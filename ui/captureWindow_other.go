//go:build !windows

package ui

import (
	"fmt"
	"llmTranslator/logHelper"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
)

func (mw *MainWindow) startCaptureSelector(req captureRequest) {
	result := make(chan selectionResult, 1)
	cancel := make(chan struct{})
	var cancelOnce sync.Once
	cancelCapture := func() {
		cancelOnce.Do(func() {
			close(cancel)
			fyne.Do(func() {
				mw.closeCaptureWindow()
				if req.onCancel != nil {
					req.onCancel()
				}
			})
		})
	}

	mw.captureMu.Lock()
	if mw.cancelCaptureFn != nil {
		mw.cancelCaptureFn()
	}
	mySeq := mw.captureSeq + 1
	mw.captureSeq = mySeq
	mw.cancelCaptureFn = func() {
		cancelOnce.Do(func() {
			close(cancel)
			fyne.Do(func() {
				mw.closeCaptureWindow()
			})
		})
	}
	mw.captureMu.Unlock()

	clearActive := func() {
		mw.captureMu.Lock()
		if mw.captureSeq == mySeq {
			mw.cancelCaptureFn = nil
		}
		mw.captureMu.Unlock()
	}

	bg := canvas.NewImageFromImage(req.img)
	bg.FillMode = canvas.ImageFillStretch
	overlayWidget := newSelectOverlay(result, cancelCapture)

	fyne.Do(func() {
		win := mw.App.NewWindow("截屏")
		win.SetFullScreen(true)
		win.SetPadded(false)
		win.SetCloseIntercept(cancelCapture)
		win.SetContent(container.NewStack(bg, overlayWidget))
		if dc, ok := win.Canvas().(desktop.Canvas); ok {
			dc.SetOnKeyDown(func(e *fyne.KeyEvent) {
				if e.Name == fyne.KeyEscape {
					cancelCapture()
				}
			})
		}
		mw.CaptureWindow = win
		win.Show()
	})

	go func() {
		defer logHelper.RecoverPanic("fyne-capture-selector")
		defer clearActive()
		select {
		case res := <-result:
			localSel, screenSel := mapSelectionToScreen(res.rect, res.overlaySize, req.targetBounds)
			if localSel.Empty() || screenSel.Empty() {
				cancelCapture()
				return
			}
			if !req.confirm {
				fyne.Do(func() {
					mw.closeCaptureWindow()
				})
				if req.onSelect != nil {
					req.onSelect(req.img, localSel, screenSel)
				}
				return
			}
			fyne.Do(func() {
				if mw.CaptureWindow == nil {
					if req.onCancel != nil {
						req.onCancel()
					}
					return
				}
				dialog.ShowConfirm("确认选区",
					fmt.Sprintf("是否使用坐标 %v ？", screenSel),
					func(ok bool) {
						mw.closeCaptureWindow()
						if ok && req.onSelect != nil {
							req.onSelect(req.img, localSel, screenSel)
							return
						}
						if req.onCancel != nil {
							req.onCancel()
						}
					},
					mw.CaptureWindow,
				)
			})
		case <-cancel:
		}
	}()
}
