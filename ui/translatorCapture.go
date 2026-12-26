package ui

import (
	"fmt"
	"image"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/utils"
	"math"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
)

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

func (mw *MainWindow) CaptureSelectArea(restoreMain bool, onSelect func(img *image.RGBA, localSel, screenSel image.Rectangle)) {
	// 立即锁定触发瞬间鼠标光标所在的显示器，避免隐藏窗口/短暂等待期间鼠标移动切屏。
	targetBounds, boundsErr := utils.DisplayBoundsAtCursor()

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

	go func() {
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
			logHelper.Error("全屏截图失败: %v", err)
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

		result := make(chan selectionResult, 1)
		cancel := make(chan struct{})
		var cancelOnce sync.Once
		cancelCapture := func() {
			cancelOnce.Do(func() {
				close(cancel)
				fyne.Do(func() {
					mw.closeCaptureWindow()
					if restoreMain {
						mw.restoreMainWindowIfNeeded()
					}
				})
			})
		}

		bg := canvas.NewImageFromImage(img)
		bg.FillMode = canvas.ImageFillStretch
		overlayWidget := newSelectOverlay(result, cancelCapture)

		fyne.Do(func() {
			mw.CaptureWindow = newCaptureWindow(mw.App)
			mw.CaptureWindow.SetCloseIntercept(cancelCapture)
			mw.CaptureWindow.SetContent(container.NewStack(bg, overlayWidget))
			if dc, ok := mw.CaptureWindow.Canvas().(desktop.Canvas); ok {
				dc.SetOnKeyDown(func(e *fyne.KeyEvent) {
					if e.Name == fyne.KeyEscape {
						cancelCapture()
					}
				})
			}
			mw.CaptureWindow.Show()
			positionCaptureWindow(mw.CaptureWindow, targetBounds)
		})

		go func() {
			select {
			case res := <-result:
				localSel, screenSel := mapSelectionToScreen(res.rect, res.overlaySize, targetBounds)
				if localSel.Empty() || screenSel.Empty() {
					cancelCapture()
					return
				}
				onSelect(img, localSel, screenSel)
			case <-cancel:
			}
		}()
	}()
}

func (mw *MainWindow) CaptureToClipboard() {
	mw.CaptureSelectArea(false, func(img *image.RGBA, localSel, _ image.Rectangle) {
		fyne.Do(func() {
			mw.closeCaptureWindow()
		})
		subImg := img.SubImage(localSel)
		go func() {
			if err := utils.ImageToClipboard(subImg); err != nil {
				logHelper.Error("截图复制到剪贴板失败: %v", err)
			}
		}()
	})
}

func (mw *MainWindow) CaptureAndSaveSelection() {
	mw.CaptureSelectArea(true, func(_ *image.RGBA, _, screenSel image.Rectangle) {
		fyne.Do(func() {
			if mw.CaptureWindow == nil {
				mw.restoreMainWindowIfNeeded()
				return
			}
			dialog.ShowConfirm("确认选区",
				fmt.Sprintf("是否使用坐标 %v ？", screenSel),
				func(ok bool) {
					mw.closeCaptureWindow()
					if ok {
						configs.Setting.Capture.StartX = screenSel.Min.X
						configs.Setting.Capture.StartY = screenSel.Min.Y
						configs.Setting.Capture.EndX = screenSel.Max.X
						configs.Setting.Capture.EndY = screenSel.Max.Y
						configs.WriteSettingToFile()
						mw.ResizeShowWindow()
						mw.notifyStateChanged()
					}
					mw.restoreMainWindowIfNeeded()
				},
				mw.CaptureWindow,
			)
		})
	})
}
