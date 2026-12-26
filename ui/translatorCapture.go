package ui

import (
	"image"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/utils"
	"math"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
)

type capturePickResult struct {
	IsWindow   bool
	Window     utils.WindowInfo
	ScreenRect image.Rectangle
	HasSubRect bool
	SubRelX    float64
	SubRelY    float64
	SubRelW    float64
	SubRelH    float64
}

type capturePickRequest struct {
	targetBounds image.Rectangle
	onPicked     func(res capturePickResult)
	onCancel     func()
}

func scaleLogicalToImageRect(logicalSel image.Rectangle, overlaySize fyne.Size, imgBounds image.Rectangle) image.Rectangle {
	if overlaySize.Width <= 0 || overlaySize.Height <= 0 || imgBounds.Empty() {
		return logicalSel.Intersect(imgBounds)
	}
	scaleX := float64(imgBounds.Dx()) / float64(overlaySize.Width)
	scaleY := float64(imgBounds.Dy()) / float64(overlaySize.Height)

	minX := imgBounds.Min.X + int(math.Round(float64(logicalSel.Min.X)*scaleX))
	minY := imgBounds.Min.Y + int(math.Round(float64(logicalSel.Min.Y)*scaleY))
	maxX := imgBounds.Min.X + int(math.Round(float64(logicalSel.Max.X)*scaleX))
	maxY := imgBounds.Min.Y + int(math.Round(float64(logicalSel.Max.Y)*scaleY))

	return image.Rect(minX, minY, maxX, maxY).Intersect(imgBounds)
}

// mapSelectionToScreen 将逻辑框选区域分别映射到截图局部像素坐标 (localSel)
// 与虚拟桌面真实物理坐标 (screenSel)，兼容副屏负坐标与跨屏混合 DPI。
func mapSelectionToScreen(logicalSel image.Rectangle, overlaySize fyne.Size, displayBounds image.Rectangle) (localSel, screenSel image.Rectangle) {
	localBounds := image.Rect(0, 0, displayBounds.Dx(), displayBounds.Dy())
	localSel = scaleLogicalToImageRect(logicalSel, overlaySize, localBounds)
	if localSel.Empty() {
		return image.Rectangle{}, image.Rectangle{}
	}
	screenSel = localSel.Add(displayBounds.Min)
	return localSel, screenSel
}

// normalizeSelectionRect 将拖拽起止点规范化并钳制到 [0, maxW] x [0, maxH] 矩形内。
func normalizeSelectionRect(startX, startY, currX, currY, maxW, maxH int) image.Rectangle {
	clamp := func(v, limit int) int {
		if v < 0 {
			return 0
		}
		if v > limit {
			return limit
		}
		return v
	}
	x1 := clamp(startX, maxW)
	x2 := clamp(currX, maxW)
	y1 := clamp(startY, maxH)
	y2 := clamp(currY, maxH)
	return image.Rect(min(x1, x2), min(y1, y2), max(x1, x2), max(y1, y2))
}

// findWindowAtPoint 按 Z 序（从前到后）查找包含 pt 的第一个可见窗口。
func findWindowAtPoint(windows []utils.WindowInfo, pt image.Point) *utils.WindowInfo {
	for i := range windows {
		if pt.In(windows[i].HitRect()) {
			return &windows[i]
		}
	}
	return nil
}

// fillPremultipliedBGRA 用预乘 BGRA 像素填充整个缓冲区。
func fillPremultipliedBGRA(dst []byte, b, g, r, a byte) {
	n := len(dst) - (len(dst) % 4)
	for i := 0; i < n; i += 4 {
		dst[i] = b
		dst[i+1] = g
		dst[i+2] = r
		dst[i+3] = a
	}
}

// drawBorderBGRA 在 BGRA 缓冲区内绘制裁剪后的矩形边框。
func drawBorderBGRA(dst []byte, w, h int, rect image.Rectangle, b, g, r, a byte, thickness int) {
	if w <= 0 || h <= 0 || thickness <= 0 || len(dst) < w*h*4 || rect.Empty() {
		return
	}
	setPx := func(x, y int) {
		if x < 0 || x >= w || y < 0 || y >= h {
			return
		}
		i := (y*w + x) * 4
		dst[i] = b
		dst[i+1] = g
		dst[i+2] = r
		dst[i+3] = a
	}
	x1, y1, x2, y2 := rect.Min.X, rect.Min.Y, rect.Max.X, rect.Max.Y
	for t := 0; t < thickness; t++ {
		for x := max(0, x1); x < min(w, x2); x++ {
			setPx(x, y1+t)
			setPx(x, y2-1-t)
		}
		for y := max(0, y1); y < min(h, y2); y++ {
			setPx(x1+t, y)
			setPx(x2-1-t, y)
		}
	}
}

// compositeTextPillBGRA 将 GDI 黑底白字提示条缓冲合成为带暗底半透明的预乘 BGRA 胶囊标签。
func compositeTextPillBGRA(dst []byte, dstW, dstH int, pillBuf []byte, pillStrideW, pw, ph, dstX, dstY int, pillAlpha uint32) {
	if dstW <= 0 || dstH <= 0 || pw <= 0 || ph <= 0 || len(dst) < dstW*dstH*4 {
		return
	}
	if pillAlpha > 255 {
		pillAlpha = 255
	}
	const (
		bgR = uint32(22)
		bgG = uint32(24)
		bgB = uint32(28)
	)
	for py := 0; py < ph; py++ {
		ty := dstY + py
		if ty < 0 || ty >= dstH {
			continue
		}
		srcRow := py * pillStrideW * 4
		dstRow := ty * dstW * 4
		for px := 0; px < pw; px++ {
			tx := dstX + px
			if tx < 0 || tx >= dstW {
				continue
			}
			si := srcRow + px*4
			di := dstRow + tx*4
			t := uint32(max(pillBuf[si], pillBuf[si+1], pillBuf[si+2]))
			r := (bgR*(255-t) + 255*t) / 255
			g := (bgG*(255-t) + 255*t) / 255
			bl := (bgB*(255-t) + 255*t) / 255
			dst[di] = byte((bl * pillAlpha) / 255)
			dst[di+1] = byte((g * pillAlpha) / 255)
			dst[di+2] = byte((r * pillAlpha) / 255)
			dst[di+3] = byte(pillAlpha)
		}
	}
}

func (mw *MainWindow) restoreMainWindowIfNeeded() {
	if !mw.isTray && mw.Window != nil {
		mw.Window.Show()
	}
}

func (mw *MainWindow) closeCaptureWindow() {
	if mw.CaptureWindow != nil {
		mw.CaptureWindow.Close()
		mw.CaptureWindow = nil
	}
}

func (mw *MainWindow) cancelActiveCapture() {
	mw.captureMu.Lock()
	fn := mw.cancelCaptureFn
	mw.cancelCaptureFn = nil
	mw.captureMu.Unlock()
	if fn != nil {
		fn()
	}
}

// BindWindowTarget 绑定指定窗口作为 OBS 式持续捕捉源（可选择是否清除子区域限制）。
func (mw *MainWindow) BindWindowTarget(win utils.WindowInfo) {
	mw.boundHWND.Store(win.Handle)
	configs.Setting.Capture.Mode = configs.CaptureModeWindow
	configs.Setting.Capture.WindowTitle = win.Title
	configs.Setting.Capture.WindowClass = win.Class
	configs.Setting.Capture.WindowProcess = win.Process
	configs.Setting.Capture.HasSubRect = false
	configs.Setting.Capture.SubRelX, configs.Setting.Capture.SubRelY = 0, 0
	configs.Setting.Capture.SubRelW, configs.Setting.Capture.SubRelH = 0, 0
	hr := win.HitRect()
	if !hr.Empty() {
		configs.Setting.Capture.StartX = hr.Min.X
		configs.Setting.Capture.StartY = hr.Min.Y
		configs.Setting.Capture.EndX = hr.Max.X
		configs.Setting.Capture.EndY = hr.Max.Y
	}
	configs.ClearDetectedScene()
	mw.getGameLayouts().Reset()
	configs.WriteSettingToFile()
	if mw.Overlay != nil {
		mw.Overlay.SetAnchorWindow(win.Handle)
	}
	logHelper.WriteInfo("已绑定窗口源: hwnd=%d proc=%q title=%q class=%q rect=%v", win.Handle, win.Process, win.Title, win.Class, hr)
	fyne.Do(mw.ResizeShowWindow)
	mw.notifyStateChanged()
	mw.triggerSceneDetectForBound(win, false)
}

// ClearCaptureTarget 清除当前绑定的窗口或固定选区。
func (mw *MainWindow) ClearCaptureTarget() {
	mw.nextSceneDetectSeq()
	mw.sceneDetectActive.Store(false)
	mw.boundHWND.Store(0)
	mw.getGameLayouts().Reset()
	if mw.Overlay != nil {
		mw.Overlay.SetAnchorWindow(0)
	}
	configs.Setting.Capture = configs.Capture{Mode: configs.CaptureModeRegion}
	configs.WriteSettingToFile()
	mw.notifyStateChanged()
}

// PickCaptureTarget 启动无冻结透明选窗/框选器：单击高亮窗口直接绑定，拖拽框选区域或窗口内子区域。
func (mw *MainWindow) PickCaptureTarget(restoreMain bool, onPicked func(res capturePickResult)) {
	mw.cancelActiveCapture()
	targetBounds, boundsErr := utils.DisplayBoundsAtCursor()
	logHelper.WriteInfo("触发选窗/框选: targetBounds=%v boundsErr=%v restoreMain=%v", targetBounds, boundsErr, restoreMain)

	fyne.DoAndWait(func() {
		mw.closeCaptureWindow()
		if !mw.isTray && mw.Window != nil {
			mw.Window.Hide()
		}
		if mw.TranslatorWindow != nil {
			mw.TranslatorWindow.Hide()
		}
	})
	if mw.Overlay != nil && mw.Overlay.IsVisible() {
		mw.hideOverlay()
	}

	restore := func() {
		if restoreMain {
			fyne.Do(mw.restoreMainWindowIfNeeded)
		}
	}

	go func() {
		defer logHelper.RecoverPanic("capture-pick-prepare")
		time.Sleep(120 * time.Millisecond)

		if boundsErr != nil || targetBounds.Empty() {
			logHelper.Error("无法确定光标所在显示器: %v", boundsErr)
			fyne.Do(func() {
				if restoreMain {
					mw.restoreMainWindowIfNeeded()
					if mw.Window != nil {
						dialog.ShowError(boundsErr, mw.Window)
					}
				}
			})
			return
		}

		mw.startCapturePicker(capturePickRequest{
			targetBounds: targetBounds,
			onPicked:     onPicked,
			onCancel:     restore,
		})
	}()
}

func (mw *MainWindow) captureFromPickResult(res capturePickResult) (*image.RGBA, image.Rectangle, error) {
	if res.IsWindow && res.Window.Handle != 0 {
		info, err := utils.GetWindowBounds(res.Window.Handle)
		if err != nil {
			info = res.Window
		}
		fullImg, err := utils.CaptureWindowImage(res.Window.Handle, info.HitRect())
		if err != nil {
			return nil, image.Rectangle{}, err
		}
		if res.HasSubRect {
			target := utils.ResolveSubRect(info.HitRect(), true, res.SubRelX, res.SubRelY, res.SubRelW, res.SubRelH)
			local := target.Sub(info.HitRect().Min).Intersect(fullImg.Bounds())
			if !local.Empty() {
				return utils.ToRGBA(fullImg.SubImage(local)), target, nil
			}
		}
		return fullImg, info.HitRect(), nil
	}
	if res.ScreenRect.Empty() {
		return nil, image.Rectangle{}, nil
	}
	// 等待选窗边框完全销毁再抓桌面区域，避免把绿色边框截进图里。
	time.Sleep(60 * time.Millisecond)
	img, err := utils.CaptureDisplayBounds(res.ScreenRect)
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	return img, res.ScreenRect, nil
}

func (mw *MainWindow) CaptureToClipboard() {
	mw.PickCaptureTarget(false, func(res capturePickResult) {
		go func() {
			defer logHelper.RecoverPanic("capture-clipboard")
			img, _, err := mw.captureFromPickResult(res)
			if err != nil {
				logHelper.Error("截图失败: %v", err)
				return
			}
			if img == nil {
				return
			}
			if err := utils.ImageToClipboard(img); err != nil {
				logHelper.Error("截图复制到剪贴板失败: %v", err)
			}
		}()
	})
}

func (mw *MainWindow) CaptureAndSaveSelection() {
	mw.PickCaptureTarget(true, func(res capturePickResult) {
		if res.IsWindow {
			mw.boundHWND.Store(res.Window.Handle)
			if mw.Overlay != nil {
				mw.Overlay.SetAnchorWindow(res.Window.Handle)
			}
			configs.Setting.Capture.Mode = configs.CaptureModeWindow
			configs.Setting.Capture.WindowTitle = res.Window.Title
			configs.Setting.Capture.WindowClass = res.Window.Class
			configs.Setting.Capture.WindowProcess = res.Window.Process
			configs.Setting.Capture.HasSubRect = res.HasSubRect
			configs.Setting.Capture.SubRelX = res.SubRelX
			configs.Setting.Capture.SubRelY = res.SubRelY
			configs.Setting.Capture.SubRelW = res.SubRelW
			configs.Setting.Capture.SubRelH = res.SubRelH
			configs.Setting.Capture.StartX = res.ScreenRect.Min.X
			configs.Setting.Capture.StartY = res.ScreenRect.Min.Y
			configs.Setting.Capture.EndX = res.ScreenRect.Max.X
			configs.Setting.Capture.EndY = res.ScreenRect.Max.Y
			configs.ClearDetectedScene()
			logHelper.WriteInfo("已保存窗口捕捉源: proc=%q title=%q hasSub=%v rect=%v", res.Window.Process, res.Window.Title, res.HasSubRect, res.ScreenRect)
			fyne.Do(func() {
				msg := "已绑定窗口：" + res.Window.DisplayLabel()
				if res.HasSubRect {
					msg += "（跟随窗口子区域）"
				}
				mw.App.SendNotification(fyne.NewNotification("捕捉源已更新", msg))
			})
		} else {
			mw.nextSceneDetectSeq()
			mw.sceneDetectActive.Store(false)
			mw.boundHWND.Store(0)
			if mw.Overlay != nil {
				mw.Overlay.SetAnchorWindow(0)
			}
			configs.Setting.Capture.Mode = configs.CaptureModeRegion
			configs.Setting.Capture.WindowTitle = ""
			configs.Setting.Capture.WindowClass = ""
			configs.Setting.Capture.WindowProcess = ""
			configs.Setting.Capture.HasSubRect = false
			configs.Setting.Capture.StartX = res.ScreenRect.Min.X
			configs.Setting.Capture.StartY = res.ScreenRect.Min.Y
			configs.Setting.Capture.EndX = res.ScreenRect.Max.X
			configs.Setting.Capture.EndY = res.ScreenRect.Max.Y
			configs.ClearDetectedScene()
			logHelper.WriteInfo("已保存固定区域: %v", res.ScreenRect)
		}
		mw.getGameLayouts().Reset()
		configs.WriteSettingToFile()
		fyne.Do(func() {
			mw.ResizeShowWindow()
			mw.restoreMainWindowIfNeeded()
		})
		mw.notifyStateChanged()
		if res.IsWindow {
			mw.triggerSceneDetectForBound(res.Window, false)
		}
	})
}
