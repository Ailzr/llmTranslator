package ui

import (
	"image"
	"llmTranslator/utils"
)

func (mw *MainWindow) CaptureAndTranslate() {
	mw.CaptureSelectArea(false, false, func(screen *image.RGBA, localSel, screenSel image.Rectangle) {
		if localSel.Empty() || screenSel.Empty() {
			return
		}
		subImg := utils.ToRGBA(screen.SubImage(localSel))
		mw.TranslateRect(screenSel, subImg)
	})
}
