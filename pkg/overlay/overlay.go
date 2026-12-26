package overlay

import "image"

// Window 表示跨平台可选的原生置顶穿透覆盖层窗口。
// 非 Windows 平台返回 (nil, nil)，由调用方回退至 Fyne 独立译文窗口。
type Window interface {
	Show(bounds image.Rectangle, img *image.RGBA) error
	Hide()
	SetAnchorWindow(hwnd uintptr)
	IsVisible() bool
	IsExcludedFromCapture() bool
	Close()
}

// New 创建当前平台支持的原生覆盖层窗口；不支持的平台返回 (nil, nil)。
func New() (Window, error) {
	return newPlatformOverlay()
}
