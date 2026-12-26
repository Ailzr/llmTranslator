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

// FrameDiffMetrics 描述两帧灰度签名之间的整体变化、局部变化比例及重点权重区指标。
type FrameDiffMetrics struct {
	MAD               float64 // 全局平均绝对误差（0..255）
	ChangedRatio      float64 // 全局差异超过阈值的网格占比（0..1），用于捕捉平滑翻页尾段与逐字打字机文本
	HasFocus          bool
	FocusMAD          float64 // 重点权重区内的平均绝对误差（0..255）
	FocusChangedRatio float64 // 重点权重区内的变化网格占比（0..1）
}

// ComputeWeightedFrameDiff 计算全图及可选归一化重点权重区 [x, y, w, h] (0..1) 内的灰度签名差异。
func ComputeWeightedFrameDiff(a, b [FrameSigEdge * FrameSigEdge]uint8, hasFocus bool, fx, fy, fw, fh float64) FrameDiffMetrics {
	m := ComputeFrameDiff(a, b)
	if !hasFocus || fw <= 0 || fh <= 0 {
		return m
	}
	clampCell := func(v int) int {
		if v < 0 {
			return 0
		}
		if v >= FrameSigEdge {
			return FrameSigEdge - 1
		}
		return v
	}
	x1 := clampCell(int(math.Floor(fx * FrameSigEdge)))
	y1 := clampCell(int(math.Floor(fy * FrameSigEdge)))
	x2 := clampCell(int(math.Ceil((fx+fw)*FrameSigEdge)) - 1)
	y2 := clampCell(int(math.Ceil((fy+fh)*FrameSigEdge)) - 1)
	if x2 < x1 {
		x2 = x1
	}
	if y2 < y1 {
		y2 = y1
	}

	var (
		sum     int
		changed int
		count   int
	)
	for gy := y1; gy <= y2; gy++ {
		row := gy * FrameSigEdge
		for gx := x1; gx <= x2; gx++ {
			d := int(a[row+gx]) - int(b[row+gx])
			if d < 0 {
				d = -d
			}
			sum += d
			if d > frameCellChangedDelta {
				changed++
			}
			count++
		}
	}
	if count == 0 {
		return m
	}
	m.HasFocus = true
	m.FocusMAD = float64(sum) / float64(count)
	m.FocusChangedRatio = float64(changed) / float64(count)
	return m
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

	if err = jpeg.Encode(&buf, work, &jpeg.Options{Quality: 92}); err != nil {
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

// FindContentBounds 自动检测并裁掉四周面积显著（>=10%）的纯色空白边缘（如宽屏浏览器的灰白留白）。
// 返回相对于 img.Bounds() 的有效内容矩形；若无可裁剪留白则返回原 bounds。
func FindContentBounds(img *image.RGBA) image.Rectangle {
	if img == nil || img.Bounds().Empty() {
		return image.Rectangle{}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 160 || h < 160 {
		return b
	}

	stepX := max(1, w/64)
	stepY := max(1, h/64)

	pixelAt := func(x, y int) (int, int, int) {
		i := (y-img.Rect.Min.Y)*img.Stride + (x-img.Rect.Min.X)*4
		return int(img.Pix[i]), int(img.Pix[i+1]), int(img.Pix[i+2])
	}

	isMarginRow := func(y, r0, g0, b0 int) bool {
		row := (y - img.Rect.Min.Y) * img.Stride
		for x := b.Min.X; x < b.Max.X; x += stepX {
			i := row + (x-img.Rect.Min.X)*4
			if absInt(int(img.Pix[i])-r0) > 16 || absInt(int(img.Pix[i+1])-g0) > 16 || absInt(int(img.Pix[i+2])-b0) > 16 {
				return false
			}
		}
		return true
	}

	isMarginCol := func(x, yMin, yMax, r0, g0, b0 int) bool {
		colOff := (x - img.Rect.Min.X) * 4
		for y := yMin; y < yMax; y += stepY {
			i := (y-img.Rect.Min.Y)*img.Stride + colOff
			if absInt(int(img.Pix[i])-r0) > 16 || absInt(int(img.Pix[i+1])-g0) > 16 || absInt(int(img.Pix[i+2])-b0) > 16 {
				return false
			}
		}
		return true
	}

	topR, topG, topB := pixelAt(b.Min.X, b.Min.Y)
	y1 := b.Min.Y
	for y1 < b.Max.Y && isMarginRow(y1, topR, topG, topB) {
		y1++
	}
	botR, botG, botB := pixelAt(b.Min.X, b.Max.Y-1)
	y2 := b.Max.Y - 1
	for y2 > y1 && isMarginRow(y2, botR, botG, botB) {
		y2--
	}
	if y2-y1 < 120 {
		return b
	}

	leftR, leftG, leftB := pixelAt(b.Min.X, y1)
	x1 := b.Min.X
	for x1 < b.Max.X && isMarginCol(x1, y1, y2+1, leftR, leftG, leftB) {
		x1++
	}
	rightR, rightG, rightB := pixelAt(b.Max.X-1, y1)
	x2 := b.Max.X - 1
	for x2 > x1 && isMarginCol(x2, y1, y2+1, rightR, rightG, rightB) {
		x2--
	}
	if x2-x1 < 120 {
		return b
	}

	const pad = 8
	cropped := image.Rect(x1-pad, y1-pad, x2+1+pad, y2+1+pad).Intersect(b)
	if cropped.Dx() < 120 || cropped.Dy() < 120 {
		return b
	}
	// 仅当裁剪掉 >= 10% 面积时才启用，避免无意义的细微裁切。
	if float64(cropped.Dx()*cropped.Dy()) > float64(w*h)*0.90 {
		return b
	}
	return cropped
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
