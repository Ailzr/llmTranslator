package ui

import (
	"image"
	"llmTranslator/utils"

	"fyne.io/fyne/v2"
)

func (mw *MainWindow) CaptureAndTranslate() {
	mw.CaptureSelectArea(false, func(screen *image.RGBA, localSel, screenSel image.Rectangle) {
		fyne.Do(func() {
			mw.closeCaptureWindow()
		})

		if localSel.Empty() || screenSel.Empty() {
			return
		}
		subImg := utils.ToRGBA(screen.SubImage(localSel))
		mw.TranslateRect(screenSel, subImg)
	})
}
