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
	llmItem := widget.NewAccordionItem("模型与接口高级参数（协议、温度、上下文、提示词）", createAdvancedLLMForm())
	llmItem.Open = true
	appItem := widget.NewAccordionItem("显示、监测与全局热键", createAdvancedAppForm())
	appItem.Open = true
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

	statusLabel := newAutoSaveStatusLabel("下拉切换即保存；输入框点出或按回车自动保存（选模型已移至「基础设置」）")

	var (
		profileSelect     *widget.Select
		nameEntry         *blurEntry
		protocolSelect    *widget.Select
		baseURLEntry      *blurEntry
		apiKeyEntry       *blurEntry
		tempEntry         *blurEntry
		maxTokensEntry    *blurEntry
		timeoutEntry      *blurEntry
		contextTurnsEntry *blurEntry
		maxEdgeEntry      *blurEntry
		thinkingSelect    *widget.Select
		sysPromptEntry    *blurEntry
		syncing           bool
	)

	currentProfileModel := func(id string) string {
		for _, p := range configs.Setting.LLM.Profiles {
			if p.ID == id {
				return p.Model
			}
		}
		return ""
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
			Model:    currentProfileModel(selectedID),
		}
	}

	refreshProfileSelect := func(targetID string) {
		labels := profileLabelList(configs.Setting.LLM.Profiles)
		profileSelect.Options = labels
		idx := findProfileIndexByID(configs.Setting.LLM.Profiles, targetID)
		if idx >= 0 {
			profileSelect.SetSelected(labels[idx])
			selectedID = configs.Setting.LLM.Profiles[idx].ID
		}
		profileSelect.Refresh()
	}

	loadProfileFields := func(id string) {
		idx := findProfileIndexByID(configs.Setting.LLM.Profiles, id)
		if idx < 0 {
			return
		}
		p := configs.Setting.LLM.Profiles[idx]
		selectedID = p.ID
		nameEntry.setTextIfUnfocused(p.Name)
		protocolSelect.SetSelected(p.Protocol)
		baseURLEntry.setTextIfUnfocused(p.BaseURL)
		apiKeyEntry.setTextIfUnfocused(p.APIKey)
	}

	loadGlobalFields := func() {
		tempEntry.setTextIfUnfocused(fmt.Sprintf("%.2f", configs.Setting.LLM.Temperature))
		maxTokensEntry.setTextIfUnfocused(strconv.Itoa(configs.Setting.LLM.MaxTokens))
		timeoutEntry.setTextIfUnfocused(strconv.Itoa(configs.Setting.LLM.MaxResponseTime))
		contextTurnsEntry.setTextIfUnfocused(strconv.Itoa(configs.Setting.LLM.ContextTurns))
		maxEdgeEntry.setTextIfUnfocused(strconv.Itoa(configs.Setting.LLM.MaxImageEdge))
		thinkingSelect.SetSelected(thinkingModeToLabel(configs.Setting.LLM.ThinkingMode))
		sysPromptEntry.setTextIfUnfocused(configs.Setting.LLM.SystemPrompt)
	}

	saveProfile := func(detail string) {
		if syncing {
			return
		}
		draft := buildDraftProfile()
		if draft.BaseURL == "" {
			statusLabel.SetText("⚠ Base URL 不能为空，未保存该项修改")
			return
		}
		configs.UpsertProfile(draft)
		configs.Setting.LLM.ActiveProfileID = draft.ID
		configs.WriteSettingToFile()
		if detail == "" {
			detail = draft.Name
		}
		statusLabel.SetText(formatAutoSavedText(detail))
		mw.notifyConfigChanged()
	}

	nameEntry = newBlurEntry(func(_ string) {
		saveProfile("配置名称已更新")
	})

	protocolSelect = widget.NewSelect([]string{configs.ProtocolOpenAI, configs.ProtocolAnthropic}, func(label string) {
		if syncing {
			return
		}
		saveProfile("协议已切换为 " + label)
	})

	baseURLEntry = newBlurEntry(func(_ string) {
		saveProfile("Base URL 已更新")
	})
	baseURLEntry.SetPlaceHolder("例如 http://127.0.0.1:8080/v1 或 https://api.deepseek.com")

	apiKeyEntry = newPasswordBlurEntry(func(_ string) {
		saveProfile("API Key 已更新")
	})
	apiKeyEntry.SetPlaceHolder("本地 Strata 可留空；官方/百炼填对应 API Key")

	tempEntry = newBlurEntry(func(raw string) {
		if syncing {
			return
		}
		temp, err := strconv.ParseFloat(strings.TrimSpace(raw), 32)
		if err != nil || temp < 0 || temp > 2 {
			statusLabel.SetText("⚠ 温度必须在 0 ~ 2 之间，未保存")
			return
		}
		configs.Setting.LLM.Temperature = float32(temp)
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText(fmt.Sprintf("温度 %.2f", temp)))
		mw.notifyConfigChanged()
	})

	maxTokensEntry = newBlurEntry(func(raw string) {
		if syncing {
			return
		}
		maxTokens, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || maxTokens <= 0 {
			statusLabel.SetText("⚠ Max Tokens 必须为正整数，未保存")
			return
		}
		configs.Setting.LLM.MaxTokens = maxTokens
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText(fmt.Sprintf("Max Tokens %d", maxTokens)))
		mw.notifyConfigChanged()
	})

	timeoutEntry = newBlurEntry(func(raw string) {
		if syncing {
			return
		}
		timeoutSec, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || timeoutSec <= 0 {
			statusLabel.SetText("⚠ 超时时间必须为正整数（秒），未保存")
			return
		}
		configs.Setting.LLM.MaxResponseTime = timeoutSec
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText(fmt.Sprintf("超时 %ds", timeoutSec)))
		mw.notifyConfigChanged()
	})

	contextTurnsEntry = newBlurEntry(func(raw string) {
		if syncing {
			return
		}
		ctxTurns, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || ctxTurns < 0 || ctxTurns > 10 {
			statusLabel.SetText("⚠ 上下文轮数必须在 0 ~ 10 之间，未保存")
			return
		}
		configs.Setting.LLM.ContextTurns = ctxTurns
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText(fmt.Sprintf("上下文 %d 轮", ctxTurns)))
		mw.notifyConfigChanged()
	})

	maxEdgeEntry = newBlurEntry(func(raw string) {
		if syncing {
			return
		}
		maxEdge, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || maxEdge < 512 {
			statusLabel.SetText("⚠ 图片最大边长必须 ≥ 512，未保存")
			return
		}
		configs.Setting.LLM.MaxImageEdge = maxEdge
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText(fmt.Sprintf("图片最大边长 %d", maxEdge)))
		mw.notifyConfigChanged()
	})

	thinkingSelect = widget.NewSelect(thinkingModeOptions, func(label string) {
		if syncing {
			return
		}
		configs.Setting.LLM.ThinkingMode = labelToThinkingMode(label)
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("思考模式 " + label))
		mw.notifyConfigChanged()
	})

	sysPromptEntry = newMultiLineBlurEntry(func(raw string) {
		if syncing {
			return
		}
		configs.Setting.LLM.SystemPrompt = strings.TrimSpace(raw)
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("补充提示词已更新"))
		mw.notifyConfigChanged()
	})
	sysPromptEntry.SetMinRowsVisible(3)
	sysPromptEntry.SetPlaceHolder("可选：填写角色译名表、语气偏好等补充提示词（留空使用内置提示词）")

	profileSelect = widget.NewSelect(profileLabelList(profiles), func(selectedLabel string) {
		if syncing {
			return
		}
		for _, p := range configs.Setting.LLM.Profiles {
			if fmt.Sprintf("%s (%s)", p.Name, p.ID) == selectedLabel {
				syncing = true
				loadProfileFields(p.ID)
				syncing = false
				configs.Setting.LLM.ActiveProfileID = p.ID
				configs.WriteSettingToFile()
				statusLabel.SetText(formatAutoSavedText("已启用 " + p.Name))
				mw.notifyConfigChanged()
				return
			}
		}
	})

	syncFromConfig := func() {
		syncing = true
		defer func() { syncing = false }()
		refreshProfileSelect(configs.Setting.LLM.ActiveProfileID)
		loadProfileFields(configs.Setting.LLM.ActiveProfileID)
		loadGlobalFields()
	}

	syncFromConfig()
	mw.addConfigListener(syncFromConfig)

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
		configs.WriteSettingToFile()
		syncing = true
		refreshProfileSelect(newID)
		loadProfileFields(newID)
		syncing = false
		statusLabel.SetText(formatAutoSavedText("已新增并启用自定义接口"))
		mw.notifyConfigChanged()
	})

	deleteBtn := widget.NewButton("删除当前配置", func() {
		if !configs.DeleteProfile(selectedID) {
			dialog.ShowError(errors.New("至少保留一条接口配置"), mw.Window)
			return
		}
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("已删除配置"))
		mw.notifyConfigChanged()
	})

	var testBtn *widget.Button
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

	form.AppendItem(widget.NewFormItem("自动保存", statusLabel))
	form.AppendItem(widget.NewFormItem("选择接口", profileSelect))
	form.AppendItem(widget.NewFormItem("配置管理", container.NewGridWithColumns(2, addBtn, deleteBtn)))
	form.AppendItem(widget.NewFormItem("配置名称", nameEntry))
	form.AppendItem(widget.NewFormItem("协议类型", protocolSelect))
	form.AppendItem(widget.NewFormItem("Base URL", baseURLEntry))
	form.AppendItem(widget.NewFormItem("API Key", apiKeyEntry))
	form.AppendItem(widget.NewFormItem("连通测试", testBtn))
	form.AppendItem(widget.NewFormItem("说明", hintLabel))
	form.AppendItem(widget.NewFormItem("温度 (0~2)", tempEntry))
	form.AppendItem(widget.NewFormItem("Max Tokens", maxTokensEntry))
	form.AppendItem(widget.NewFormItem("超时 (秒)", timeoutEntry))
	form.AppendItem(widget.NewFormItem("上下文轮数", contextTurnsEntry))
	form.AppendItem(widget.NewFormItem("图片最大边长", maxEdgeEntry))
	form.AppendItem(widget.NewFormItem("思考模式", thinkingSelect))
	form.AppendItem(widget.NewFormItem("补充提示词", sysPromptEntry))

	return form
}

type hotKeyFieldMeta struct {
	id    string
	label string
	get   func(*configs.HotKey) string
	set   func(*configs.HotKey, string)
}

var hotKeyFieldsMeta = []hotKeyFieldMeta{
	{TranslateHotKey, "翻译当前源热键", func(h *configs.HotKey) string { return h.Translate }, func(h *configs.HotKey, v string) { h.Translate = v }},
	{CaptureHotKey, "准星选窗/框选热键", func(h *configs.HotKey) string { return h.Capture }, func(h *configs.HotKey, v string) { h.Capture = v }},
	{CaptureTranslateHotKey, "自由捕捉翻译热键", func(h *configs.HotKey) string { return h.CaptureTranslate }, func(h *configs.HotKey, v string) { h.CaptureTranslate = v }},
	{ToggleOverlayHotKey, "隐藏/显示覆盖层热键", func(h *configs.HotKey) string { return h.ToggleOverlay }, func(h *configs.HotKey, v string) { h.ToggleOverlay = v }},
	{ToggleAutoWatchHotKey, "开关自动监测热键", func(h *configs.HotKey) string { return h.ToggleAutoWatch }, func(h *configs.HotKey, v string) { h.ToggleAutoWatch = v }},
	{CaptureImgToClipboardHotKey, "捕捉复制剪贴板热键", func(h *configs.HotKey) string { return h.CaptureToClipboard }, func(h *configs.HotKey, v string) { h.CaptureToClipboard = v }},
}

func validateHotKeyChange(fieldID, rawText string, current configs.HotKey) (canonical string, err error) {
	var field hotKeyFieldMeta
	found := false
	for _, f := range hotKeyFieldsMeta {
		if f.id == fieldID {
			field = f
			found = true
			break
		}
	}
	if !found {
		return "", fmt.Errorf("未知热键项：%s", fieldID)
	}
	mods, key, canon, err := parseHotKeyDetailed(rawText)
	if err != nil {
		return "", fmt.Errorf("%s格式错误：%v", field.label, err)
	}
	targetFP := hotkeyFingerprint(mods, key)
	for _, other := range hotKeyFieldsMeta {
		if other.id == fieldID {
			continue
		}
		oMods, oKey, oErr := ParseHotKey(other.get(&current))
		if oErr != nil {
			continue
		}
		if hotkeyFingerprint(oMods, oKey) == targetFP {
			return "", fmt.Errorf("%s（%s）与「%s」冲突", field.label, canon, other.label)
		}
	}
	return canon, nil
}

func formatHotKeyStatusSummary(prefix string, errs map[string]error) string {
	if len(errs) == 0 {
		if prefix != "" {
			return formatAutoSavedText(prefix + "（已生效）")
		}
		return "✓ 全部全局热键已注册生效"
	}
	parts := make([]string, 0, len(errs))
	for _, f := range hotKeyFieldsMeta {
		if err, ok := errs[f.id]; ok && err != nil {
			parts = append(parts, fmt.Sprintf("%s（%s）：%v", f.label, f.get(&configs.Setting.HotKey), err))
		}
	}
	return "⚠ 部分热键注册失败（可能被其他程序占用）：" + strings.Join(parts, "；")
}

func createAdvancedAppForm() *widget.Form {
	form := &widget.Form{}

	statusLabel := newAutoSaveStatusLabel("勾选/下拉即保存；输入框点出或按回车自动保存")
	hotkeyStatusLabel := newAutoSaveStatusLabel("")
	remindLabel := widget.NewLabel("支持 Ctrl、Shift、Alt、Win + A-Z / 0-9 / F1-F20 / Space / Tab / Enter / Delete / 方向键，或单独 F1-F20；编辑热键期间暂不触发全局热键，点出或按回车自动保存并重注册。")
	remindLabel.Wrapping = fyne.TextWrapWord

	var (
		syncing             bool
		opacityEntry        *blurEntry
		fontScaleEntry      *blurEntry
		fontPathEntry       *blurEntry
		autoWatchMsEntry    *blurEntry
		sourceLangCombo     *widget.Select
		freeTextStyleSelect *widget.Select
		showRawText         *widget.Check
		defaultTray         *widget.Check
		useBubbleDetector   *widget.Check
		hotKeyEntries       = make(map[string]*blurEntry, len(hotKeyFieldsMeta))
	)

	updateHotKeyStatus := func(prefix string, errs map[string]error) {
		hotkeyStatusLabel.SetText(formatHotKeyStatusSummary(prefix, errs))
	}

	makeHotKeyEntry := func(meta hotKeyFieldMeta) *blurEntry {
		var entry *blurEntry
		holdingEdit := false
		entry = newBlurEntry(func(raw string) {
			if holdingEdit {
				holdingEdit = false
				if mw.hotkeyEditingCount.Add(-1) < 0 {
					mw.hotkeyEditingCount.Store(0)
				}
			}
			if syncing {
				return
			}
			canon, err := validateHotKeyChange(meta.id, raw, configs.Setting.HotKey)
			if err != nil {
				msg := "⚠ " + err.Error()
				hotkeyStatusLabel.SetText(msg)
				statusLabel.SetText(msg)
				return
			}
			prev := meta.get(&configs.Setting.HotKey)
			curErrs := GetHotKeyErrors()
			if canon == prev && curErrs[meta.id] == nil {
				entry.setTextIfUnfocused(canon)
				return
			}
			meta.set(&configs.Setting.HotKey, canon)
			configs.WriteSettingToFile()
			entry.setTextIfUnfocused(canon)
			errs := ReloadAllHotKeys()
			prefix := fmt.Sprintf("%s 已改为 %s", meta.label, canon)
			updateHotKeyStatus(prefix, errs)
			if errs[meta.id] != nil {
				statusLabel.SetText(fmt.Sprintf("⚠ %s 已保存为 %s，但注册失败（可能被其他程序占用）", meta.label, canon))
			} else {
				statusLabel.SetText(formatAutoSavedText(prefix))
			}
			mw.notifyConfigChanged()
		})
		entry.onFocus = func() {
			if !holdingEdit {
				holdingEdit = true
				mw.hotkeyEditingCount.Add(1)
			}
		}
		// 按回车提交时仍保持聚焦，因此通过独立 OnSubmitted 立即保存而不误减 hotkeyEditingCount。
		entry.OnSubmitted = func(raw string) {
			if syncing {
				return
			}
			canon, err := validateHotKeyChange(meta.id, raw, configs.Setting.HotKey)
			if err != nil {
				msg := "⚠ " + err.Error()
				hotkeyStatusLabel.SetText(msg)
				statusLabel.SetText(msg)
				return
			}
			meta.set(&configs.Setting.HotKey, canon)
			configs.WriteSettingToFile()
			if entry.Text != canon {
				entry.SetText(canon)
			}
			errs := ReloadAllHotKeys()
			prefix := fmt.Sprintf("%s 已改为 %s", meta.label, canon)
			updateHotKeyStatus(prefix, errs)
			if errs[meta.id] != nil {
				statusLabel.SetText(fmt.Sprintf("⚠ %s 已保存为 %s，但注册失败（可能被其他程序占用）", meta.label, canon))
			} else {
				statusLabel.SetText(formatAutoSavedText(prefix))
			}
			mw.notifyConfigChanged()
		}
		return entry
	}

	for _, meta := range hotKeyFieldsMeta {
		hotKeyEntries[meta.id] = makeHotKeyEntry(meta)
	}

	opacityEntry = newBlurEntry(func(raw string) {
		if syncing {
			return
		}
		opacity, err := strconv.ParseFloat(strings.TrimSpace(raw), 32)
		if err != nil || opacity < 0.5 || opacity > 1.0 {
			statusLabel.SetText("⚠ 覆盖层不透明度必须在 0.5 ~ 1.0 之间，未保存")
			return
		}
		configs.Setting.AppSetting.OverlayOpacity = float32(opacity)
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText(fmt.Sprintf("不透明度 %.2f", opacity)))
		mw.notifyConfigChanged()
	})

	fontScaleEntry = newBlurEntry(func(raw string) {
		if syncing {
			return
		}
		fontScale, err := strconv.ParseFloat(strings.TrimSpace(raw), 32)
		if err != nil || fontScale < 0.7 || fontScale > 1.6 {
			statusLabel.SetText("⚠ 字体缩放必须在 0.7 ~ 1.6 之间，未保存")
			return
		}
		configs.Setting.AppSetting.FontScale = float32(fontScale)
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText(fmt.Sprintf("字体缩放 %.2f", fontScale)))
		mw.notifyConfigChanged()
	})

	fontPathEntry = newBlurEntry(func(raw string) {
		if syncing {
			return
		}
		configs.Setting.AppSetting.FontPath = strings.TrimSpace(raw)
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("字体路径已更新"))
		mw.notifyConfigChanged()
	})
	fontPathEntry.SetPlaceHolder("留空自动选用系统微软雅黑/黑体/Noto CJK")

	autoWatchMsEntry = newBlurEntry(func(raw string) {
		if syncing {
			return
		}
		watchMs, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || watchMs < 250 {
			statusLabel.SetText("⚠ 自动监测间隔必须为 ≥ 250 的整数（毫秒），未保存")
			return
		}
		configs.Setting.AppSetting.AutoWatchMs = watchMs
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText(fmt.Sprintf("监测间隔 %dms", watchMs)))
		mw.notifyConfigChanged()
	})

	sourceLangCombo = widget.NewSelect(langMap.SourceLangOrder, func(label string) {
		if syncing {
			return
		}
		srcLang, ok := langMap.LangUnMap[label]
		if !ok {
			statusLabel.SetText(fmt.Sprintf("⚠ 无效的源语言：%s", label))
			return
		}
		configs.Setting.AppSetting.SourceLang = srcLang
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("源语言 " + label))
		mw.notifyConfigChanged()
	})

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
	freeTextStyleSelect = widget.NewSelect(freeTextStyleOptions, func(label string) {
		if syncing {
			return
		}
		configs.Setting.AppSetting.FreeTextStyle = labelToFreeTextStyle(label)
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("气泡外文字样式 " + label))
		mw.notifyConfigChanged()
	})

	showRawText = widget.NewCheck("字幕/窗口模式同时显示原文", func(checked bool) {
		if syncing {
			return
		}
		configs.Setting.AppSetting.ShowRawText = checked
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("已更新显示原文选项"))
		mw.notifyConfigChanged()
	})

	defaultTray = widget.NewCheck("启动时默认隐藏到系统托盘", func(checked bool) {
		if syncing {
			return
		}
		configs.Setting.AppSetting.DefaultTray = checked
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("已更新默认托盘选项"))
		mw.notifyConfigChanged()
	})

	useBubbleDetector = widget.NewCheck("启用本地气泡检测器（ogkalu 43.8MB，Set-of-Mark 精准定框）", func(checked bool) {
		if syncing {
			return
		}
		configs.Setting.AppSetting.UseBubbleDetector = checked
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("已更新气泡检测器开关"))
		mw.notifyConfigChanged()
	})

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
		syncing = true
		defer func() { syncing = false }()

		opacityEntry.setTextIfUnfocused(fmt.Sprintf("%.2f", configs.Setting.AppSetting.OverlayOpacity))
		fontScaleEntry.setTextIfUnfocused(fmt.Sprintf("%.2f", configs.Setting.AppSetting.FontScale))
		fontPathEntry.setTextIfUnfocused(configs.Setting.AppSetting.FontPath)
		autoWatchMsEntry.setTextIfUnfocused(strconv.Itoa(configs.Setting.AppSetting.AutoWatchMs))
		sourceLangCombo.SetSelected(langMap.DisplayName(configs.Setting.AppSetting.SourceLang))
		freeTextStyleSelect.SetSelected(freeTextStyleToLabel(configs.Setting.AppSetting.FreeTextStyle))
		showRawText.SetChecked(configs.Setting.AppSetting.ShowRawText)
		defaultTray.SetChecked(configs.Setting.AppSetting.DefaultTray)
		useBubbleDetector.SetChecked(configs.Setting.AppSetting.UseBubbleDetector)
		updateDetStatusLabel()

		hk := configs.Setting.HotKey
		for _, meta := range hotKeyFieldsMeta {
			hotKeyEntries[meta.id].setTextIfUnfocused(meta.get(&hk))
		}
		updateHotKeyStatus("", GetHotKeyErrors())
	}

	syncFromConfig()
	mw.addConfigListener(syncFromConfig)

	form.AppendItem(widget.NewFormItem("自动保存", statusLabel))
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
	form.AppendItem(widget.NewFormItem("热键状态", hotkeyStatusLabel))
	for _, meta := range hotKeyFieldsMeta {
		form.AppendItem(widget.NewFormItem(meta.label, hotKeyEntries[meta.id]))
	}

	return form
}
