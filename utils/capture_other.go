//go:build !windows

package utils

import (
	"image"

	"github.com/kbinani/screenshot"
)

func captureRectPlatform(rect image.Rectangle) (*image.RGBA, error) {
	return screenshot.CaptureRect(rect)
}
