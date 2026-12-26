package utils

import (
	"errors"
	"fmt"
	"github.com/kbinani/screenshot"
	"image"
	"image/draw"
)

// VirtualScreenBounds 返回所有活跃显示器的并集矩形。
func VirtualScreenBounds() image.Rectangle {
	n := screenshot.NumActiveDisplays()
	if n <= 0 {
		return image.Rectangle{}
	}
	bounds := screenshot.GetDisplayBounds(0)
	for i := 1; i < n; i++ {
		bounds = bounds.Union(screenshot.GetDisplayBounds(i))
	}
	return bounds
}

func CaptureAllScreen() (*image.RGBA, error) {
	n := screenshot.NumActiveDisplays()
	if n <= 0 {
		return nil, errors.New("没有找到显示器")
	}
	bounds := screenshot.GetDisplayBounds(0)
	img, err := screenshot.CaptureRect(bounds)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// CaptureImg 截取屏幕上的指定区域（支持多显示器虚拟桌面坐标）。
func CaptureImg(minPt, maxPt image.Point) (*image.RGBA, error) {
	n := screenshot.NumActiveDisplays()
	if n <= 0 {
		return nil, errors.New("没有找到显示器")
	}
	bounds := VirtualScreenBounds()
	rect := image.Rect(minPt.X, minPt.Y, maxPt.X, maxPt.Y)
	if rect.Empty() {
		return nil, errors.New("截屏区域为空，请先框选有效区域")
	}
	if !rect.In(bounds) {
		return nil, fmt.Errorf("截屏区域越界: 选区%v 不在屏幕范围%v内", rect, bounds)
	}

	img, err := screenshot.CaptureRect(rect)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// ToRGBA 安全地将任意 image.Image 转为 *image.RGBA，避免类型断言 panic。
func ToRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	bounds := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)
	return rgba
}
