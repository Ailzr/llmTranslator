package ui

import (
	"errors"
	"net"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
)

func startTray(mw *MainWindow) {
	if desk, ok := mw.App.(desktop.App); ok {
		m := fyne.NewMenu("llmTranslator",
			fyne.NewMenuItem("显示主窗口", func() {
				mw.Window.Show()
				mw.Window.RequestFocus()
				mw.isTray = false
			}),
			fyne.NewMenuItemSeparator(),
			fyne.NewMenuItem("隐藏/显示覆盖层", func() {
				mw.ToggleOverlay()
			}),
			fyne.NewMenuItem("开关自动监测", func() {
				mw.ToggleAutoWatch()
			}),
			fyne.NewMenuItem("复制最近译文", func() {
				mw.CopyLastTranslation()
			}),
			fyne.NewMenuItem("清空上下文记忆", func() {
				mw.ClearHistory()
			}),
			fyne.NewMenuItemSeparator(),
			fyne.NewMenuItem("退出", func() {
				mw.App.Quit()
			}),
		)
		desk.SetSystemTrayMenu(m)
		desk.SetSystemTrayIcon(resourceIconPng)
	}

	mw.Window.SetCloseIntercept(func() {
		mw.Window.Hide()
		mw.isTray = true
	})

	if mw.TranslatorWindow != nil {
		mw.TranslatorWindow.SetCloseIntercept(func() {
			mw.TranslatorWindow.Hide()
			mw.translatorWinVisible.Store(false)
		})
	}
}

func sendActivateSignal() {
	conn, err := net.DialTimeout("tcp", ipcPort, time.Second)
	if err != nil {
		return
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("activate"))
}

func listenForActivateSignal(mw *MainWindow) {
	for {
		conn, err := mw.Listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		buf := make([]byte, 32)
		n, readErr := conn.Read(buf)
		_ = conn.Close()
		if readErr != nil || n == 0 {
			continue
		}
		if strings.TrimSpace(string(buf[:n])) == "activate" {
			fyne.Do(func() {
				mw.App.SendNotification(fyne.NewNotification("提示", "已激活窗口"))
				if mw.Window != nil {
					mw.Window.Show()
					mw.Window.RequestFocus()
					mw.isTray = false
				}
			})
		}
	}
}
