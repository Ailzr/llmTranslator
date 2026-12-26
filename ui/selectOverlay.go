package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
	"image"
	"image/color"
)

type selectionResult struct {
	rect        image.Rectangle
	overlaySize fyne.Size
}

type selectOverlay struct {
	widget.BaseWidget
	maskTop    *canvas.Rectangle
	maskBottom *canvas.Rectangle
	maskLeft   *canvas.Rectangle
	maskRight  *canvas.Rectangle
	rect       *canvas.Rectangle
	start      fyne.Position
	curr       fyne.Position
	selecting  bool
	submitted  bool
	result     chan selectionResult
	onCancel   func()
}

func newSelectOverlay(result chan selectionResult, onCancel func()) *selectOverlay {
	maskColor := color.NRGBA{R: 0, G: 0, B: 0, A: 128}
	o := &selectOverlay{
		maskTop:    canvas.NewRectangle(maskColor),
		maskBottom: canvas.NewRectangle(maskColor),
		maskLeft:   canvas.NewRectangle(maskColor),
		maskRight:  canvas.NewRectangle(maskColor),
		rect:       canvas.NewRectangle(color.NRGBA{R: 0, G: 255, B: 0, A: 0}), // 先只画边框
		result:     result,
		onCancel:   onCancel,
	}
	o.rect.StrokeColor = color.NRGBA{R: 0, G: 255, B: 0, A: 255}
	o.rect.StrokeWidth = 2
	o.rect.Hide()
	o.maskBottom.Hide()
	o.maskLeft.Hide()
	o.maskRight.Hide()

	o.ExtendBaseWidget(o)
	return o
}

func (o *selectOverlay) updateMaskAndRect(size fyne.Size) {
	w, h := size.Width, size.Height
	if !o.selecting && !o.submitted {
		o.maskTop.Move(fyne.NewPos(0, 0))
		o.maskTop.Resize(fyne.NewSize(w, h))
		o.maskTop.Show()
		o.maskBottom.Hide()
		o.maskLeft.Hide()
		o.maskRight.Hide()
		o.rect.Hide()
		return
	}

	minX := max(float32(0), min(o.start.X, o.curr.X))
	maxX := min(w, max(o.start.X, o.curr.X))
	minY := max(float32(0), min(o.start.Y, o.curr.Y))
	maxY := min(h, max(o.start.Y, o.curr.Y))
	selW := max(float32(0), maxX-minX)
	selH := max(float32(0), maxY-minY)

	o.maskTop.Move(fyne.NewPos(0, 0))
	o.maskTop.Resize(fyne.NewSize(w, minY))
	o.maskTop.Show()

	o.maskBottom.Move(fyne.NewPos(0, maxY))
	o.maskBottom.Resize(fyne.NewSize(w, max(float32(0), h-maxY)))
	o.maskBottom.Show()

	o.maskLeft.Move(fyne.NewPos(0, minY))
	o.maskLeft.Resize(fyne.NewSize(minX, selH))
	o.maskLeft.Show()

	o.maskRight.Move(fyne.NewPos(maxX, minY))
	o.maskRight.Resize(fyne.NewSize(max(float32(0), w-maxX), selH))
	o.maskRight.Show()

	o.rect.Move(fyne.NewPos(minX, minY))
	o.rect.Resize(fyne.NewSize(selW, selH))
	o.rect.Show()
}

type overlayRenderer struct {
	overlay *selectOverlay
}

func (o *selectOverlay) CreateRenderer() fyne.WidgetRenderer {
	return &overlayRenderer{overlay: o}
}

func (r *overlayRenderer) Layout(size fyne.Size) {
	r.overlay.updateMaskAndRect(size)
}

func (r *overlayRenderer) MinSize() fyne.Size { return fyne.NewSize(0, 0) }

func (r *overlayRenderer) Refresh() {
	r.overlay.updateMaskAndRect(r.overlay.Size())
	r.overlay.maskTop.Refresh()
	r.overlay.maskBottom.Refresh()
	r.overlay.maskLeft.Refresh()
	r.overlay.maskRight.Refresh()
	r.overlay.rect.Refresh()
}

func (r *overlayRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{
		r.overlay.maskTop,
		r.overlay.maskBottom,
		r.overlay.maskLeft,
		r.overlay.maskRight,
		r.overlay.rect,
	}
}

func (r *overlayRenderer) Destroy() {}

func (o *selectOverlay) MouseDown(e *desktop.MouseEvent) {
	if e.Button == desktop.MouseButtonSecondary {
		if o.onCancel != nil {
			o.onCancel()
		}
		return
	}
	if e.Button != desktop.MouseButtonPrimary || o.submitted {
		return
	}
	o.start = e.Position
	o.curr = e.Position
	o.selecting = true
	o.Refresh()
}

func (o *selectOverlay) MouseMoved(e *desktop.MouseEvent) {
	if !o.selecting {
		return
	}
	o.curr = e.Position
	o.Refresh()
}

func (o *selectOverlay) MouseUp(e *desktop.MouseEvent) {
	if e.Button != desktop.MouseButtonPrimary || !o.selecting {
		return
	}
	o.curr = e.Position
	o.selecting = false

	x1, y1 := int(o.start.X), int(o.start.Y)
	x2, y2 := int(o.curr.X), int(o.curr.Y)
	sel := image.Rect(min(x1, x2), min(y1, y2), max(x1, x2), max(y1, y2))
	if sel.Dx() < 5 || sel.Dy() < 5 {
		o.Refresh()
		return
	}

	o.submitted = true
	o.Refresh()
	select {
	case o.result <- selectionResult{rect: sel, overlaySize: o.Size()}:
	default:
	}
}

func (o *selectOverlay) MouseIn(_ *desktop.MouseEvent) {} // 必须实现
func (o *selectOverlay) MouseOut()                     {} // 必须实现
