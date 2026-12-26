package utils

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestToRGBAAndSaveLoadRoundTrip(t *testing.T) {
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	tmpDir := t.TempDir()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origDir) }()

	nrgba := image.NewNRGBA(image.Rect(0, 0, 10, 8))
	nrgba.Set(2, 3, color.NRGBA{R: 120, G: 200, B: 50, A: 255})

	rgba := ToRGBA(nrgba)
	if rgba.Bounds().Dx() != 10 || rgba.Bounds().Dy() != 8 {
		t.Fatalf("unexpected bounds: %v", rgba.Bounds())
	}

	if err := SaveImgToPng(nrgba, "roundtrip"); err != nil {
		t.Fatalf("SaveImgToPng failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "tmp_img", "roundtrip.png")); err != nil {
		t.Fatalf("expected saved PNG to exist: %v", err)
	}

	loaded, err := LoadPngFromTmp("roundtrip")
	if err != nil {
		t.Fatalf("LoadPngFromTmp failed: %v", err)
	}
	got := loaded.RGBAAt(2, 3)
	if got.R != 120 || got.G != 200 || got.B != 50 || got.A != 255 {
		t.Fatalf("unexpected pixel at (2,3): %+v", got)
	}

	if err := SaveImgToPng(nil, "nil"); err == nil {
		t.Fatalf("expected error when saving nil image")
	}
}
