package utils

import (
	"errors"
	"fmt"
	"github.com/kbinani/screenshot"
	"image"
	"image/draw"
)

// AllDisplayBounds 返回所有活跃显示器的物理像素边界切片。
func AllDisplayBounds() []image.Rectangle {
	n := screenshot.NumActiveDisplays()
	if n <= 0 {
		return nil
	}
	displays := make([]image.Rectangle, 0, n)
	for i := 0; i < n; i++ {
		displays = append(displays, screenshot.GetDisplayBounds(i))
	}
	return displays
}

// SelectDisplayBounds 从给定显示器边界列表中选择包含 pt 的显示器；
// 若无显示器严格包含 pt（如边缘或无效坐标），回退到第一块显示器。
func SelectDisplayBounds(displays []image.Rectangle, pt image.Point) image.Rectangle {
	for _, b := range displays {
		if pt.In(b) {
			return b
		}
	}
	if len(displays) > 0 {
		return displays[0]
	}
	return image.Rectangle{}
}

// DisplayBoundsAtCursor 返回当前鼠标光标所在显示器的物理像素边界。
func DisplayBoundsAtCursor() (image.Rectangle, error) {
	displays := AllDisplayBounds()
	if len(displays) == 0 {
		return image.Rectangle{}, errors.New("没有找到显示器")
	}
	pt, err := GetCursorPos()
	if err != nil {
		return displays[0], nil
	}
	return SelectDisplayBounds(displays, pt), nil
}

// VirtualScreenBounds 返回所有活跃显示器的并集矩形。
func VirtualScreenBounds() image.Rectangle {
	displays := AllDisplayBounds()
	if len(displays) == 0 {
		return image.Rectangle{}
	}
	bounds := displays[0]
	for _, b := range displays[1:] {
		bounds = bounds.Union(b)
	}
	return bounds
}

// CaptureDisplayBounds 截取指定显示器边界矩形内的屏幕图像（返回的 img.Bounds() 从 (0,0) 开始）。
func CaptureDisplayBounds(bounds image.Rectangle) (*image.RGBA, error) {
	if bounds.Empty() {
		return nil, errors.New("显示器边界无效")
	}
	return captureRectPlatform(bounds)
}

// CaptureDisplayAtCursor 截取当前鼠标光标所在显示器，同时返回图像与该显示器在虚拟桌面中的真实物理边界。
func CaptureDisplayAtCursor() (*image.RGBA, image.Rectangle, error) {
	bounds, err := DisplayBoundsAtCursor()
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	img, err := CaptureDisplayBounds(bounds)
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	return img, bounds, nil
}

// CaptureAllScreen 截取当前鼠标光标所在显示器的全屏图像。
func CaptureAllScreen() (*image.RGBA, error) {
	img, _, err := CaptureDisplayAtCursor()
	return img, err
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

	return captureRectPlatform(rect)
}

// bgraToOpaqueRGBA 将 32 位自顶向下 BGRA DIB 字节流转换为不透明 RGBA 像素切片。
func bgraToOpaqueRGBA(src, dst []byte) {
	n := len(src)
	if len(dst) < n {
		n = len(dst)
	}
	n -= n % 4
	for i := 0; i < n; i += 4 {
		dst[i] = src[i+2]
		dst[i+1] = src[i+1]
		dst[i+2] = src[i]
		dst[i+3] = 255
	}
}

// ToRGBA 安全地将任意 image.Image 转为起点归零 (0,0) 的独立 *image.RGBA，
// 避免 SubImage 返回带非零 Rect.Min 的 *image.RGBA 导致下游像素坐标错位、框选区域大面积丢失或裁切。
func ToRGBA(img image.Image) *image.RGBA {
	if img == nil {
		return nil
	}
	bounds := img.Bounds()
	if rgba, ok := img.(*image.RGBA); ok && bounds.Min == (image.Point{}) {
		return rgba
	}
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)
	return rgba
}
