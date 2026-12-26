//go:build !windows

package ui

import (
	"llmTranslator/logHelper"
	"llmTranslator/utils"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
)

func (mw *MainWindow) startCapturePicker(req capturePickRequest) {
	img, err := utils.CaptureDisplayBounds(req.targetBounds)
	if err != nil {
		logHelper.Error("全屏截图失败: %v", err)
		if req.onCancel != nil {
			req.onCancel()
		}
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

	bg := canvas.NewImageFromImage(img)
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
		defer logHelper.RecoverPanic("fyne-capture-picker")
		defer clearActive()
		select {
		case res := <-result:
			_, screenSel := mapSelectionToScreen(res.rect, res.overlaySize, req.targetBounds)
			fyne.Do(mw.closeCaptureWindow)
			if screenSel.Empty() {
				if req.onCancel != nil {
					req.onCancel()
				}
				return
			}
			if req.onPicked != nil {
				req.onPicked(capturePickResult{ScreenRect: screenSel})
			}
		case <-cancel:
		}
	}()
}
