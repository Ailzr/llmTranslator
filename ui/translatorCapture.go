package ui

import (
	"fmt"
	"image"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/utils"
	"math"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
)

type captureRequest struct {
	img          *image.RGBA
	targetBounds image.Rectangle
	confirm      bool
	onSelect     func(img *image.RGBA, localSel, screenSel image.Rectangle)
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

// rgbaToBGRA 将 *image.RGBA 转换为自顶向下 32 位 BGRA DIB 字节序（alpha 固定为 255）。
// dim 为 true 时将 RGB 减半，用于无外部 DLL 依赖的框选暗色遮罩。
func rgbaToBGRA(src *image.RGBA, dst []byte, dim bool) {
	if src == nil {
		return
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	need := w * h * 4
	if w <= 0 || h <= 0 || len(dst) < need {
		return
	}
	for y := 0; y < h; y++ {
		srcRow := (b.Min.Y+y-src.Rect.Min.Y)*src.Stride + (b.Min.X-src.Rect.Min.X)*4
		dstRow := y * w * 4
		for x := 0; x < w; x++ {
			si := srcRow + x*4
			di := dstRow + x*4
			r := src.Pix[si]
			g := src.Pix[si+1]
			bl := src.Pix[si+2]
			if dim {
				r >>= 1
				g >>= 1
				bl >>= 1
			}
			dst[di] = bl
			dst[di+1] = g
			dst[di+2] = r
			dst[di+3] = 255
		}
	}
}

// rgbaToBGRAStretched 在截图尺寸与目标窗口尺寸不一致时使用最近邻缩放到 BGRA 目标缓冲。
func rgbaToBGRAStretched(src *image.RGBA, dstW, dstH int, dst []byte, dim bool) {
	if src == nil || dstW <= 0 || dstH <= 0 || len(dst) < dstW*dstH*4 {
		return
	}
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return
	}
	for y := 0; y < dstH; y++ {
		sy := b.Min.Y + (y*srcH)/dstH
		srcRow := (sy - src.Rect.Min.Y) * src.Stride
		dstRow := y * dstW * 4
		for x := 0; x < dstW; x++ {
			sx := b.Min.X + (x*srcW)/dstW
			si := srcRow + (sx-src.Rect.Min.X)*4
			di := dstRow + x*4
			r := src.Pix[si]
			g := src.Pix[si+1]
			bl := src.Pix[si+2]
			if dim {
				r >>= 1
				g >>= 1
				bl >>= 1
			}
			dst[di] = bl
			dst[di+1] = g
			dst[di+2] = r
			dst[di+3] = 255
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

func (mw *MainWindow) CaptureSelectArea(restoreMain, confirm bool, onSelect func(img *image.RGBA, localSel, screenSel image.Rectangle)) {
	// 若已有框选窗口打开，先取消旧窗口避免重复叠加。
	mw.cancelActiveCapture()

	// 立即锁定触发瞬间鼠标光标所在的显示器，避免隐藏窗口/短暂等待期间鼠标移动切屏。
	targetBounds, boundsErr := utils.DisplayBoundsAtCursor()
	logHelper.WriteInfo("触发框选: targetBounds=%v boundsErr=%v restoreMain=%v confirm=%v", targetBounds, boundsErr, restoreMain, confirm)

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
		mw.Overlay.Hide()
	}

	restore := func() {
		if restoreMain {
			fyne.Do(mw.restoreMainWindowIfNeeded)
		}
	}

	go func() {
		defer logHelper.RecoverPanic("capture-prepare")
		time.Sleep(250 * time.Millisecond)

		var (
			img *image.RGBA
			err error
		)
		if boundsErr == nil && !targetBounds.Empty() {
			img, err = utils.CaptureDisplayBounds(targetBounds)
		} else {
			img, targetBounds, err = utils.CaptureDisplayAtCursor()
		}
		if err != nil {
			logHelper.Error("全屏截图失败 (bounds=%v): %v", targetBounds, err)
			fyne.Do(func() {
				if restoreMain {
					mw.restoreMainWindowIfNeeded()
				}
				if mw.Window != nil && restoreMain {
					dialog.ShowError(fmt.Errorf("截图失败: %w", err), mw.Window)
				}
			})
			return
		}
		logHelper.WriteInfo("全屏截图完成: bounds=%v image=%v", targetBounds, img.Bounds())

		mw.startCaptureSelector(captureRequest{
			img:          img,
			targetBounds: targetBounds,
			confirm:      confirm,
			onSelect:     onSelect,
			onCancel:     restore,
		})
	}()
}

func (mw *MainWindow) CaptureToClipboard() {
	mw.CaptureSelectArea(false, false, func(img *image.RGBA, localSel, _ image.Rectangle) {
		subImg := img.SubImage(localSel)
		go func() {
			defer logHelper.RecoverPanic("capture-clipboard")
			if err := utils.ImageToClipboard(subImg); err != nil {
				logHelper.Error("截图复制到剪贴板失败: %v", err)
			}
		}()
	})
}

func (mw *MainWindow) CaptureAndSaveSelection() {
	mw.CaptureSelectArea(true, true, func(_ *image.RGBA, _, screenSel image.Rectangle) {
		configs.Setting.Capture.StartX = screenSel.Min.X
		configs.Setting.Capture.StartY = screenSel.Min.Y
		configs.Setting.Capture.EndX = screenSel.Max.X
		configs.Setting.Capture.EndY = screenSel.Max.Y
		configs.WriteSettingToFile()
		logHelper.WriteInfo("已保存固定选区: %v", screenSel)
		fyne.Do(func() {
			mw.ResizeShowWindow()
			mw.restoreMainWindowIfNeeded()
		})
		mw.notifyStateChanged()
	})
}
