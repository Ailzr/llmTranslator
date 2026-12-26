package overlay

import (
	"image"
	"image/color"
	"image/draw"
	"llmTranslator/pkg/llm"
	"testing"
)

func TestRGBAToPremultipliedBGRA(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	// Normal pixel
	src.SetRGBA(0, 0, color.RGBA{R: 100, G: 150, B: 200, A: 220})
	// Invalid un-premultiplied pixel (R > A) should be clamped safely
	src.Pix[4] = 250
	src.Pix[5] = 50
	src.Pix[6] = 20
	src.Pix[7] = 100

	dst := make([]byte, 8)
	RGBAToPremultipliedBGRA(src, dst)

	if dst[0] != 200 || dst[1] != 150 || dst[2] != 100 || dst[3] != 220 {
		t.Fatalf("unexpected BGRA pixel 0: %v", dst[:4])
	}
	if dst[4] != 20 || dst[5] != 50 || dst[6] != 100 || dst[7] != 100 {
		t.Fatalf("unexpected clamped BGRA pixel 1: %v", dst[4:8])
	}
}

func TestSampleRegionBackground(t *testing.T) {
	lightImg := image.NewRGBA(image.Rect(0, 0, 100, 100))
	draw.Draw(lightImg, lightImg.Bounds(), image.NewUniform(color.RGBA{R: 250, G: 248, B: 240, A: 255}), image.Point{}, draw.Src)
	col, isLight := SampleRegionBackground(lightImg, image.Rect(10, 10, 80, 60))
	if !isLight || col.R < 240 {
		t.Fatalf("expected light background, got col=%+v isLight=%v", col, isLight)
	}

	darkImg := image.NewRGBA(image.Rect(0, 0, 100, 100))
	draw.Draw(darkImg, darkImg.Bounds(), image.NewUniform(color.RGBA{R: 20, G: 24, B: 30, A: 255}), image.Point{}, draw.Src)
	col, isLight = SampleRegionBackground(darkImg, image.Rect(10, 10, 80, 60))
	if isLight || col.R > 40 {
		t.Fatalf("expected dark background, got col=%+v isLight=%v", col, isLight)
	}
}

func TestRendererOutputs(t *testing.T) {
	r := NewRenderer()
	opts := RenderOptions{Opacity: 0.92, FontScale: 1.0}

	pill := r.RenderStatusPillColored(400, 200, "翻译中... 2s", color.NRGBA{R: 56, G: 189, B: 248, A: 255}, opts)
	if pill == nil || pill.Bounds() != image.Rect(0, 0, 400, 200) {
		t.Fatalf("unexpected pill bounds: %v", pill)
	}
	if pill.RGBAAt(10, 180).A != 0 {
		t.Fatalf("expected bottom-left corner of status pill canvas to remain transparent")
	}
	if pill.RGBAAt(388, 12).A != 0 {
		t.Fatalf("expected extreme top-right corner to remain transparent")
	}
	// h=200 => y1=clamp(200/12=16, 16, 110)=16, centered around x=200
	if pill.RGBAAt(200, 30).A == 0 {
		t.Fatalf("expected top-center status pill area to be drawn")
	}

	src := image.NewRGBA(image.Rect(0, 0, 400, 300))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}), image.Point{}, draw.Src)
	// Add simulated dark Japanese text strokes inside bubble [180..224, 30..210]
	draw.Draw(src, image.Rect(194, 55, 200, 175), image.NewUniform(color.RGBA{R: 15, G: 15, B: 15, A: 255}), image.Point{}, draw.Src)
	draw.Draw(src, image.Rect(206, 65, 212, 165), image.NewUniform(color.RGBA{R: 15, G: 15, B: 15, A: 255}), image.Point{}, draw.Src)

	hud := r.RenderSubtitleHUD(400, 140, src, "Hello world subtitle test", opts)
	if hud == nil || hud.RGBAAt(200, 70).A == 0 {
		t.Fatalf("expected subtitle HUD center pixel to be opaque/translucent")
	}

	// Narrow vertical manga bubble must strictly stay inside its detected box (no horizontal spillover!).
	// Phantom box placed on blank right margin [750..900, 100..500] must be skipped cleanly.
	blocks := []llm.RegionBlock{
		{Box: [4]int{450, 100, 560, 700}, Text: "你好呀，这是一段竖排漫画气泡台词！"},
		{Box: [4]int{750, 100, 900, 500}, Text: "幽灵框不应该画出来"},
	}
	replaced := r.RenderInPlaceBlocks(400, 300, src, blocks, opts)
	if replaced == nil {
		t.Fatalf("expected non-nil replacement image")
	}
	if replaced.RGBAAt(5, 5).A != 0 {
		t.Fatalf("expected corner pixel outside bubble to remain transparent")
	}
	if replaced.RGBAAt(200, 120).A != 255 {
		t.Fatalf("expected bubble center pixel to be fully opaque (A=255), got %d", replaced.RGBAAt(200, 120).A)
	}
	if replaced.RGBAAt(170, 120).A != 0 || replaced.RGBAAt(235, 120).A != 0 {
		t.Fatalf("expected narrow vertical bubble NOT to overflow horizontally onto neighboring art")
	}
	if replaced.RGBAAt(330, 90).A != 0 {
		t.Fatalf("expected zero-ink phantom box on blank margin to be skipped")
	}

	if !shouldRenderVertical(image.Rect(0, 0, 44, 180), "你好世界啊") {
		t.Fatalf("expected tall CJK bubble to use vertical layout")
	}
	if shouldRenderVertical(image.Rect(0, 0, 200, 60), "你好世界啊") {
		t.Fatalf("expected wide bubble to use horizontal layout")
	}
	cols := splitVerticalColumns("一二三四五", 2)
	if len(cols) != 3 || string(cols[0]) != "一二" || string(cols[2]) != "五" {
		t.Fatalf("unexpected vertical column split: %+v", cols)
	}
}

func TestRefineBubbleRect(t *testing.T) {
	// Simulate a loose VLM box covering a white manga bubble with black top/bottom panel borders and margins.
	comic := image.NewRGBA(image.Rect(0, 0, 120, 160))
	draw.Draw(comic, comic.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}), image.Point{}, draw.Src)
	// Black panel borders spanning across top (y=12..14) and bottom (y=145..148)
	draw.Draw(comic, image.Rect(0, 12, 120, 15), image.NewUniform(color.RGBA{R: 0, G: 0, B: 0, A: 255}), image.Point{}, draw.Src)
	draw.Draw(comic, image.Rect(0, 145, 120, 149), image.NewUniform(color.RGBA{R: 0, G: 0, B: 0, A: 255}), image.Point{}, draw.Src)
	// Vertical text strokes in center (x=48..70, y=45..110)
	draw.Draw(comic, image.Rect(48, 45, 56, 110), image.NewUniform(color.RGBA{R: 10, G: 10, B: 10, A: 255}), image.Point{}, draw.Src)
	draw.Draw(comic, image.Rect(64, 52, 71, 102), image.NewUniform(color.RGBA{R: 10, G: 10, B: 10, A: 255}), image.Point{}, draw.Src)

	raw := image.Rect(10, 8, 110, 152)
	refined, bg, isLight, hasInk := RefineBubbleRect(comic, raw)
	if !hasInk {
		t.Fatalf("expected comic bubble to report hasInk=true")
	}
	if !isLight || bg.R < 245 {
		t.Fatalf("expected white dominant bubble color, got bg=%+v isLight=%v", bg, isLight)
	}
	if refined.Min.Y < 35 || refined.Max.Y > 120 || refined.Min.X < 38 || refined.Max.X > 82 {
		t.Fatalf("expected box to strip borders and tighten around text ink, got %v", refined)
	}
	if !refined.In(raw) {
		t.Fatalf("refined rect %v must never expand outside raw rect %v", refined, raw)
	}

	// Blank solid region must report hasInk=false (phantom box rejection)
	blank := image.NewRGBA(image.Rect(0, 0, 100, 100))
	draw.Draw(blank, blank.Bounds(), image.NewUniform(color.RGBA{R: 240, G: 240, B: 240, A: 255}), image.Point{}, draw.Src)
	if _, _, _, bInk := RefineBubbleRect(blank, image.Rect(10, 10, 90, 90)); bInk {
		t.Fatalf("expected blank region to report hasInk=false")
	}

	// Dark game dialogue box with light border and white text
	game := image.NewRGBA(image.Rect(0, 0, 200, 100))
	draw.Draw(game, game.Bounds(), image.NewUniform(color.RGBA{R: 22, G: 26, B: 36, A: 255}), image.Point{}, draw.Src)
	draw.Draw(game, image.Rect(0, 10, 200, 13), image.NewUniform(color.RGBA{R: 220, G: 210, B: 160, A: 255}), image.Point{}, draw.Src)
	draw.Draw(game, image.Rect(40, 38, 120, 62), image.NewUniform(color.RGBA{R: 248, G: 250, B: 252, A: 255}), image.Point{}, draw.Src)

	gRefined, gBG, gLight, gInk := RefineBubbleRect(game, image.Rect(5, 5, 195, 95))
	if !gInk {
		t.Fatalf("expected game dialogue box to report hasInk=true")
	}
	if gLight || gBG.R > 40 {
		t.Fatalf("expected dark game box background, got bg=%+v isLight=%v", gBG, gLight)
	}
	if gRefined.Min.Y < 28 || gRefined.Max.Y > 75 || gRefined.Min.X < 30 || gRefined.Max.X > 132 {
		t.Fatalf("expected game rect to tighten to text, got %v", gRefined)
	}
}

func TestComputeZOrderInsertAfter(t *testing.T) {
	const (
		ov      = uintptr(100)
		browser = uintptr(200)
		agy     = uintptr(300)
		taskbar = uintptr(400)
	)

	makeChain := func(prev map[uintptr]uintptr, top map[uintptr]bool) (func(uintptr) uintptr, func(uintptr) bool) {
		return func(h uintptr) uintptr { return prev[h] }, func(h uintptr) bool { return top[h] }
	}

	// 1. Region mode (anchor=0) stays topmost; skips move if already topmost with nothing above it.
	getPrev, isTop := makeChain(map[uintptr]uintptr{ov: 0}, map[uintptr]bool{ov: false})
	if ins, demote, move := computeZOrderInsertAfter(ov, 0, getPrev, isTop); !move || demote || ins != zorderTopmost {
		t.Fatalf("expected promote to topmost, got ins=%v demote=%v move=%v", ins, demote, move)
	}
	getPrev, isTop = makeChain(map[uintptr]uintptr{ov: 0}, map[uintptr]bool{ov: true})
	if _, _, move := computeZOrderInsertAfter(ov, 0, getPrev, isTop); move {
		t.Fatalf("expected no move when already topmost")
	}

	// 2. Browser covered by agy (non-topmost): overlay demotes from topmost and slots behind agy / above browser.
	getPrev, isTop = makeChain(
		map[uintptr]uintptr{browser: agy, agy: taskbar, taskbar: 0},
		map[uintptr]bool{ov: true, browser: false, agy: false, taskbar: true},
	)
	if ins, demote, move := computeZOrderInsertAfter(ov, browser, getPrev, isTop); !move || !demote || ins != agy {
		t.Fatalf("expected demote and insert behind agy (%d), got ins=%v demote=%v move=%v", agy, ins, demote, move)
	}

	// 3. Overlay already directly above browser (behind agy): no redundant SetWindowPos.
	getPrev, isTop = makeChain(
		map[uintptr]uintptr{browser: ov, ov: agy, agy: taskbar},
		map[uintptr]bool{ov: false, browser: false, agy: false, taskbar: true},
	)
	if _, _, move := computeZOrderInsertAfter(ov, browser, getPrev, isTop); move {
		t.Fatalf("expected no move when overlay already sits directly above browser")
	}

	// 4. Browser focused (only topmost taskbar above it): insert at non-topmost HWND_TOP.
	getPrev, isTop = makeChain(
		map[uintptr]uintptr{browser: taskbar, taskbar: 0},
		map[uintptr]bool{ov: false, browser: false, taskbar: true},
	)
	if ins, demote, move := computeZOrderInsertAfter(ov, browser, getPrev, isTop); !move || demote || ins != zorderTop {
		t.Fatalf("expected non-topmost HWND_TOP, got ins=%v demote=%v move=%v", ins, demote, move)
	}

	// 5. Topmost borderless game with another topmost window above it: stay in topmost band right behind that window.
	getPrev, isTop = makeChain(
		map[uintptr]uintptr{browser: ov, ov: taskbar, taskbar: 0},
		map[uintptr]bool{ov: false, browser: true, taskbar: true},
	)
	if ins, demote, move := computeZOrderInsertAfter(ov, browser, getPrev, isTop); !move || demote || ins != taskbar {
		t.Fatalf("expected topmost insert behind taskbar (%d), got ins=%v demote=%v move=%v", taskbar, ins, demote, move)
	}
}

func TestResolvePreparedOverlaps(t *testing.T) {
	items := []preparedBlock{
		{rect: image.Rect(100, 100, 200, 300)},
		{rect: image.Rect(180, 110, 280, 310)},
	}
	resolvePreparedOverlaps(items)
	if !items[0].rect.Intersect(items[1].rect).Empty() {
		t.Fatalf("expected horizontal overlap resolved, got %v and %v", items[0].rect, items[1].rect)
	}
	vItems := []preparedBlock{
		{rect: image.Rect(100, 100, 300, 180)},
		{rect: image.Rect(105, 160, 295, 240)},
	}
	resolvePreparedOverlaps(vItems)
	if !vItems[0].rect.Intersect(vItems[1].rect).Empty() {
		t.Fatalf("expected vertical overlap resolved, got %v and %v", vItems[0].rect, vItems[1].rect)
	}
}

func TestRefineBubbleRectNonZeroOrigin(t *testing.T) {
	// Simulate a sub-rect SubImage starting at (605, 155) with a white bubble & dark text at local (20..120, 20..140).
	parent := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	draw.Draw(parent, parent.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}), image.Point{}, draw.Src)
	draw.Draw(parent, image.Rect(655, 205, 675, 265), image.NewUniform(color.RGBA{R: 15, G: 15, B: 15, A: 255}), image.Point{}, draw.Src)
	sub := parent.SubImage(image.Rect(605, 155, 905, 455)).(*image.RGBA)

	// Left-side canvas-local rect (x=20..120, which is completely < 605) must NOT be clipped away!
	raw := image.Rect(20, 20, 120, 140)
	refined, bg, isLight, hasInk := RefineBubbleRect(sub, raw)
	if !hasInk || !isLight || bg.R < 245 {
		t.Fatalf("expected white bubble with ink on non-zero-origin SubImage, got refined=%v bg=%+v isLight=%v hasInk=%v", refined, bg, isLight, hasInk)
	}
	if refined.Min.X < 40 || refined.Max.X > 80 || refined.Min.Y < 40 || refined.Max.Y > 120 {
		t.Fatalf("expected refined rect centered around local (50..70, 50..110), got %v", refined)
	}
}

func TestRenderFreeTextStyles(t *testing.T) {
	r := NewRenderer()
	w, h := 200, 120
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	// Dark textured background with white-haloed strokes mimicking manga art without a bubble.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(45 + ((x/8)+(y/8))%2*18)
			src.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v + 8, A: 255})
		}
	}
	for y := 45; y < 75; y++ {
		for x := 70; x < 130; x += 6 {
			src.SetRGBA(x, y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
		}
	}
	blocks := []llm.RegionBlock{
		{Box: [4]int{150, 200, 850, 800}, Text: "不行啊", IsFreeText: true},
	}

	// 1. skip: canvas remains completely transparent.
	skipped := r.RenderInPlaceBlocks(w, h, src, blocks, RenderOptions{FreeTextStyle: FreeTextSkip})
	for i := 3; i < len(skipped.Pix); i += 4 {
		if skipped.Pix[i] != 0 {
			t.Fatalf("expected fully transparent overlay in skip mode, found alpha=%d", skipped.Pix[i])
		}
	}

	// 2. translucent_outline: corner inside box is semi-transparent (neither 0 nor 255).
	trans := r.RenderInPlaceBlocks(w, h, src, blocks, RenderOptions{FreeTextStyle: FreeTextTranslucentOutline})
	pillAlpha := trans.RGBAAt(42, 34).A
	if pillAlpha == 0 || pillAlpha >= 230 {
		t.Fatalf("expected translucent backing pill in translucent_outline mode, got alpha=%d", pillAlpha)
	}

	// 3. outline: box corners stay completely transparent while glyph/halo center has opaque pixels.
	outline := r.RenderInPlaceBlocks(w, h, src, blocks, RenderOptions{FreeTextStyle: FreeTextOutline})
	if a := outline.RGBAAt(36, 30).A; a != 0 {
		t.Fatalf("expected transparent box corner in outline mode, got alpha=%d", a)
	}
	hasOpaque := false
	for y := 30; y < 90; y++ {
		for x := 40; x < 160; x++ {
			if outline.RGBAAt(x, y).A >= 220 {
				hasOpaque = true
				break
			}
		}
	}
	if !hasOpaque {
		t.Fatalf("expected opaque glyph/halo pixels in outline mode")
	}

	// 3b. vertical outline block renders without error and leaves outer corner transparent.
	vertBlocks := []llm.RegionBlock{
		{Box: [4]int{350, 50, 650, 950}, Text: "真的不行啊", IsFreeText: true},
	}
	vertOut := r.RenderInPlaceBlocks(w, h, src, vertBlocks, RenderOptions{FreeTextStyle: FreeTextOutline})
	if a := vertOut.RGBAAt(76, 10).A; a != 0 {
		t.Fatalf("expected transparent corner in vertical outline mode, got alpha=%d", a)
	}

	// 4. opaque: keeps fully opaque background rect.
	opaque := r.RenderInPlaceBlocks(w, h, src, blocks, RenderOptions{FreeTextStyle: FreeTextOpaque})
	if a := opaque.RGBAAt(100, 60).A; a != 255 {
		t.Fatalf("expected opaque backing in opaque mode, got alpha=%d", a)
	}

	// 5. Non-free bubble stays opaque even when FreeTextStyle is skip/outline.
	bubbleBlocks := []llm.RegionBlock{
		{Box: [4]int{150, 200, 850, 800}, Text: "对白", IsFreeText: false},
	}
	whiteSrc := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			whiteSrc.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	for y := 45; y < 75; y++ {
		for x := 70; x < 130; x += 6 {
			whiteSrc.SetRGBA(x, y, color.RGBA{R: 15, G: 15, B: 15, A: 255})
		}
	}
	bubbleImg := r.RenderInPlaceBlocks(w, h, whiteSrc, bubbleBlocks, RenderOptions{FreeTextStyle: FreeTextSkip})
	if a := bubbleImg.RGBAAt(100, 60).A; a != 255 {
		t.Fatalf("expected non-free bubble to remain opaque even in skip mode, got alpha=%d", a)
	}
}

func TestRenderStatusPillBounded(t *testing.T) {
	r := NewRenderer()
	target := image.Rect(100, 50, 2660, 1490) // 2560x1440 monitor offset
	pillRect, pillImg := r.RenderStatusPillBounded(target, "等待画面稳定...", color.NRGBA{R: 251, G: 191, B: 36, A: 255}, RenderOptions{})
	if pillImg == nil || pillRect.Empty() {
		t.Fatalf("expected non-empty bounded status pill")
	}
	if pillRect.Dx() >= target.Dx()/4 || pillRect.Dy() >= target.Dy()/8 {
		t.Fatalf("expected compact pill bounds, got %v inside %v", pillRect, target)
	}
	if pillRect.Dx() != pillImg.Bounds().Dx() || pillRect.Dy() != pillImg.Bounds().Dy() {
		t.Fatalf("rect/image size mismatch: rect=%v img=%v", pillRect, pillImg.Bounds())
	}
	// Horizontally centered inside targetRect.
	centerDiff := (pillRect.Min.X + pillRect.Max.X) - (target.Min.X + target.Max.X)
	if centerDiff < -2 || centerDiff > 2 {
		t.Fatalf("expected horizontally centered pill, centerDiff=%d rect=%v target=%v", centerDiff, pillRect, target)
	}
}
