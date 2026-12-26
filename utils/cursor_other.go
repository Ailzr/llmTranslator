//go:build !windows

package utils

import (
	"errors"
	"image"
)

// GetCursorPos 在非 Windows 平台暂未实现，上层自动回退至主显示器。
func GetCursorPos() (image.Point, error) {
	return image.Point{}, errors.New("当前平台不支持 GetCursorPos")
}
