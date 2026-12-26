package detector

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
)

func TestPreprocessStretchRGB(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 200))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 128, B: 0, A: 255}), image.Point{}, draw.Src)
	tensor := PreprocessStretchRGB(img)
	if len(tensor) != 3*InputSize*InputSize {
		t.Fatalf("unexpected tensor len: %d", len(tensor))
	}
	plane := InputSize * InputSize
	if math.Abs(float64(tensor[0]-1.0)) > 0.01 {
		t.Fatalf("expected R=1.0, got %f", tensor[0])
	}
	if math.Abs(float64(tensor[plane]-128.0/255.0)) > 0.02 {
		t.Fatalf("expected G~0.502, got %f", tensor[plane])
	}
	if math.Abs(float64(tensor[2*plane]-0.0)) > 0.01 {
		t.Fatalf("expected B=0.0, got %f", tensor[2*plane])
	}
}

func TestPostprocessDetectionsAndReadingOrder(t *testing.T) {
	raw := []RawDetection{
		// Bubble container (ignored as direct translation region)
		{Class: ClassBubble, Score: 0.96, X1: 710, Y1: 190, X2: 930, Y2: 460},
		// Rightmost top bubble text
		{Class: ClassTextBubble, Score: 0.90, X1: 750, Y1: 207, X2: 896, Y2: 430},
		// Duplicate text_free overlapping middle text_bubble (seen on real Frieren photo!)
		{Class: ClassTextFree, Score: 0.72, X1: 455, Y1: 417, X2: 590, Y2: 631},
		{Class: ClassTextBubble, Score: 0.70, X1: 460, Y1: 424, X2: 579, Y2: 622},
		// Left bottom bubble
		{Class: ClassTextFree, Score: 0.83, X1: 195, Y1: 474, X2: 301, Y2: 628},
		// Low-confidence text_free noise (filtered by 0.50 floor)
		{Class: ClassTextFree, Score: 0.42, X1: 50, Y1: 50, X2: 140, Y2: 120},
		// Tiny box noise
		{Class: ClassTextBubble, Score: 0.95, X1: 10, Y1: 10, X2: 18, Y2: 18},
		// Top-left bubble (should appear after top-right in manga RTL reading order)
		{Class: ClassTextBubble, Score: 0.88, X1: 120, Y1: 210, X2: 260, Y2: 380},
	}

	got := PostprocessDetections(raw, image.Rect(0, 0, 1024, 768))
	if len(got) != 4 {
		t.Fatalf("expected 4 deduplicated boxes, got %d: %+v", len(got), got)
	}
	// Reading order: top-right (750..896) -> top-left (120..260) -> middle-right (460..579) -> bottom-left (195..301)
	if got[0].ID != 1 || got[0].Rect.Min.X < 700 {
		t.Fatalf("expected top-right bubble as #1, got %+v", got[0])
	}
	if got[1].ID != 2 || got[1].Rect.Min.X > 200 {
		t.Fatalf("expected top-left bubble as #2, got %+v", got[1])
	}
	// Duplicate middle box should keep text_bubble (near-tie preference within 0.05)
	if got[2].ID != 3 || got[2].Class != ClassTextBubble {
		t.Fatalf("expected middle text_bubble preferred as #3, got %+v", got[2])
	}
	if got[3].ID != 4 || got[3].Rect.Min.X > 250 {
		t.Fatalf("expected bottom-left bubble as #4, got %+v", got[3])
	}
}

func TestDrawNumberedBoxesDoesNotMutateSource(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 400, 300))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}), image.Point{}, draw.Src)

	boxes := []Box{
		{ID: 1, Class: ClassTextBubble, Score: 0.9, Rect: image.Rect(100, 80, 220, 200)},
		{ID: 12, Class: ClassTextFree, Score: 0.8, Rect: image.Rect(20, 2, 120, 90)},
	}
	annotated := DrawNumberedBoxes(src, boxes)
	if annotated == nil || annotated.Bounds() != src.Bounds() {
		t.Fatalf("unexpected annotated image bounds")
	}
	// Source pixel on border must stay untouched pure white.
	if c := src.RGBAAt(100, 80); c.R != 255 || c.G != 255 || c.B != 255 {
		t.Fatalf("source image was mutated: %+v", c)
	}
	// Annotated border must carry red color (#EF4444).
	if c := annotated.RGBAAt(100, 80); c.R != 239 || c.G != 68 || c.B != 68 {
		t.Fatalf("expected red border at (100,80), got %+v", c)
	}
	// Badge above box 1 must be drawn.
	if c := annotated.RGBAAt(105, 70); c.R == 255 && c.G == 255 && c.B == 255 {
		t.Fatalf("expected badge background above box 1")
	}
}

func TestMergeSplitAndOverlappingBoxes(t *testing.T) {
	raw := []RawDetection{
		// Single speech balloon containing two slightly separated text fragments (like Frieren panel).
		{Class: ClassBubble, Score: 0.95, X1: 300, Y1: 180, X2: 620, Y2: 600},
		{Class: ClassTextBubble, Score: 0.85, X1: 480, Y1: 210, X2: 590, Y2: 520},
		{Class: ClassTextBubble, Score: 0.80, X1: 340, Y1: 260, X2: 468, Y2: 560},
		// Separate bubble outside the first balloon must stay separate.
		{Class: ClassBubble, Score: 0.92, X1: 80, Y1: 180, X2: 260, Y2: 520},
		{Class: ClassTextBubble, Score: 0.88, X1: 110, Y1: 220, X2: 230, Y2: 480},
		// Two overlapping text_free fragments with NO bubble container (>=20% overlap of min area).
		{Class: ClassTextFree, Score: 0.78, X1: 700, Y1: 100, X2: 820, Y2: 300},
		{Class: ClassTextFree, Score: 0.75, X1: 780, Y1: 140, X2: 900, Y2: 340},
	}
	got := PostprocessDetections(raw, image.Rect(0, 0, 1000, 800))
	if len(got) != 3 {
		t.Fatalf("expected 3 merged regions, got %d: %+v", len(got), got)
	}
	// Union of the split bubble should span [340..590, 210..560].
	foundMergedBubble := false
	for _, b := range got {
		if b.Rect == image.Rect(340, 210, 590, 560) {
			foundMergedBubble = true
		}
	}
	if !foundMergedBubble {
		t.Fatalf("expected split same-bubble text merged into [340,210]-[590,560], got %+v", got)
	}
}
