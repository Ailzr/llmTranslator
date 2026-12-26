package utils

import (
	"image"
	"testing"
)

func TestSelectDisplayBounds(t *testing.T) {
	displays := []image.Rectangle{
		image.Rect(0, 0, 1920, 1080),
		image.Rect(1920, 0, 5760, 2160), // 右侧 4K 副屏
		image.Rect(-1920, 0, 0, 1080),   // 左侧负坐标副屏
	}

	if got := SelectDisplayBounds(displays, image.Pt(500, 300)); got != displays[0] {
		t.Fatalf("expected primary monitor, got %v", got)
	}
	if got := SelectDisplayBounds(displays, image.Pt(3000, 1000)); got != displays[1] {
		t.Fatalf("expected right 4K monitor, got %v", got)
	}
	if got := SelectDisplayBounds(displays, image.Pt(-100, 500)); got != displays[2] {
		t.Fatalf("expected left negative-X monitor, got %v", got)
	}
	if got := SelectDisplayBounds(displays, image.Pt(9999, 9999)); got != displays[0] {
		t.Fatalf("expected fallback to primary monitor, got %v", got)
	}
	if got := SelectDisplayBounds(nil, image.Pt(10, 10)); !got.Empty() {
		t.Fatalf("expected empty rect for no displays, got %v", got)
	}
}
