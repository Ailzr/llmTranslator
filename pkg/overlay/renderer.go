package overlay

import (
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"image"
	"image/color"
	"llmTranslator/pkg/llm"
	"math"
	"sort"
	"strings"
	"sync"
	"unicode"
)

const (
	FreeTextTranslucentOutline = "translucent_outline"
	FreeTextOutline            = "outline"
	FreeTextSkip               = "skip"
	FreeTextOpaque             = "opaque"
)

// RenderOptions 控制覆盖层透明度、字体缩放、自定义字体路径与无气泡文字样式。
type RenderOptions struct {
	Opacity       float32
	FontScale     float32
	FontPath      string
	FreeTextStyle string
}

func normalizeRenderOpts(opts RenderOptions) RenderOptions {
	if opts.Opacity <= 0 {
		opts.Opacity = 0.92
	} else if opts.Opacity < 0.5 {
		opts.Opacity = 0.5
	} else if opts.Opacity > 1.0 {
		opts.Opacity = 1.0
	}
	if opts.FontScale <= 0 {
		opts.FontScale = 1.0
	} else if opts.FontScale < 0.7 {
		opts.FontScale = 0.7
	} else if opts.FontScale > 1.6 {
		opts.FontScale = 1.6
	}
	switch opts.FreeTextStyle {
	case FreeTextTranslucentOutline, FreeTextOutline, FreeTextSkip, FreeTextOpaque:
	default:
		opts.FreeTextStyle = FreeTextTranslucentOutline
	}
	return opts
}

// Renderer 将原位译文块、字幕 HUD 或状态角标绘制到透明 *image.RGBA 图层。
type Renderer struct {
	mu    sync.Mutex
	fonts *FontCache
}

func NewRenderer() *Renderer {
	return &Renderer{
		fonts: NewFontCache(),
	}
}

// SampleRegionBackground 采样矩形四周 2px 边框像素的中值颜色，用于漫画白底气泡与游戏深色框自适应配色。
// 返回颜色及是否为浅色背景（L >= 140）。
func SampleRegionBackground(src *image.RGBA, box image.Rectangle) (color.NRGBA, bool) {
	if src == nil || src.Bounds().Empty() {
		return color.NRGBA{R: 20, G: 22, B: 28, A: 255}, false
	}
	sb := src.Bounds()
	clamped := box.Add(sb.Min).Intersect(sb)
	if clamped.Empty() {
		return color.NRGBA{R: 20, G: 22, B: 28, A: 255}, false
	}

	var rs, gs, bs []int
	addPx := func(x, y int) {
		if x < sb.Min.X || x >= sb.Max.X || y < sb.Min.Y || y >= sb.Max.Y {
			return
		}
		c := src.RGBAAt(x, y)
		rs = append(rs, int(c.R))
		gs = append(gs, int(c.G))
		bs = append(bs, int(c.B))
	}

	stepX := max(1, clamped.Dx()/24)
	stepY := max(1, clamped.Dy()/24)

	for ring := 0; ring < 2; ring++ {
		top := clamped.Min.Y + ring
		bot := clamped.Max.Y - 1 - ring
		left := clamped.Min.X + ring
		right := clamped.Max.X - 1 - ring
		if top > bot || left > right {
			break
		}
		for x := left; x <= right; x += stepX {
			addPx(x, top)
			if bot != top {
				addPx(x, bot)
			}
		}
		for y := top + stepY; y < bot; y += stepY {
			addPx(left, y)
			if right != left {
				addPx(right, y)
			}
		}
	}

	if len(rs) == 0 {
		return color.NRGBA{R: 20, G: 22, B: 28, A: 255}, false
	}
	sort.Ints(rs)
	sort.Ints(gs)
	sort.Ints(bs)
	mid := len(rs) / 2
	col := color.NRGBA{
		R: uint8(rs[mid]),
		G: uint8(gs[mid]),
		B: uint8(bs[mid]),
		A: 255,
	}
	lum := 0.299*float64(col.R) + 0.587*float64(col.G) + 0.114*float64(col.B)
	return col, lum >= 140
}

func isLeadingForbiddenPunct(r rune) bool {
	switch r {
	case '，', '。', '！', '？', '、', '；', '：', '”', '’', '）', '】', '》', '』', '」', '…', '—', '.', ',', '!', '?', ';', ':', ')', ']', '}':
		return true
	}
	return false
}

// WrapText 根据指定字体与最大像素宽度对文本自动换行，兼顾 CJK 按字换行与短英文单词完整性。
func WrapText(face font.Face, text string, maxWidth int) []string {
	if text == "" {
		return nil
	}
	if maxWidth <= 10 {
		maxWidth = 10
	}
	maxW := fixed.I(maxWidth)
	var lines []string

	paragraphs := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, para := range paragraphs {
		if para == "" {
			lines = append(lines, "")
			continue
		}
		tokens := tokenizeForWrap(para)
		var cur strings.Builder
		var curW fixed.Int26_6

		for _, tok := range tokens {
			tokW := font.MeasureString(face, tok)
			if cur.Len() > 0 && curW+tokW > maxW {
				// 尽量避免行首标点：若只是单个标点，允许轻微挤在本行末尾。
				tr := []rune(tok)
				if len(tr) == 1 && isLeadingForbiddenPunct(tr[0]) && curW+tokW <= maxW+fixed.I(16) {
					cur.WriteString(tok)
					curW += tokW
					continue
				}
				lines = append(lines, strings.TrimRight(cur.String(), " "))
				cur.Reset()
				curW = 0
				tok = strings.TrimLeft(tok, " ")
				if tok == "" {
					continue
				}
				tokW = font.MeasureString(face, tok)
			}

			// 若单个长英文词超过行宽，则按字符强制拆分。
			if cur.Len() == 0 && tokW > maxW && len([]rune(tok)) > 1 {
				for _, r := range tok {
					rs := string(r)
					rw := font.MeasureString(face, rs)
					if cur.Len() > 0 && curW+rw > maxW {
						lines = append(lines, cur.String())
						cur.Reset()
						curW = 0
					}
					cur.WriteRune(r)
					curW += rw
				}
				continue
			}

			cur.WriteString(tok)
			curW += tokW
		}
		if cur.Len() > 0 {
			lines = append(lines, strings.TrimRight(cur.String(), " "))
		}
	}
	return lines
}

func tokenizeForWrap(s string) []string {
	var tokens []string
	var asciiBuf strings.Builder
	flushASCII := func() {
		if asciiBuf.Len() > 0 {
			tokens = append(tokens, asciiBuf.String())
			asciiBuf.Reset()
		}
	}

	for _, r := range s {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '-') {
			asciiBuf.WriteRune(r)
			continue
		}
		flushASCII()
		tokens = append(tokens, string(r))
	}
	flushASCII()
	return tokens
}

// RenderStatusPill 在透明 w×h 画布的顶部居中视野区绘制半透明状态提示胶囊（如“翻译中... 2s”）。
func (r *Renderer) RenderStatusPill(w, h int, label string, opts RenderOptions) *image.RGBA {
	return r.RenderStatusPillColored(w, h, label, color.NRGBA{R: 56, G: 189, B: 248, A: 255}, opts)
}

// RenderStatusPillColored 绘制带彩色状态指示圆点的顶部居中胶囊提示，避免全屏窗口下跑到右上角控制按钮区域被忽略。
func (r *Renderer) RenderStatusPillColored(w, h int, label string, dotColor color.NRGBA, opts RenderOptions) *image.RGBA {
	if w <= 0 || h <= 0 {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	r.DrawStatusPillOn(dst, label, dotColor, opts)
	return dst
}

// RenderStatusPillBounded 仅分配胶囊自身的紧凑透明画布并返回对应屏幕物理矩形，
// 避免全屏游戏下为了展示小提示胶囊而反复上传 2K/4K 透明图层诱发 DWM 闪烁。
func (r *Renderer) RenderStatusPillBounded(targetRect image.Rectangle, label string, dotColor color.NRGBA, opts RenderOptions) (image.Rectangle, *image.RGBA) {
	w, h := targetRect.Dx(), targetRect.Dy()
	if w <= 0 || h <= 0 || strings.TrimSpace(label) == "" {
		return image.Rectangle{}, nil
	}
	opts = normalizeRenderOpts(opts)

	r.mu.Lock()
	defer r.mu.Unlock()

	fontSize := max(14, int(math.Round(16*float64(opts.FontScale))))
	face := r.fonts.FaceForSize(fontSize, opts.FontPath)
	relRect, ok := computeStatusPillLayout(w, h, label, face)
	if !ok {
		return image.Rectangle{}, nil
	}

	const pad = 2
	pw := relRect.Dx() + pad*2
	ph := relRect.Dy() + pad*2
	dst := image.NewRGBA(image.Rect(0, 0, pw, ph))
	drawStatusPillInRect(dst, image.Rect(pad, pad, pad+relRect.Dx(), pad+relRect.Dy()), face, label, dotColor)
	screenRect := image.Rect(
		targetRect.Min.X+relRect.Min.X-pad,
		targetRect.Min.Y+relRect.Min.Y-pad,
		targetRect.Min.X+relRect.Max.X+pad,
		targetRect.Min.Y+relRect.Max.Y+pad,
	)
	return screenRect, dst
}

// DrawStatusPillOn 在已有透明或已渲染译文块的画布顶部居中叠加状态提示胶囊。
func (r *Renderer) DrawStatusPillOn(dst *image.RGBA, label string, dotColor color.NRGBA, opts RenderOptions) {
	if dst == nil || dst.Bounds().Empty() || strings.TrimSpace(label) == "" {
		return
	}
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	opts = normalizeRenderOpts(opts)

	r.mu.Lock()
	defer r.mu.Unlock()

	fontSize := max(14, int(math.Round(16*float64(opts.FontScale))))
	face := r.fonts.FaceForSize(fontSize, opts.FontPath)
	rect, ok := computeStatusPillLayout(w, h, label, face)
	if !ok {
		return
	}
	drawStatusPillInRect(dst, rect, face, label, dotColor)
}

func computeStatusPillLayout(w, h int, label string, face font.Face) (image.Rectangle, bool) {
	tw := font.MeasureString(face, label).Ceil()
	metrics := face.Metrics()
	ascent := metrics.Ascent.Ceil()
	descent := metrics.Descent.Ceil()

	const (
		dotSize = 10
		dotGap  = 8
		padX    = 16
		padY    = 8
		margin  = 8
	)
	pillW := min(w-12, tw+padX*2+dotSize+dotGap)
	pillH := min(h-12, max(dotSize+padY*2, ascent+descent+padY*2))
	if pillW < 28 || pillH < 20 {
		return image.Rectangle{}, false
	}

	x1 := max(margin, (w-pillW)/2)
	x2 := min(w-margin, x1+pillW)
	y1 := clampInt(h/12, 16, 110)
	if y1+pillH > h-margin {
		y1 = max(margin, (h-pillH)/2)
	}
	y2 := min(h-margin, y1+pillH)
	return image.Rect(x1, y1, x2, y2), true
}

func drawStatusPillInRect(dst *image.RGBA, rect image.Rectangle, face font.Face, label string, dotColor color.NRGBA) {
	const (
		dotSize = 10
		dotGap  = 8
		padX    = 16
	)
	pillH := rect.Dy()
	bg := color.NRGBA{R: 15, G: 18, B: 26, A: 235}
	fillRoundedRect(dst, rect, float64(pillH)/2.0, bg)
	strokeRoundedRect(dst, rect, float64(pillH)/2.0, 1.2, color.NRGBA{R: 255, G: 255, B: 255, A: 72})

	dotX := rect.Min.X + padX
	dotY := rect.Min.Y + (rect.Dy()-dotSize)/2
	fillRoundedRect(dst, image.Rect(dotX, dotY, dotX+dotSize, dotY+dotSize), float64(dotSize)/2.0, dotColor)

	textRect := image.Rect(dotX+dotSize+dotGap, rect.Min.Y, rect.Max.X-padX, rect.Max.Y)
	textCol := color.NRGBA{R: 248, G: 250, B: 252, A: 255}
	drawSingleLineCentered(dst, textRect, face, label, textCol)
}

// RenderSubtitleHUD 在对话框区域绘制圆角半透明深色字幕卡，适合游戏对话框/字幕流式覆盖。
func (r *Renderer) RenderSubtitleHUD(w, h int, src *image.RGBA, text string, opts RenderOptions) *image.RGBA {
	if w <= 0 || h <= 0 {
		return nil
	}
	opts = normalizeRenderOpts(opts)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return dst
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	cardRect := image.Rect(0, 0, w, h)
	alpha := uint8(math.Round(255 * float64(opts.Opacity)))
	bg := color.NRGBA{R: 16, G: 18, B: 24, A: alpha}
	radius := min(16.0, float64(min(w, h))/6.0)
	fillRoundedRect(dst, cardRect, radius, bg)

	// 轻微边框增加在亮色背景下的层次感
	border := color.NRGBA{R: 255, G: 255, B: 255, A: uint8(min(70, int(alpha)/4))}
	strokeRoundedRect(dst, cardRect, radius, 1.0, border)

	padX := clampInt(w/28, 12, 24)
	padY := clampInt(h/18, 8, 18)
	inner := image.Rect(padX, padY, max(padX+10, w-padX), max(padY+10, h-padY))

	textCol := color.NRGBA{R: 248, G: 250, B: 252, A: 255}
	if _, isLight := SampleRegionBackground(src, cardRect); isLight && opts.Opacity < 0.72 {
		// 透明度较低且原图偏亮时增强遮罩以保证可读性
		fillRoundedRect(dst, cardRect, radius, color.NRGBA{R: 16, G: 18, B: 24, A: 190})
	}

	maxSize := max(14, int(math.Round(float64(clampInt(h/5, 16, 28))*float64(opts.FontScale))))
	minSize := 12
	face, lines, lineH := r.fitTextInBox(trimmed, inner.Dx(), inner.Dy(), minSize, maxSize, opts.FontPath)
	drawLinesCentered(dst, inner, face, lines, lineH, textCol)
	return dst
}

// RenderInPlaceBlocks 在完全透明的 w×h 画布上严格贴合各气泡/文本框原坐标采样底色并重绘译文，
// 不向外强行扩宽以免遮挡相邻漫画画面；狭长竖排日漫气泡自动切换为从右到左竖排中文排版。
func (r *Renderer) RenderInPlaceBlocks(w, h int, src *image.RGBA, blocks []llm.RegionBlock, opts RenderOptions) *image.RGBA {
	if w <= 0 || h <= 0 {
		return nil
	}
	opts = normalizeRenderOpts(opts)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if len(blocks) == 0 {
		return dst
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	canvasBounds := image.Rect(0, 0, w, h)
	prepared := make([]preparedBlock, 0, len(blocks))

	for _, blk := range blocks {
		text := strings.TrimSpace(blk.Text)
		if text == "" {
			continue
		}
		if blk.IsFreeText && opts.FreeTextStyle == FreeTextSkip {
			continue
		}
		x1 := int(math.Round(float64(blk.Box[0]) * float64(w) / 1000.0))
		y1 := int(math.Round(float64(blk.Box[1]) * float64(h) / 1000.0))
		x2 := int(math.Round(float64(blk.Box[2]) * float64(w) / 1000.0))
		y2 := int(math.Round(float64(blk.Box[3]) * float64(h) / 1000.0))

		rawRect := image.Rect(x1, y1, x2, y2).Intersect(canvasBounds)
		if rawRect.Empty() {
			continue
		}

		// 无气泡文字（ClassTextFree）在透明/半透明描边模式下直接使用检测器的紧凑文字框，
		// 避免把背景树林/砖墙误判为墨迹收紧或采样成白描边颜色。
		if blk.IsFreeText && opts.FreeTextStyle != FreeTextOpaque {
			sampled, isLight := SampleRegionBackground(src, rawRect)
			prepared = append(prepared, preparedBlock{
				rect:       rawRect,
				sampled:    sampled,
				isLight:    isLight,
				text:       text,
				isFreeText: true,
			})
			continue
		}

		// 智能收紧到文字实际墨迹并剔除漫画分镜框线；使用主色histogram避免踩边取错底色。
		rect, sampled, isLight, hasInk := RefineBubbleRect(src, rawRect)
		if rect.Empty() || (src != nil && !hasInk) {
			// 模型在纯空白留白区幻觉出的“幽灵框”不含任何原文墨迹，直接跳过以免悬浮遮挡留白。
			continue
		}
		prepared = append(prepared, preparedBlock{
			rect:       rect,
			sampled:    sampled,
			isLight:    isLight,
			text:       text,
			isFreeText: blk.IsFreeText,
		})
	}

	resolvePreparedOverlaps(prepared)

	for _, item := range prepared {
		rect := item.rect
		if rect.Dx() < 8 || rect.Dy() < 8 {
			continue
		}
		useFreeStyle := item.isFreeText && opts.FreeTextStyle != FreeTextOpaque

		var bgCol, fgCol, strokeCol color.NRGBA
		if useFreeStyle {
			if item.isLight {
				bgCol = blendFreeTextPillColor(item.sampled, color.NRGBA{R: 248, G: 248, B: 252}, 162)
				fgCol = color.NRGBA{R: 18, G: 18, B: 22, A: 255}
				strokeCol = color.NRGBA{R: 255, G: 255, B: 255, A: 245}
			} else {
				bgCol = blendFreeTextPillColor(item.sampled, color.NRGBA{R: 16, G: 18, B: 24}, 165)
				fgCol = color.NRGBA{R: 250, G: 250, B: 252, A: 255}
				strokeCol = color.NRGBA{R: 12, G: 14, B: 20, A: 240}
			}
			if opts.FreeTextStyle == FreeTextOutline {
				strokeCol.A = 255
			} else {
				radius := min(12.0, float64(min(rect.Dx(), rect.Dy()))*0.28)
				fillRoundedRect(dst, rect, radius, bgCol)
			}
		} else {
			// 原位替换层使用 100% 不透明底色，彻底消除白底黑字漫画原文透影残影。
			if item.isLight {
				bgCol = color.NRGBA{R: item.sampled.R, G: item.sampled.G, B: item.sampled.B, A: 255}
				fgCol = color.NRGBA{R: 20, G: 20, B: 24, A: 255}
			} else {
				bgCol = color.NRGBA{R: item.sampled.R, G: item.sampled.G, B: item.sampled.B, A: 255}
				fgCol = color.NRGBA{R: 248, G: 250, B: 252, A: 255}
			}
			radius := min(10.0, float64(min(rect.Dx(), rect.Dy()))*0.25)
			if item.isLight {
				// 浅色漫画气泡采用更柔和的椭圆圆角，减少方角探出气泡轮廓。
				radius = min(18.0, float64(min(rect.Dx(), rect.Dy()))*0.32)
			}
			fillRoundedRect(dst, rect, radius, bgCol)
		}

		padX := clampInt(rect.Dx()/18, 2, 7)
		padY := clampInt(rect.Dy()/18, 2, 7)
		if useFreeStyle {
			padX = clampInt(rect.Dx()/20, 2, 5)
			padY = clampInt(rect.Dy()/20, 2, 5)
		}
		inner := image.Rect(
			rect.Min.X+padX,
			rect.Min.Y+padY,
			max(rect.Min.X+padX+4, rect.Max.X-padX),
			max(rect.Min.Y+padY+4, rect.Max.Y-padY),
		).Intersect(rect)
		if inner.Empty() {
			continue
		}

		maxSize := max(10, int(math.Round(float64(clampInt(min(inner.Dx(), inner.Dy()), 14, 30))*float64(opts.FontScale))))
		if maxSize > 32 {
			maxSize = 32
		}
		if shouldRenderVertical(inner, item.text) {
			face, cols, colW, stepY := r.fitVerticalTextInBox(item.text, inner.Dx(), inner.Dy(), 8, maxSize, opts.FontPath)
			if useFreeStyle {
				drawOutlinedText(dst, inner, face, strokeCol, fgCol, func(mask *image.RGBA, white color.NRGBA) {
					drawVerticalColumnsCentered(mask, inner, face, cols, colW, stepY, white)
				})
				continue
			}
			drawVerticalColumnsCentered(dst, inner, face, cols, colW, stepY, fgCol)
			continue
		}
		face, lines, lineH := r.fitTextInBox(item.text, inner.Dx(), inner.Dy(), 8, maxSize, opts.FontPath)
		if useFreeStyle {
			drawOutlinedText(dst, inner, face, strokeCol, fgCol, func(mask *image.RGBA, white color.NRGBA) {
				drawLinesCentered(mask, inner, face, lines, lineH, white)
			})
			continue
		}
		drawLinesCentered(dst, inner, face, lines, lineH, fgCol)
	}

	return dst
}

type preparedBlock struct {
	rect       image.Rectangle
	sampled    color.NRGBA
	isLight    bool
	text       string
	isFreeText bool
}

// resolvePreparedOverlaps 沿重叠较浅的轴向居中拉开相邻覆盖框（保留 2px 缝隙），防止译文相互压盖。
func resolvePreparedOverlaps(items []preparedBlock) {
	const (
		halfGap = 1
		minSide = 14
	)
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			a, b := items[i].rect, items[j].rect
			inter := a.Intersect(b)
			if inter.Empty() {
				continue
			}
			if inter.Dx() <= inter.Dy() {
				mid := (inter.Min.X + inter.Max.X) / 2
				na, nb := a, b
				if a.Min.X+a.Max.X <= b.Min.X+b.Max.X {
					na.Max.X = mid - halfGap
					nb.Min.X = mid + halfGap
				} else {
					nb.Max.X = mid - halfGap
					na.Min.X = mid + halfGap
				}
				if na.Dx() >= minSide && nb.Dx() >= minSide {
					items[i].rect, items[j].rect = na, nb
				}
				continue
			}
			mid := (inter.Min.Y + inter.Max.Y) / 2
			na, nb := a, b
			if a.Min.Y+a.Max.Y <= b.Min.Y+b.Max.Y {
				na.Max.Y = mid - halfGap
				nb.Min.Y = mid + halfGap
			} else {
				nb.Max.Y = mid - halfGap
				na.Min.Y = mid + halfGap
			}
			if na.Dy() >= minSide && nb.Dy() >= minSide {
				items[i].rect, items[j].rect = na, nb
			}
		}
	}
}

func hasCJKRunes(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

func shouldRenderVertical(box image.Rectangle, text string) bool {
	if box.Dx() <= 0 || box.Dy() <= 0 {
		return false
	}
	return float64(box.Dy()) > float64(box.Dx())*1.45 && len([]rune(text)) >= 3 && hasCJKRunes(text)
}

func mapVerticalRune(r rune) rune {
	switch r {
	case '—', '–', '-':
		return '丨'
	case '…':
		return '︙'
	case '（':
		return '︵'
	case '）':
		return '︶'
	case '「':
		return '﹁'
	case '」':
		return '﹂'
	case '『':
		return '﹃'
	case '』':
		return '﹄'
	case '《':
		return '︽'
	case '》':
		return '︾'
	case '【':
		return '︻'
	case '】':
		return '︼'
	}
	return r
}

func splitVerticalColumns(text string, maxRows int) [][]rune {
	if maxRows < 1 {
		maxRows = 1
	}
	var cols [][]rune
	paragraphs := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, para := range paragraphs {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		var col []rune
		for _, r := range para {
			vr := mapVerticalRune(r)
			if len(col) >= maxRows && !isLeadingForbiddenPunct(r) {
				cols = append(cols, col)
				col = nil
			}
			col = append(col, vr)
		}
		if len(col) > 0 {
			cols = append(cols, col)
		}
	}
	return cols
}

func (r *Renderer) fitVerticalTextInBox(text string, boxW, boxH, minSize, maxSize int, fontPath string) (font.Face, [][]rune, int, int) {
	if maxSize < minSize {
		maxSize = minSize
	}
	var (
		lastFace font.Face
		lastCols [][]rune
		lastColW int
		lastStep int
	)
	for size := maxSize; size >= minSize; size-- {
		face := r.fonts.FaceForSize(size, fontPath)
		stepY := int(math.Round(float64(size) * 1.05))
		if stepY < size+1 {
			stepY = size + 1
		}
		colW := int(math.Round(float64(size) * 1.15))
		if colW < size+2 {
			colW = size + 2
		}
		maxRows := max(1, boxH/stepY)
		cols := splitVerticalColumns(text, maxRows)
		totalW := len(cols) * colW
		lastFace, lastCols, lastColW, lastStep = face, cols, colW, stepY
		if totalW <= boxW || size == minSize {
			return face, cols, colW, stepY
		}
	}
	return lastFace, lastCols, lastColW, lastStep
}

func drawVerticalColumnsCentered(dst *image.RGBA, rect image.Rectangle, face font.Face, cols [][]rune, colW, stepY int, col color.NRGBA) {
	if len(cols) == 0 {
		return
	}
	metrics := face.Metrics()
	ascent := metrics.Ascent.Ceil()
	totalW := len(cols) * colW
	startRight := rect.Max.X - max(0, (rect.Dx()-totalW)/2)
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
	}
	for ci, runes := range cols {
		colRight := startRight - ci*colW
		colLeft := colRight - colW
		if colRight < rect.Min.X {
			break
		}
		colH := len(runes) * stepY
		startY := rect.Min.Y + max(0, (rect.Dy()-colH)/2) + ascent
		for ri, rn := range runes {
			y := startY + ri*stepY
			if y-ascent > rect.Max.Y {
				break
			}
			ch := string(rn)
			gw := font.MeasureString(face, ch).Ceil()
			x := colLeft + max(0, (colW-gw)/2)
			if x < rect.Min.X {
				x = rect.Min.X
			}
			d.Dot = fixed.P(x, y)
			d.DrawString(ch)
		}
	}
}

func (r *Renderer) fitTextInBox(text string, boxW, boxH, minSize, maxSize int, fontPath string) (font.Face, []string, int) {
	if maxSize < minSize {
		maxSize = minSize
	}
	var lastFace font.Face
	var lastLines []string
	var lastLineH int

	for size := maxSize; size >= minSize; size-- {
		face := r.fonts.FaceForSize(size, fontPath)
		lines := WrapText(face, text, boxW)
		metrics := face.Metrics()
		lineH := int(math.Round(float64(metrics.Ascent.Ceil()+metrics.Descent.Ceil()) * 1.18))
		if lineH < size+2 {
			lineH = size + 2
		}
		totalH := len(lines) * lineH
		lastFace, lastLines, lastLineH = face, lines, lineH
		if totalH <= boxH || size == minSize {
			return face, lines, lineH
		}
	}
	return lastFace, lastLines, lastLineH
}

func drawSingleLineCentered(dst *image.RGBA, rect image.Rectangle, face font.Face, text string, col color.NRGBA) {
	tw := font.MeasureString(face, text).Ceil()
	metrics := face.Metrics()
	ascent := metrics.Ascent.Ceil()
	descent := metrics.Descent.Ceil()
	x := rect.Min.X + (rect.Dx()-tw)/2
	y := rect.Min.Y + (rect.Dy()-(ascent+descent))/2 + ascent
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(x, y),
	}
	d.DrawString(text)
}

func drawLinesCentered(dst *image.RGBA, rect image.Rectangle, face font.Face, lines []string, lineH int, col color.NRGBA) {
	if len(lines) == 0 {
		return
	}
	metrics := face.Metrics()
	ascent := metrics.Ascent.Ceil()
	totalH := len(lines) * lineH
	startY := rect.Min.Y + (rect.Dy()-totalH)/2 + ascent
	if startY < rect.Min.Y+ascent {
		startY = rect.Min.Y + ascent
	}

	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
	}
	for i, line := range lines {
		y := startY + i*lineH
		if y-ascent > rect.Max.Y {
			break
		}
		lw := font.MeasureString(face, line).Ceil()
		x := rect.Min.X + max(0, (rect.Dx()-lw)/2)
		d.Dot = fixed.P(x, y)
		d.DrawString(line)
	}
}

func roundedRectSDF(px, py, x1, y1, x2, y2, radius float64) float64 {
	cx := (x1 + x2) * 0.5
	cy := (y1 + y2) * 0.5
	hx := (x2-x1)*0.5 - radius
	hy := (y2-y1)*0.5 - radius
	if hx < 0 {
		hx = 0
	}
	if hy < 0 {
		hy = 0
	}
	dx := math.Abs(px-cx) - hx
	dy := math.Abs(py-cy) - hy
	ox := math.Max(dx, 0)
	oy := math.Max(dy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(dx, dy), 0) - radius
}

func fillRoundedRect(dst *image.RGBA, rect image.Rectangle, radius float64, c color.NRGBA) {
	r := rect.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	maxR := float64(min(r.Dx(), r.Dy())) * 0.5
	if radius > maxR {
		radius = maxR
	}
	if radius < 0 {
		radius = 0
	}

	x1, y1 := float64(r.Min.X), float64(r.Min.Y)
	x2, y2 := float64(r.Max.X), float64(r.Max.Y)
	baseA := float64(c.A) / 255.0

	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			dist := roundedRectSDF(float64(x)+0.5, float64(y)+0.5, x1, y1, x2, y2, radius)
			cov := 0.5 - dist
			if cov <= 0 {
				continue
			}
			if cov > 1 {
				cov = 1
			}
			srcA := baseA * cov
			blendPremulPixel(dst, x, y, c.R, c.G, c.B, srcA)
		}
	}
}

func strokeRoundedRect(dst *image.RGBA, rect image.Rectangle, radius, width float64, c color.NRGBA) {
	r := rect.Intersect(dst.Bounds())
	if r.Empty() || width <= 0 {
		return
	}
	maxR := float64(min(r.Dx(), r.Dy())) * 0.5
	if radius > maxR {
		radius = maxR
	}
	x1, y1 := float64(r.Min.X), float64(r.Min.Y)
	x2, y2 := float64(r.Max.X), float64(r.Max.Y)
	baseA := float64(c.A) / 255.0

	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			dist := roundedRectSDF(float64(x)+0.5, float64(y)+0.5, x1, y1, x2, y2, radius)
			if dist > 0.5 || dist < -width-0.5 {
				continue
			}
			edge := math.Min(0.5-dist, dist+width+0.5)
			if edge <= 0 {
				continue
			}
			if edge > 1 {
				edge = 1
			}
			blendPremulPixel(dst, x, y, c.R, c.G, c.B, baseA*edge)
		}
	}
}

func blendPremulPixel(dst *image.RGBA, x, y int, r, g, b uint8, srcA float64) {
	if srcA <= 0 {
		return
	}
	if srcA > 1 {
		srcA = 1
	}
	off := dst.PixOffset(x, y)
	invA := 1.0 - srcA

	sr := float64(r) * srcA
	sg := float64(g) * srcA
	sb := float64(b) * srcA

	dr := sr + float64(dst.Pix[off])*invA
	dg := sg + float64(dst.Pix[off+1])*invA
	db := sb + float64(dst.Pix[off+2])*invA
	da := srcA*255.0 + float64(dst.Pix[off+3])*invA

	dst.Pix[off] = uint8(math.Min(255, math.Round(dr)))
	dst.Pix[off+1] = uint8(math.Min(255, math.Round(dg)))
	dst.Pix[off+2] = uint8(math.Min(255, math.Round(db)))
	dst.Pix[off+3] = uint8(math.Min(255, math.Round(da)))
}

func blendFreeTextPillColor(sampled, base color.NRGBA, alpha uint8) color.NRGBA {
	// 混入 25% 采样底色与 75% 净白/深色基底，既贴合原漫画色调又避免中灰背景发脏。
	mix := func(s, b uint8) uint8 {
		return uint8(math.Round(float64(s)*0.25 + float64(b)*0.75))
	}
	return color.NRGBA{
		R: mix(sampled.R, base.R),
		G: mix(sampled.G, base.G),
		B: mix(sampled.B, base.B),
		A: alpha,
	}
}

type haloOffset struct {
	dx, dy int
	weight float64
}

func buildHaloKernel(radius float64) []haloOffset {
	if radius <= 0 {
		return nil
	}
	lim := int(math.Ceil(radius + 0.5))
	out := make([]haloOffset, 0, (lim*2+1)*(lim*2+1))
	for dy := -lim; dy <= lim; dy++ {
		for dx := -lim; dx <= lim; dx++ {
			w := radius + 0.5 - math.Hypot(float64(dx), float64(dy))
			if w <= 0 {
				continue
			}
			if w > 1 {
				w = 1
			}
			out = append(out, haloOffset{dx: dx, dy: dy, weight: w})
		}
	}
	return out
}

func strokeRadiusForFace(face font.Face) float64 {
	m := face.Metrics()
	h := float64(m.Ascent.Ceil() + m.Descent.Ceil())
	r := h * 0.13
	if r < 1.6 {
		return 1.6
	}
	if r > 3.0 {
		return 3.0
	}
	return r
}

func drawOutlinedText(dst *image.RGBA, inner image.Rectangle, face font.Face, strokeCol, fgCol color.NRGBA, renderMask func(mask *image.RGBA, white color.NRGBA)) {
	strokeR := strokeRadiusForFace(face)
	pad := int(math.Ceil(strokeR)) + 2
	work := image.Rect(inner.Min.X-pad, inner.Min.Y-pad, inner.Max.X+pad, inner.Max.Y+pad).Intersect(dst.Bounds())
	if work.Empty() {
		return
	}

	mask := image.NewRGBA(work)
	renderMask(mask, color.NRGBA{R: 255, G: 255, B: 255, A: 255})

	ww, wh := work.Dx(), work.Dy()
	halo := make([]uint8, ww*wh)
	kernel := buildHaloKernel(strokeR)

	// 从非透明字形像素向外扩散生成平滑圆形描边，仅做一次字体光栅化。
	for y := work.Min.Y; y < work.Max.Y; y++ {
		row := (y - mask.Rect.Min.Y) * mask.Stride
		ly := y - work.Min.Y
		for x := work.Min.X; x < work.Max.X; x++ {
			a := mask.Pix[row+(x-mask.Rect.Min.X)*4+3]
			if a == 0 {
				continue
			}
			lx := x - work.Min.X
			af := float64(a)
			for _, k := range kernel {
				hx := lx + k.dx
				hy := ly + k.dy
				if hx < 0 || hx >= ww || hy < 0 || hy >= wh {
					continue
				}
				v := uint8(math.Min(255, math.Round(af*k.weight)))
				idx := hy*ww + hx
				if v > halo[idx] {
					halo[idx] = v
				}
			}
		}
	}

	strokeScale := float64(strokeCol.A) / 255.0
	fgScale := float64(fgCol.A) / 255.0
	for y := work.Min.Y; y < work.Max.Y; y++ {
		row := (y - mask.Rect.Min.Y) * mask.Stride
		ly := y - work.Min.Y
		for x := work.Min.X; x < work.Max.X; x++ {
			lx := x - work.Min.X
			if ha := halo[ly*ww+lx]; ha > 0 {
				blendPremulPixel(dst, x, y, strokeCol.R, strokeCol.G, strokeCol.B, (float64(ha)/255.0)*strokeScale)
			}
			if fa := mask.Pix[row+lx*4+3]; fa > 0 {
				blendPremulPixel(dst, x, y, fgCol.R, fgCol.G, fgCol.B, (float64(fa)/255.0)*fgScale)
			}
		}
	}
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
