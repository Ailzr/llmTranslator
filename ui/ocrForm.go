package ui

import (
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/pkg/ocr"
	"llmTranslator/utils"
	"slices"
	"strings"
	"time"
)

// 创建OCR表单
func createOCRForm() *widget.Form {
	ocrForm := &widget.Form{}
	ocrProvider := configs.Setting.OCR.Provider

	apiKeyEntry := widget.NewEntry()
	apiSecretEntry := widget.NewEntry()
	apiKeyEntry.Password = true
	apiSecretEntry.Password = true

	updateAPIInfo := func(provider string) {
		fyne.Do(func() {
			if slices.Contains(ocr.LocalOCR, provider) {
				apiKeyEntry.Disable()
				apiSecretEntry.Disable()
				apiKeyEntry.SetText("")
				apiSecretEntry.SetText("")
			} else {
				apiKeyEntry.Enable()
				apiSecretEntry.Enable()
				if provider == "baidu" {
					apiKeyEntry.SetText(configs.Setting.OCR.Baidu.APIKey)
					apiSecretEntry.SetText(configs.Setting.OCR.Baidu.APISecret)
				}
			}
			ocrForm.Refresh()
		})
	}

	ocrProviderCombo := widget.NewSelect(
		[]string{"paddle", "dango", "baidu"}, func(s string) {
			ocrProvider = s
			updateAPIInfo(s)
		})
	ocrProviderCombo.SetSelected(ocrProvider)

	var dangoStartBtn, dangoStopBtn *widget.Button
	dangoStartBtn = widget.NewButton("启动DangoOCR", func() {
		dangoStartBtn.Disable()
		go func() {
			defer fyne.Do(func() {
				dangoStartBtn.Enable()
			})
			if err := utils.StartupDangoOCR(); err != nil {
				logHelper.Error("DangoOCR启动失败: %v", err)
				fyne.Do(func() {
					dialog.ShowError(fmt.Errorf("DangoOCR启动失败: %v", err), mw.Window)
				})
				return
			}
			if err := utils.WaitForDangoOCR(15 * time.Second); err != nil {
				logHelper.Error("DangoOCR启动检测失败: %v", err)
				fyne.Do(func() {
					dialog.ShowError(err, mw.Window)
				})
				return
			}
			fyne.Do(func() {
				dialog.ShowInformation("提示", "DangoOCR启动成功", mw.Window)
			})
		}()
	})
	dangoStopBtn = widget.NewButton("停止DangoOCR", func() {
		dangoStopBtn.Disable()
		go func() {
			defer fyne.Do(func() {
				dangoStopBtn.Enable()
			})
			if err := utils.StopDangoOCR(); err != nil {
				logHelper.Error("DangoOCR停止失败: %v", err)
				fyne.Do(func() {
					dialog.ShowError(fmt.Errorf("DangoOCR停止失败: %v", err), mw.Window)
				})
				return
			}
			fyne.Do(func() {
				dialog.ShowInformation("提示", "DangoOCR停止成功", mw.Window)
			})
		}()
	})

	ocrForm.AppendItem(widget.NewFormItem("OCR提供者", ocrProviderCombo))
	ocrForm.AppendItem(widget.NewFormItem("DangoOCR", container.NewGridWithColumns(2, dangoStartBtn, dangoStopBtn)))
	ocrForm.AppendItem(widget.NewFormItem("API KEY", apiKeyEntry))
	ocrForm.AppendItem(widget.NewFormItem("API Secret", apiSecretEntry))

	ocrForm.SubmitText = "保存"
	ocrForm.OnSubmit = func() {
		configs.Setting.OCR.Provider = ocrProvider
		if ocrProvider == "baidu" {
			newKey := strings.TrimSpace(apiKeyEntry.Text)
			newSecret := strings.TrimSpace(apiSecretEntry.Text)
			if newKey != configs.Setting.OCR.Baidu.APIKey || newSecret != configs.Setting.OCR.Baidu.APISecret {
				ocr.InvalidateBaiduToken()
			}
			configs.Setting.OCR.Baidu.APIKey = newKey
			configs.Setting.OCR.Baidu.APISecret = newSecret
		}
		configs.WriteSettingToFile()

		dialog.ShowInformation("提示", "保存成功", mw.Window)
	}
	ocrForm.CancelText = "取消"
	ocrForm.OnCancel = func() {
		ocrProvider = configs.Setting.OCR.Provider
		ocrProviderCombo.SetSelected(ocrProvider)
		updateAPIInfo(ocrProvider)
	}

	return ocrForm
}
