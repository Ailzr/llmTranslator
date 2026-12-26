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

const FrameSigEdge = 32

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

// ComputeFrameSignature 对图像做 32×32 灰度点采样，用于自动监测模式快速判重。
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

	for gy := 0; gy < FrameSigEdge; gy++ {
		py := bounds.Min.Y + (gy*h+h/2)/FrameSigEdge
		if py >= bounds.Max.Y {
			py = bounds.Max.Y - 1
		}
		rowOff := gy * FrameSigEdge
		for gx := 0; gx < FrameSigEdge; gx++ {
			px := bounds.Min.X + (gx*w+w/2)/FrameSigEdge
			if px >= bounds.Max.X {
				px = bounds.Max.X - 1
			}
			r, g, b, _ := img.At(px, py).RGBA()
			// BT.601 近似灰度（RGBA() 返回 0..65535）
			lum := (299*r + 587*g + 114*b) / 1000
			sig[rowOff+gx] = uint8(lum >> 8)
		}
	}
	return sig
}

// FrameDiffMAD 返回两帧灰度签名的平均绝对误差（0..255）。
func FrameDiffMAD(a, b [FrameSigEdge * FrameSigEdge]uint8) float64 {
	var sum int
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return float64(sum) / float64(len(a))
}
