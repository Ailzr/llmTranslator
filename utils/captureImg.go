package utils

import (
	"errors"
	"fmt"
	"github.com/kbinani/screenshot"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
)

func CaptureAllScreen() (*image.RGBA, error) {
	// 获取当前活跃的显示器数量
	n := screenshot.NumActiveDisplays()
	// 如果没有找到显示器，则记录日志
	if n <= 0 {
		return nil, errors.New("没有找到显示器")
	}
	// 获取第一个显示器的边界
	bounds := screenshot.GetDisplayBounds(0)
	// 截取整个屏幕的图像
	img, err := screenshot.CaptureRect(bounds)
	// 如果截取图像时发生错误，则记录日志
	if err != nil {
		return nil, err
	}
	return img, nil
}

// CaptureImg函数用于截取屏幕上的指定区域
func CaptureImg(minPt, maxPt image.Point) (*image.RGBA, error) {
	// 获取当前活跃的显示器数量
	n := screenshot.NumActiveDisplays()
	// 如果没有找到显示器，则记录日志
	if n <= 0 {
		return nil, errors.New("没有找到显示器")
	}
	// 获取第一个显示器的边界
	bounds := screenshot.GetDisplayBounds(0)
	rect := image.Rect(minPt.X, minPt.Y, maxPt.X, maxPt.Y)
	if rect.Empty() {
		return nil, errors.New("截屏区域为空，请先框选有效区域")
	}
	if !rect.In(bounds) {
		return nil, fmt.Errorf("截屏区域越界: 选区%v 不在屏幕范围%v内", rect, bounds)
	}

	// 截取指定区域的图像
	img, err := screenshot.CaptureRect(rect)
	// 如果截取图像时发生错误，则记录日志
	if err != nil {
		return nil, err
	}
	return img, nil
}

func SaveImgToPng(img image.Image, imgName string) error {
	if img == nil {
		return errors.New("无法保存空图像")
	}
	if err := os.MkdirAll("tmp_img", 0755); err != nil {
		return fmt.Errorf("创建tmp_img目录失败: %w", err)
	}

	fileName := filepath.Join("tmp_img", fmt.Sprintf("%s.png", imgName))
	tmpFile, err := os.CreateTemp("tmp_img", imgName+"-*.png.tmp")
	if err != nil {
		return fmt.Errorf("创建临时图片文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()

	if err = png.Encode(tmpFile, img); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("编码PNG失败: %w", err)
	}
	if err = tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("关闭临时图片文件失败: %w", err)
	}
	if err = os.Rename(tmpPath, fileName); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("保存PNG文件失败: %w", err)
	}
	return nil
}

func LoadPngFromTmp(imgName string) (*image.RGBA, error) {
	fileName := filepath.Join("tmp_img", fmt.Sprintf("%s.png", imgName))
	file, err := os.Open(fileName)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	if err != nil {
		return nil, err
	}
	return ToRGBA(img), nil
}

// ToRGBA returns img as *image.RGBA without panicking if it uses another color model.
func ToRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	bounds := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)
	return rgba
}
