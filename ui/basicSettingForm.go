package ui

import (
	"context"
	"errors"
	"fmt"
	"llmTranslator/configs"
	"llmTranslator/langMap"
	"llmTranslator/pkg/llm"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

func profileLabelList(profiles []configs.LLMProfile) []string {
	labels := make([]string, len(profiles))
	for i, p := range profiles {
		labels[i] = fmt.Sprintf("%s (%s)", p.Name, p.ID)
	}
	return labels
}

func findProfileIndexByID(profiles []configs.LLMProfile, id string) int {
	for i, p := range profiles {
		if p.ID == id {
			return i
		}
	}
	if len(profiles) > 0 {
		return 0
	}
	return -1
}

func isBuiltinDefaultModel(model string) bool {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "", "strata", "deepseek-flash", "qwen3-vl-plus", "claude-sonnet-4-5", "gpt-4o-mini":
		return true
	default:
		return false
	}
}

// inferProtocolAndModel 根据用户填写的 Base URL 自动推断协议与默认模型，
// 让基础设置仅需填写 URL 和 API Key 即可开箱即用；自定义模型名不会被覆盖。
func inferProtocolAndModel(baseURL, currentProto, currentModel string) (proto, model string) {
	lower := strings.ToLower(strings.TrimSpace(baseURL))
	proto = currentProto
	model = strings.TrimSpace(currentModel)

	switch {
	case strings.Contains(lower, "deepseek.com/anthropic"):
		proto = configs.ProtocolAnthropic
		if isBuiltinDefaultModel(model) {
			model = "deepseek-flash"
		}
	case strings.Contains(lower, "deepseek.com"):
		proto = configs.ProtocolOpenAI
		if isBuiltinDefaultModel(model) {
			model = "deepseek-flash"
		}
	case strings.Contains(lower, "dashscope") && strings.Contains(lower, "anthropic"):
		proto = configs.ProtocolAnthropic
		if isBuiltinDefaultModel(model) {
			model = "qwen3-vl-plus"
		}
	case strings.Contains(lower, "dashscope"):
		proto = configs.ProtocolOpenAI
		if isBuiltinDefaultModel(model) {
			model = "qwen3-vl-plus"
		}
	case strings.Contains(lower, "anthropic"):
		proto = configs.ProtocolAnthropic
		if isBuiltinDefaultModel(model) {
			model = "claude-sonnet-4-5"
		}
	case strings.Contains(lower, "127.0.0.1") || strings.Contains(lower, "localhost"):
		if proto != configs.ProtocolAnthropic {
			proto = configs.ProtocolOpenAI
		}
		if isBuiltinDefaultModel(model) {
			model = "strata"
		}
	default:
		if proto != configs.ProtocolAnthropic {
			proto = configs.ProtocolOpenAI
		}
	}
	return proto, model
}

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

var thinkingModeOptions = []string{
	"关闭思考（最快，推荐）",
	"开启 · 低强度",
	"开启 · 中强度",
	"开启 · 高强度",
	"跟随模型默认",
}

func thinkingModeToLabel(mode string) string {
	switch mode {
	case configs.ThinkingModeLow:
		return "开启 · 低强度"
	case configs.ThinkingModeMedium:
		return "开启 · 中强度"
	case configs.ThinkingModeHigh:
		return "开启 · 高强度"
	case configs.ThinkingModeDefault:
		return "跟随模型默认"
	default:
		return "关闭思考（最快，推荐）"
	}
}

func labelToThinkingMode(label string) string {
	switch label {
	case "开启 · 低强度":
		return configs.ThinkingModeLow
	case "开启 · 中强度":
		return configs.ThinkingModeMedium
	case "开启 · 高强度":
		return configs.ThinkingModeHigh
	case "跟随模型默认":
		return configs.ThinkingModeDefault
	default:
		return configs.ThinkingModeOff
	}
}

func createBasicSettingForm() *widget.Form {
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

	statusLabel := newAutoSaveStatusLabel("下拉/选项切换即保存；输入框点出或按回车自动保存")

	var (
		profileSelect         *widget.Select
		fetchedModelSelect    *widget.Select
		baseURLEntry          *blurEntry
		apiKeyEntry           *blurEntry
		modelEntry            *blurEntry
		targetLangCombo       *widget.Select
		modeSelect            *widget.Select
		thinkingSelect        *widget.Select
		autoSummary           = widget.NewLabel("")
		syncing               bool
		updatingFetchedSelect bool
		currentProto          = configs.ProtocolOpenAI
		currentName           = ""
	)
	autoSummary.Wrapping = fyne.TextWrapWord

	updateSummary := func() {
		proto, model := inferProtocolAndModel(baseURLEntry.Text, currentProto, modelEntry.Text)
		if model == "" {
			model = "（未指定，可手动填写或点击「拉取模型列表」）"
		}
		autoSummary.SetText(fmt.Sprintf("自动适配：%s 协议 · 模型 %s（温度、上下文、提示词与热键请前往「高级设置」）", strings.ToUpper(proto), model))
	}

	buildDraft := func() configs.LLMProfile {
		proto, model := inferProtocolAndModel(baseURLEntry.Text, currentProto, modelEntry.Text)
		name := strings.TrimSpace(currentName)
		if name == "" {
			name = selectedID
		}
		return configs.LLMProfile{
			ID:       selectedID,
			Name:     name,
			Protocol: proto,
			BaseURL:  strings.TrimSpace(baseURLEntry.Text),
			APIKey:   strings.TrimSpace(apiKeyEntry.Text),
			Model:    strings.TrimSpace(model),
		}
	}

	saveActiveProfile := func(detail string, inferFromURL bool) {
		if syncing {
			return
		}
		baseURL := strings.TrimSpace(baseURLEntry.Text)
		if baseURL == "" {
			statusLabel.SetText("⚠ Base URL 不能为空，未保存该项修改")
			return
		}
		proto := currentProto
		model := strings.TrimSpace(modelEntry.Text)
		if inferFromURL {
			proto, model = inferProtocolAndModel(baseURL, currentProto, model)
			currentProto = proto
			if model != strings.TrimSpace(modelEntry.Text) {
				modelEntry.setTextIfUnfocused(model)
			}
		} else {
			inferredProto, _ := inferProtocolAndModel(baseURL, currentProto, model)
			proto = inferredProto
			currentProto = proto
		}
		name := strings.TrimSpace(currentName)
		if name == "" {
			name = selectedID
		}
		draft := configs.LLMProfile{
			ID:       selectedID,
			Name:     name,
			Protocol: proto,
			BaseURL:  baseURL,
			APIKey:   strings.TrimSpace(apiKeyEntry.Text),
			Model:    model,
		}
		configs.UpsertProfile(draft)
		configs.Setting.LLM.ActiveProfileID = draft.ID
		configs.WriteSettingToFile()
		updateSummary()
		if draft.Model == "" {
			statusLabel.SetText("⚠ 已保存地址与密钥，但模型名称为空（请填写或点击「拉取模型列表」）")
		} else {
			if detail == "" {
				detail = fmt.Sprintf("%s / %s", draft.Name, draft.Model)
			}
			statusLabel.SetText(formatAutoSavedText(detail))
		}
		mw.notifyConfigChanged()
	}

	baseURLEntry = newBlurEntry(func(_ string) {
		saveActiveProfile("", true)
	})
	baseURLEntry.SetPlaceHolder("例如 http://127.0.0.1:8080/v1 或 https://api.deepseek.com")
	baseURLEntry.OnChanged = func(_ string) {
		updateSummary()
	}

	apiKeyEntry = newPasswordBlurEntry(func(_ string) {
		saveActiveProfile("API Key 已更新", false)
	})
	apiKeyEntry.SetPlaceHolder("本地 Strata 可留空；云端接口填写 API Key")

	modelEntry = newBlurEntry(func(_ string) {
		saveActiveProfile("", false)
	})
	modelEntry.SetPlaceHolder("例如 strata / deepseek-flash / qwen3-vl-plus")
	modelEntry.OnChanged = func(_ string) {
		updateSummary()
	}

	fetchedModelSelect = widget.NewSelect(nil, func(s string) {
		if syncing || updatingFetchedSelect || strings.TrimSpace(s) == "" {
			return
		}
		modelEntry.SetText(strings.TrimSpace(s))
		saveActiveProfile("已选择模型 "+strings.TrimSpace(s), false)
	})
	fetchedModelSelect.PlaceHolder = "拉取后可从此处选择"

	targetLangCombo = widget.NewSelect(langMap.TargetLangOrder, func(label string) {
		if syncing {
			return
		}
		dstLang, ok := langMap.LangUnMap[label]
		if !ok {
			statusLabel.SetText(fmt.Sprintf("⚠ 无效的目标语言：%s", label))
			return
		}
		configs.Setting.AppSetting.TargetLang = dstLang
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("目标语言 " + label))
		mw.notifyConfigChanged()
	})

	modeSelect = widget.NewSelect(displayModeOptions, func(label string) {
		if syncing {
			return
		}
		configs.Setting.AppSetting.DisplayMode = displayModeToCode(label)
		configs.WriteSettingToFile()
		statusLabel.SetText(formatAutoSavedText("显示模式 " + label))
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

	loadProfile := func(id string) {
		idx := findProfileIndexByID(configs.Setting.LLM.Profiles, id)
		if idx < 0 {
			return
		}
		p := configs.Setting.LLM.Profiles[idx]
		selectedID = p.ID
		currentName = p.Name
		currentProto = p.Protocol
		baseURLEntry.setTextIfUnfocused(p.BaseURL)
		apiKeyEntry.setTextIfUnfocused(p.APIKey)
		modelEntry.setTextIfUnfocused(p.Model)
		updateSummary()
	}

	syncFromConfig := func() {
		syncing = true
		defer func() { syncing = false }()

		labels := profileLabelList(configs.Setting.LLM.Profiles)
		profileSelect.Options = labels
		idx := findProfileIndexByID(configs.Setting.LLM.Profiles, configs.Setting.LLM.ActiveProfileID)
		if idx >= 0 {
			profileSelect.SetSelected(labels[idx])
			selectedID = configs.Setting.LLM.Profiles[idx].ID
		}
		profileSelect.Refresh()

		loadProfile(selectedID)
		targetLangCombo.SetSelected(langMap.DisplayName(configs.Setting.AppSetting.TargetLang))
		modeSelect.SetSelected(displayModeLabel(configs.Setting.AppSetting.DisplayMode))
		thinkingSelect.SetSelected(thinkingModeToLabel(configs.Setting.LLM.ThinkingMode))
	}

	profileSelect = widget.NewSelect(profileLabelList(profiles), func(selectedLabel string) {
		if syncing {
			return
		}
		for _, p := range configs.Setting.LLM.Profiles {
			if fmt.Sprintf("%s (%s)", p.Name, p.ID) == selectedLabel {
				syncing = true
				updatingFetchedSelect = true
				fetchedModelSelect.Options = nil
				fetchedModelSelect.ClearSelected()
				fetchedModelSelect.Refresh()
				updatingFetchedSelect = false
				loadProfile(p.ID)
				syncing = false

				configs.Setting.LLM.ActiveProfileID = p.ID
				configs.WriteSettingToFile()
				statusLabel.SetText(formatAutoSavedText("已启用 " + p.Name))
				mw.notifyConfigChanged()
				return
			}
		}
	})

	var fetchBtn, testBtn *widget.Button
	fetchBtn = widget.NewButton("拉取模型列表", func() {
		draft := buildDraft()
		if draft.BaseURL == "" {
			dialog.ShowError(errors.New("请先填写 Base URL"), mw.Window)
			return
		}
		fetchBtn.Disable()
		statusLabel.SetText("正在拉取模型列表...")
		go func() {
			defer fyne.Do(func() { fetchBtn.Enable() })
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			models, err := llm.ListProfileModels(ctx, draft)
			fyne.Do(func() {
				if err != nil {
					statusLabel.SetText(fmt.Sprintf("⚠ 拉取模型列表失败：%v", trimErr(err)))
					dialog.ShowError(err, mw.Window)
					return
				}
				if len(models) == 0 {
					statusLabel.SetText("⚠ 接口未返回可用模型")
					return
				}
				updatingFetchedSelect = true
				fetchedModelSelect.Options = models
				fetchedModelSelect.ClearSelected()
				fetchedModelSelect.Refresh()
				updatingFetchedSelect = false
				statusLabel.SetText(fmt.Sprintf("已拉取 %d 个模型，请从「可选模型」下拉框选择", len(models)))
			})
		}()
	})

	testBtn = widget.NewButton("测试连接", func() {
		draft := buildDraft()
		if draft.BaseURL == "" {
			dialog.ShowError(errors.New("请先填写 Base URL"), mw.Window)
			return
		}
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
				dialog.ShowInformation("连接成功", fmt.Sprintf("%s 可正常使用", draft.Name), mw.Window)
			})
		}()
	})

	syncFromConfig()
	mw.addConfigListener(syncFromConfig)

	form.AppendItem(widget.NewFormItem("自动保存", statusLabel))
	form.AppendItem(widget.NewFormItem("快速预设", profileSelect))
	form.AppendItem(widget.NewFormItem("Base URL", baseURLEntry))
	form.AppendItem(widget.NewFormItem("API Key", apiKeyEntry))
	form.AppendItem(widget.NewFormItem("模型名称", modelEntry))
	form.AppendItem(widget.NewFormItem("可选模型", container.NewBorder(nil, nil, nil, fetchBtn, fetchedModelSelect)))
	form.AppendItem(widget.NewFormItem("目标语言", targetLangCombo))
	form.AppendItem(widget.NewFormItem("显示模式", modeSelect))
	form.AppendItem(widget.NewFormItem("思考模式", thinkingSelect))
	form.AppendItem(widget.NewFormItem("连接检查", container.NewHBox(testBtn)))
	form.AppendItem(widget.NewFormItem("当前策略", autoSummary))

	return form
}
