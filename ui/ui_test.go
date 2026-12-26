package ui

import (
	"fyne.io/fyne/v2"
	"golang.design/x/hotkey"
	"image"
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
