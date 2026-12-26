package detector

import (
	"image"
	"math"
	"sort"

	"golang.org/x/image/draw"
)

const (
	minScoreBubble     = float32(0.45)
	minScoreTextBubble = float32(0.35)
	minScoreTextFree   = float32(0.50)
	nmsIoUThresh       = 0.45
	containThresh      = 0.85
	mergeOverlapThresh = 0.20
	maxDetectedBoxes   = 40
)

// PreprocessStretchRGB 将任意图像直接双线性拉伸至 640×640，并转为 NCHW float32 [0..1] RGB 张量（无均值/方差归一化）。
// 与 ogkalu RT-DETR-v2 的 preprocessor_config.json 及训练方式严格一致。
func PreprocessStretchRGB(src image.Image) []float32 {
	out := make([]float32, 3*InputSize*InputSize)
	if src == nil || src.Bounds().Empty() {
		return out
	}
	dst := image.NewRGBA(image.Rect(0, 0, InputSize, InputSize))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)

	plane := InputSize * InputSize
	const inv255 = float32(1.0 / 255.0)
	for y := 0; y < InputSize; y++ {
		rowOff := y * dst.Stride
		dstRow := y * InputSize
		for x := 0; x < InputSize; x++ {
			i := rowOff + x*4
			idx := dstRow + x
			out[idx] = float32(dst.Pix[i]) * inv255
			out[plane+idx] = float32(dst.Pix[i+1]) * inv255
			out[2*plane+idx] = float32(dst.Pix[i+2]) * inv255
		}
	}
	return out
}

// PostprocessDetections 过滤文字框、执行类别无关 NMS 与嵌套去重，
// 合并被模型拆分的同一气泡/重叠文字框，并按日漫自然阅读顺序编号（1..N）。
func PostprocessDetections(raw []RawDetection, imgBounds image.Rectangle) []Box {
	if len(raw) == 0 || imgBounds.Empty() {
		return nil
	}
	w, h := imgBounds.Dx(), imgBounds.Dy()
	clampBox := func(x1, y1, x2, y2 float32) image.Rectangle {
		ix1 := clampInt(int(math.Floor(float64(x1))), 0, w)
		iy1 := clampInt(int(math.Floor(float64(y1))), 0, h)
		ix2 := clampInt(int(math.Ceil(float64(x2))), 0, w)
		iy2 := clampInt(int(math.Ceil(float64(y2))), 0, h)
		if ix1 > ix2 {
			ix1, ix2 = ix2, ix1
		}
		if iy1 > iy2 {
			iy1, iy2 = iy2, iy1
		}
		return image.Rect(ix1, iy1, ix2, iy2)
	}

	bubbles := make([]Box, 0, 16)
	texts := make([]Box, 0, len(raw))
	for _, d := range raw {
		rect := clampBox(d.X1, d.Y1, d.X2, d.Y2)
		if rect.Dx() < 12 || rect.Dy() < 12 || rect.Dx()*rect.Dy() < 220 {
			continue
		}
		switch d.Class {
		case ClassBubble:
			if d.Score >= minScoreBubble {
				bubbles = append(bubbles, Box{Class: d.Class, Score: d.Score, Rect: rect})
			}
		case ClassTextBubble:
			if d.Score >= minScoreTextBubble {
				texts = append(texts, Box{Class: d.Class, Score: d.Score, Rect: rect})
			}
		case ClassTextFree:
			// 对话外文字提高置信度下限，减少低分拟声词/浏览器 UI 误框。
			if d.Score >= minScoreTextFree {
				texts = append(texts, Box{Class: d.Class, Score: d.Score, Rect: rect})
			}
		}
	}
	if len(texts) == 0 {
		return nil
	}

	bubbles = nmsBoxes(bubbles, 0.50)

	// 优先保留更高置信度；分差极小时优先保留 text_bubble（气泡内对话更贴合文字区域）。
	sort.Slice(texts, func(i, j int) bool {
		diff := texts[i].Score - texts[j].Score
		if diff > 0.05 || diff < -0.05 {
			return texts[i].Score > texts[j].Score
		}
		if texts[i].Class != texts[j].Class {
			return texts[i].Class == ClassTextBubble
		}
		return texts[i].Score > texts[j].Score
	})

	kept := make([]Box, 0, len(texts))
	for _, cand := range texts {
		duplicate := false
		for _, prev := range kept {
			if rectIoU(cand.Rect, prev.Rect) >= nmsIoUThresh {
				duplicate = true
				break
			}
			// 若较小框 85% 以上面积被已保留框包含（典型为同一气泡内 text_bubble 与 text_free 重叠），去重。
			if overlapOverMin(cand.Rect, prev.Rect) >= containThresh {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		kept = append(kept, cand)
		if len(kept) >= maxDetectedBoxes {
			break
		}
	}

	kept = mergeSplitAndOverlappingBoxes(kept, bubbles)

	SortMangaReadingOrder(kept, h)
	for i := range kept {
		kept[i].ID = i + 1
	}
	return kept
}

func nmsBoxes(boxes []Box, iouThresh float64) []Box {
	if len(boxes) <= 1 {
		return boxes
	}
	sort.Slice(boxes, func(i, j int) bool {
		return boxes[i].Score > boxes[j].Score
	})
	out := make([]Box, 0, len(boxes))
	for _, cand := range boxes {
		dup := false
		for _, prev := range out {
			if rectIoU(cand.Rect, prev.Rect) >= iouThresh {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, cand)
		}
	}
	return out
}

func enclosingBubbleIndex(textRect image.Rectangle, bubbles []Box) int {
	bestIdx := -1
	bestArea := 0
	textArea := float64(textRect.Dx() * textRect.Dy())
	if textArea <= 0 {
		return -1
	}
	for i, b := range bubbles {
		inter := textRect.Intersect(b.Rect)
		if inter.Empty() {
			continue
		}
		if float64(inter.Dx()*inter.Dy())/textArea < 0.70 {
			continue
		}
		area := b.Rect.Dx() * b.Rect.Dy()
		if bestIdx == -1 || area < bestArea {
			bestIdx = i
			bestArea = area
		}
	}
	return bestIdx
}

func rectMinGap(a, b image.Rectangle) int {
	gx := 0
	if a.Max.X < b.Min.X {
		gx = b.Min.X - a.Max.X
	} else if b.Max.X < a.Min.X {
		gx = a.Min.X - b.Max.X
	}
	gy := 0
	if a.Max.Y < b.Min.Y {
		gy = b.Min.Y - a.Max.Y
	} else if b.Max.Y < a.Min.Y {
		gy = a.Min.Y - b.Max.Y
	}
	if gx > gy {
		return gx
	}
	return gy
}

func mergeSplitAndOverlappingBoxes(texts, bubbles []Box) []Box {
	if len(texts) <= 1 {
		return texts
	}
	out := make([]Box, len(texts))
	copy(out, texts)

	merged := true
	for merged {
		merged = false
		for i := 0; i < len(out); i++ {
			bi := enclosingBubbleIndex(out[i].Rect, bubbles)
			for j := i + 1; j < len(out); j++ {
				shouldMerge := false
				// 规则 1：两个文字框显著重叠（>=20% 较小框面积），直接合并为单一覆盖框避免译文打架。
				if overlapOverMin(out[i].Rect, out[j].Rect) >= mergeOverlapThresh {
					shouldMerge = true
				} else if bi >= 0 && bi == enclosingBubbleIndex(out[j].Rect, bubbles) {
					// 规则 2：落在同一个 speech bubble 气泡容器内且相邻极近（典型如被拆开的多列日文台词）。
					shortSide := min(min(out[i].Rect.Dx(), out[i].Rect.Dy()), min(out[j].Rect.Dx(), out[j].Rect.Dy()))
					maxGap := max(12, shortSide/3)
					if rectMinGap(out[i].Rect, out[j].Rect) <= maxGap {
						shouldMerge = true
					}
				}
				if !shouldMerge {
					continue
				}
				out[i].Rect = out[i].Rect.Union(out[j].Rect)
				if out[j].Score > out[i].Score {
					out[i].Score = out[j].Score
				}
				if out[j].Class == ClassTextBubble {
					out[i].Class = ClassTextBubble
				}
				out = append(out[:j], out[j+1:]...)
				merged = true
				break
			}
			if merged {
				break
			}
		}
	}
	return out
}

// SortMangaReadingOrder 按大致行带从上到下、同行带内从右到左排列（贴合日漫阅读顺序）。
func SortMangaReadingOrder(boxes []Box, pageH int) {
	if len(boxes) <= 1 {
		return
	}
	bandH := max(60, pageH/7)
	sort.SliceStable(boxes, func(i, j int) bool {
		yi := (boxes[i].Rect.Min.Y + boxes[i].Rect.Max.Y) / 2
		yj := (boxes[j].Rect.Min.Y + boxes[j].Rect.Max.Y) / 2
		bi := yi / bandH
		bj := yj / bandH
		if bi != bj {
			return bi < bj
		}
		xi := (boxes[i].Rect.Min.X + boxes[i].Rect.Max.X) / 2
		xj := (boxes[j].Rect.Min.X + boxes[j].Rect.Max.X) / 2
		if xi != xj {
			return xi > xj
		}
		return yi < yj
	})
}

func rectIoU(a, b image.Rectangle) float64 {
	inter := a.Intersect(b)
	if inter.Empty() {
		return 0
	}
	interArea := float64(inter.Dx() * inter.Dy())
	unionArea := float64(a.Dx()*a.Dy()+b.Dx()*b.Dy()) - interArea
	if unionArea <= 0 {
		return 0
	}
	return interArea / unionArea
}

func overlapOverMin(a, b image.Rectangle) float64 {
	inter := a.Intersect(b)
	if inter.Empty() {
		return 0
	}
	minArea := float64(min(a.Dx()*a.Dy(), b.Dx()*b.Dy()))
	if minArea <= 0 {
		return 0
	}
	return float64(inter.Dx()*inter.Dy()) / minArea
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
