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

	pill := r.RenderStatusPill(400, 200, "Translating...", opts)
	if pill == nil || pill.Bounds() != image.Rect(0, 0, 400, 200) {
		t.Fatalf("unexpected pill bounds: %v", pill)
	}
	if pill.RGBAAt(10, 180).A != 0 {
		t.Fatalf("expected bottom-left corner of status pill canvas to remain transparent")
	}

	src := image.NewRGBA(image.Rect(0, 0, 400, 300))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}), image.Point{}, draw.Src)

	hud := r.RenderSubtitleHUD(400, 140, src, "Hello world subtitle test", opts)
	if hud == nil || hud.RGBAAt(200, 70).A == 0 {
		t.Fatalf("expected subtitle HUD center pixel to be opaque/translucent")
	}

	// Narrow vertical bubble should widen horizontally around center without crashing.
	blocks := []llm.RegionBlock{
		{Box: [4]int{450, 100, 560, 700}, Text: "Hello from a narrow manga speech bubble!"},
	}
	replaced := r.RenderInPlaceBlocks(400, 300, src, blocks, opts)
	if replaced == nil {
		t.Fatalf("expected non-nil replacement image")
	}
	// Transparent outside bubble region
	if replaced.RGBAAt(5, 5).A != 0 {
		t.Fatalf("expected corner pixel outside bubble to remain transparent")
	}
	// Center inside bubble is filled
	if replaced.RGBAAt(200, 120).A == 0 {
		t.Fatalf("expected bubble center pixel to be filled")
	}
	// Verify widening expanded left of original x1 (450/1000 * 400 - 4 = 176 -> widened past 160)
	if replaced.RGBAAt(150, 120).A == 0 {
		t.Fatalf("expected narrow vertical bubble to widen horizontally")
	}
}
