package ui

import (
	"context"
	"fmt"
	"image/color"
	"llmTranslator/configs"
	"llmTranslator/pkg/llm"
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

func createHomeForm() *widget.Form {
	statusLabel := widget.NewLabel("")
	statusLabel.Wrapping = fyne.TextWrapWord

	connStatus := canvas.NewText("", theme.Color(theme.ColorNameForeground))

	refreshStatus := func() {
		profile, ok := configs.ActiveProfile()
		profileDesc := "未配置"
		if ok {
			profileDesc = fmt.Sprintf("%s [%s / %s]", profile.Name, profile.Protocol, profile.Model)
		}
		overlayDesc := "独立窗口回退（当前系统不支持 Win32 穿透覆盖层）"
		if mw.Overlay != nil {
			if mw.Overlay.IsExcludedFromCapture() {
				overlayDesc = "Win32 穿透置顶覆盖层（已启用防自截屏）"
			} else {
				overlayDesc = "Win32 穿透置顶覆盖层（当前系统不支持防自截屏）"
			}
		}
		watchDesc := "关闭"
		if mw.autoWatchActive.Load() {
			watchDesc = "运行中"
		}
		rect := FixedCaptureRect()
		rectDesc := "未设置（按 Ctrl+Shift+O 框选）"
		if !rect.Empty() {
			rectDesc = fmt.Sprintf("(%d, %d) - (%d, %d) [%dx%d]", rect.Min.X, rect.Min.Y, rect.Max.X, rect.Max.Y, rect.Dx(), rect.Dy())
		}
		statusLabel.SetText(fmt.Sprintf(
			"当前接口：%s\n显示模式：%s\n覆盖层状态：%s\n固定选区：%s\n自动监测：%s | 上下文记忆：%d 轮",
			profileDesc,
			displayModeLabel(configs.Setting.AppSetting.DisplayMode),
			overlayDesc,
			rectDesc,
			watchDesc,
			mw.HistoryCount(),
		))
	}

	mw.stateMu.Lock()
	mw.onStateChanged = refreshStatus
	mw.stateMu.Unlock()
	refreshStatus()

	var testBtn *widget.Button
	testBtn = widget.NewButton("测试当前接口", func() {
		profile, ok := configs.ActiveProfile()
		if !ok {
			connStatus.Text = "请先配置接口"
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

	translateInput := widget.NewMultiLineEntry()
	translateInput.SetPlaceHolder("输入需要翻译的文本（流式输出）")
	translateInput.SetMinRowsVisible(4)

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
			{Text: "快捷控制", Widget: container.NewGridWithColumns(2, watchBtn, overlayBtn)},
			{Text: "连接与记忆", Widget: container.NewGridWithColumns(2, testBtn, clearHistoryBtn)},
			{Text: "连接状态", Widget: connStatus},
			{Text: "输入文本", Widget: translateInput},
			{Text: "操作", Widget: container.NewGridWithColumns(2, translateBtn, copyBtn)},
			{Text: "翻译结果", Widget: translateText},
		},
	}
}
