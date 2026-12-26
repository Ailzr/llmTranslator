package overlay

import "image"

// RGBAToPremultipliedBGRA 将 *image.RGBA 像素转换为 Windows UpdateLayeredWindow 所需的
// 预乘 Alpha BGRA 字节序。目标切片长度至少为 w*h*4。
func RGBAToPremultipliedBGRA(src *image.RGBA, dst []byte) {
	if src == nil {
		return
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	need := w * h * 4
	if w <= 0 || h <= 0 || len(dst) < need {
		return
	}

	for y := 0; y < h; y++ {
		srcRow := (y) * src.Stride
		dstRow := y * w * 4
		for x := 0; x < w; x++ {
			si := srcRow + x*4
			di := dstRow + x*4
			r := src.Pix[si]
			g := src.Pix[si+1]
			bl := src.Pix[si+2]
			a := src.Pix[si+3]
			// 防御性钳制，确保预乘格式满足 R,G,B <= A，避免 DWM 合成伪影。
			if r > a {
				r = a
			}
			if g > a {
				g = a
			}
			if bl > a {
				bl = a
			}
			dst[di] = bl
			dst[di+1] = g
			dst[di+2] = r
			dst[di+3] = a
		}
	}
}
