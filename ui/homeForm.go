package ui

import (
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"image/color"
	"llmTranslator/pkg/llm"
	"llmTranslator/pkg/ocr"
)

func createHomeForm() *widget.Form {
	var form *widget.Form

	neutralColor := theme.Color(theme.ColorNameForeground)
	ocrConnLabel := canvas.NewText("", neutralColor)
	llmConnLabel := canvas.NewText("", neutralColor)

	var testOCR, testLLM, translateBtn *widget.Button

	testOCR = widget.NewButton("OCR测试", func() {
		testOCR.Disable()
		ocrConnLabel.Text = "测试中..."
		ocrConnLabel.Color = theme.Color(theme.ColorNameForeground)
		ocrConnLabel.Refresh()

		go func() {
			ok := ocr.OCRTest()
			fyne.Do(func() {
				if ok {
					ocrConnLabel.Text = "OCR测试成功"
					ocrConnLabel.Color = color.NRGBA{G: 0x80, A: 0xff}
				} else {
					ocrConnLabel.Text = "OCR测试失败"
					ocrConnLabel.Color = color.NRGBA{R: 0xc0, A: 0xff}
				}
				ocrConnLabel.Refresh()
				testOCR.Enable()
			})
		}()
	})

	testLLM = widget.NewButton("LLM测试", func() {
		testLLM.Disable()
		llmConnLabel.Text = "测试中..."
		llmConnLabel.Color = theme.Color(theme.ColorNameForeground)
		llmConnLabel.Refresh()

		go func() {
			ok := llm.TestConn()
			fyne.Do(func() {
				if ok {
					llmConnLabel.Text = "LLM测试成功"
					llmConnLabel.Color = color.NRGBA{G: 0x80, A: 0xff}
				} else {
					llmConnLabel.Text = "LLM测试失败"
					llmConnLabel.Color = color.NRGBA{R: 0xc0, A: 0xff}
				}
				llmConnLabel.Refresh()
				testLLM.Enable()
			})
		}()
	})

	translateInput := widget.NewMultiLineEntry()
	translateInput.SetPlaceHolder("请输入需要翻译的文本")
	translateText := widget.NewLabel("")
	translateText.Wrapping = fyne.TextWrapBreak

	translateBtn = widget.NewButton("翻译", func() {
		if translateInput.Text == "" {
			return
		}
		input := translateInput.Text
		translateBtn.Disable()
		translateText.SetText("翻译中...")
		go func() {
			text, err := llm.Translate(input)
			fyne.Do(func() {
				if err != nil {
					translateText.SetText(fmt.Sprintf("翻译失败: %v", err))
				} else {
					translateText.SetText(text)
				}
				translateBtn.Enable()
			})
		}()
	})
	form = &widget.Form{
		Items: []*widget.FormItem{
			{Text: "测试链接", Widget: container.NewGridWithColumns(2, testOCR, testLLM)},
			{Text: "链接状态", Widget: container.NewGridWithColumns(2, ocrConnLabel, llmConnLabel)},
			{Text: "输入文本", Widget: translateInput},
			{Text: "翻译", Widget: translateBtn},
			{Text: "翻译结果", Widget: translateText},
		},
	}

	return form
}
