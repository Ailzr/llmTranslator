package detector

import (
	"image"
	"image/color"
	"image/draw"
	"strconv"
)

var somPalette = []color.RGBA{
	{R: 239, G: 68, B: 68, A: 255},  // red
	{R: 37, G: 99, B: 235, A: 255},  // blue
	{R: 22, G: 163, B: 74, A: 255},  // green
	{R: 234, G: 88, B: 12, A: 255},  // orange
	{R: 147, G: 51, B: 234, A: 255}, // purple
	{R: 13, G: 148, B: 136, A: 255}, // teal
}

// 5x7 crisp bitmap digits (0-9) for dependency-free Set-of-Mark badges.
var digitGlyphs5x7 = [10][7]uint8{
	{0b01110, 0b10001, 0b10011, 0b10101, 0b11001, 0b10001, 0b01110}, // 0
	{0b00100, 0b01100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110}, // 1
	{0b01110, 0b10001, 0b00001, 0b00110, 0b01000, 0b10000, 0b11111}, // 2
	{0b11110, 0b00001, 0b00001, 0b01110, 0b00001, 0b00001, 0b11110}, // 3
	{0b00010, 0b00110, 0b01010, 0b10010, 0b11111, 0b00010, 0b00010}, // 4
	{0b11111, 0b10000, 0b11110, 0b00001, 0b00001, 0b10001, 0b01110}, // 5
	{0b01110, 0b10000, 0b11110, 0b10001, 0b10001, 0b10001, 0b01110}, // 6
	{0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b01000, 0b01000}, // 7
	{0b01110, 0b10001, 0b10001, 0b01110, 0b10001, 0b10001, 0b01110}, // 8
	{0b01110, 0b10001, 0b10001, 0b01111, 0b00001, 0b00001, 0b01110}, // 9
}

// DrawNumberedBoxes 在原图副本上绘制高对比度彩色编号框（Set-of-Mark），供 VLM 直接按编号输出译文。
// 绝不修改传入的 src 图像，确保后续擦除/底色采样不受标记颜色污染。
func DrawNumberedBoxes(src image.Image, boxes []Box) *image.RGBA {
	if src == nil || src.Bounds().Empty() {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	if len(boxes) == 0 {
		return dst
	}

	thick := 3
	if max(w, h) < 900 {
		thick = 2
	}
	scale := 3
	if max(w, h) >= 1600 {
		scale = 4
	} else if max(w, h) < 700 {
		scale = 2
	}

	for i, box := range boxes {
		col := somPalette[i%len(somPalette)]
		r := box.Rect.Intersect(dst.Bounds())
		if r.Empty() {
			continue
		}
		drawRectBorder(dst, r, col, thick)
	}

	// 角标统一在边框之后绘制，避免被相邻框线压住数字。
	for i, box := range boxes {
		col := somPalette[i%len(somPalette)]
		r := box.Rect.Intersect(dst.Bounds())
		if r.Empty() {
			continue
		}
		label := strconv.Itoa(box.ID)
		drawNumberBadge(dst, r, label, col, scale)
	}
	return dst
}

func drawRectBorder(dst *image.RGBA, r image.Rectangle, col color.RGBA, thick int) {
	b := dst.Bounds()
	for t := 0; t < thick; t++ {
		yTop := r.Min.Y + t
		yBot := r.Max.Y - 1 - t
		for x := r.Min.X; x < r.Max.X; x++ {
			if image.Pt(x, yTop).In(b) {
				dst.SetRGBA(x, yTop, col)
			}
			if image.Pt(x, yBot).In(b) {
				dst.SetRGBA(x, yBot, col)
			}
		}
		xLeft := r.Min.X + t
		xRight := r.Max.X - 1 - t
		for y := r.Min.Y; y < r.Max.Y; y++ {
			if image.Pt(xLeft, y).In(b) {
				dst.SetRGBA(xLeft, y, col)
			}
			if image.Pt(xRight, y).In(b) {
				dst.SetRGBA(xRight, y, col)
			}
		}
	}
}

func drawNumberBadge(dst *image.RGBA, rect image.Rectangle, label string, bg color.RGBA, scale int) {
	b := dst.Bounds()
	padX := scale * 2
	padY := scale
	charW := 5 * scale
	charH := 7 * scale
	gap := scale
	textW := len(label)*charW + max(0, len(label)-1)*gap
	badgeW := textW + padX*2
	badgeH := charH + padY*2

	x1 := rect.Min.X
	y1 := rect.Min.Y - badgeH
	if y1 < b.Min.Y {
		y1 = rect.Min.Y
	}
	if x1+badgeW > b.Max.X {
		x1 = max(b.Min.X, b.Max.X-badgeW)
	}
	badgeRect := image.Rect(x1, y1, x1+badgeW, y1+badgeH).Intersect(b)
	if badgeRect.Empty() {
		return
	}

	// 填充底色并加一圈白描边，保证在黑白漫画背景下都极易辨认。
	draw.Draw(dst, badgeRect, image.NewUniform(bg), image.Point{}, draw.Src)
	drawRectBorder(dst, badgeRect, color.RGBA{R: 255, G: 255, B: 255, A: 255}, 1)

	fg := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	curX := badgeRect.Min.X + padX
	curY := badgeRect.Min.Y + padY
	for _, ch := range label {
		if ch < '0' || ch > '9' {
			curX += charW + gap
			continue
		}
		glyph := digitGlyphs5x7[ch-'0']
		for row := 0; row < 7; row++ {
			bits := glyph[row]
			for col := 0; col < 5; col++ {
				if (bits & (1 << (4 - col))) == 0 {
					continue
				}
				for sy := 0; sy < scale; sy++ {
					py := curY + row*scale + sy
					for sx := 0; sx < scale; sx++ {
						px := curX + col*scale + sx
						if image.Pt(px, py).In(b) {
							dst.SetRGBA(px, py, fg)
						}
					}
				}
			}
		}
		curX += charW + gap
	}
}
