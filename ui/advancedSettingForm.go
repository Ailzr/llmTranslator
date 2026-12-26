package ui

import (
	"context"
	"errors"
	"fmt"
	"llmTranslator/configs"
	"llmTranslator/langMap"
	"llmTranslator/pkg/detector"
	"llmTranslator/pkg/llm"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

func createAdvancedSettingView() fyne.CanvasObject {
	llmItem := widget.NewAccordionItem("模型与接口高级参数（协议、模型名、温度、上下文、提示词）", createAdvancedLLMForm())
	llmItem.Open = true
	appItem := widget.NewAccordionItem("显示、监测与全局热键", createAdvancedAppForm())
	acc := widget.NewAccordion(llmItem, appItem)
	acc.MultiOpen = true
	return acc
}

func createAdvancedLLMForm() *widget.Form {
	form := &widget.Form{}

	profiles := configs.Setting.LLM.Profiles
	if len(profiles) == 0 {
		profiles = configs.DefaultProfiles()
		configs.Setting.LLM.Profiles = profiles
		configs.Setting.LLM.ActiveProfileID = profiles[0].ID
	}

	selectedID := configs.Setting.LLM.ActiveProfileID
	if idx := findProfileIndexByID(profiles, selectedID); idx >= 0 {
		selectedID = profiles[idx].ID
	}

	nameEntry := widget.NewEntry()
	protocolSelect := widget.NewSelect([]string{configs.ProtocolOpenAI, configs.ProtocolAnthropic}, nil)
	baseURLEntry := widget.NewEntry()
	baseURLEntry.SetPlaceHolder("例如 http://127.0.0.1:8080/v1 或 https://api.deepseek.com")
	apiKeyEntry := widget.NewPasswordEntry()
	apiKeyEntry.SetPlaceHolder("本地 Strata 可留空；官方/百炼填对应 API Key")
	modelEntry := widget.NewEntry()
	modelEntry.SetPlaceHolder("例如 strata / deepseek-flash / qwen3-vl-plus")

	fetchedModelSelect := widget.NewSelect(nil, func(s string) {
		if strings.TrimSpace(s) != "" {
			modelEntry.SetText(s)
		}
	})
	fetchedModelSelect.PlaceHolder = "拉取后可从此处选择"

	tempEntry := widget.NewEntry()
	maxTokensEntry := widget.NewEntry()
	timeoutEntry := widget.NewEntry()
	contextTurnsEntry := widget.NewEntry()
	maxEdgeEntry := widget.NewEntry()
	thinkingSelect := widget.NewSelect(thinkingModeOptions, nil)
	sysPromptEntry := widget.NewMultiLineEntry()
	sysPromptEntry.Wrapping = fyne.TextWrapWord
	sysPromptEntry.SetMinRowsVisible(3)
	sysPromptEntry.SetPlaceHolder("可选：填写角色译名表、语气偏好等补充提示词（留空使用内置提示词）")

	var profileSelect *widget.Select
	updatingSelect := false

	loadProfileFields := func(id string) {
		idx := findProfileIndexByID(configs.Setting.LLM.Profiles, id)
		if idx < 0 {
			return
		}
		p := configs.Setting.LLM.Profiles[idx]
		selectedID = p.ID
		nameEntry.SetText(p.Name)
		protocolSelect.SetSelected(p.Protocol)
		baseURLEntry.SetText(p.BaseURL)
		apiKeyEntry.SetText(p.APIKey)
		modelEntry.SetText(p.Model)
	}

	refreshProfileSelect := func(targetID string) {
		updatingSelect = true
		labels := profileLabelList(configs.Setting.LLM.Profiles)
		profileSelect.Options = labels
		idx := findProfileIndexByID(configs.Setting.LLM.Profiles, targetID)
		if idx >= 0 {
			profileSelect.SetSelected(labels[idx])
			selectedID = configs.Setting.LLM.Profiles[idx].ID
		}
		profileSelect.Refresh()
		updatingSelect = false
	}

	loadGlobalFields := func() {
		tempEntry.SetText(fmt.Sprintf("%.2f", configs.Setting.LLM.Temperature))
		maxTokensEntry.SetText(strconv.Itoa(configs.Setting.LLM.MaxTokens))
		timeoutEntry.SetText(strconv.Itoa(configs.Setting.LLM.MaxResponseTime))
		contextTurnsEntry.SetText(strconv.Itoa(configs.Setting.LLM.ContextTurns))
		maxEdgeEntry.SetText(strconv.Itoa(configs.Setting.LLM.MaxImageEdge))
		thinkingSelect.SetSelected(thinkingModeToLabel(configs.Setting.LLM.ThinkingMode))
		sysPromptEntry.SetText(configs.Setting.LLM.SystemPrompt)
	}

	buildDraftProfile := func() configs.LLMProfile {
		proto := protocolSelect.Selected
		if proto != configs.ProtocolAnthropic {
			proto = configs.ProtocolOpenAI
		}
		name := strings.TrimSpace(nameEntry.Text)
		if name == "" {
			name = selectedID
		}
		return configs.LLMProfile{
			ID:       selectedID,
			Name:     name,
			Protocol: proto,
			BaseURL:  strings.TrimSpace(baseURLEntry.Text),
			APIKey:   strings.TrimSpace(apiKeyEntry.Text),
			Model:    strings.TrimSpace(modelEntry.Text),
		}
	}

	profileSelect = widget.NewSelect(profileLabelList(profiles), func(selectedLabel string) {
		if updatingSelect {
			return
		}
		for _, p := range configs.Setting.LLM.Profiles {
			if fmt.Sprintf("%s (%s)", p.Name, p.ID) == selectedLabel {
				loadProfileFields(p.ID)
				return
			}
		}
	})

	syncFromConfig := func() {
		refreshProfileSelect(configs.Setting.LLM.ActiveProfileID)
		loadProfileFields(configs.Setting.LLM.ActiveProfileID)
		loadGlobalFields()
	}

	syncFromConfig()
	mw.addStateListener(syncFromConfig)

	addBtn := widget.NewButton("新增配置", func() {
		newID := fmt.Sprintf("custom-%d", time.Now().Unix()%100000)
		newProfile := configs.LLMProfile{
			ID:       newID,
			Name:     "新自定义接口",
			Protocol: configs.ProtocolOpenAI,
			BaseURL:  "http://127.0.0.1:8080/v1",
			APIKey:   "",
			Model:    "",
		}
		configs.UpsertProfile(newProfile)
		configs.Setting.LLM.ActiveProfileID = newID
		refreshProfileSelect(newID)
		loadProfileFields(newID)
		mw.notifyStateChanged()
	})

	deleteBtn := widget.NewButton("删除当前配置", func() {
		if !configs.DeleteProfile(selectedID) {
			dialog.ShowError(errors.New("至少保留一条接口配置"), mw.Window)
			return
		}
		configs.WriteSettingToFile()
		mw.notifyStateChanged()
	})

	var fetchBtn, testBtn *widget.Button
	fetchBtn = widget.NewButton("拉取模型列表", func() {
		draft := buildDraftProfile()
		if draft.BaseURL == "" {
			dialog.ShowError(errors.New("请先填写 Base URL"), mw.Window)
			return
		}
		fetchBtn.Disable()
		go func() {
			defer fyne.Do(func() { fetchBtn.Enable() })
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			models, err := llm.ListProfileModels(ctx, draft)
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, mw.Window)
					return
				}
				if len(models) == 0 {
					dialog.ShowInformation("提示", "接口未返回可用模型", mw.Window)
					return
				}
				fetchedModelSelect.Options = models
				fetchedModelSelect.Refresh()
				dialog.ShowInformation("提示", fmt.Sprintf("已拉取 %d 个模型，请在下拉框中选择", len(models)), mw.Window)
			})
		}()
	})

	testBtn = widget.NewButton("测试连接", func() {
		draft := buildDraftProfile()
		testBtn.Disable()
		go func() {
			defer fyne.Do(func() { testBtn.Enable() })
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err := llm.TestProfile(ctx, draft)
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(fmt.Errorf("连接失败: %w", err), mw.Window)
					return
				}
				dialog.ShowInformation("提示", fmt.Sprintf("%s 连接正常", draft.Name), mw.Window)
			})
		}()
	})

	hintLabel := widget.NewLabel("提示：百炼按量付费地域 Key 需匹配对应域名（北京 dashscope.aliyuncs.com / 新加坡 dashscope-intl.aliyuncs.com）；DeepSeek 视觉翻译建议使用 deepseek-flash。")
	hintLabel.Wrapping = fyne.TextWrapWord

	form.AppendItem(widget.NewFormItem("选择接口", profileSelect))
	form.AppendItem(widget.NewFormItem("配置管理", container.NewGridWithColumns(2, addBtn, deleteBtn)))
	form.AppendItem(widget.NewFormItem("配置名称", nameEntry))
	form.AppendItem(widget.NewFormItem("协议类型", protocolSelect))
	form.AppendItem(widget.NewFormItem("Base URL", baseURLEntry))
	form.AppendItem(widget.NewFormItem("API Key", apiKeyEntry))
	form.AppendItem(widget.NewFormItem("模型名称", modelEntry))
	form.AppendItem(widget.NewFormItem("可选模型", container.NewBorder(nil, nil, nil, fetchBtn, fetchedModelSelect)))
	form.AppendItem(widget.NewFormItem("连通测试", testBtn))
	form.AppendItem(widget.NewFormItem("说明", hintLabel))
	form.AppendItem(widget.NewFormItem("温度 (0~2)", tempEntry))
	form.AppendItem(widget.NewFormItem("Max Tokens", maxTokensEntry))
	form.AppendItem(widget.NewFormItem("超时 (秒)", timeoutEntry))
	form.AppendItem(widget.NewFormItem("上下文轮数", contextTurnsEntry))
	form.AppendItem(widget.NewFormItem("图片最大边长", maxEdgeEntry))
	form.AppendItem(widget.NewFormItem("思考模式", thinkingSelect))
	form.AppendItem(widget.NewFormItem("补充提示词", sysPromptEntry))

	form.SubmitText = "保存模型参数"
	form.OnSubmit = func() {
		draft := buildDraftProfile()
		if draft.BaseURL == "" {
			dialog.ShowError(errors.New("Base URL 不能为空"), mw.Window)
			return
		}
		if draft.Model == "" {
			dialog.ShowError(errors.New("模型名称不能为空"), mw.Window)
			return
		}
		temp, err := strconv.ParseFloat(strings.TrimSpace(tempEntry.Text), 32)
		if err != nil || temp < 0 || temp > 2 {
			dialog.ShowError(errors.New("温度必须在 0 ~ 2 之间"), mw.Window)
			return
		}
		maxTokens, err := strconv.Atoi(strings.TrimSpace(maxTokensEntry.Text))
		if err != nil || maxTokens <= 0 {
			dialog.ShowError(errors.New("Max Tokens 必须为正整数"), mw.Window)
			return
		}
		timeoutSec, err := strconv.Atoi(strings.TrimSpace(timeoutEntry.Text))
		if err != nil || timeoutSec <= 0 {
			dialog.ShowError(errors.New("超时时间必须为正整数"), mw.Window)
			return
		}
		ctxTurns, err := strconv.Atoi(strings.TrimSpace(contextTurnsEntry.Text))
		if err != nil || ctxTurns < 0 || ctxTurns > 10 {
			dialog.ShowError(errors.New("上下文轮数必须在 0 ~ 10 之间"), mw.Window)
			return
		}
		maxEdge, err := strconv.Atoi(strings.TrimSpace(maxEdgeEntry.Text))
		if err != nil || maxEdge < 512 {
			dialog.ShowError(errors.New("图片最大边长必须 ≥ 512"), mw.Window)
			return
		}

		configs.UpsertProfile(draft)
		configs.Setting.LLM.ActiveProfileID = draft.ID
		configs.Setting.LLM.Temperature = float32(temp)
		configs.Setting.LLM.MaxTokens = maxTokens
		configs.Setting.LLM.MaxResponseTime = timeoutSec
		configs.Setting.LLM.ContextTurns = ctxTurns
		configs.Setting.LLM.MaxImageEdge = maxEdge
		configs.Setting.LLM.ThinkingMode = labelToThinkingMode(thinkingSelect.Selected)
		configs.Setting.LLM.SystemPrompt = strings.TrimSpace(sysPromptEntry.Text)
		configs.WriteSettingToFile()

		mw.notifyStateChanged()
		dialog.ShowInformation("提示", "已保存高级模型参数："+draft.Name, mw.Window)
	}

	form.CancelText = "重置"
	form.OnCancel = syncFromConfig

	return form
}

func createAdvancedAppForm() *widget.Form {
	form := &widget.Form{}

	remindLabel := widget.NewLabel("支持的按键：Ctrl、Shift、Alt、F1-F12、A-Z | 输入格式：Ctrl+Shift+T")
	remindLabel.Wrapping = fyne.TextWrapWord

	translateEntry := widget.NewEntry()
	captureEntry := widget.NewEntry()
	tcEntry := widget.NewEntry()
	overlayEntry := widget.NewEntry()
	autoWatchEntry := widget.NewEntry()
	ctcEntry := widget.NewEntry()

	opacityEntry := widget.NewEntry()
	fontScaleEntry := widget.NewEntry()
	fontPathEntry := widget.NewEntry()
	fontPathEntry.SetPlaceHolder("留空自动选用系统微软雅黑/黑体/Noto CJK")
	autoWatchMsEntry := widget.NewEntry()

	sourceLangCombo := widget.NewSelect(langMap.SourceLangOrder, nil)
	freeTextStyleOptions := []string{
		"半透明衬底 + 描边",
		"纯描边透明",
		"跳过不覆盖",
		"不透明底框",
	}
	freeTextStyleToLabel := func(style string) string {
		switch style {
		case configs.FreeTextStyleOutline:
			return "纯描边透明"
		case configs.FreeTextStyleSkip:
			return "跳过不覆盖"
		case configs.FreeTextStyleOpaque:
			return "不透明底框"
		default:
			return "半透明衬底 + 描边"
		}
	}
	labelToFreeTextStyle := func(label string) string {
		switch label {
		case "纯描边透明":
			return configs.FreeTextStyleOutline
		case "跳过不覆盖":
			return configs.FreeTextStyleSkip
		case "不透明底框":
			return configs.FreeTextStyleOpaque
		default:
			return configs.FreeTextStyleTranslucentOutline
		}
	}
	freeTextStyleSelect := widget.NewSelect(freeTextStyleOptions, nil)
	showRawText := widget.NewCheck("字幕/窗口模式同时显示原文", nil)
	defaultTray := widget.NewCheck("启动时默认隐藏到系统托盘", nil)
	useBubbleDetector := widget.NewCheck("启用本地气泡检测器（ogkalu 43.8MB，Set-of-Mark 精准定框）", nil)

	detStatusLabel := widget.NewLabel("")
	detStatusLabel.Wrapping = fyne.TextWrapWord
	updateDetStatusLabel := func() {
		st := detector.GetStatus()
		switch {
		case !st.Supported:
			detStatusLabel.SetText("当前系统暂不支持本地 ONNX 检测（自动使用纯 VLM）")
		case st.Ready():
			detStatusLabel.SetText(fmt.Sprintf("已就绪：%s", st.Dir))
		default:
			missing := ""
			if !st.HasModel && !st.HasDLL {
				missing = "detector_int8.onnx 与 onnxruntime.dll"
			} else if !st.HasModel {
				missing = "detector_int8.onnx"
			} else {
				missing = "onnxruntime.dll"
			}
			detStatusLabel.SetText(fmt.Sprintf("未就绪（缺少 %s），未下载前自动回退纯 VLM", missing))
		}
	}

	var downloadDetBtn *widget.Button
	downloadDetBtn = widget.NewButton("下载 / 校验检测模型", func() {
		downloadDetBtn.Disable()
		detStatusLabel.SetText("准备下载...")
		go func() {
			defer fyne.Do(func() { downloadDetBtn.Enable() })
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			err := detector.EnsureAssetsDownloaded(ctx, func(msg string) {
				fyne.Do(func() { detStatusLabel.SetText(msg) })
			})
			fyne.Do(func() {
				if err != nil {
					detStatusLabel.SetText(fmt.Sprintf("下载失败: %v", err))
					dialog.ShowError(err, mw.Window)
					return
				}
				updateDetStatusLabel()
				mw.notifyStateChanged()
				dialog.ShowInformation("提示", "检测模型与 ONNX Runtime 已就绪，原位替换将自动启用精准定框！", mw.Window)
			})
		}()
	})

	syncFromConfig := func() {
		opacityEntry.SetText(fmt.Sprintf("%.2f", configs.Setting.AppSetting.OverlayOpacity))
		fontScaleEntry.SetText(fmt.Sprintf("%.2f", configs.Setting.AppSetting.FontScale))
		fontPathEntry.SetText(configs.Setting.AppSetting.FontPath)
		autoWatchMsEntry.SetText(strconv.Itoa(configs.Setting.AppSetting.AutoWatchMs))
		sourceLangCombo.SetSelected(langMap.DisplayName(configs.Setting.AppSetting.SourceLang))
		freeTextStyleSelect.SetSelected(freeTextStyleToLabel(configs.Setting.AppSetting.FreeTextStyle))
		showRawText.SetChecked(configs.Setting.AppSetting.ShowRawText)
		defaultTray.SetChecked(configs.Setting.AppSetting.DefaultTray)
		useBubbleDetector.SetChecked(configs.Setting.AppSetting.UseBubbleDetector)
		updateDetStatusLabel()

		hk := configs.Setting.HotKey
		translateEntry.SetText(hk.Translate)
		captureEntry.SetText(hk.Capture)
		tcEntry.SetText(hk.CaptureTranslate)
		overlayEntry.SetText(hk.ToggleOverlay)
		autoWatchEntry.SetText(hk.ToggleAutoWatch)
		ctcEntry.SetText(hk.CaptureToClipboard)
	}

	syncFromConfig()
	mw.addStateListener(syncFromConfig)

	form.AppendItem(widget.NewFormItem("源语言提示", sourceLangCombo))
	form.AppendItem(widget.NewFormItem("气泡检测器", useBubbleDetector))
	form.AppendItem(widget.NewFormItem("检测模型状态", container.NewBorder(nil, nil, nil, downloadDetBtn, detStatusLabel)))
	form.AppendItem(widget.NewFormItem("气泡外文字样式", freeTextStyleSelect))
	form.AppendItem(widget.NewFormItem("覆盖层不透明度 (0.5~1)", opacityEntry))
	form.AppendItem(widget.NewFormItem("字体缩放 (0.7~1.6)", fontScaleEntry))
	form.AppendItem(widget.NewFormItem("自定义字体路径", fontPathEntry))
	form.AppendItem(widget.NewFormItem("自动监测间隔 (ms)", autoWatchMsEntry))
	form.AppendItem(widget.NewFormItem("显示原文", showRawText))
	form.AppendItem(widget.NewFormItem("默认托盘", defaultTray))
	form.AppendItem(widget.NewFormItem("快捷键说明", remindLabel))
	form.AppendItem(widget.NewFormItem("翻译当前源热键", translateEntry))
	form.AppendItem(widget.NewFormItem("准星选窗/框选热键", captureEntry))
	form.AppendItem(widget.NewFormItem("自由捕捉翻译热键", tcEntry))
	form.AppendItem(widget.NewFormItem("隐藏/显示覆盖层热键", overlayEntry))
	form.AppendItem(widget.NewFormItem("开关自动监测热键", autoWatchEntry))
	form.AppendItem(widget.NewFormItem("捕捉复制剪贴板热键", ctcEntry))

	form.SubmitText = "保存显示与热键"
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
			{"翻译当前源热键", tText},
			{"准星选窗/框选热键", cText},
			{"自由捕捉翻译热键", tcText},
			{"隐藏/显示覆盖层热键", ovText},
			{"开关自动监测热键", awText},
			{"捕捉复制剪贴板热键", ctcText},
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

		configs.Setting.HotKey.Translate = tText
		configs.Setting.HotKey.Capture = cText
		configs.Setting.HotKey.CaptureTranslate = tcText
		configs.Setting.HotKey.ToggleOverlay = ovText
		configs.Setting.HotKey.ToggleAutoWatch = awText
		configs.Setting.HotKey.CaptureToClipboard = ctcText

		configs.Setting.AppSetting.OverlayOpacity = float32(opacity)
		configs.Setting.AppSetting.FontScale = float32(fontScale)
		configs.Setting.AppSetting.FontPath = strings.TrimSpace(fontPathEntry.Text)
		configs.Setting.AppSetting.AutoWatchMs = watchMs
		configs.Setting.AppSetting.SourceLang = srcLang
		configs.Setting.AppSetting.ShowRawText = showRawText.Checked
		configs.Setting.AppSetting.DefaultTray = defaultTray.Checked
		configs.Setting.AppSetting.UseBubbleDetector = useBubbleDetector.Checked
		configs.Setting.AppSetting.FreeTextStyle = labelToFreeTextStyle(freeTextStyleSelect.Selected)
		configs.WriteSettingToFile()

		UnregisterAllHotKey()
		RegisterAllHotKey()
		mw.notifyStateChanged()

		dialog.ShowInformation("保存成功", "高级设置已保存并生效", mw.Window)
	}

	form.CancelText = "重置"
	form.OnCancel = syncFromConfig

	return form
}
