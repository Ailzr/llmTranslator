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
	lastOverlayAnchor    uintptr
	lastStatusKey        string
	lastTranslationText  string
	history              []llm.HistoryTurn
	frameCache           *frameTranslationCache
	gameLayouts          *gameLayoutTracker
	cancelTranslate      context.CancelFunc
	translateSeq         uint64
	autoWatchCancel      context.CancelFunc
	autoWatchActive      atomic.Bool
	translatorWinVisible atomic.Bool
	hotkeyEditingCount   atomic.Int32
	stateListeners       []func()
	configListeners      []func()

	captureMu         sync.Mutex
	cancelCaptureFn   func()
	captureSeq        uint64
	sceneDetectSeq    uint64
	sceneDetectActive atomic.Bool
	boundHWND         atomic.Uintptr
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
	mw.App.SetIcon(resourceIconPng)
	mw.Renderer = overlay.NewRenderer()
	mw.frameCache = newFrameTranslationCache(defaultFrameCacheMaxEntries)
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
	mw.Window.Resize(fyne.NewSize(800, 620))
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
					widget.NewLabelWithStyle("主页 · 捕捉源与状态", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					createHomeForm(),
				),
			),
		),
		container.NewTabItem(
			"基础设置",
			container.NewVScroll(
				container.NewVBox(
					widget.NewLabelWithStyle("基础设置（URL、API Key 与模型选择 · 自动保存）", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					createBasicSettingForm(),
				),
			),
		),
		container.NewTabItem(
			"高级设置",
			container.NewVScroll(
				container.NewVBox(
					widget.NewLabelWithStyle("高级设置（接口参数、显示与全局热键 · 自动保存）", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					createAdvancedSettingView(),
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

func (mw *MainWindow) addStateListener(cb func()) {
	if cb == nil {
		return
	}
	mw.stateMu.Lock()
	mw.stateListeners = append(mw.stateListeners, cb)
	mw.stateMu.Unlock()
}

func (mw *MainWindow) notifyStateChanged() {
	mw.stateMu.Lock()
	listeners := make([]func(), len(mw.stateListeners))
	copy(listeners, mw.stateListeners)
	mw.stateMu.Unlock()
	if len(listeners) == 0 {
		return
	}
	fyne.Do(func() {
		for _, cb := range listeners {
			if cb != nil {
				cb()
			}
		}
	})
}

func (mw *MainWindow) addConfigListener(cb func()) {
	if cb == nil {
		return
	}
	mw.stateMu.Lock()
	mw.configListeners = append(mw.configListeners, cb)
	mw.stateMu.Unlock()
}

// notifyConfigChanged 仅在配置字段变化时刷新各设置表单，并同步触发主页状态更新。
// 这样自动监测、场景识别或上下文更新不会打断用户正在输入的表单字段。
func (mw *MainWindow) notifyConfigChanged() {
	mw.stateMu.Lock()
	cfgListeners := make([]func(), len(mw.configListeners))
	copy(cfgListeners, mw.configListeners)
	stateListeners := make([]func(), len(mw.stateListeners))
	copy(stateListeners, mw.stateListeners)
	mw.stateMu.Unlock()
	if len(cfgListeners) == 0 && len(stateListeners) == 0 {
		return
	}
	fyne.Do(func() {
		for _, cb := range cfgListeners {
			if cb != nil {
				cb()
			}
		}
		for _, cb := range stateListeners {
			if cb != nil {
				cb()
			}
		}
	})
}

func GetMainWindow() *MainWindow {
	return mw
}

func ShowAndRun() {
	mw.App.Run()
}
