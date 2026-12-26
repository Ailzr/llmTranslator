package ui

import (
	"context"
	"fmt"
	"image/color"
	"llmTranslator/configs"
	"llmTranslator/pkg/detector"
	"llmTranslator/pkg/llm"
	"llmTranslator/utils"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func displayModeLabel(mode string) string {
	switch mode {
	case configs.DisplayModeOverlayReplace:
		return "画面原位替换 (漫画/游戏)"
	case configs.DisplayModeOverlaySubtitle:
		return "区域流式覆盖 (对话框)"
	case configs.DisplayModeWindow:
		return "独立译文窗口"
	default:
		return mode
	}
}

func detectorStatusSummary() string {
	if !configs.Setting.AppSetting.UseBubbleDetector {
		return "已关闭（使用纯 VLM 坐标）"
	}
	st := detector.GetStatus()
	if !st.Supported {
		return "当前平台不支持（使用纯 VLM 坐标）"
	}
	if st.Ready() {
		if st.Loaded {
			return "已就绪并加载（Set-of-Mark · detector_int8.onnx）"
		}
		return "已就绪（Set-of-Mark · 按需加载）"
	}
	return "缺少模型或运行库（可在「高级设置」一键下载，当前回退纯 VLM）"
}

func formatCaptureTargetSummary() string {
	c := configs.Setting.Capture
	if c.Mode == configs.CaptureModeWindow && (c.WindowTitle != "" || c.WindowClass != "") {
		label := c.WindowTitle
		if label == "" {
			label = c.WindowClass
		}
		if c.HasSubRect {
			return fmt.Sprintf("窗口源（跟随子区域）：%s", label)
		}
		return fmt.Sprintf("窗口源（跟随移动/缩放）：%s", label)
	}
	rect := FixedCaptureRect()
	if !rect.Empty() {
		return fmt.Sprintf("固定区域：(%d, %d) - (%d, %d) [%dx%d]", rect.Min.X, rect.Min.Y, rect.Max.X, rect.Max.Y, rect.Dx(), rect.Dy())
	}
	return fmt.Sprintf("未绑定（可在下方选窗口，或按 %s 准星选窗/框选）", configs.Setting.HotKey.Capture)
}

type autoRefreshSelect struct {
	widget.Select
	onBeforeOpen func()
}

func newAutoRefreshSelect(onBeforeOpen func(), onChanged func(string)) *autoRefreshSelect {
	s := &autoRefreshSelect{onBeforeOpen: onBeforeOpen}
	s.OnChanged = onChanged
	s.ExtendBaseWidget(s)
	return s
}

func (s *autoRefreshSelect) Tapped(pe *fyne.PointEvent) {
	if s.onBeforeOpen != nil {
		s.onBeforeOpen()
	}
	s.Select.Tapped(pe)
}

func createHomeForm() *widget.Form {
	statusLabel := widget.NewLabel("")
	statusLabel.Wrapping = fyne.TextWrapWord

	connStatus := canvas.NewText("", theme.Color(theme.ColorNameForeground))

	var (
		cachedWindows        []utils.WindowInfo
		updatingWindowSelect bool
		windowSelect         *autoRefreshSelect
	)

	refreshWindows := func() {
		updatingWindowSelect = true
		defer func() { updatingWindowSelect = false }()

		list, err := utils.ListCapturableWindows()
		if err != nil {
			cachedWindows = nil
			windowSelect.Options = nil
			windowSelect.PlaceHolder = err.Error()
			windowSelect.ClearSelected()
			windowSelect.Refresh()
			return
		}
		cachedWindows = list
		labels := make([]string, len(list))
		selectedLabel := ""
		boundHandle := mw.boundHWND.Load()
		for i, w := range list {
			labels[i] = fmt.Sprintf("%d. %s", i+1, w.DisplayLabel())
			if boundHandle != 0 && w.Handle == boundHandle {
				selectedLabel = labels[i]
			}
		}
		windowSelect.Options = labels
		if len(labels) == 0 {
			windowSelect.PlaceHolder = "未检测到可捕捉窗口"
		} else {
			windowSelect.PlaceHolder = "点开选择窗口（选中即绑定）"
		}
		if selectedLabel != "" {
			windowSelect.SetSelected(selectedLabel)
		} else {
			windowSelect.ClearSelected()
		}
		windowSelect.Refresh()
	}

	windowSelect = newAutoRefreshSelect(refreshWindows, func(_ string) {
		if updatingWindowSelect {
			return
		}
		idx := windowSelect.SelectedIndex()
		if idx < 0 || idx >= len(cachedWindows) {
			return
		}
		mw.BindWindowTarget(cachedWindows[idx])
	})
	windowSelect.PlaceHolder = "点开选择窗口（选中即绑定）"

	pickBtn := widget.NewButton("准星选窗 / 框选", func() {
		mw.CaptureAndSaveSelection()
	})
	clearBindBtn := widget.NewButton("清除绑定", func() {
		mw.ClearCaptureTarget()
		updatingWindowSelect = true
		windowSelect.ClearSelected()
		updatingWindowSelect = false
	})

	sceneOptions := []string{"自动识别（绑定时检测）", "漫画模式", "游戏模式"}
	sceneModeToLabel := func(mode string) string {
		switch mode {
		case configs.SceneModeManga:
			return "漫画模式"
		case configs.SceneModeGame:
			return "游戏模式"
		default:
			return "自动识别（绑定时检测）"
		}
	}
	labelToSceneMode := func(label string) string {
		switch label {
		case "漫画模式":
			return configs.SceneModeManga
		case "游戏模式":
			return configs.SceneModeGame
		default:
			return configs.SceneModeAuto
		}
	}
	updatingSceneSelect := false
	sceneSelect := widget.NewSelect(sceneOptions, func(label string) {
		if updatingSceneSelect {
			return
		}
		configs.SetSceneMode(labelToSceneMode(label))
		mw.getGameLayouts().Reset()
		configs.WriteSettingToFile()
		mw.notifyStateChanged()
	})
	redetectBtn := widget.NewButton("重新识别", func() {
		mw.RedetectBoundScene()
	})

	refreshStatus := func() {
		profile, ok := configs.ActiveProfile()
		profileDesc := "未配置"
		if ok {
			profileDesc = fmt.Sprintf("%s [%s / %s]", profile.Name, profile.Protocol, profile.Model)
		}
		overlayDesc := "独立窗口回退（当前系统不支持 Win32 穿透覆盖层）"
		if mw.Overlay != nil {
			if mw.Overlay.IsExcludedFromCapture() {
				overlayDesc = "Win32 穿透覆盖层（Z 序跟随窗口 · 防自截屏）"
			} else {
				overlayDesc = "Win32 穿透覆盖层（Z 序跟随窗口）"
			}
		}
		watchDesc := "关闭"
		if mw.autoWatchActive.Load() {
			watchDesc = "运行中"
		}
		detDesc := detectorStatusSummary()
		sceneState := configs.GetSceneState()
		updatingSceneSelect = true
		sceneSelect.SetSelected(sceneModeToLabel(sceneState.ConfiguredMode))
		updatingSceneSelect = false
		if mw.sceneDetectActive.Load() {
			redetectBtn.Disable()
		} else {
			redetectBtn.Enable()
		}
		if configs.Setting.Capture.Mode != configs.CaptureModeWindow && windowSelect.Selected != "" {
			updatingWindowSelect = true
			windowSelect.ClearSelected()
			updatingWindowSelect = false
		}
		statusLabel.SetText(fmt.Sprintf(
			"当前接口：%s\n显示模式：%s\n场景识别：%s\n覆盖层状态：%s\n气泡检测器：%s\n捕捉目标：%s\n自动监测：%s | 上下文记忆：%d 轮 | 画面缓存：%d 页",
			profileDesc,
			displayModeLabel(configs.Setting.AppSetting.DisplayMode),
			sceneModeSummaryWithLayout(sceneState, mw.sceneDetectActive.Load(), mw.getGameLayouts().Snapshot()),
			overlayDesc,
			detDesc,
			formatCaptureTargetSummary(),
			watchDesc,
			mw.HistoryCount(),
			mw.CacheCount(),
		))
	}

	mw.addStateListener(refreshStatus)
	refreshStatus()
	refreshWindows()

	var testBtn *widget.Button
	testBtn = widget.NewButton("测试当前接口", func() {
		profile, ok := configs.ActiveProfile()
		if !ok {
			connStatus.Text = "请先在「基础设置」配置接口"
			connStatus.Color = color.NRGBA{R: 0xc0, A: 0xff}
			connStatus.Refresh()
			return
		}
		testBtn.Disable()
		connStatus.Text = "测试中..."
		connStatus.Color = theme.Color(theme.ColorNameForeground)
		connStatus.Refresh()

		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err := llm.TestProfile(ctx, profile)
			fyne.Do(func() {
				if err != nil {
					connStatus.Text = fmt.Sprintf("连接失败: %v", trimErr(err))
					connStatus.Color = color.NRGBA{R: 0xc0, A: 0xff}
				} else {
					connStatus.Text = fmt.Sprintf("连接成功 (%s)", profile.Name)
					connStatus.Color = color.NRGBA{G: 0x80, A: 0xff}
				}
				connStatus.Refresh()
				testBtn.Enable()
			})
		}()
	})

	watchBtn := widget.NewButton("开关自动监测", func() {
		mw.ToggleAutoWatch()
	})
	overlayBtn := widget.NewButton("显示/隐藏覆盖层", func() {
		mw.ToggleOverlay()
	})
	clearHistoryBtn := widget.NewButton("清空上下文记忆", func() {
		mw.ClearHistory()
	})
	clearCacheBtn := widget.NewButton("清空画面缓存", func() {
		mw.ClearCache()
	})

	translateInput := widget.NewMultiLineEntry()
	translateInput.SetPlaceHolder("输入需要翻译的文本（流式输出测试）")
	translateInput.SetMinRowsVisible(3)

	translateText := widget.NewLabel("")
	translateText.Wrapping = fyne.TextWrapWord

	copyBtn := widget.NewButton("复制结果", func() {
		if strings.TrimSpace(translateText.Text) == "" {
			return
		}
		if clip := mw.App.Clipboard(); clip != nil {
			clip.SetContent(translateText.Text)
		}
	})

	var translateBtn *widget.Button
	translateBtn = widget.NewButton("翻译", func() {
		input := strings.TrimSpace(translateInput.Text)
		if input == "" {
			return
		}
		translateBtn.Disable()
		translateText.SetText("翻译中...")

		go func() {
			var (
				sb         strings.Builder
				lastUpdate time.Time
			)
			res, err := llm.TranslateText(context.Background(), input, func(delta string) {
				sb.WriteString(delta)
				now := time.Now()
				if now.Sub(lastUpdate) < 40*time.Millisecond {
					return
				}
				lastUpdate = now
				text := sb.String()
				fyne.Do(func() {
					translateText.SetText(text)
				})
			})
			fyne.Do(func() {
				if err != nil {
					translateText.SetText(fmt.Sprintf("翻译失败: %v", err))
				} else {
					translateText.SetText(res)
				}
				translateBtn.Enable()
			})
		}()
	})

	return &widget.Form{
		Items: []*widget.FormItem{
			{Text: "运行状态", Widget: statusLabel},
			{Text: "窗口捕捉源", Widget: windowSelect},
			{Text: "其他方式", Widget: container.NewGridWithColumns(2, pickBtn, clearBindBtn)},
			{Text: "场景模式", Widget: container.NewBorder(nil, nil, nil, redetectBtn, sceneSelect)},
			{Text: "快捷控制", Widget: container.NewGridWithColumns(2, watchBtn, overlayBtn)},
			{Text: "连接与记忆", Widget: container.NewGridWithColumns(3, testBtn, clearHistoryBtn, clearCacheBtn)},
			{Text: "连接状态", Widget: connStatus},
			{Text: "文本测试", Widget: translateInput},
			{Text: "操作", Widget: container.NewGridWithColumns(2, translateBtn, copyBtn)},
			{Text: "翻译结果", Widget: translateText},
		},
	}
}
