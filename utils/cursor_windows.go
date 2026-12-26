//go:build windows

package utils

import (
	"errors"
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32DLL        = windows.NewLazySystemDLL("user32.dll")
	procGetCursorPos = user32DLL.NewProc("GetCursorPos")
)

type winCursorPoint struct {
	X int32
	Y int32
}

// GetCursorPos 返回鼠标光标在虚拟桌面中的物理像素坐标（PER_MONITOR_AWARE_V2）。
func GetCursorPos() (image.Point, error) {
	var pt winCursorPoint
	ret, _, callErr := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if ret == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return image.Point{}, callErr
		}
		return image.Point{}, errors.New("GetCursorPos 失败")
	}
	return image.Pt(int(pt.X), int(pt.Y)), nil
}
