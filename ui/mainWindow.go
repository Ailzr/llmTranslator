package ui

import (
	"context"
	"image"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/pkg/llm"
	"llmTranslator/pkg/overlay"
	"net"
	"os"
	"sync"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

const ipcPort = "127.0.0.1:23258"

type MainWindow struct {
	App              fyne.App
	Listener         net.Listener
	Window           fyne.Window
	TranslatorWindow fyne.Window
	CaptureWindow    fyne.Window
	Overlay          overlay.Window
	Renderer         *overlay.Renderer
	isTray           bool

	stateMu              sync.Mutex
	lastOverlayBounds    image.Rectangle
	lastOverlayImg       *image.RGBA
	lastTranslationText  string
	history              []llm.HistoryTurn
	cancelTranslate      context.CancelFunc
	translateSeq         uint64
	autoWatchCancel      context.CancelFunc
	autoWatchActive      atomic.Bool
	translatorWinVisible atomic.Bool
	onStateChanged       func()

	captureMu       sync.Mutex
	cancelCaptureFn func()
	captureSeq      uint64
}

var mw = &MainWindow{}

func Init() {
	var err error
	mw.Listener, err = net.Listen("tcp", ipcPort)
	if err != nil {
		sendActivateSignal()
		os.Exit(0)
	}

	mw.App = app.New()
	mw.Renderer = overlay.NewRenderer()
	ov, ovErr := overlay.New()
	if ovErr != nil {
		logHelper.Warn("初始化原生覆盖层失败，将回退至独立窗口模式: %v", ovErr)
	} else {
		mw.Overlay = ov
	}

	mw.Window = mw.App.NewWindow("llmTranslator")
	if configs.Setting.AppSetting.DefaultTray {
		mw.Window.Hide()
		mw.isTray = true
	} else {
		mw.Window.Show()
		mw.isTray = false
	}

	mw.Window.SetMaster()
	mw.Window.Resize(fyne.NewSize(860, 680))
	mw.Window.SetIcon(resourceIconPng)

	go listenForActivateSignal(mw)

	mw.App.Lifecycle().SetOnStopped(func() {
		mw.cancelActiveCapture()
		mw.stopAutoWatch()
		mw.cancelActiveTranslation()
		UnregisterAllHotKey()
		if mw.Overlay != nil {
			mw.Overlay.Close()
		}
		if mw.Listener != nil {
			_ = mw.Listener.Close()
		}
	})

	tabs := container.NewAppTabs(
		container.NewTabItem(
			"主页",
			container.NewVScroll(
				container.NewVBox(
					widget.NewLabelWithStyle("主页", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					createHomeForm(),
				),
			),
		),
		container.NewTabItem(
			"模型与接口",
			container.NewVScroll(
				container.NewVBox(
					widget.NewLabelWithStyle("模型与接口配置 (OpenAI / Anthropic)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					createLLMForm(),
				),
			),
		),
		container.NewTabItem(
			"应用设置",
			container.NewVScroll(
				container.NewVBox(
					widget.NewLabelWithStyle("应用与无感覆盖层设置", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					createAppSettingForm(),
				),
			),
		),
	)
	tabs.SetTabLocation(container.TabLocationLeading)

	mw.Window.SetContent(tabs)
	mw.CreateShowWindow()
	startTray(mw)
	RegisterAllHotKey()
	mw.notifyStateChanged()
}

func (mw *MainWindow) notifyStateChanged() {
	mw.stateMu.Lock()
	cb := mw.onStateChanged
	mw.stateMu.Unlock()
	if cb != nil {
		fyne.Do(cb)
	}
}

func GetMainWindow() *MainWindow {
	return mw
}

func ShowAndRun() {
	mw.App.Run()
}
