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

func (mw *MainWindow) CaptureSelectArea(restoreMain bool, onSelect func(img *image.RGBA, sel image.Rectangle)) {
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
		img, err := utils.CaptureAllScreen()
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
			mw.CaptureWindow = mw.App.NewWindow("截屏")
			mw.CaptureWindow.SetFullScreen(true)
			mw.CaptureWindow.SetPadded(false)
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
		})

		go func() {
			select {
			case res := <-result:
				sel := scaleLogicalToImageRect(res.rect, res.overlaySize, img.Bounds())
				if sel.Empty() {
					cancelCapture()
					return
				}
				onSelect(img, sel)
			case <-cancel:
			}
		}()
	}()
}

func (mw *MainWindow) CaptureToClipboard() {
	mw.CaptureSelectArea(false, func(img *image.RGBA, sel image.Rectangle) {
		fyne.Do(func() {
			mw.closeCaptureWindow()
		})
		subImg := img.SubImage(sel)
		go func() {
			if err := utils.ImageToClipboard(subImg); err != nil {
				logHelper.Error("截图复制到剪贴板失败: %v", err)
			}
		}()
	})
}

func (mw *MainWindow) CaptureAndSaveSelection() {
	mw.CaptureSelectArea(true, func(_ *image.RGBA, sel image.Rectangle) {
		fyne.Do(func() {
			if mw.CaptureWindow == nil {
				mw.restoreMainWindowIfNeeded()
				return
			}
			dialog.ShowConfirm("确认选区",
				fmt.Sprintf("是否使用坐标 %v ？", sel),
				func(ok bool) {
					mw.closeCaptureWindow()
					if ok {
						configs.Setting.Capture.StartX = sel.Min.X
						configs.Setting.Capture.StartY = sel.Min.Y
						configs.Setting.Capture.EndX = sel.Max.X
						configs.Setting.Capture.EndY = sel.Max.Y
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
