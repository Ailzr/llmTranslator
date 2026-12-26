package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/pkg/llm"
	"llmTranslator/pkg/overlay"
	"llmTranslator/utils"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

var contentShow *widget.Label

func (mw *MainWindow) renderOptions() overlay.RenderOptions {
	s := configs.Setting.AppSetting
	return overlay.RenderOptions{
		Opacity:   s.OverlayOpacity,
		FontScale: s.FontScale,
		FontPath:  s.FontPath,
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

func (mw *MainWindow) showStatusOnTarget(rect image.Rectangle, useOverlay bool, label string) {
	if useOverlay {
		if pill := mw.Renderer.RenderStatusPill(rect.Dx(), rect.Dy(), label, mw.renderOptions()); pill != nil {
			if err := mw.Overlay.Show(rect, pill); err != nil {
				logHelper.Warn("显示覆盖层状态失败: %v", err)
			}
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

func (mw *MainWindow) appendHistory(orig, translation string) {
	translation = strings.TrimSpace(translation)
	if translation == "" {
		return
	}
	maxTurns := configs.Setting.LLM.ContextTurns
	mw.stateMu.Lock()
	mw.lastTranslationText = translation
	if maxTurns > 0 {
		mw.history = append(mw.history, llm.HistoryTurn{
			Original:    strings.TrimSpace(orig),
			Translation: translation,
		})
		if len(mw.history) > maxTurns {
			mw.history = mw.history[len(mw.history)-maxTurns:]
		}
	}
	mw.stateMu.Unlock()
	mw.notifyStateChanged()
}

func (mw *MainWindow) storeLastOverlay(bounds image.Rectangle, img *image.RGBA) {
	mw.stateMu.Lock()
	mw.lastOverlayBounds = bounds
	mw.lastOverlayImg = img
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
			mw.Overlay.Hide()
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

func (mw *MainWindow) resolveFixedTarget() (hwnd uintptr, clientBounds, targetRect image.Rectangle, isWindow bool, err error) {
	c := configs.Setting.Capture
	if c.Mode == configs.CaptureModeWindow {
		h := mw.boundHWND.Load()
		var (
			info utils.WindowInfo
			ok   bool
		)
		if h != 0 {
			if cur, gErr := utils.GetWindowBounds(h); gErr == nil {
				info = cur
				ok = true
			}
		}
		if !ok {
			candidates, lErr := utils.ListCapturableWindows()
			if lErr == nil {
				if matched, found := utils.MatchWindow(candidates, c.WindowClass, c.WindowTitle); found {
					mw.boundHWND.Store(matched.Handle)
					info = matched
					ok = true
				}
			}
		}
		if !ok {
			return 0, image.Rectangle{}, image.Rectangle{}, true, fmt.Errorf("未找到绑定窗口（%s），请重新选择窗口或按 %s", c.WindowTitle, configs.Setting.HotKey.Capture)
		}
		cb := info.HitRect()
		sub := utils.ResolveSubRect(cb, c.HasSubRect, c.SubRelX, c.SubRelY, c.SubRelW, c.SubRelH)
		return info.Handle, cb, sub, true, nil
	}

	rect := FixedCaptureRect()
	if rect.Empty() {
		return 0, image.Rectangle{}, image.Rectangle{}, false, fmt.Errorf("请先绑定窗口或按 %s 框选翻译区域", configs.Setting.HotKey.Capture)
	}
	return 0, rect, rect, false, nil
}

func (mw *MainWindow) captureFixedImage(hwnd uintptr, clientBounds, targetRect image.Rectangle, isWindow, hideUI bool) (*image.RGBA, error) {
	if isWindow && hwnd != 0 {
		fullImg, err := utils.CaptureWindowImage(hwnd, clientBounds)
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
		hwnd, cb, targetRect, isWindow, err := mw.resolveFixedTarget()
		if err != nil {
			mw.showWindowText(err.Error())
			return
		}
		var img *image.RGBA
		img, err = mw.captureFixedImage(hwnd, cb, targetRect, isWindow, true)
		if err != nil {
			logHelper.Error("捕捉画面失败: %v", err)
			mw.showStatusOnTarget(targetRect, mw.useNativeOverlay(), fmt.Sprintf("截图失败: %v", err))
			return
		}
		mw.translateRectInternal(targetRect, img, false)
	}()
}

// TranslateRect 异步翻译指定屏幕区域（preCaptured 为空时自动在内存中截取）。
func (mw *MainWindow) TranslateRect(rect image.Rectangle, preCaptured *image.RGBA) {
	go func() {
		defer logHelper.RecoverPanic("translate-rect")
		mw.translateRectInternal(rect, preCaptured, false)
	}()
}

func (mw *MainWindow) translateRectInternal(rect image.Rectangle, preCaptured *image.RGBA, fromAutoWatch bool) {
	if rect.Empty() {
		return
	}
	ctx, seq := mw.beginTranslation()
	defer mw.finishTranslation(seq)

	useOverlay := mw.useNativeOverlay()
	mode := configs.Setting.AppSetting.DisplayMode

	img := preCaptured
	if img == nil {
		var err error
		img, err = mw.captureRegionForTranslate(rect)
		if err != nil {
			logHelper.Error("区域截图失败: %v", err)
			if !fromAutoWatch {
				mw.showStatusOnTarget(rect, useOverlay, fmt.Sprintf("截图失败: %v", err))
			}
			return
		}
	}
	if !mw.isCurrentSeq(seq) {
		return
	}

	if !fromAutoWatch {
		mw.showStatusOnTarget(rect, useOverlay, "翻译中...")
	} else if useOverlay && !mw.Overlay.IsVisible() {
		mw.showStatusOnTarget(rect, true, "识别变化...")
	}

	imgBytes, mime, imgW, imgH, err := utils.PrepareImageForLLM(img, configs.Setting.LLM.MaxImageEdge)
	if err != nil {
		logHelper.Error("图像编码失败: %v", err)
		mw.showStatusOnTarget(rect, useOverlay, fmt.Sprintf("图像编码失败: %v", err))
		return
	}
	if !mw.isCurrentSeq(seq) {
		return
	}

	history := mw.snapshotHistory()
	opts := mw.renderOptions()

	// 模式一：画面原位替换（漫画气泡 / 游戏多区域）
	if useOverlay && mode == configs.DisplayModeOverlayReplace {
		blocks, rawFallback, err := llm.TranslateImageRegions(ctx, imgBytes, mime, imgW, imgH, history)
		if !mw.isCurrentSeq(seq) || errors.Is(err, context.Canceled) {
			return
		}
		if err != nil {
			mw.showStatusOnTarget(rect, true, fmt.Sprintf("翻译失败: %v", trimErr(err)))
			return
		}
		if len(blocks) > 0 {
			overlayImg := mw.Renderer.RenderInPlaceBlocks(rect.Dx(), rect.Dy(), img, blocks, opts)
			if overlayImg != nil {
				if err := mw.Overlay.Show(rect, overlayImg); err != nil {
					logHelper.Error("刷新覆盖层失败: %v", err)
				}
				mw.storeLastOverlay(rect, overlayImg)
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
			mw.appendHistory(origJoined.String(), joined.String())
			return
		}
		if rawFallback != "" {
			// 模型未返回结构化 JSON 时优雅回退为字幕卡片
			hud := mw.Renderer.RenderSubtitleHUD(rect.Dx(), rect.Dy(), img, rawFallback, opts)
			if hud != nil {
				_ = mw.Overlay.Show(rect, hud)
				mw.storeLastOverlay(rect, hud)
			}
			mw.appendHistory("", rawFallback)
			return
		}
		// 无文字：自动监测静默隐藏，手动触发显示轻量提示
		if fromAutoWatch {
			mw.Overlay.Hide()
		} else {
			mw.showStatusOnTarget(rect, true, "未检测到文字")
		}
		return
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
				mw.storeLastOverlay(rect, hud)
			}
			return
		}
		mw.showWindowText(text)
	}

	result, err := llm.TranslateImageSubtitle(ctx, imgBytes, mime, history, func(delta string) {
		streamBuf.WriteString(delta)
		renderProgress(streamBuf.String(), false)
	})
	if !mw.isCurrentSeq(seq) || errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		mw.showStatusOnTarget(rect, useOverlay, fmt.Sprintf("翻译失败: %v", trimErr(err)))
		return
	}
	result = strings.TrimSpace(result)
	if result == "" {
		if fromAutoWatch && useOverlay {
			mw.Overlay.Hide()
		} else {
			mw.showStatusOnTarget(rect, useOverlay, "未检测到文字")
		}
		return
	}
	renderProgress(result, true)
	mw.appendHistory("", result)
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
			mw.Overlay.Hide()
			return
		}
		mw.stateMu.Lock()
		bounds := mw.lastOverlayBounds
		img := mw.lastOverlayImg
		mw.stateMu.Unlock()
		if img != nil && !bounds.Empty() {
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

	if _, _, _, _, err := mw.resolveFixedTarget(); err != nil {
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

	var (
		hasLastTranslated bool
		lastTranslatedSig [utils.FrameSigEdge * utils.FrameSigEdge]uint8
		hasPrev           bool
		prevSig           [utils.FrameSigEdge * utils.FrameSigEdge]uint8
		stableCount       int
		translatedCurrent bool
	)

	// 若覆盖层无法从截屏排除，跳过屏幕区域自遮挡抓拍以免死循环（窗口 PrintWindow 模式不受影响）。
	canSilentRegionCapture := mw.Overlay == nil || mw.Overlay.IsExcludedFromCapture()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hwnd, cb, targetRect, isWindow, err := mw.resolveFixedTarget()
			if err != nil {
				continue
			}
			if !isWindow && !canSilentRegionCapture && mw.Overlay != nil && mw.Overlay.IsVisible() {
				continue
			}
			img, err := mw.captureFixedImage(hwnd, cb, targetRect, isWindow, false)
			if err != nil {
				logHelper.Warn("自动监测截图失败: %v", err)
				continue
			}

			sig := utils.ComputeFrameSignature(img)
			if !hasPrev {
				prevSig = sig
				hasPrev = true
				stableCount = 1
				continue
			}

			diffPrev := utils.FrameDiffMAD(sig, prevSig)
			prevSig = sig
			if diffPrev < 5.0 {
				stableCount++
			} else {
				stableCount = 0
				translatedCurrent = false
				// 画面开始滚动/打字变化时，取消旧的过期请求，避免旧译文闪回
				mw.cancelActiveTranslation()
				continue
			}

			if stableCount < 2 || translatedCurrent {
				continue
			}
			if hasLastTranslated && utils.FrameDiffMAD(sig, lastTranslatedSig) <= 6.5 {
				translatedCurrent = true
				continue
			}

			hasLastTranslated = true
			lastTranslatedSig = sig
			translatedCurrent = true
			rectCopy := targetRect
			go func() {
				defer logHelper.RecoverPanic("auto-watch-translate")
				mw.translateRectInternal(rectCopy, img, true)
			}()
		}
	}
}
