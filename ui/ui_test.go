package ui

import (
	"fyne.io/fyne/v2"
	"golang.design/x/hotkey"
	"image"
	"image/color"
	"testing"
)

func TestParseHotKey(t *testing.T) {
	mods, key, err := ParseHotKey("Ctrl+Shift+F12")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mods) != 2 || mods[0] != hotkey.ModCtrl || mods[1] != hotkey.ModShift || key != hotkey.KeyF12 {
		t.Fatalf("unexpected parse result: mods=%v key=%v", mods, key)
	}

	if _, _, err := ParseHotKey("Ctrl+Ctrl+A"); err == nil {
		t.Fatalf("expected error for duplicate modifiers")
	}
	if _, _, err := ParseHotKey("T"); err == nil {
		t.Fatalf("expected error when modifier is missing")
	}
}

func TestScaleLogicalToImageRect(t *testing.T) {
	// 150% DPI scaling: 1920x1080 logical overlay -> 2880x1620 physical image
	got := scaleLogicalToImageRect(
		image.Rect(100, 200, 500, 400),
		fyne.NewSize(1920, 1080),
		image.Rect(0, 0, 2880, 1620),
	)
	want := image.Rect(150, 300, 750, 600)
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}

	// Clamps out-of-range coordinates to image bounds with non-zero origin
	clamped := scaleLogicalToImageRect(
		image.Rect(-10, 0, 1100, 600),
		fyne.NewSize(1000, 500),
		image.Rect(100, 50, 1100, 550),
	)
	wantClamped := image.Rect(100, 50, 1100, 550)
	if clamped != wantClamped {
		t.Fatalf("got %v, want %v", clamped, wantClamped)
	}
}

func TestMapSelectionToScreen(t *testing.T) {
	// 左侧负坐标副屏（1920x1080，100% DPI）
	local, screen := mapSelectionToScreen(
		image.Rect(100, 200, 500, 600),
		fyne.NewSize(1920, 1080),
		image.Rect(-1920, 0, 0, 1080),
	)
	if local != image.Rect(100, 200, 500, 600) {
		t.Fatalf("unexpected left localSel: %v", local)
	}
	if screen != image.Rect(-1820, 200, -1420, 600) {
		t.Fatalf("unexpected left screenSel: %v", screen)
	}

	// 右侧 4K 150% DPI 副屏（物理 3840x2160，逻辑 2560x1440）
	local, screen = mapSelectionToScreen(
		image.Rect(100, 200, 500, 400),
		fyne.NewSize(2560, 1440),
		image.Rect(1920, 0, 5760, 2160),
	)
	if local != image.Rect(150, 300, 750, 600) {
		t.Fatalf("unexpected right localSel: %v", local)
	}
	if screen != image.Rect(2070, 300, 2670, 600) {
		t.Fatalf("unexpected right screenSel: %v", screen)
	}
}

func TestNormalizeSelectionRect(t *testing.T) {
	got := normalizeSelectionRect(500, 400, -20, 1200, 400, 800)
	want := image.Rect(0, 400, 400, 800)
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRGBAToBGRA(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.SetRGBA(0, 0, colorRGBA(100, 150, 200, 120))
	src.SetRGBA(1, 0, colorRGBA(10, 20, 30, 255))

	dst := make([]byte, 8)
	rgbaToBGRA(src, dst, false)
	want := []byte{200, 150, 100, 255, 30, 20, 10, 255}
	for i := range want {
		if dst[i] != want[i] {
			t.Fatalf("normal byte %d: got %d, want %d", i, dst[i], want[i])
		}
	}

	rgbaToBGRA(src, dst, true)
	wantDim := []byte{100, 75, 50, 255, 15, 10, 5, 255}
	for i := range wantDim {
		if dst[i] != wantDim[i] {
			t.Fatalf("dim byte %d: got %d, want %d", i, dst[i], wantDim[i])
		}
	}

	// Sub-image with non-zero origin
	sub := src.SubImage(image.Rect(1, 0, 2, 1)).(*image.RGBA)
	stretched := make([]byte, 8)
	rgbaToBGRAStretched(sub, 2, 1, stretched, false)
	wantSub := []byte{30, 20, 10, 255, 30, 20, 10, 255}
	for i := range wantSub {
		if stretched[i] != wantSub[i] {
			t.Fatalf("stretched byte %d: got %d, want %d", i, stretched[i], wantSub[i])
		}
	}
}

func colorRGBA(r, g, b, a uint8) color.RGBA {
	return color.RGBA{R: r, G: g, B: b, A: a}
}
