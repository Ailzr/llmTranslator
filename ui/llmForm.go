package ui

import (
	"context"
	"errors"
	"fmt"
	"llmTranslator/configs"
	"llmTranslator/pkg/llm"
	"strconv"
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

func createLLMForm() *widget.Form {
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
	sysPromptEntry := widget.NewMultiLineEntry()
	sysPromptEntry.Wrapping = fyne.TextWrapWord
	sysPromptEntry.SetMinRowsVisible(3)
	sysPromptEntry.SetPlaceHolder("可选：填写角色译名表、语气偏好等补充提示词（留空使用内置漫画/游戏本地化提示词）")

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

	refreshProfileSelect(selectedID)
	loadProfileFields(selectedID)
	loadGlobalFields()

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
		refreshProfileSelect(configs.Setting.LLM.ActiveProfileID)
		loadProfileFields(configs.Setting.LLM.ActiveProfileID)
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
	form.AppendItem(widget.NewFormItem("补充提示词", sysPromptEntry))

	form.SubmitText = "保存并启用"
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
		configs.Setting.LLM.SystemPrompt = strings.TrimSpace(sysPromptEntry.Text)
		configs.WriteSettingToFile()

		refreshProfileSelect(draft.ID)
		mw.notifyStateChanged()
		dialog.ShowInformation("提示", "已保存并启用："+draft.Name, mw.Window)
	}

	form.CancelText = "重置"
	form.OnCancel = func() {
		refreshProfileSelect(configs.Setting.LLM.ActiveProfileID)
		loadProfileFields(configs.Setting.LLM.ActiveProfileID)
		loadGlobalFields()
	}

	return form
}
