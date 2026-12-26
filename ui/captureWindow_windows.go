//go:build windows

package ui

import (
	"image"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/driver/desktop"
	"golang.org/x/sys/windows"
)

const (
	captureHwndTopmost     = ^uintptr(0) // (HWND)-1
	captureSwpFrameChanged = 0x0020
	captureSwpShowWindow   = 0x0040
)

var (
	uiUser32                = windows.NewLazySystemDLL("user32.dll")
	procCaptureSetWindowPos = uiUser32.NewProc("SetWindowPos")
	procSetForegroundWindow = uiUser32.NewProc("SetForegroundWindow")
)

func newCaptureWindow(a fyne.App) fyne.Window {
	// 使用无边框 Splash 窗口替代 SetFullScreen，避免 GLFW 强制独占全屏并固定跳回主显示器。
	if drv, ok := a.Driver().(desktop.Driver); ok {
		win := drv.CreateSplashWindow()
		win.SetPadded(false)
		return win
	}
	win := a.NewWindow("截屏")
	win.SetPadded(false)
	return win
}

func positionCaptureWindow(win fyne.Window, bounds image.Rectangle) {
	nw, ok := win.(driver.NativeWindow)
	if !ok || bounds.Empty() {
		return
	}
	nw.RunNative(func(ctx any) {
		wc, ok := ctx.(driver.WindowsWindowContext)
		if !ok || wc.HWND == 0 {
			return
		}
		hwnd := wc.HWND
		x := uintptr(int32(bounds.Min.X))
		y := uintptr(int32(bounds.Min.Y))
		w := uintptr(int32(bounds.Dx()))
		h := uintptr(int32(bounds.Dy()))
		// 跨不同 DPI 显示器移动时，第一次 SetWindowPos 可能触发 WM_DPICHANGED 改写窗口尺寸，
		// 第二次确保窗口严格覆盖目标显示器的全部物理像素。
		procCaptureSetWindowPos.Call(hwnd, captureHwndTopmost, x, y, w, h, captureSwpFrameChanged|captureSwpShowWindow)
		procCaptureSetWindowPos.Call(hwnd, captureHwndTopmost, x, y, w, h, captureSwpShowWindow)
		procSetForegroundWindow.Call(hwnd)
	})
}
