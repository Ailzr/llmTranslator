package ui

import (
	"fmt"
	"llmTranslator/configs"
	"llmTranslator/langMap"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

var displayModeOptions = []string{
	"画面原位替换 (漫画/游戏)",
	"区域流式覆盖 (对话框)",
	"独立译文窗口",
}

func displayModeToCode(label string) string {
	switch label {
	case "区域流式覆盖 (对话框)":
		return configs.DisplayModeOverlaySubtitle
	case "独立译文窗口":
		return configs.DisplayModeWindow
	default:
		return configs.DisplayModeOverlayReplace
	}
}

func createAppSettingForm() *widget.Form {
	form := &widget.Form{}

	remindLabel := widget.NewLabel("支持的按键：Ctrl、Shift、Alt、F1-F12、A-Z | 输入格式：Ctrl+Shift+T")
	remindLabel.Wrapping = fyne.TextWrapWord

	hk := configs.Setting.HotKey
	translateEntry := widget.NewEntry()
	translateEntry.SetText(hk.Translate)
	captureEntry := widget.NewEntry()
	captureEntry.SetText(hk.Capture)
	tcEntry := widget.NewEntry()
	tcEntry.SetText(hk.CaptureTranslate)
	overlayEntry := widget.NewEntry()
	overlayEntry.SetText(hk.ToggleOverlay)
	autoWatchEntry := widget.NewEntry()
	autoWatchEntry.SetText(hk.ToggleAutoWatch)
	ctcEntry := widget.NewEntry()
	ctcEntry.SetText(hk.CaptureToClipboard)

	modeSelect := widget.NewSelect(displayModeOptions, nil)
	modeSelect.SetSelected(displayModeLabel(configs.Setting.AppSetting.DisplayMode))

	opacityEntry := widget.NewEntry()
	opacityEntry.SetText(fmt.Sprintf("%.2f", configs.Setting.AppSetting.OverlayOpacity))

	fontScaleEntry := widget.NewEntry()
	fontScaleEntry.SetText(fmt.Sprintf("%.2f", configs.Setting.AppSetting.FontScale))

	fontPathEntry := widget.NewEntry()
	fontPathEntry.SetPlaceHolder("留空自动选用系统微软雅黑/黑体/Noto CJK")
	fontPathEntry.SetText(configs.Setting.AppSetting.FontPath)

	autoWatchMsEntry := widget.NewEntry()
	autoWatchMsEntry.SetText(strconv.Itoa(configs.Setting.AppSetting.AutoWatchMs))

	sourceLangCombo := widget.NewSelect(langMap.SourceLangOrder, nil)
	sourceLangCombo.SetSelected(langMap.DisplayName(configs.Setting.AppSetting.SourceLang))
	targetLangCombo := widget.NewSelect(langMap.TargetLangOrder, nil)
	targetLangCombo.SetSelected(langMap.DisplayName(configs.Setting.AppSetting.TargetLang))

	showRawText := widget.NewCheck("字幕/窗口模式同时显示原文", nil)
	showRawText.Checked = configs.Setting.AppSetting.ShowRawText

	defaultTray := widget.NewCheck("启动时默认隐藏到系统托盘", nil)
	defaultTray.Checked = configs.Setting.AppSetting.DefaultTray

	form.AppendItem(widget.NewFormItem("显示模式", modeSelect))
	form.AppendItem(widget.NewFormItem("覆盖层不透明度 (0.5~1)", opacityEntry))
	form.AppendItem(widget.NewFormItem("字体缩放 (0.7~1.6)", fontScaleEntry))
	form.AppendItem(widget.NewFormItem("自定义字体路径", fontPathEntry))
	form.AppendItem(widget.NewFormItem("自动监测间隔 (ms)", autoWatchMsEntry))
	form.AppendItem(widget.NewFormItem("源语言提示", sourceLangCombo))
	form.AppendItem(widget.NewFormItem("目标语言", targetLangCombo))
	form.AppendItem(widget.NewFormItem("显示原文", showRawText))
	form.AppendItem(widget.NewFormItem("默认托盘", defaultTray))
	form.AppendItem(widget.NewFormItem("快捷键说明", remindLabel))
	form.AppendItem(widget.NewFormItem("固定选区翻译热键", translateEntry))
	form.AppendItem(widget.NewFormItem("框选固定选区热键", captureEntry))
	form.AppendItem(widget.NewFormItem("自由截图翻译热键", tcEntry))
	form.AppendItem(widget.NewFormItem("隐藏/显示覆盖层热键", overlayEntry))
	form.AppendItem(widget.NewFormItem("开关自动监测热键", autoWatchEntry))
	form.AppendItem(widget.NewFormItem("截图复制剪贴板热键", ctcEntry))

	form.SubmitText = "保存"
	form.OnSubmit = func() {
		opacity, err := strconv.ParseFloat(strings.TrimSpace(opacityEntry.Text), 32)
		if err != nil || opacity < 0.5 || opacity > 1.0 {
			dialog.ShowError(fmt.Errorf("覆盖层不透明度必须在 0.5 ~ 1.0 之间"), mw.Window)
			return
		}
		fontScale, err := strconv.ParseFloat(strings.TrimSpace(fontScaleEntry.Text), 32)
		if err != nil || fontScale < 0.7 || fontScale > 1.6 {
			dialog.ShowError(fmt.Errorf("字体缩放必须在 0.7 ~ 1.6 之间"), mw.Window)
			return
		}
		watchMs, err := strconv.Atoi(strings.TrimSpace(autoWatchMsEntry.Text))
		if err != nil || watchMs < 250 {
			dialog.ShowError(fmt.Errorf("自动监测间隔必须为 ≥ 250 的整数（毫秒）"), mw.Window)
			return
		}

		tText := strings.TrimSpace(translateEntry.Text)
		cText := strings.TrimSpace(captureEntry.Text)
		tcText := strings.TrimSpace(tcEntry.Text)
		ovText := strings.TrimSpace(overlayEntry.Text)
		awText := strings.TrimSpace(autoWatchEntry.Text)
		ctcText := strings.TrimSpace(ctcEntry.Text)

		hotkeyChecks := []struct {
			label string
			text  string
		}{
			{"固定选区翻译热键", tText},
			{"框选固定选区热键", cText},
			{"自由截图翻译热键", tcText},
			{"隐藏/显示覆盖层热键", ovText},
			{"开关自动监测热键", awText},
			{"截图复制剪贴板热键", ctcText},
		}
		seen := make(map[string]string, len(hotkeyChecks))
		for _, item := range hotkeyChecks {
			if item.text == "" {
				dialog.ShowError(fmt.Errorf("请填写%s", item.label), mw.Window)
				return
			}
			mods, key, err := ParseHotKey(item.text)
			if err != nil {
				dialog.ShowError(fmt.Errorf("%s格式错误：%v", item.label, err), mw.Window)
				return
			}
			var modMask int
			for _, m := range mods {
				modMask |= int(m)
			}
			norm := fmt.Sprintf("%d:%d", modMask, int(key))
			if prev, exists := seen[norm]; exists {
				dialog.ShowError(fmt.Errorf("%s 与 %s 冲突", item.label, prev), mw.Window)
				return
			}
			seen[norm] = item.label
		}

		srcLang, ok := langMap.LangUnMap[sourceLangCombo.Selected]
		if !ok {
			dialog.ShowError(fmt.Errorf("无效的源语言：%s", sourceLangCombo.Selected), mw.Window)
			return
		}
		dstLang, ok := langMap.LangUnMap[targetLangCombo.Selected]
		if !ok {
			dialog.ShowError(fmt.Errorf("无效的目标语言：%s", targetLangCombo.Selected), mw.Window)
			return
		}

		configs.Setting.HotKey.Translate = tText
		configs.Setting.HotKey.Capture = cText
		configs.Setting.HotKey.CaptureTranslate = tcText
		configs.Setting.HotKey.ToggleOverlay = ovText
		configs.Setting.HotKey.ToggleAutoWatch = awText
		configs.Setting.HotKey.CaptureToClipboard = ctcText

		configs.Setting.AppSetting.DisplayMode = displayModeToCode(modeSelect.Selected)
		configs.Setting.AppSetting.OverlayOpacity = float32(opacity)
		configs.Setting.AppSetting.FontScale = float32(fontScale)
		configs.Setting.AppSetting.FontPath = strings.TrimSpace(fontPathEntry.Text)
		configs.Setting.AppSetting.AutoWatchMs = watchMs
		configs.Setting.AppSetting.SourceLang = srcLang
		configs.Setting.AppSetting.TargetLang = dstLang
		configs.Setting.AppSetting.ShowRawText = showRawText.Checked
		configs.Setting.AppSetting.DefaultTray = defaultTray.Checked
		configs.WriteSettingToFile()

		UnregisterAllHotKey()
		RegisterAllHotKey()
		mw.notifyStateChanged()

		dialog.ShowInformation("保存成功", "设置已保存并生效", mw.Window)
	}

	form.CancelText = "取消"
	form.OnCancel = func() {
		modeSelect.SetSelected(displayModeLabel(configs.Setting.AppSetting.DisplayMode))
		opacityEntry.SetText(fmt.Sprintf("%.2f", configs.Setting.AppSetting.OverlayOpacity))
		fontScaleEntry.SetText(fmt.Sprintf("%.2f", configs.Setting.AppSetting.FontScale))
		fontPathEntry.SetText(configs.Setting.AppSetting.FontPath)
		autoWatchMsEntry.SetText(strconv.Itoa(configs.Setting.AppSetting.AutoWatchMs))
		sourceLangCombo.SetSelected(langMap.DisplayName(configs.Setting.AppSetting.SourceLang))
		targetLangCombo.SetSelected(langMap.DisplayName(configs.Setting.AppSetting.TargetLang))
		showRawText.SetChecked(configs.Setting.AppSetting.ShowRawText)
		defaultTray.SetChecked(configs.Setting.AppSetting.DefaultTray)

		hk := configs.Setting.HotKey
		translateEntry.SetText(hk.Translate)
		captureEntry.SetText(hk.Capture)
		tcEntry.SetText(hk.CaptureTranslate)
		overlayEntry.SetText(hk.ToggleOverlay)
		autoWatchEntry.SetText(hk.ToggleAutoWatch)
		ctcEntry.SetText(hk.CaptureToClipboard)
	}

	return form
}
