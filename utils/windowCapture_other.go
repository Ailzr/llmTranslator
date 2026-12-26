//go:build !windows

package utils

import (
	"errors"
	"image"
)

func ListCapturableWindows() ([]WindowInfo, error) {
	return nil, errors.New("当前平台暂不支持窗口列表捕捉")
}

func IsWindowAlive(hwnd uintptr) bool {
	return hwnd != 0
}

func GetWindowBounds(_ uintptr) (WindowInfo, error) {
	return WindowInfo{}, errors.New("当前平台暂不支持窗口绑定")
}

func ForegroundWindow() (WindowInfo, error) {
	return WindowInfo{}, errors.New("当前平台暂不支持前台窗口检测")
}

func CaptureWindowImage(_ uintptr, clientBounds image.Rectangle) (*image.RGBA, error) {
	return CaptureWindowImageEx(0, clientBounds, false)
}

func CaptureWindowImageEx(_ uintptr, clientBounds image.Rectangle, _ bool) (*image.RGBA, error) {
	return CaptureDisplayBounds(clientBounds)
}
