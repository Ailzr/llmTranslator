package utils

import (
	"bytes"
	"errors"
	"golang.org/x/image/draw"
	"image"
	"image/jpeg"
	"image/png"
	"math"
)

const (
	FrameSigEdge          = 64
	frameCellChangedDelta = 4
)

// FrameDiffMetrics 描述两帧灰度签名之间的整体变化与局部变化比例。
type FrameDiffMetrics struct {
	MAD          float64 // 全局平均绝对误差（0..255）
	ChangedRatio float64 // 差异超过阈值的网格占比（0..1），用于捕捉平滑翻页尾段与逐字打字机文本
}

// PrepareImageForLLM 将截图在内存中按需等比缩小并编码为 PNG（小图锐利）或 JPEG（大图省流量/防超限）。
func PrepareImageForLLM(img image.Image, maxEdge int) (data []byte, mime string, width, height int, err error) {
	if img == nil {
		return nil, "", 0, 0, errors.New("图像为空")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, "", 0, 0, errors.New("图像尺寸无效")
	}
	if maxEdge <= 0 {
		maxEdge = 1600
	}

	work := img
	if w > maxEdge || h > maxEdge {
		scale := float64(maxEdge) / float64(max(w, h))
		nw := max(1, int(math.Round(float64(w)*scale)))
		nh := max(1, int(math.Round(float64(h)*scale)))
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		draw.BiLinear.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)
		work = dst
		w, h = nw, nh
	}

	var buf bytes.Buffer
	if w*h <= 640*480 {
		if err = png.Encode(&buf, work); err != nil {
			return nil, "", 0, 0, err
		}
		return buf.Bytes(), "image/png", w, h, nil
	}

	if err = jpeg.Encode(&buf, work, &jpeg.Options{Quality: 88}); err != nil {
		return nil, "", 0, 0, err
	}
	return buf.Bytes(), "image/jpeg", w, h, nil
}

// ComputeFrameSignature 对图像做 64×64 区域 2×2 均值灰度采样，
// 相比单点采样更能捕捉细小日文笔画、平滑翻页尾段偏移与 Galgame 逐字输出变化。
func ComputeFrameSignature(img image.Image) [FrameSigEdge * FrameSigEdge]uint8 {
	var sig [FrameSigEdge * FrameSigEdge]uint8
	if img == nil {
		return sig
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return sig
	}

	sampleLum := func(px, py int) uint32 {
		if px >= bounds.Max.X {
			px = bounds.Max.X - 1
		}
		if py >= bounds.Max.Y {
			py = bounds.Max.Y - 1
		}
		r, g, b, _ := img.At(px, py).RGBA()
		// BT.601 近似灰度（RGBA() 返回 0..65535）
		return ((299*r + 587*g + 114*b) / 1000) >> 8
	}

	for gy := 0; gy < FrameSigEdge; gy++ {
		y0 := bounds.Min.Y + (gy*h+h/4)/FrameSigEdge
		y1 := bounds.Min.Y + (gy*h+3*h/4)/FrameSigEdge
		rowOff := gy * FrameSigEdge
		for gx := 0; gx < FrameSigEdge; gx++ {
			x0 := bounds.Min.X + (gx*w+w/4)/FrameSigEdge
			x1 := bounds.Min.X + (gx*w+3*w/4)/FrameSigEdge
			sum := sampleLum(x0, y0) + sampleLum(x1, y0) + sampleLum(x0, y1) + sampleLum(x1, y1)
			sig[rowOff+gx] = uint8(sum / 4)
		}
	}
	return sig
}

// ComputeFrameDiff 计算两帧灰度签名的全局平均绝对误差与局部变化网格占比。
func ComputeFrameDiff(a, b [FrameSigEdge * FrameSigEdge]uint8) FrameDiffMetrics {
	var (
		sum     int
		changed int
	)
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		sum += d
		if d > frameCellChangedDelta {
			changed++
		}
	}
	total := float64(len(a))
	return FrameDiffMetrics{
		MAD:          float64(sum) / total,
		ChangedRatio: float64(changed) / total,
	}
}

// FrameDiffMAD 返回两帧灰度签名的平均绝对误差（0..255）。
func FrameDiffMAD(a, b [FrameSigEdge * FrameSigEdge]uint8) float64 {
	return ComputeFrameDiff(a, b).MAD
}
