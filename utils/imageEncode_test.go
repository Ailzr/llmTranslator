package utils

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestPrepareImageForLLM(t *testing.T) {
	small := image.NewRGBA(image.Rect(0, 0, 320, 200))
	draw.Draw(small, small.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}), image.Point{}, draw.Src)

	data, mime, w, h, err := PrepareImageForLLM(small, 1600)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mime != "image/png" || w != 320 || h != 200 || len(data) == 0 {
		t.Fatalf("unexpected small encode result: mime=%s %dx%d len=%d", mime, w, h, len(data))
	}

	large := image.NewRGBA(image.Rect(0, 0, 2400, 1200))
	draw.Draw(large, large.Bounds(), image.NewUniform(color.RGBA{R: 40, G: 80, B: 120, A: 255}), image.Point{}, draw.Src)

	data, mime, w, h, err = PrepareImageForLLM(large, 1600)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if mime != "image/jpeg" || w != 1600 || h != 800 || len(data) == 0 {
		t.Fatalf("unexpected large encode result: mime=%s %dx%d len=%d", mime, w, h, len(data))
	}
}

func TestFrameSignatureAndDiff(t *testing.T) {
	black := image.NewRGBA(image.Rect(0, 0, 200, 100))
	draw.Draw(black, black.Bounds(), image.NewUniform(color.RGBA{R: 0, G: 0, B: 0, A: 255}), image.Point{}, draw.Src)

	white := image.NewRGBA(image.Rect(0, 0, 200, 100))
	draw.Draw(white, white.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}), image.Point{}, draw.Src)

	sBlack := ComputeFrameSignature(black)
	sBlack2 := ComputeFrameSignature(black)
	sWhite := ComputeFrameSignature(white)

	if diff := FrameDiffMAD(sBlack, sBlack2); diff != 0 {
		t.Fatalf("identical frames diff=%f, want 0", diff)
	}
	if diff := FrameDiffMAD(sBlack, sWhite); diff < 250 {
		t.Fatalf("black vs white diff=%f, expected ~255", diff)
	}

	// Simulate a single newly-typed galgame character inside a dialogue box.
	typed := image.NewRGBA(image.Rect(0, 0, 200, 100))
	draw.Draw(typed, typed.Bounds(), image.NewUniform(color.RGBA{R: 0, G: 0, B: 0, A: 255}), image.Point{}, draw.Src)
	draw.Draw(typed, image.Rect(40, 40, 56, 58), image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}), image.Point{}, draw.Src)
	sTyped := ComputeFrameSignature(typed)
	metrics := ComputeFrameDiff(sBlack, sTyped)
	if metrics.ChangedRatio < 0.002 {
		t.Fatalf("expected localized char change to be detected, got %+v", metrics)
	}
}

func TestComputeWeightedFrameDiff(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 200, 100))
	draw.Draw(base, base.Bounds(), image.NewUniform(color.RGBA{R: 40, G: 80, B: 140, A: 255}), image.Point{}, draw.Src)

	// Sakura petals drifting in upper half (y=0..40) while bottom focus box (y=65..95) stays static.
	skyMove := image.NewRGBA(base.Bounds())
	draw.Draw(skyMove, skyMove.Bounds(), base, image.Point{}, draw.Src)
	draw.Draw(skyMove, image.Rect(10, 5, 190, 35), image.NewUniform(color.RGBA{R: 255, G: 210, B: 220, A: 255}), image.Point{}, draw.Src)

	sBase := ComputeFrameSignature(base)
	sSky := ComputeFrameSignature(skyMove)
	m := ComputeWeightedFrameDiff(sBase, sSky, true, 0.05, 0.65, 0.90, 0.30)
	if !m.HasFocus || m.MAD < 20 || m.FocusMAD != 0 || m.FocusChangedRatio != 0 {
		t.Fatalf("expected high global diff with zero focus diff, got %+v", m)
	}

	// Dialogue text change inside focus box.
	textMove := image.NewRGBA(base.Bounds())
	draw.Draw(textMove, textMove.Bounds(), base, image.Point{}, draw.Src)
	draw.Draw(textMove, image.Rect(20, 72, 160, 88), image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}), image.Point{}, draw.Src)
	sText := ComputeFrameSignature(textMove)
	mt := ComputeWeightedFrameDiff(sBase, sText, true, 0.05, 0.65, 0.90, 0.30)
	if mt.FocusMAD < 30 || mt.FocusChangedRatio < 0.3 {
		t.Fatalf("expected strong focus diff when dialogue changes, got %+v", mt)
	}
}

func TestFindContentBounds(t *testing.T) {
	// 1000x600 image where manga content is on left 550px and right 450px is blank gray margin
	img := image.NewRGBA(image.Rect(0, 0, 1000, 600))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 230, G: 230, B: 230, A: 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(50, 40, 550, 560), image.NewUniform(color.RGBA{R: 30, G: 30, B: 30, A: 255}), image.Point{}, draw.Src)

	got := FindContentBounds(img)
	if got.Max.X > 570 || got.Min.X < 35 || got.Min.Y < 25 || got.Max.Y > 580 {
		t.Fatalf("expected uniform outer margins to be trimmed, got %v", got)
	}
}
