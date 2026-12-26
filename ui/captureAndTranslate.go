package ui

import (
	"image"
	"llmTranslator/utils"

	"fyne.io/fyne/v2"
)

func (mw *MainWindow) CaptureAndTranslate() {
	mw.CaptureSelectArea(false, func(screen *image.RGBA, sel image.Rectangle) {
		fyne.Do(func() {
			mw.closeCaptureWindow()
		})

		if sel.Empty() {
			return
		}
		subImg := utils.ToRGBA(screen.SubImage(sel))
		mw.TranslateRect(sel, subImg)
	})
}
