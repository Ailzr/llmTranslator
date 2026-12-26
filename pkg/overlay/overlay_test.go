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
