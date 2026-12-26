package ui

import (
	"errors"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"net"
	"strings"
	"time"
)

func startTray(mw *MainWindow) {
	// 系统托盘
	if desk, ok := mw.App.(desktop.App); ok {
		m := fyne.NewMenu("llmTranslator",
			fyne.NewMenuItem("显示", func() {
				mw.Window.Show()
				mw.Window.RequestFocus()
				mw.isTray = false
			}))
		desk.SetSystemTrayMenu(m)
		desk.SetSystemTrayIcon(resourceIconPng)
	}

	// 将关闭按钮修改为隐藏
	mw.Window.SetCloseIntercept(func() {
		mw.Window.Hide()
		mw.isTray = true
	})

	// 将翻译结果展示窗口的关闭按钮也修改为隐藏
	if mw.TranslatorWindow != nil {
		mw.TranslatorWindow.SetCloseIntercept(func() {
			mw.TranslatorWindow.Hide()
		})
	}
}

// 发送激活信号到已有实例
func sendActivateSignal() {
	conn, err := net.DialTimeout("tcp", ipcPort, time.Second)
	if err != nil {
		return
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("activate"))
}

// 监听激活信号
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
