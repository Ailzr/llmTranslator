//go:build !windows

package ui

import (
	"image"

	"fyne.io/fyne/v2"
)

func newCaptureWindow(a fyne.App) fyne.Window {
	win := a.NewWindow("截屏")
	win.SetFullScreen(true)
	win.SetPadded(false)
	return win
}

func positionCaptureWindow(_ fyne.Window, _ image.Rectangle) {}
