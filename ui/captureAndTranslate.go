package ui

import (
	"fmt"
	"fyne.io/fyne/v2"
	"image"
	"llmTranslator/logHelper"
	"llmTranslator/utils"
)

func (mw *MainWindow) CaptureAndTranslate() {
	mw.CaptureSelectArea(func(screen *image.RGBA, sel image.Rectangle) {
		fyne.Do(func() {
			mw.closeCaptureWindow()
		})

		go func() {
			if sel.Empty() {
				mw.ShowTranslate("选区无效")
				return
			}
			if !translateBusy.CompareAndSwap(false, true) {
				mw.ShowTranslate("正在处理上一次翻译，请稍候...")
				return
			}
			defer translateBusy.Store(false)

			subImg := utils.ToRGBA(screen.SubImage(sel))
			if err := utils.SaveImgToPng(subImg, "tmp"); err != nil {
				logHelper.Error("保存截图失败: %v", err)
				fyne.Do(func() {
					mw.restoreMainWindowIfNeeded()
				})
				mw.ShowTranslate(fmt.Sprintf("保存截图失败: %v", err))
				return
			}
			mw.translateSync()
		}()
	})
}
