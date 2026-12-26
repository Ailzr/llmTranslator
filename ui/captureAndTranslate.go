package ui

import (
	"llmTranslator/logHelper"
)

func (mw *MainWindow) CaptureAndTranslate() {
	mw.PickCaptureTarget(false, func(res capturePickResult) {
		go func() {
			defer logHelper.RecoverPanic("capture-and-translate")
			img, rect, err := mw.captureFromPickResult(res)
			if err != nil {
				logHelper.Error("自由捕捉失败: %v", err)
				return
			}
			if img == nil || rect.Empty() {
				return
			}
			var anchor uintptr
			if res.IsWindow {
				anchor = res.Window.Handle
			}
			mw.translateRectWithAnchor(rect, img, anchor)
		}()
	})
}
