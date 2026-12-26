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

	baseURLEntry := widget.NewEntry()
	baseURLEntry.SetPlaceHolder("例如 http://127.0.0.1:8080/v1 或 https://api.deepseek.com")

	apiKeyEntry := widget.NewPasswordEntry()
	apiKeyEntry.SetPlaceHolder("本地 Strata 可留空；云端接口填写 API Key")

	targetLangCombo := widget.NewSelect(langMap.TargetLangOrder, nil)
	modeSelect := widget.NewSelect(displayModeOptions, nil)
	thinkingSelect := widget.NewSelect(thinkingModeOptions, nil)

	autoSummary := widget.NewLabel("")
	autoSummary.Wrapping = fyne.TextWrapWord

	var (
		profileSelect  *widget.Select
		updatingSelect bool
		currentProto   = configs.ProtocolOpenAI
		currentModel   = ""
		currentName    = ""
	)

	updateSummary := func() {
		proto, model := inferProtocolAndModel(baseURLEntry.Text, currentProto, currentModel)
		if model == "" {
			model = "（未指定，可在高级设置填写）"
		}
		autoSummary.SetText(fmt.Sprintf("自动适配：%s 协议 · 模型 %s（如需调整模型、温度、提示词或热键，请前往「高级设置」）", strings.ToUpper(proto), model))
	}

	loadProfile := func(id string) {
		idx := findProfileIndexByID(configs.Setting.LLM.Profiles, id)
		if idx < 0 {
			return
		}
		p := configs.Setting.LLM.Profiles[idx]
		selectedID = p.ID
		currentName = p.Name
		currentProto = p.Protocol
		currentModel = p.Model
		baseURLEntry.SetText(p.BaseURL)
		apiKeyEntry.SetText(p.APIKey)
		updateSummary()
	}

	syncFromConfig := func() {
		updatingSelect = true
		labels := profileLabelList(configs.Setting.LLM.Profiles)
		profileSelect.Options = labels
		idx := findProfileIndexByID(configs.Setting.LLM.Profiles, configs.Setting.LLM.ActiveProfileID)
		if idx >= 0 {
			profileSelect.SetSelected(labels[idx])
			selectedID = configs.Setting.LLM.Profiles[idx].ID
		}
		profileSelect.Refresh()
		updatingSelect = false

		loadProfile(selectedID)
		targetLangCombo.SetSelected(langMap.DisplayName(configs.Setting.AppSetting.TargetLang))
		modeSelect.SetSelected(displayModeLabel(configs.Setting.AppSetting.DisplayMode))
		thinkingSelect.SetSelected(thinkingModeToLabel(configs.Setting.LLM.ThinkingMode))
	}

	profileSelect = widget.NewSelect(profileLabelList(profiles), func(selectedLabel string) {
		if updatingSelect {
			return
		}
		for _, p := range configs.Setting.LLM.Profiles {
			if fmt.Sprintf("%s (%s)", p.Name, p.ID) == selectedLabel {
				loadProfile(p.ID)
				return
			}
		}
	})

	baseURLEntry.OnChanged = func(_ string) {
		updateSummary()
	}

	buildDraft := func() configs.LLMProfile {
		proto, model := inferProtocolAndModel(baseURLEntry.Text, currentProto, currentModel)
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
			Model:    model,
		}
	}

	var testBtn *widget.Button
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

	saveHint := widget.NewLabel("只需选择预设或填入 Base URL + API Key，点击下方「保存并启用」即可。")
	saveHint.Wrapping = fyne.TextWrapWord

	syncFromConfig()
	mw.addStateListener(syncFromConfig)

	form.AppendItem(widget.NewFormItem("快速预设", profileSelect))
	form.AppendItem(widget.NewFormItem("Base URL", baseURLEntry))
	form.AppendItem(widget.NewFormItem("API Key", apiKeyEntry))
	form.AppendItem(widget.NewFormItem("目标语言", targetLangCombo))
	form.AppendItem(widget.NewFormItem("显示模式", modeSelect))
	form.AppendItem(widget.NewFormItem("思考模式", thinkingSelect))
	form.AppendItem(widget.NewFormItem("连接检查", container.NewHBox(testBtn)))
	form.AppendItem(widget.NewFormItem("当前策略", autoSummary))
	form.AppendItem(widget.NewFormItem("使用说明", saveHint))

	form.SubmitText = "保存并启用"
	form.OnSubmit = func() {
		draft := buildDraft()
		if draft.BaseURL == "" {
			dialog.ShowError(errors.New("Base URL 不能为空"), mw.Window)
			return
		}
		if draft.Model == "" {
			dialog.ShowError(errors.New("无法自动推断模型名称，请前往「高级设置」填写模型名"), mw.Window)
			return
		}
		dstLang, ok := langMap.LangUnMap[targetLangCombo.Selected]
		if !ok {
			dialog.ShowError(fmt.Errorf("无效的目标语言：%s", targetLangCombo.Selected), mw.Window)
			return
		}
		configs.UpsertProfile(draft)
		configs.Setting.LLM.ActiveProfileID = draft.ID
		configs.Setting.LLM.ThinkingMode = labelToThinkingMode(thinkingSelect.Selected)
		configs.Setting.AppSetting.TargetLang = dstLang
		configs.Setting.AppSetting.DisplayMode = displayModeToCode(modeSelect.Selected)
		configs.WriteSettingToFile()

		mw.notifyStateChanged()
		dialog.ShowInformation("保存成功", fmt.Sprintf("已启用 %s（%s / %s）", draft.Name, draft.Protocol, draft.Model), mw.Window)
	}

	form.CancelText = "还原"
	form.OnCancel = syncFromConfig

	return form
}
