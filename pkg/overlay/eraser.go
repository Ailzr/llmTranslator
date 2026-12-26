package overlay

import (
	"image"
	"image/color"
)

type rgbAccum struct {
	r, g, b int
	count   int
}

// RefineBubbleRect 分析 VLM 给出的粗略框内像素：
// 1. 通过主色直方图提取气泡/对话框内部真实底色（避免外框 2px 采样误踩黑边或灰底）；
// 2. 剔除边缘空白与贯通边框线，将框体收紧贴合到实际文字墨迹（绝不超出 rawRect）；
// 返回收紧后的矩形、主底色、是否为浅色背景，以及框内是否确实存在非背景文字墨迹。
func RefineBubbleRect(src *image.RGBA, rawRect image.Rectangle) (image.Rectangle, color.NRGBA, bool, bool) {
	if src == nil || src.Bounds().Empty() {
		return rawRect, color.NRGBA{R: 20, G: 22, B: 28, A: 255}, false, true
	}
	sb := src.Bounds()
	origin := sb.Min
	clamped := rawRect.Add(origin).Intersect(sb)
	if clamped.Empty() {
		return image.Rectangle{}, color.NRGBA{R: 20, G: 22, B: 28, A: 255}, false, false
	}
	if clamped.Dx() < 12 || clamped.Dy() < 12 {
		col, isLight := SampleRegionBackground(src, rawRect)
		return clamped.Sub(origin), col, isLight, true
	}

	bgCol, isLight := dominantInteriorColor(src, clamped)
	trimmed, hasInk := trimRectToInk(src, clamped, bgCol)
	return trimmed.Sub(origin), bgCol, isLight, hasInk
}

func dominantInteriorColor(src *image.RGBA, rect image.Rectangle) (color.NRGBA, bool) {
	inner := rect
	if rect.Dx() > 10 && rect.Dy() > 10 {
		inner = image.Rect(rect.Min.X+2, rect.Min.Y+2, rect.Max.X-2, rect.Max.Y-2)
	}
	stepX := max(1, inner.Dx()/48)
	stepY := max(1, inner.Dy()/48)

	buckets := make(map[uint16]rgbAccum, 32)
	var bestKey uint16
	bestCount := 0

	for y := inner.Min.Y; y < inner.Max.Y; y += stepY {
		row := (y - src.Rect.Min.Y) * src.Stride
		for x := inner.Min.X; x < inner.Max.X; x += stepX {
			i := row + (x-src.Rect.Min.X)*4
			r := src.Pix[i]
			g := src.Pix[i+1]
			b := src.Pix[i+2]
			key := (uint16(r>>4) << 8) | (uint16(g>>4) << 4) | uint16(b>>4)
			acc := buckets[key]
			acc.r += int(r)
			acc.g += int(g)
			acc.b += int(b)
			acc.count++
			buckets[key] = acc
			if acc.count > bestCount {
				bestCount = acc.count
				bestKey = key
			}
		}
	}

	if bestCount == 0 {
		return SampleRegionBackground(src, rect)
	}
	best := buckets[bestKey]
	col := color.NRGBA{
		R: uint8(best.r / best.count),
		G: uint8(best.g / best.count),
		B: uint8(best.b / best.count),
		A: 255,
	}
	lum := 0.299*float64(col.R) + 0.587*float64(col.G) + 0.114*float64(col.B)
	return col, lum >= 140
}

func maxChannelDist(r, g, b uint8, bg color.NRGBA) int {
	dr := int(r) - int(bg.R)
	if dr < 0 {
		dr = -dr
	}
	dg := int(g) - int(bg.G)
	if dg < 0 {
		dg = -dg
	}
	db := int(b) - int(bg.B)
	if db < 0 {
		db = -db
	}
	return max(dr, dg, db)
}

func trimRectToInk(src *image.RGBA, rect image.Rectangle, bg color.NRGBA) (image.Rectangle, bool) {
	const inkThresh = 48
	w, h := rect.Dx(), rect.Dy()

	rowInkCount := func(y, xMin, xMax int) int {
		row := (y - src.Rect.Min.Y) * src.Stride
		n := 0
		for x := xMin; x < xMax; x++ {
			i := row + (x-src.Rect.Min.X)*4
			if maxChannelDist(src.Pix[i], src.Pix[i+1], src.Pix[i+2], bg) >= inkThresh {
				n++
			}
		}
		return n
	}

	colInkCount := func(x, yMin, yMax int) int {
		colOff := (x - src.Rect.Min.X) * 4
		n := 0
		for y := yMin; y < yMax; y++ {
			i := (y-src.Rect.Min.Y)*src.Stride + colOff
			if maxChannelDist(src.Pix[i], src.Pix[i+1], src.Pix[i+2], bg) >= inkThresh {
				n++
			}
		}
		return n
	}

	minRowPx := 2
	if w < 24 {
		minRowPx = 1
	}
	// 先从外缘剥离空白行与贯通 70% 以上的实线分镜框线，避免涂盖漫画黑框。
	skipEdgeRow := func(y int) bool {
		c := rowInkCount(y, rect.Min.X, rect.Max.X)
		return c < minRowPx || float64(c) > float64(w)*0.70
	}
	skipEdgeCol := func(x int) bool {
		c := colInkCount(x, rect.Min.Y, rect.Max.Y)
		minColPx := 2
		if h < 24 {
			minColPx = 1
		}
		return c < minColPx || float64(c) > float64(h)*0.70
	}

	y1 := rect.Min.Y
	for y1 < rect.Max.Y && skipEdgeRow(y1) {
		y1++
	}
	y2 := rect.Max.Y - 1
	for y2 > y1 && skipEdgeRow(y2) {
		y2--
	}
	if y1 >= y2 {
		return rect, false
	}

	x1 := rect.Min.X
	for x1 < rect.Max.X && skipEdgeCol(x1) {
		x1++
	}
	x2 := rect.Max.X - 1
	for x2 > x1 && skipEdgeCol(x2) {
		x2--
	}
	if x1 >= x2 {
		return rect, false
	}

	// 再在剥离外框后的区域内收紧空余白边（此步不把竖线笔画当成边框）。
	spanY := y2 + 1 - y1
	minColPx := 2
	if spanY < 24 {
		minColPx = 1
	}
	for x1 < x2 && colInkCount(x1, y1, y2+1) < minColPx {
		x1++
	}
	for x2 > x1 && colInkCount(x2, y1, y2+1) < minColPx {
		x2--
	}

	// 在文字实际墨迹外仅留 5px 呼吸边距，并严格钳制在原 VLM 框内。
	const pad = 5
	refined := image.Rect(x1-pad, y1-pad, x2+1+pad, y2+1+pad).Intersect(rect)
	if refined.Dx() < 12 || refined.Dy() < 12 {
		return rect, false
	}
	return refined, true
}
