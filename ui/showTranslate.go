package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/pkg/detector"
	"llmTranslator/pkg/llm"
	"llmTranslator/pkg/overlay"
	"llmTranslator/utils"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

var contentShow *widget.Label

func (mw *MainWindow) renderOptions() overlay.RenderOptions {
	s := configs.Setting.AppSetting
	return overlay.RenderOptions{
		Opacity:       s.OverlayOpacity,
		FontScale:     s.FontScale,
		FontPath:      s.FontPath,
		FreeTextStyle: s.FreeTextStyle,
	}
}

func (mw *MainWindow) useNativeOverlay() bool {
	return mw.Overlay != nil && configs.Setting.AppSetting.DisplayMode != configs.DisplayModeWindow
}

func (mw *MainWindow) translatorWindowSize() fyne.Size {
	w := float32(configs.Setting.Capture.EndX - configs.Setting.Capture.StartX)
	h := float32(configs.Setting.Capture.EndY - configs.Setting.Capture.StartY)
	if mw.TranslatorWindow != nil && mw.TranslatorWindow.Canvas() != nil {
		if scale := mw.TranslatorWindow.Canvas().Scale(); scale > 0 {
			w /= scale
			h /= scale
		}
	}
	if w < 320 {
		w = 460
	}
	if h < 140 {
		h = 220
	}
	return fyne.NewSize(w, h)
}

func (mw *MainWindow) CreateShowWindow() {
	if mw.TranslatorWindow != nil {
		mw.TranslatorWindow.Close()
		mw.TranslatorWindow = nil
	}
	mw.TranslatorWindow = mw.App.NewWindow("Translator")
	mw.TranslatorWindow.SetIcon(resourceIconPng)

	contentShow = widget.NewLabel("")
	contentShow.Wrapping = fyne.TextWrapWord

	copyBtn := widget.NewButton("复制译文", func() {
		mw.CopyLastTranslation()
	})
	clearBtn := widget.NewButton("清空记忆", func() {
		mw.ClearHistory()
	})
	toolbar := container.NewHBox(copyBtn, clearBtn)

	mw.TranslatorWindow.SetContent(container.NewBorder(toolbar, nil, nil, nil, container.NewScroll(contentShow)))
	mw.TranslatorWindow.SetCloseIntercept(func() {
		mw.TranslatorWindow.Hide()
		mw.translatorWinVisible.Store(false)
	})
	mw.TranslatorWindow.Resize(mw.translatorWindowSize())
}

func (mw *MainWindow) ResizeShowWindow() {
	if mw.TranslatorWindow == nil {
		mw.CreateShowWindow()
		return
	}
	mw.TranslatorWindow.Resize(mw.translatorWindowSize())
}

func (mw *MainWindow) showWindowText(text string) {
	fyne.Do(func() {
		if contentShow != nil && mw.TranslatorWindow != nil {
			contentShow.SetText(text)
			mw.TranslatorWindow.Show()
			mw.translatorWinVisible.Store(true)
		}
	})
}

var (
	statusDotBlue  = color.NRGBA{R: 56, G: 189, B: 248, A: 255}
	statusDotAmber = color.NRGBA{R: 251, G: 191, B: 36, A: 255}
	statusDotRed   = color.NRGBA{R: 248, G: 113, B: 113, A: 255}
)

func (mw *MainWindow) showStatusOnTarget(rect image.Rectangle, useOverlay bool, label string) {
	mw.showStatusOnTargetColored(rect, useOverlay, label, statusDotBlue)
}

func (mw *MainWindow) hideOverlay() {
	mw.stateMu.Lock()
	mw.lastStatusKey = ""
	mw.stateMu.Unlock()
	if mw.Overlay != nil {
		mw.Overlay.Hide()
	}
}

func (mw *MainWindow) showStatusOnTargetColored(rect image.Rectangle, useOverlay bool, label string, dot color.NRGBA) {
	if useOverlay {
		opts := mw.renderOptions()
		key := fmt.Sprintf("%d,%d,%d,%d|%s|%02x%02x%02x%02x|%.2f|%s",
			rect.Min.X, rect.Min.Y, rect.Max.X, rect.Max.Y,
			label, dot.R, dot.G, dot.B, dot.A, opts.FontScale, opts.FontPath)
		mw.stateMu.Lock()
		same := mw.lastStatusKey == key
		mw.stateMu.Unlock()
		if same && mw.Overlay.IsVisible() {
			return
		}
		if pillRect, pill := mw.Renderer.RenderStatusPillBounded(rect, label, dot, opts); pill != nil {
			if err := mw.Overlay.Show(pillRect, pill); err != nil {
				logHelper.Warn("显示覆盖层状态失败: %v", err)
				return
			}
			mw.stateMu.Lock()
			mw.lastStatusKey = key
			mw.stateMu.Unlock()
		}
		return
	}
	mw.showWindowText(label)
}

func (mw *MainWindow) beginTranslation() (context.Context, uint64) {
	mw.stateMu.Lock()
	defer mw.stateMu.Unlock()
	if mw.cancelTranslate != nil {
		mw.cancelTranslate()
	}
	timeout := time.Duration(configs.Setting.LLM.MaxResponseTime) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	mw.translateSeq++
	seq := mw.translateSeq
	mw.cancelTranslate = cancel
	return ctx, seq
}

func (mw *MainWindow) finishTranslation(seq uint64) {
	mw.stateMu.Lock()
	defer mw.stateMu.Unlock()
	if mw.translateSeq == seq {
		mw.cancelTranslate = nil
	}
}

func (mw *MainWindow) isCurrentSeq(seq uint64) bool {
	mw.stateMu.Lock()
	defer mw.stateMu.Unlock()
	return mw.translateSeq == seq
}

func (mw *MainWindow) cancelActiveTranslation() {
	mw.stateMu.Lock()
	cancel := mw.cancelTranslate
	mw.cancelTranslate = nil
	mw.translateSeq++
	mw.stateMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (mw *MainWindow) snapshotHistory() []llm.HistoryTurn {
	mw.stateMu.Lock()
	defer mw.stateMu.Unlock()
	if len(mw.history) == 0 {
		return nil
	}
	out := make([]llm.HistoryTurn, len(mw.history))
	copy(out, mw.history)
	return out
}

func isBrokenJSONBlob(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return false
	}
	return strings.HasPrefix(trimmed, "{") ||
		strings.HasPrefix(trimmed, "```json") ||
		strings.Contains(trimmed, `"blocks":`) ||
		strings.Contains(trimmed, `"box":`)
}

func sanitizeHistoryText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if s == "" || isBrokenJSONBlob(s) {
		return ""
	}
	r := []rune(s)
	if maxRunes > 0 && len(r) > maxRunes {
		return string(r[:maxRunes])
	}
	return s
}

func (mw *MainWindow) appendHistory(orig, translation string) {
	translation = strings.TrimSpace(translation)
	if translation == "" {
		return
	}
	maxTurns := configs.Setting.LLM.ContextTurns
	mw.stateMu.Lock()
	mw.lastTranslationText = translation
	if maxTurns > 0 {
		cleanTrans := sanitizeHistoryText(translation, 220)
		cleanOrig := sanitizeHistoryText(orig, 180)
		if cleanTrans != "" {
			mw.history = append(mw.history, llm.HistoryTurn{
				Original:    cleanOrig,
				Translation: cleanTrans,
			})
			if len(mw.history) > maxTurns {
				mw.history = mw.history[len(mw.history)-maxTurns:]
			}
		}
	}
	mw.stateMu.Unlock()
	mw.notifyStateChanged()
}

func (mw *MainWindow) storeLastOverlay(bounds image.Rectangle, img *image.RGBA, anchor uintptr) {
	mw.stateMu.Lock()
	mw.lastOverlayBounds = bounds
	mw.lastOverlayImg = img
	mw.lastOverlayAnchor = anchor
	mw.lastStatusKey = ""
	mw.stateMu.Unlock()
}

// ClearHistory 清空连续对话上下文记忆。
func (mw *MainWindow) ClearHistory() {
	mw.stateMu.Lock()
	mw.history = nil
	mw.stateMu.Unlock()
	mw.notifyStateChanged()
}

// HistoryCount 返回当前缓存的上下文轮数。
func (mw *MainWindow) HistoryCount() int {
	mw.stateMu.Lock()
	defer mw.stateMu.Unlock()
	return len(mw.history)
}

func (mw *MainWindow) getFrameCache() *frameTranslationCache {
	mw.stateMu.Lock()
	defer mw.stateMu.Unlock()
	if mw.frameCache == nil {
		mw.frameCache = newFrameTranslationCache(defaultFrameCacheMaxEntries)
	}
	return mw.frameCache
}

func (mw *MainWindow) getGameLayouts() *gameLayoutTracker {
	mw.stateMu.Lock()
	defer mw.stateMu.Unlock()
	if mw.gameLayouts == nil {
		mw.gameLayouts = newGameLayoutTracker()
	}
	return mw.gameLayouts
}

func (mw *MainWindow) learnGameLayout(blocks []llm.RegionBlock, scene configs.SceneState) {
	if mw.getGameLayouts().LearnFromBlocks(blocks, scene) {
		mw.notifyStateChanged()
	}
}

// ClearCache 清空画面译文 LRU 缓存。
func (mw *MainWindow) ClearCache() {
	mw.getFrameCache().Clear()
	mw.notifyStateChanged()
}

// CacheCount 返回当前已缓存的画面译文条数。
func (mw *MainWindow) CacheCount() int {
	return mw.getFrameCache().Len()
}

func (mw *MainWindow) setLastTranslationText(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	mw.stateMu.Lock()
	mw.lastTranslationText = text
	mw.stateMu.Unlock()
}

func (mw *MainWindow) applyCachedFrame(rect image.Rectangle, img *image.RGBA, entry frameCacheEntry, useOverlay bool, anchorHWND uintptr, scene configs.SceneState) {
	opts := mw.renderOptions()
	if entry.IsEmpty {
		if useOverlay {
			mw.hideOverlay()
		}
		return
	}
	if entry.IsSubtitle {
		if useOverlay {
			if hud := mw.Renderer.RenderSubtitleHUD(rect.Dx(), rect.Dy(), img, entry.Subtitle, opts); hud != nil {
				if err := mw.Overlay.Show(rect, hud); err != nil {
					logHelper.Warn("显示缓存字幕覆盖层失败: %v", err)
				}
				mw.storeLastOverlay(rect, hud, anchorHWND)
			}
		} else {
			mw.showWindowText(entry.Subtitle)
		}
		mw.setLastTranslationText(entry.Subtitle)
		return
	}
	if len(entry.Blocks) > 0 && useOverlay {
		if overlayImg := mw.Renderer.RenderInPlaceBlocks(rect.Dx(), rect.Dy(), img, entry.Blocks, opts); overlayImg != nil {
			if err := mw.Overlay.Show(rect, overlayImg); err != nil {
				logHelper.Warn("显示缓存原位覆盖层失败: %v", err)
			}
			mw.storeLastOverlay(rect, overlayImg, anchorHWND)
		}
		var joined strings.Builder
		for i, b := range entry.Blocks {
			if i > 0 {
				joined.WriteByte('\n')
			}
			joined.WriteString(b.Text)
		}
		mw.setLastTranslationText(joined.String())
		mw.learnGameLayout(entry.Blocks, scene)
	}
}

// CopyLastTranslation 复制最近一次翻译结果到系统剪贴板。
func (mw *MainWindow) CopyLastTranslation() {
	mw.stateMu.Lock()
	text := mw.lastTranslationText
	mw.stateMu.Unlock()
	if strings.TrimSpace(text) == "" || mw.Window == nil {
		return
	}
	fyne.Do(func() {
		if clip := mw.App.Clipboard(); clip != nil {
			clip.SetContent(text)
		}
	})
}

func (mw *MainWindow) captureRegionForTranslate(rect image.Rectangle) (*image.RGBA, error) {
	needHide := mw.Overlay == nil || !mw.Overlay.IsExcludedFromCapture()
	if needHide {
		fyne.DoAndWait(func() {
			if mw.TranslatorWindow != nil {
				mw.TranslatorWindow.Hide()
			}
			if !mw.isTray && mw.Window != nil {
				mw.Window.Hide()
			}
		})
		if mw.Overlay != nil && mw.Overlay.IsVisible() {
			mw.hideOverlay()
		}
		time.Sleep(180 * time.Millisecond)
	}
	return utils.CaptureImg(rect.Min, rect.Max)
}

// FixedCaptureRect 返回当前保存的固定选区或上次绑定窗口坐标。
func FixedCaptureRect() image.Rectangle {
	c := configs.Setting.Capture
	return image.Rect(c.StartX, c.StartY, c.EndX, c.EndY)
}

var (
	errBoundWindowClosed = errors.New("绑定窗口已关闭")
	errBoundWindowHidden = errors.New("绑定窗口已最小化或暂不可见")
)

func (mw *MainWindow) resolveFixedTarget(allowReconnect bool) (hwnd uintptr, clientBounds, targetRect image.Rectangle, isWindow bool, err error) {
	hwnd, clientBounds, targetRect, _, _, isWindow, err = mw.resolveFixedTargetInfo(allowReconnect)
	return
}

func (mw *MainWindow) resolveFixedTargetInfo(allowReconnect bool) (hwnd uintptr, clientBounds, targetRect image.Rectangle, winTitle, winProc string, isWindow bool, err error) {
	c := configs.Setting.Capture
	if c.Mode == configs.CaptureModeWindow {
		h := mw.boundHWND.Load()
		if h != 0 {
			if cur, gErr := utils.GetWindowBounds(h); gErr == nil {
				cb := cur.HitRect()
				sub := utils.ResolveSubRect(cb, c.HasSubRect, c.SubRelX, c.SubRelY, c.SubRelW, c.SubRelH)
				return cur.Handle, cb, sub, cur.Title, cur.Process, true, nil
			}
			// 句柄仍存在说明只是最小化/暂时隐藏，暂停抓取等待恢复，绝不乱跳其他窗口。
			if utils.IsWindowAlive(h) {
				return 0, image.Rectangle{}, image.Rectangle{}, c.WindowTitle, c.WindowProcess, true, errBoundWindowHidden
			}
			// 原绑定窗口已关闭销毁：清空句柄并严禁自动重连到其他窗口（防止误烧云端 API）。
			mw.boundHWND.Store(0)
			return 0, image.Rectangle{}, image.Rectangle{}, c.WindowTitle, c.WindowProcess, true, fmt.Errorf("%w（%s），请重新选择窗口或按 %s", errBoundWindowClosed, c.WindowTitle, configs.Setting.HotKey.Capture)
		}

		// 仅在程序刚启动尚未持有 HWND 且用户主动触发时，按“进程+类名+标题”做严格重连。
		if allowReconnect {
			candidates, lErr := utils.ListCapturableWindows()
			if lErr == nil {
				if matched, found := utils.MatchWindow(candidates, c.WindowClass, c.WindowTitle, c.WindowProcess); found {
					mw.boundHWND.Store(matched.Handle)
					cb := matched.HitRect()
					sub := utils.ResolveSubRect(cb, c.HasSubRect, c.SubRelX, c.SubRelY, c.SubRelW, c.SubRelH)
					return matched.Handle, cb, sub, matched.Title, matched.Process, true, nil
				}
			}
		}
		return 0, image.Rectangle{}, image.Rectangle{}, c.WindowTitle, c.WindowProcess, true, fmt.Errorf("未找到绑定窗口（%s），请重新选择窗口或按 %s", c.WindowTitle, configs.Setting.HotKey.Capture)
	}

	rect := FixedCaptureRect()
	if rect.Empty() {
		return 0, image.Rectangle{}, image.Rectangle{}, "", "", false, fmt.Errorf("请先绑定窗口或按 %s 框选翻译区域", configs.Setting.HotKey.Capture)
	}
	return 0, rect, rect, "", "", false, nil
}

func (mw *MainWindow) captureFixedImage(hwnd uintptr, clientBounds, targetRect image.Rectangle, isWindow, hideUI bool) (*image.RGBA, error) {
	if isWindow && hwnd != 0 {
		allowDirectBitBlt := mw.Overlay != nil && mw.Overlay.IsExcludedFromCapture()
		fullImg, err := utils.CaptureWindowImageEx(hwnd, clientBounds, allowDirectBitBlt)
		if err != nil {
			return nil, err
		}
		if targetRect != clientBounds {
			local := targetRect.Sub(clientBounds.Min).Intersect(fullImg.Bounds())
			if !local.Empty() {
				return utils.ToRGBA(fullImg.SubImage(local)), nil
			}
		}
		return fullImg, nil
	}
	if hideUI {
		return mw.captureRegionForTranslate(targetRect)
	}
	return utils.CaptureImg(targetRect.Min, targetRect.Max)
}

// TranslateFixedRegion 翻译当前绑定的窗口源或固定屏幕区域。
func (mw *MainWindow) TranslateFixedRegion() {
	go func() {
		defer logHelper.RecoverPanic("translate-fixed-region")
		hwnd, cb, targetRect, isWindow, err := mw.resolveFixedTarget(true)
		if err != nil {
			mw.showWindowText(err.Error())
			return
		}
		var img *image.RGBA
		img, err = mw.captureFixedImage(hwnd, cb, targetRect, isWindow, true)
		if err != nil {
			logHelper.Error("捕捉画面失败: %v", err)
			if mw.Overlay != nil && isWindow {
				mw.Overlay.SetAnchorWindow(hwnd)
			}
			mw.showStatusOnTarget(targetRect, mw.useNativeOverlay(), fmt.Sprintf("截图失败: %v", err))
			return
		}
		var anchor uintptr
		if isWindow {
			anchor = hwnd
		}
		mw.translateRectInternal(targetRect, img, false, anchor)
	}()
}

// TranslateRect 异步翻译指定屏幕区域（preCaptured 为空时自动在内存中截取）。
func (mw *MainWindow) TranslateRect(rect image.Rectangle, preCaptured *image.RGBA) {
	mw.translateRectWithAnchor(rect, preCaptured, 0)
}

func (mw *MainWindow) translateRectWithAnchor(rect image.Rectangle, preCaptured *image.RGBA, anchorHWND uintptr) {
	go func() {
		defer logHelper.RecoverPanic("translate-rect")
		mw.translateRectInternal(rect, preCaptured, false, anchorHWND)
	}()
}

// translateRectInternal 执行一次翻译请求，返回 true 表示该帧已完成翻译（未取消、未报错）。
func (mw *MainWindow) translateRectInternal(rect image.Rectangle, preCaptured *image.RGBA, fromAutoWatch bool, anchorHWND uintptr) bool {
	if rect.Empty() {
		return false
	}
	ctx, seq := mw.beginTranslation()
	defer mw.finishTranslation(seq)

	useOverlay := mw.useNativeOverlay()
	if useOverlay {
		mw.Overlay.SetAnchorWindow(anchorHWND)
	}
	mode := configs.Setting.AppSetting.DisplayMode

	img := preCaptured
	if img == nil {
		var err error
		img, err = mw.captureRegionForTranslate(rect)
		if err != nil {
			logHelper.Error("区域截图失败: %v", err)
			if !fromAutoWatch {
				mw.showStatusOnTargetColored(rect, useOverlay, fmt.Sprintf("截图失败: %v", err), statusDotRed)
			}
			return false
		}
	}
	if !mw.isCurrentSeq(seq) {
		return false
	}

	scene := configs.GetSceneState()
	cacheKey := currentFrameCacheKey()
	frameSig := utils.ComputeFrameSignature(img)
	frameW, frameH := img.Bounds().Dx(), img.Bounds().Dy()
	// 自动监测模式优先查 LRU 画面缓存：漫画回翻与二游主菜单往返可直接秒开，不闪加载条、不调模型。
	// 手动热键触发则强制重译并覆盖缓存，方便修正不满意的译文。
	if fromAutoWatch {
		if cached, hit := mw.getFrameCache().Lookup(cacheKey, frameSig, frameW, frameH); hit {
			logHelper.WriteInfo("命中画面翻译缓存: mode=%s blocks=%d empty=%v", cacheKey.DisplayMode, len(cached.Blocks), cached.IsEmpty)
			mw.applyCachedFrame(rect, img, cached, useOverlay, anchorHWND, scene)
			return true
		}
	}

	// 无论手动触发还是自动监测翻页，调用 LLM 时立刻展示带计时的加载胶囊，让用户明确感知已触发。
	var (
		loadingMu        sync.Mutex
		stopLoading      bool
		closeLoadingOnce sync.Once
	)
	loadingDone := make(chan struct{})
	haltLoading := func() {
		loadingMu.Lock()
		stopLoading = true
		loadingMu.Unlock()
		closeLoadingOnce.Do(func() { close(loadingDone) })
	}
	defer haltLoading()

	mw.showStatusOnTargetColored(rect, useOverlay, "翻译中... 0s", statusDotBlue)
	startedAt := time.Now()
	go func() {
		defer logHelper.RecoverPanic("loading-pill-timer")
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-loadingDone:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				elapsed := int(time.Since(startedAt).Seconds())
				if elapsed < 1 {
					elapsed = 1
				}
				loadingMu.Lock()
				if stopLoading || !mw.isCurrentSeq(seq) {
					loadingMu.Unlock()
					return
				}
				mw.showStatusOnTargetColored(rect, useOverlay, fmt.Sprintf("翻译中... %ds", elapsed), statusDotBlue)
				loadingMu.Unlock()
			}
		}
	}()

	fullBounds := img.Bounds()
	contentRect := computeTranslationContentRect(img, scene)
	sendImg := image.Image(img)
	if !contentRect.Empty() && contentRect != fullBounds {
		sendImg = img.SubImage(contentRect)
	} else {
		contentRect = fullBounds
	}

	history := mw.snapshotHistory()
	opts := mw.renderOptions()

	// 模式一：画面原位替换（优先使用本地检测器 + Set-of-Mark 编号流式翻译，未就绪或禁用时自动回退纯 VLM 坐标）
	if useOverlay && mode == configs.DisplayModeOverlayReplace {
		if configs.Setting.AppSetting.UseBubbleDetector && detector.GetStatus().Ready() {
			detected, detErr := detector.Detect(sendImg)
			if !mw.isCurrentSeq(seq) {
				return false
			}
			if detErr != nil {
				logHelper.Warn("本地气泡检测失败，回退纯 VLM 坐标模式: %v", detErr)
			} else if len(detected) == 0 {
				if fromAutoWatch && configs.GetSceneState().EffectiveScene != configs.SceneModeGame {
					haltLoading()
					mw.hideOverlay()
					mw.getFrameCache().Put(cacheKey, frameSig, frameW, frameH, frameCacheEntry{IsEmpty: true})
					mw.notifyStateChanged()
					return true
				}
				// 游戏模式或手动触发未检测到漫画气泡时继续回退纯 VLM，兼容无框字幕/Galgame 画面。
			} else {
				idToMeta := buildIDToRegionMeta(detected, contentRect, fullBounds)
				annotated := detector.DrawNumberedBoxes(sendImg, detected)
				somBytes, somMime, _, _, encErr := utils.PrepareImageForLLM(annotated, configs.Setting.LLM.MaxImageEdge)
				if encErr != nil {
					haltLoading()
					logHelper.Error("编号图像编码失败: %v", encErr)
					mw.showStatusOnTargetColored(rect, true, fmt.Sprintf("图像编码失败: %v", encErr), statusDotRed)
					return false
				}
				if !mw.isCurrentSeq(seq) {
					return false
				}

				seen := make(map[int]llm.RegionBlock, len(detected))
				order := make([]int, 0, len(detected))
				onIDBlock := func(idBlk llm.IDBlock) {
					if !mw.isCurrentSeq(seq) || errors.Is(ctx.Err(), context.Canceled) {
						return
					}
					meta, ok := idToMeta[idBlk.ID]
					if !ok {
						return
					}
					haltLoading()
					if _, exists := seen[idBlk.ID]; !exists {
						order = append(order, idBlk.ID)
					}
					seen[idBlk.ID] = llm.RegionBlock{
						Box:        meta.Box,
						Text:       idBlk.Text,
						Original:   idBlk.Original,
						IsFreeText: meta.IsFreeText,
					}
					partialBlocks := make([]llm.RegionBlock, 0, len(order))
					for _, id := range order {
						partialBlocks = append(partialBlocks, seen[id])
					}
					partial := mw.Renderer.RenderInPlaceBlocks(rect.Dx(), rect.Dy(), img, partialBlocks, opts)
					if partial != nil {
						mw.Renderer.DrawStatusPillOn(partial, fmt.Sprintf("翻译中... 已出 %d/%d 处", len(partialBlocks), len(detected)), statusDotBlue, opts)
						if err := mw.Overlay.Show(rect, partial); err != nil {
							logHelper.Warn("流式刷新覆盖层失败: %v", err)
						}
						mw.storeLastOverlay(rect, partial, anchorHWND)
					}
				}

				idBlocks, rawFallback, err := llm.TranslateImageRegionsByID(ctx, somBytes, somMime, len(detected), history, onIDBlock)
				haltLoading()
				if !mw.isCurrentSeq(seq) || errors.Is(err, context.Canceled) {
					return false
				}
				if err != nil {
					mw.showStatusOnTargetColored(rect, true, fmt.Sprintf("翻译失败: %v", trimErr(err)), statusDotRed)
					return false
				}
				mappedBlocks := mapIDBlocksToRegions(idBlocks, idToMeta)
				if len(mappedBlocks) > 0 {
					overlayImg := mw.Renderer.RenderInPlaceBlocks(rect.Dx(), rect.Dy(), img, mappedBlocks, opts)
					if overlayImg != nil {
						if err := mw.Overlay.Show(rect, overlayImg); err != nil {
							logHelper.Error("刷新覆盖层失败: %v", err)
						}
						mw.storeLastOverlay(rect, overlayImg, anchorHWND)
					}
					var joined strings.Builder
					var origJoined strings.Builder
					for i, b := range mappedBlocks {
						if i > 0 {
							joined.WriteByte('\n')
							origJoined.WriteByte('\n')
						}
						joined.WriteString(b.Text)
						origJoined.WriteString(b.Original)
					}
					mw.getFrameCache().Put(cacheKey, frameSig, frameW, frameH, frameCacheEntry{
						Blocks:   mappedBlocks,
						Original: origJoined.String(),
					})
					mw.appendHistory(origJoined.String(), joined.String())
					mw.learnGameLayout(mappedBlocks, scene)
					return true
				}
				if rawFallback != "" {
					if isBrokenJSONBlob(rawFallback) {
						logHelper.Warn("模型返回的编号 JSON 不完整或被截断，已跳过写入上下文 (len=%d)", len(rawFallback))
						mw.showStatusOnTargetColored(rect, true, "输出被截断或格式异常（已跳过）", statusDotRed)
						return false
					}
					hud := mw.Renderer.RenderSubtitleHUD(rect.Dx(), rect.Dy(), img, rawFallback, opts)
					if hud != nil {
						_ = mw.Overlay.Show(rect, hud)
						mw.storeLastOverlay(rect, hud, anchorHWND)
					}
					mw.getFrameCache().Put(cacheKey, frameSig, frameW, frameH, frameCacheEntry{
						IsSubtitle: true,
						Subtitle:   rawFallback,
					})
					mw.appendHistory("", rawFallback)
					return true
				}
				if fromAutoWatch {
					mw.hideOverlay()
				} else {
					mw.showStatusOnTargetColored(rect, true, "未检测到有效台词", statusDotAmber)
				}
				mw.getFrameCache().Put(cacheKey, frameSig, frameW, frameH, frameCacheEntry{IsEmpty: true})
				mw.notifyStateChanged()
				return true
			}
		}

		imgBytes, mime, imgW, imgH, err := utils.PrepareImageForLLM(sendImg, configs.Setting.LLM.MaxImageEdge)
		if err != nil {
			haltLoading()
			logHelper.Error("图像编码失败: %v", err)
			mw.showStatusOnTargetColored(rect, true, fmt.Sprintf("图像编码失败: %v", err), statusDotRed)
			return false
		}
		if !mw.isCurrentSeq(seq) {
			return false
		}

		var streamedBlocks []llm.RegionBlock
		onBlock := func(blk llm.RegionBlock) {
			if !mw.isCurrentSeq(seq) || errors.Is(ctx.Err(), context.Canceled) {
				return
			}
			haltLoading()
			mapped := remapRegionBoxes([]llm.RegionBlock{blk}, contentRect, fullBounds)[0]
			streamedBlocks = append(streamedBlocks, mapped)
			partial := mw.Renderer.RenderInPlaceBlocks(rect.Dx(), rect.Dy(), img, streamedBlocks, opts)
			if partial != nil {
				mw.Renderer.DrawStatusPillOn(partial, fmt.Sprintf("翻译中... 已出 %d 处", len(streamedBlocks)), statusDotBlue, opts)
				if err := mw.Overlay.Show(rect, partial); err != nil {
					logHelper.Warn("流式刷新覆盖层失败: %v", err)
				}
				mw.storeLastOverlay(rect, partial, anchorHWND)
			}
		}

		blocks, rawFallback, err := llm.TranslateImageRegions(ctx, imgBytes, mime, imgW, imgH, history, onBlock)
		haltLoading()
		if !mw.isCurrentSeq(seq) || errors.Is(err, context.Canceled) {
			return false
		}
		if err != nil {
			mw.showStatusOnTargetColored(rect, true, fmt.Sprintf("翻译失败: %v", trimErr(err)), statusDotRed)
			return false
		}
		if len(blocks) > 0 {
			blocks = remapRegionBoxes(blocks, contentRect, fullBounds)
			overlayImg := mw.Renderer.RenderInPlaceBlocks(rect.Dx(), rect.Dy(), img, blocks, opts)
			if overlayImg != nil {
				if err := mw.Overlay.Show(rect, overlayImg); err != nil {
					logHelper.Error("刷新覆盖层失败: %v", err)
				}
				mw.storeLastOverlay(rect, overlayImg, anchorHWND)
			}
			var joined strings.Builder
			var origJoined strings.Builder
			for i, b := range blocks {
				if i > 0 {
					joined.WriteByte('\n')
					origJoined.WriteByte('\n')
				}
				joined.WriteString(b.Text)
				origJoined.WriteString(b.Original)
			}
			mw.getFrameCache().Put(cacheKey, frameSig, frameW, frameH, frameCacheEntry{
				Blocks:   blocks,
				Original: origJoined.String(),
			})
			mw.appendHistory(origJoined.String(), joined.String())
			mw.learnGameLayout(blocks, scene)
			return true
		}
		if rawFallback != "" {
			if isBrokenJSONBlob(rawFallback) {
				logHelper.Warn("模型返回的区域 JSON 不完整或被截断，已跳过写入上下文 (len=%d)", len(rawFallback))
				mw.showStatusOnTargetColored(rect, true, "输出被截断或格式异常（已跳过）", statusDotRed)
				return false
			}
			// 模型未返回结构化 JSON 时优雅回退为字幕卡片
			hud := mw.Renderer.RenderSubtitleHUD(rect.Dx(), rect.Dy(), img, rawFallback, opts)
			if hud != nil {
				_ = mw.Overlay.Show(rect, hud)
				mw.storeLastOverlay(rect, hud, anchorHWND)
			}
			mw.getFrameCache().Put(cacheKey, frameSig, frameW, frameH, frameCacheEntry{
				IsSubtitle: true,
				Subtitle:   rawFallback,
			})
			mw.appendHistory("", rawFallback)
			return true
		}
		// 无文字：自动监测静默隐藏，手动触发显示轻量提示
		if fromAutoWatch {
			mw.hideOverlay()
		} else {
			mw.showStatusOnTargetColored(rect, true, "未检测到文字", statusDotAmber)
		}
		mw.getFrameCache().Put(cacheKey, frameSig, frameW, frameH, frameCacheEntry{IsEmpty: true})
		mw.notifyStateChanged()
		return true
	}

	imgBytes, mime, _, _, err := utils.PrepareImageForLLM(sendImg, configs.Setting.LLM.MaxImageEdge)
	if err != nil {
		haltLoading()
		logHelper.Error("图像编码失败: %v", err)
		mw.showStatusOnTargetColored(rect, useOverlay, fmt.Sprintf("图像编码失败: %v", err), statusDotRed)
		return false
	}
	if !mw.isCurrentSeq(seq) {
		return false
	}

	// 模式二/三：流式字幕覆盖或独立译文窗口
	var (
		streamBuf  strings.Builder
		lastRender time.Time
	)
	renderProgress := func(text string, force bool) {
		if !mw.isCurrentSeq(seq) {
			return
		}
		now := time.Now()
		if !force && now.Sub(lastRender) < 60*time.Millisecond {
			return
		}
		lastRender = now
		if useOverlay {
			hud := mw.Renderer.RenderSubtitleHUD(rect.Dx(), rect.Dy(), img, text, opts)
			if hud != nil {
				_ = mw.Overlay.Show(rect, hud)
				mw.storeLastOverlay(rect, hud, anchorHWND)
			}
			return
		}
		mw.showWindowText(text)
	}

	result, err := llm.TranslateImageSubtitle(ctx, imgBytes, mime, history, func(delta string) {
		haltLoading()
		streamBuf.WriteString(delta)
		renderProgress(streamBuf.String(), false)
	})
	haltLoading()
	if !mw.isCurrentSeq(seq) || errors.Is(err, context.Canceled) {
		return false
	}
	if err != nil {
		mw.showStatusOnTargetColored(rect, useOverlay, fmt.Sprintf("翻译失败: %v", trimErr(err)), statusDotRed)
		return false
	}
	result = strings.TrimSpace(result)
	if result == "" {
		if fromAutoWatch && useOverlay {
			mw.hideOverlay()
		} else {
			mw.showStatusOnTargetColored(rect, useOverlay, "未检测到文字", statusDotAmber)
		}
		mw.getFrameCache().Put(cacheKey, frameSig, frameW, frameH, frameCacheEntry{IsEmpty: true})
		mw.notifyStateChanged()
		return true
	}
	renderProgress(result, true)
	mw.getFrameCache().Put(cacheKey, frameSig, frameW, frameH, frameCacheEntry{
		IsSubtitle: true,
		Subtitle:   result,
	})
	mw.appendHistory("", result)
	return true
}

func trimErr(err error) string {
	s := strings.TrimSpace(err.Error())
	r := []rune(s)
	if len(r) > 80 {
		return string(r[:80]) + "..."
	}
	return s
}

// ToggleOverlay 一键显示/隐藏当前覆盖层（或独立译文窗口）。
func (mw *MainWindow) ToggleOverlay() {
	if mw.useNativeOverlay() {
		if mw.Overlay.IsVisible() {
			mw.hideOverlay()
			return
		}
		mw.stateMu.Lock()
		bounds := mw.lastOverlayBounds
		img := mw.lastOverlayImg
		anchor := mw.lastOverlayAnchor
		mw.stateMu.Unlock()
		if img != nil && !bounds.Empty() {
			mw.Overlay.SetAnchorWindow(anchor)
			_ = mw.Overlay.Show(bounds, img)
		}
		return
	}

	fyne.Do(func() {
		if mw.TranslatorWindow == nil {
			return
		}
		if mw.translatorWinVisible.Load() {
			mw.TranslatorWindow.Hide()
			mw.translatorWinVisible.Store(false)
		} else {
			mw.TranslatorWindow.Show()
			mw.translatorWinVisible.Store(true)
		}
	})
}

func (mw *MainWindow) stopAutoWatch() {
	mw.stateMu.Lock()
	cancel := mw.autoWatchCancel
	mw.autoWatchCancel = nil
	mw.stateMu.Unlock()
	if cancel != nil {
		cancel()
	}
	mw.autoWatchActive.Store(false)
	// 关闭自动监测时立即取消在途请求并隐藏覆盖层，避免旧页面译文一直滞留屏幕。
	mw.cancelActiveTranslation()
	if mw.Overlay != nil && mw.Overlay.IsVisible() {
		mw.hideOverlay()
	}
	mw.notifyStateChanged()
}

// ToggleAutoWatch 开关固定区域或绑定窗口自动画面变化监测翻译。
func (mw *MainWindow) ToggleAutoWatch() {
	if mw.autoWatchActive.Load() {
		mw.stopAutoWatch()
		fyne.Do(func() {
			mw.App.SendNotification(fyne.NewNotification("自动监测", "已关闭自动翻译监测"))
		})
		return
	}

	if _, _, _, _, err := mw.resolveFixedTarget(true); err != nil {
		mw.showWindowText(err.Error())
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	mw.stateMu.Lock()
	mw.autoWatchCancel = cancel
	mw.stateMu.Unlock()
	mw.autoWatchActive.Store(true)
	mw.notifyStateChanged()

	fyne.Do(func() {
		mw.App.SendNotification(fyne.NewNotification("自动监测", "已开启自动翻译监测"))
	})

	go mw.runAutoWatchLoop(ctx)
}

func computeTranslationContentRect(img *image.RGBA, scene configs.SceneState) image.Rectangle {
	if img == nil || img.Bounds().Empty() {
		return image.Rectangle{}
	}
	fullBounds := img.Bounds()
	base := fullBounds
	// 漫画模式下用重点权重区（focus_box）直接裁掉浏览器标签栏、地址栏、书签栏与侧边栏，避免误译界面 UI；
	// 游戏模式保留全图送入翻译，以免漏掉偶尔出现在对话框外的居中选项或角色名牌。
	if scene.EffectiveScene == configs.SceneModeManga && scene.HasFocusRect {
		if f := utils.ResolveSubRect(fullBounds, true, scene.FocusRelX, scene.FocusRelY, scene.FocusRelW, scene.FocusRelH); !f.Empty() && f.Dx() >= 80 && f.Dy() >= 80 {
			base = f
		}
	}
	sub := img
	if base != fullBounds {
		sub = utils.ToRGBA(img.SubImage(base))
	}
	trimmed := utils.FindContentBounds(sub)
	if !trimmed.Empty() {
		out := trimmed.Add(base.Min).Intersect(fullBounds)
		if !out.Empty() {
			return out
		}
	}
	return base
}

func isFrameStable(d utils.FrameDiffMetrics) bool {
	// 严格判定：避免漫画平滑翻页尾段提前抓拍发给 LLM。
	return d.MAD < 0.5 && d.ChangedRatio < 0.002
}

func isFrameStableForScene(d utils.FrameDiffMetrics, scene configs.SceneState) bool {
	if scene.EffectiveScene == configs.SceneModeGame {
		if d.HasFocus {
			// 游戏已提取重点权重区（如底部字幕带）：忽略外部飘樱花/云朵/Live2D 眨眼，仅在权重区内判稳并容许 1~2 片零星花瓣穿过。
			return d.FocusMAD < 0.9 && d.FocusChangedRatio < 0.008
		}
		// 游戏无固定对话框区域：适度放宽全图散点粒子抖动容差。
		return d.MAD < 1.0 && d.ChangedRatio < 0.012
	}
	if scene.EffectiveScene == configs.SceneModeManga && d.HasFocus {
		// 漫画模式在正文权重区内保持严格翻页停稳检测，同时忽略标签栏/加载图标/下载动画变化。
		return d.FocusMAD < 0.5 && d.FocusChangedRatio < 0.002
	}
	return isFrameStable(d)
}

func isSameFrame(d utils.FrameDiffMetrics) bool {
	return d.MAD < 1.2 && d.ChangedRatio < 0.006
}

func isSameFrameForScene(d utils.FrameDiffMetrics, scene configs.SceneState) bool {
	if d.HasFocus {
		if scene.EffectiveScene == configs.SceneModeGame {
			return d.FocusMAD < 0.9 && d.FocusChangedRatio < 0.008
		}
		if scene.EffectiveScene == configs.SceneModeManga {
			return d.FocusMAD < 1.2 && d.FocusChangedRatio < 0.006
		}
	}
	return isSameFrame(d)
}

func sceneSoftMovingParams(scene configs.SceneState) (tickLimit int, maxMAD float64, maxCancels int) {
	if scene.EffectiveScene == configs.SceneModeGame {
		// 游戏微动（如花瓣穿过文字区）最多等待约 5 tick (~2s)，避免长时间卡死在“等待文字出完...”。
		return 5, 3.0, 4
	}
	return 12, 2.5, 2
}

func sceneEffectiveMAD(d utils.FrameDiffMetrics, scene configs.SceneState) float64 {
	if d.HasFocus && (scene.EffectiveScene == configs.SceneModeGame || scene.EffectiveScene == configs.SceneModeManga) {
		return d.FocusMAD
	}
	return d.MAD
}

func sceneEffectiveChangedRatio(d utils.FrameDiffMetrics, scene configs.SceneState) float64 {
	if d.HasFocus && (scene.EffectiveScene == configs.SceneModeGame || scene.EffectiveScene == configs.SceneModeManga) {
		return d.FocusChangedRatio
	}
	return d.ChangedRatio
}

func remapRegionBoxes(blocks []llm.RegionBlock, contentRect, fullBounds image.Rectangle) []llm.RegionBlock {
	if len(blocks) == 0 || contentRect.Empty() || fullBounds.Empty() || contentRect == fullBounds {
		return blocks
	}
	fw := float64(fullBounds.Dx())
	fh := float64(fullBounds.Dy())
	cw := float64(contentRect.Dx())
	ch := float64(contentRect.Dy())
	ox := float64(contentRect.Min.X - fullBounds.Min.X)
	oy := float64(contentRect.Min.Y - fullBounds.Min.Y)

	out := make([]llm.RegionBlock, len(blocks))
	for i, b := range blocks {
		nb := b
		x1 := int(((ox + float64(b.Box[0])*cw/1000.0) * 1000.0 / fw) + 0.5)
		y1 := int(((oy + float64(b.Box[1])*ch/1000.0) * 1000.0 / fh) + 0.5)
		x2 := int(((ox + float64(b.Box[2])*cw/1000.0) * 1000.0 / fw) + 0.5)
		y2 := int(((oy + float64(b.Box[3])*ch/1000.0) * 1000.0 / fh) + 0.5)
		clamp := func(v int) int {
			if v < 0 {
				return 0
			}
			if v > 1000 {
				return 1000
			}
			return v
		}
		nb.Box = [4]int{clamp(x1), clamp(y1), clamp(x2), clamp(y2)}
		out[i] = nb
	}
	return out
}

type somRegionMeta struct {
	Box        [4]int
	IsFreeText bool
}

func buildIDToRegionMeta(detected []detector.Box, contentRect, fullBounds image.Rectangle) map[int]somRegionMeta {
	out := make(map[int]somRegionMeta, len(detected))
	if len(detected) == 0 || fullBounds.Empty() {
		return out
	}
	fw := float64(fullBounds.Dx())
	fh := float64(fullBounds.Dy())
	ox := float64(contentRect.Min.X - fullBounds.Min.X)
	oy := float64(contentRect.Min.Y - fullBounds.Min.Y)
	clamp := func(v int) int {
		if v < 0 {
			return 0
		}
		if v > 1000 {
			return 1000
		}
		return v
	}
	for _, d := range detected {
		x1 := clamp(int(((ox + float64(d.Rect.Min.X)) * 1000.0 / fw) + 0.5))
		y1 := clamp(int(((oy + float64(d.Rect.Min.Y)) * 1000.0 / fh) + 0.5))
		x2 := clamp(int(((ox + float64(d.Rect.Max.X)) * 1000.0 / fw) + 0.5))
		y2 := clamp(int(((oy + float64(d.Rect.Max.Y)) * 1000.0 / fh) + 0.5))
		if x2 > x1 && y2 > y1 {
			out[d.ID] = somRegionMeta{
				Box:        [4]int{x1, y1, x2, y2},
				IsFreeText: d.Class == detector.ClassTextFree,
			}
		}
	}
	return out
}

func mapIDBlocksToRegions(idBlocks []llm.IDBlock, idToMeta map[int]somRegionMeta) []llm.RegionBlock {
	if len(idBlocks) == 0 || len(idToMeta) == 0 {
		return nil
	}
	seen := make(map[int]llm.RegionBlock, len(idBlocks))
	order := make([]int, 0, len(idBlocks))
	for _, b := range idBlocks {
		meta, ok := idToMeta[b.ID]
		if !ok || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if _, exists := seen[b.ID]; !exists {
			order = append(order, b.ID)
		}
		seen[b.ID] = llm.RegionBlock{
			Box:        meta.Box,
			Text:       strings.TrimSpace(b.Text),
			Original:   strings.TrimSpace(b.Original),
			IsFreeText: meta.IsFreeText,
		}
	}
	out := make([]llm.RegionBlock, 0, len(order))
	for _, id := range order {
		out = append(out, seen[id])
	}
	return out
}

func shouldCancelInFlight(diff utils.FrameDiffMetrics) bool {
	// 小幅局部抖动（如监控折线图刷新、Live2D 眨眼）不中断在途请求；真正翻页/切对话才取消。
	return diff.MAD >= 2.0 || diff.ChangedRatio >= 0.04
}

func shouldCancelInFlightForScene(diff utils.FrameDiffMetrics, scene configs.SceneState) bool {
	if scene.EffectiveScene == configs.SceneModeGame {
		if diff.HasFocus {
			return diff.FocusMAD >= 2.2 || diff.FocusChangedRatio >= 0.04
		}
		return diff.MAD >= 2.5 || diff.ChangedRatio >= 0.06
	}
	return shouldCancelInFlight(diff)
}

func autoWatchBackoff(consecutiveCancels int) time.Duration {
	switch {
	case consecutiveCancels <= 0:
		return 0
	case consecutiveCancels == 1:
		return 2 * time.Second
	case consecutiveCancels == 2:
		return 4 * time.Second
	case consecutiveCancels == 3:
		return 8 * time.Second
	default:
		return 15 * time.Second
	}
}

func (mw *MainWindow) runAutoWatchLoop(ctx context.Context) {
	defer logHelper.RecoverPanic("auto-watch-loop")
	defer func() {
		mw.autoWatchActive.Store(false)
		mw.notifyStateChanged()
	}()

	interval := time.Duration(configs.Setting.AppSetting.AutoWatchMs) * time.Millisecond
	if interval < 250*time.Millisecond {
		interval = 400 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	const minDispatchGap = 1500 * time.Millisecond

	var (
		sigMu              sync.Mutex
		hasLastTranslated  bool
		lastTranslatedSig  [utils.FrameSigEdge * utils.FrameSigEdge]uint8
		inFlightSig        [utils.FrameSigEdge * utils.FrameSigEdge]uint8
		hasInFlight        bool
		consecutiveCancels int
		cooldownUntil      time.Time
		lastDispatchAt     time.Time

		hasPrev             bool
		prevSig             [utils.FrameSigEdge * utils.FrameSigEdge]uint8
		stableCount         int
		softMovingTicks     int
		translatedCurrent   bool
		pausedOnInternalTab bool
	)

	// 若覆盖层无法从截屏排除，跳过屏幕区域自遮挡抓拍以免死循环（窗口 PrintWindow 模式不受影响）。
	canSilentRegionCapture := mw.Overlay == nil || mw.Overlay.IsExcludedFromCapture()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hwnd, cb, targetRect, winTitle, winProc, isWindow, err := mw.resolveFixedTargetInfo(false)
			if err != nil {
				if errors.Is(err, errBoundWindowHidden) {
					mw.cancelActiveTranslation()
					if mw.Overlay != nil && mw.Overlay.IsVisible() {
						mw.hideOverlay()
					}
					hasPrev = false
					stableCount = 0
					translatedCurrent = false
					continue
				}
				// 目标窗口已关闭或丢失：立即取消在途请求、隐藏覆盖层、自动解除绑定并停止自动监测，杜绝误扣云端 API。
				mw.cancelActiveTranslation()
				if mw.Overlay != nil && mw.Overlay.IsVisible() {
					mw.hideOverlay()
				}
				if isWindow {
					mw.ClearCaptureTarget()
				}
				logHelper.WriteInfo("绑定窗口已关闭，已自动解除绑定并停止监测: %v", err)
				fyne.Do(func() {
					mw.App.SendNotification(fyne.NewNotification("已自动解除绑定", "目标窗口已关闭，已停止监测并清除绑定"))
				})
				return
			}
			// 浏览器关闭漫画标签页后若落入下载页/新标签页/历史/设置/扩展等内部页，自动暂停翻译并隐藏覆盖层，避免误烧 Token。
			boundTitle := configs.Setting.Capture.WindowTitle
			if isWindow && utils.IsBrowserProcess(winProc) && winTitle != boundTitle && utils.IsBrowserInternalTabTitle(winTitle) {
				mw.cancelActiveTranslation()
				if mw.Overlay != nil && mw.Overlay.IsVisible() {
					mw.hideOverlay()
				}
				hasPrev = false
				stableCount = 0
				softMovingTicks = 0
				translatedCurrent = false
				if !pausedOnInternalTab {
					pausedOnInternalTab = true
					logHelper.WriteInfo("检测到浏览器切换到内部页面，已自动暂停监测: title=%q", winTitle)
					titleCopy := winTitle
					fyne.Do(func() {
						if mw.App != nil {
							mw.App.SendNotification(fyne.NewNotification("已自动暂停翻译", "当前标签页为浏览器内部页面（"+titleCopy+"），切回正文后自动恢复"))
						}
					})
				}
				continue
			}
			pausedOnInternalTab = false
			useOverlay := mw.useNativeOverlay()
			if !isWindow && !canSilentRegionCapture && mw.Overlay != nil && mw.Overlay.IsVisible() {
				continue
			}
			img, err := mw.captureFixedImage(hwnd, cb, targetRect, isWindow, false)
			if err != nil {
				logHelper.Warn("自动监测截图失败: %v", err)
				continue
			}

			baseScene := configs.GetSceneState()
			layouts := mw.getGameLayouts()
			scene := layouts.ApplyToSceneState(baseScene)
			computeDiff := func(a, b [utils.FrameSigEdge * utils.FrameSigEdge]uint8) utils.FrameDiffMetrics {
				return utils.ComputeWeightedFrameDiff(a, b, scene.HasFocusRect, scene.FocusRelX, scene.FocusRelY, scene.FocusRelW, scene.FocusRelH)
			}

			sig := utils.ComputeFrameSignature(img)
			if !hasPrev {
				prevSig = sig
				hasPrev = true
				stableCount = 1
				continue
			}

			oldPrevSig := prevSig
			diffPrev := computeDiff(sig, oldPrevSig)
			prevSig = sig

			sigMu.Lock()
			hasRef := hasLastTranslated
			refSig := lastTranslatedSig
			sigMu.Unlock()
			var diffRef utils.FrameDiffMetrics
			if hasRef {
				diffRef = computeDiff(sig, refSig)
			}
			if layouts.ObserveFrameDiff(diffPrev, hasRef, diffRef, scene) {
				// 检测到跨界面切换（如标题进正篇、弹出居中选项框）：临时解锁为全屏自适应探测并清理旧帧状态（不计入异常取消退避）。
				scene = layouts.ApplyToSceneState(baseScene)
				computeDiff = func(a, b [utils.FrameSigEdge * utils.FrameSigEdge]uint8) utils.FrameDiffMetrics {
					return utils.ComputeWeightedFrameDiff(a, b, scene.HasFocusRect, scene.FocusRelX, scene.FocusRelY, scene.FocusRelW, scene.FocusRelH)
				}
				diffPrev = computeDiff(sig, oldPrevSig)
				sigMu.Lock()
				hadInFlight := hasInFlight
				hasInFlight = false
				hasLastTranslated = false
				sigMu.Unlock()
				if hadInFlight {
					mw.cancelActiveTranslation()
				}
				translatedCurrent = false
				softMovingTicks = 0
				if isFrameStableForScene(diffPrev, scene) {
					stableCount = 1
				} else {
					stableCount = 0
				}
				mw.notifyStateChanged()
				if useOverlay {
					var anchor uintptr
					if isWindow {
						anchor = hwnd
					}
					mw.Overlay.SetAnchorWindow(anchor)
					mw.showStatusOnTargetColored(targetRect, true, "等待画面稳定...", statusDotAmber)
				}
				continue
			}
			effMAD := sceneEffectiveMAD(diffPrev, scene)
			effRatio := sceneEffectiveChangedRatio(diffPrev, scene)
			softTickLimit, softMaxMAD, softMaxCancels := sceneSoftMovingParams(scene)

			if isFrameStableForScene(diffPrev, scene) {
				stableCount++
				softMovingTicks = 0
			} else {
				sigMu.Lock()
				inFlight := hasInFlight
				cancels := consecutiveCancels
				sigMu.Unlock()

				// 若有请求正在飞且当前仅是极小局部抖动（如监控折线图/背景飘樱花/Live2D 眨眼），保留在途请求，避免无限取消循环。
				if inFlight && !shouldCancelInFlightForScene(diffPrev, scene) {
					continue
				}
				if effMAD < 1.5 && translatedCurrent {
					sigMu.Lock()
					stillSame := hasLastTranslated && isSameFrameForScene(computeDiff(sig, lastTranslatedSig), scene)
					sigMu.Unlock()
					if stillSame {
						continue
					}
				}
				// 平滑翻页或 Galgame 逐字输出/背景粒子微动：游戏模式缩短兜底等待，避免花瓣穿过字幕区时长时间卡住。
				if effMAD < softMaxMAD && cancels < softMaxCancels {
					softMovingTicks++
				} else {
					softMovingTicks = 0
				}
				if softMovingTicks >= softTickLimit && !translatedCurrent {
					stableCount = 2
					softMovingTicks = 0
				} else {
					stableCount = 0
					translatedCurrent = false
					if inFlight && shouldCancelInFlightForScene(diffPrev, scene) {
						sigMu.Lock()
						hasInFlight = false
						consecutiveCancels++
						cancels = consecutiveCancels
						cooldownUntil = time.Now().Add(autoWatchBackoff(cancels))
						sigMu.Unlock()
						mw.cancelActiveTranslation()
					}
					if useOverlay {
						var anchor uintptr
						if isWindow {
							anchor = hwnd
						}
						mw.Overlay.SetAnchorWindow(anchor)
						label := "等待画面稳定..."
						if cancels >= 3 {
							label = "画面持续变动，已降频等待稳定..."
						} else if scene.EffectiveScene == configs.SceneModeManga {
							label = "等待翻页稳定..."
						} else if effMAD < 1.5 && effRatio < 0.04 {
							label = "等待文字出完..."
						}
						mw.showStatusOnTargetColored(targetRect, true, label, statusDotAmber)
					}
					continue
				}
			}

			if stableCount < 2 || translatedCurrent {
				continue
			}

			now := time.Now()
			sigMu.Lock()
			inCooldown := !cooldownUntil.IsZero() && now.Before(cooldownUntil)
			tooSoon := !lastDispatchAt.IsZero() && now.Sub(lastDispatchAt) < minDispatchGap
			sameAsTranslated := hasLastTranslated && isSameFrameForScene(computeDiff(sig, lastTranslatedSig), scene)
			sameAsInFlight := hasInFlight && isSameFrameForScene(computeDiff(sig, inFlightSig), scene)
			sigMu.Unlock()
			if inCooldown || tooSoon {
				continue
			}
			if sameAsTranslated || sameAsInFlight {
				translatedCurrent = true
				continue
			}

			sigMu.Lock()
			hasInFlight = true
			inFlightSig = sig
			lastDispatchAt = now
			sigMu.Unlock()
			translatedCurrent = true
			rectCopy := targetRect
			sigCopy := sig
			var anchorCopy uintptr
			if isWindow {
				anchorCopy = hwnd
			}
			go func() {
				defer logHelper.RecoverPanic("auto-watch-translate")
				completed := mw.translateRectInternal(rectCopy, img, true, anchorCopy)
				sigMu.Lock()
				if hasInFlight && inFlightSig == sigCopy {
					hasInFlight = false
				}
				if completed {
					hasLastTranslated = true
					lastTranslatedSig = sigCopy
					consecutiveCancels = 0
					cooldownUntil = time.Time{}
				}
				sigMu.Unlock()
			}()
		}
	}
}
