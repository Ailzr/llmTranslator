package ui

import (
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"image"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/pkg/llm"
	"llmTranslator/pkg/ocr"
	"llmTranslator/utils"
	"strings"
	"time"
)

var contentShow *widget.Label

func (mw *MainWindow) translatorWindowSize() fyne.Size {
	w := float32(configs.Setting.Capture.EndX - configs.Setting.Capture.StartX)
	h := float32(configs.Setting.Capture.EndY - configs.Setting.Capture.StartY)
	if mw.TranslatorWindow != nil && mw.TranslatorWindow.Canvas() != nil {
		if scale := mw.TranslatorWindow.Canvas().Scale(); scale > 0 {
			w /= scale
			h /= scale
		}
	}
	if w < 300 {
		w = 400
	}
	if h < 120 {
		h = 180
	}
	return fyne.NewSize(w, h)
}

func (mw *MainWindow) CreateShowWindow() {
	if mw.TranslatorWindow != nil {
		mw.TranslatorWindow.Close()
		mw.TranslatorWindow = nil
	}
	mw.TranslatorWindow = mw.App.NewWindow("Translator")
	mw.TranslatorWindow.SetIcon(resourceIconPng)

	contentShow = widget.NewLabel("")
	contentShow.Wrapping = fyne.TextWrapWord

	mw.TranslatorWindow.SetContent(container.NewScroll(contentShow))
	mw.TranslatorWindow.SetCloseIntercept(func() {
		mw.TranslatorWindow.Hide()
	})
	mw.TranslatorWindow.Resize(mw.translatorWindowSize())
}

func (mw *MainWindow) ResizeShowWindow() {
	if mw.TranslatorWindow == nil {
		mw.CreateShowWindow()
		return
	}
	mw.TranslatorWindow.Resize(mw.translatorWindowSize())
}

// ShowTranslate函数用于显示翻译后的文本
func (mw *MainWindow) ShowTranslate(text string) {
	fyne.Do(func() {
		if contentShow != nil && mw.TranslatorWindow != nil {
			contentShow.SetText(text)
			mw.TranslatorWindow.Show()
		} else if mw.Window != nil {
			dialog.ShowInformation("错误", "未选择需要翻译的部分", mw.Window)
		}
	})
}

// Translate函数用于翻译文本
func (mw *MainWindow) Translate() {
	go func() {
		if !translateBusy.CompareAndSwap(false, true) {
			return
		}
		defer translateBusy.Store(false)
		mw.translateSync()
	}()
}

func (mw *MainWindow) translateSync() {
	mw.ShowTranslate("识别中...")

	// 获取OCR识别结果
	ocrResult, err := ocr.GetOCRResult()
	if err != nil {
		fyne.Do(func() {
			mw.restoreMainWindowIfNeeded()
		})
		mw.ShowTranslate(fmt.Sprintf("OCR识别失败: %v", err))
		return
	}
	// 如果未识别到文字，显示未识别到文字并直接返回，避免继续调用LLM
	if strings.TrimSpace(ocrResult) == "" {
		fyne.Do(func() {
			mw.restoreMainWindowIfNeeded()
		})
		mw.ShowTranslate("未识别到文字")
		return
	}

	// 在fyne主线程中执行
	fyne.Do(func() {
		mw.restoreMainWindowIfNeeded()
	})

	mw.ShowTranslate("翻译中...")

	// 调用llm翻译接口
	result, err := llm.Translate(ocrResult)
	if err != nil {
		mw.ShowTranslate(fmt.Sprintf("翻译失败: %v", err))
		return
	}
	if configs.Setting.AppSetting.ShowRawText {
		result = ocrResult + "\n--------------分割线----------------\n" + result
	}

	mw.ShowTranslate(result)
}

func hideWindowCapture() bool {
	// 同步等待隐藏请求执行后再延迟截图，避免截到自身窗口
	fyne.DoAndWait(func() {
		if mw.TranslatorWindow != nil {
			mw.TranslatorWindow.Hide()
		}
		if !mw.isTray && mw.Window != nil {
			mw.Window.Hide()
		}
	})

	time.Sleep(300 * time.Millisecond)

	// 截取屏幕图像
	img, err := utils.CaptureImg(
		image.Point{X: configs.Setting.Capture.StartX, Y: configs.Setting.Capture.StartY},
		image.Point{X: configs.Setting.Capture.EndX, Y: configs.Setting.Capture.EndY},
	)
	if err != nil {
		logHelper.Error("区域截图失败: %v", err)
		fyne.Do(func() {
			mw.restoreMainWindowIfNeeded()
		})
		mw.ShowTranslate(fmt.Sprintf("截图失败: %v", err))
		return false
	}

	if err = utils.SaveImgToPng(img, "tmp"); err != nil {
		logHelper.Error("保存截图失败: %v", err)
		fyne.Do(func() {
			mw.restoreMainWindowIfNeeded()
		})
		mw.ShowTranslate(fmt.Sprintf("保存截图失败: %v", err))
		return false
	}

	return true
}
