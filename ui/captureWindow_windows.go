//go:build windows

package ui

import (
	"fmt"
	"image"
	"llmTranslator/logHelper"
	"llmTranslator/utils"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pickWsPopup       = 0x80000000
	pickWsExLayered   = 0x00080000
	pickWsExTopmost   = 0x00000008
	pickWsExToolWin   = 0x00000080
	pickSwShow        = 5
	pickHwndTopmost   = ^uintptr(0) // (HWND)-1
	pickSwpShowWindow = 0x0040
	pickUlwAlpha      = 0x00000002
	pickAcSrcOver     = 0x00
	pickAcSrcAlpha    = 0x01

	pickWmDestroy        = 0x0002
	pickWmPaint          = 0x000F
	pickWmClose          = 0x0010
	pickWmEraseBkgnd     = 0x0014
	pickWmKeyDown        = 0x0100
	pickWmMouseMove      = 0x0200
	pickWmLButtonDown    = 0x0201
	pickWmLButtonUp      = 0x0202
	pickWmRButtonUp      = 0x0205
	pickWmCaptureChanged = 0x0215
	pickWmDpiChanged     = 0x02E0
	pickWmAppClose       = 0x8001

	pickVkEscape       = 0x1B
	pickIdcCross       = 32515
	pickDibRGBColors   = 0
	pickBiRGB          = 0
	pickDefaultGuiFont = 17
	pickTransparentBk  = 1

	pickDtCenter     = 0x00000001
	pickDtVCenter    = 0x00000004
	pickDtSingleLine = 0x00000020
	pickDtCalcRect   = 0x00000400
	pickDtNoPrefix   = 0x00000800

	pickPillMaxW = 640
	pickPillH    = 32
)

var (
	uiUser32   = windows.NewLazySystemDLL("user32.dll")
	uiGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	uiKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procPickRegisterClassExW     = uiUser32.NewProc("RegisterClassExW")
	procPickCreateWindowExW      = uiUser32.NewProc("CreateWindowExW")
	procPickDefWindowProcW       = uiUser32.NewProc("DefWindowProcW")
	procPickDestroyWindow        = uiUser32.NewProc("DestroyWindow")
	procPickShowWindow           = uiUser32.NewProc("ShowWindow")
	procPickSetWindowPos         = uiUser32.NewProc("SetWindowPos")
	procPickUpdateLayeredWindow  = uiUser32.NewProc("UpdateLayeredWindow")
	procPickSetForegroundWindow  = uiUser32.NewProc("SetForegroundWindow")
	procPickSetFocus             = uiUser32.NewProc("SetFocus")
	procPickGetDC                = uiUser32.NewProc("GetDC")
	procPickReleaseDC            = uiUser32.NewProc("ReleaseDC")
	procPickDrawTextW            = uiUser32.NewProc("DrawTextW")
	procPickSetCapture           = uiUser32.NewProc("SetCapture")
	procPickReleaseCapture       = uiUser32.NewProc("ReleaseCapture")
	procPickLoadCursorW          = uiUser32.NewProc("LoadCursorW")
	procPickGetMessageW          = uiUser32.NewProc("GetMessageW")
	procPickTranslateMessage     = uiUser32.NewProc("TranslateMessage")
	procPickDispatchMessageW     = uiUser32.NewProc("DispatchMessageW")
	procPickPostMessageW         = uiUser32.NewProc("PostMessageW")
	procPickPostQuitMessage      = uiUser32.NewProc("PostQuitMessage")
	procPickSetThreadDpiAwareCtx = uiUser32.NewProc("SetThreadDpiAwarenessContext")

	procPickCreateCompatibleDC = uiGdi32.NewProc("CreateCompatibleDC")
	procPickDeleteDC           = uiGdi32.NewProc("DeleteDC")
	procPickCreateDIBSection   = uiGdi32.NewProc("CreateDIBSection")
	procPickSelectObject       = uiGdi32.NewProc("SelectObject")
	procPickDeleteObject       = uiGdi32.NewProc("DeleteObject")
	procPickSetBkMode          = uiGdi32.NewProc("SetBkMode")
	procPickSetTextColor       = uiGdi32.NewProc("SetTextColor")
	procPickGetStockObject     = uiGdi32.NewProc("GetStockObject")
	procPickGdiFlush           = uiGdi32.NewProc("GdiFlush")

	procPickGetModuleHandleW = uiKernel32.NewProc("GetModuleHandleW")

	pickerClassOnce sync.Once
	pickerClassErr  error
	pickerWndProc   uintptr
	pickerRegistry  sync.Map // hwnd(uintptr) -> *winLivePicker
)

type pickPoint struct {
	X int32
	Y int32
}

type pickSize struct {
	CX int32
	CY int32
}

type pickRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type pickBlendFunc struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type pickBitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type pickBitmapInfo struct {
	BmiHeader pickBitmapInfoHeader
	BmiColors [1]uint32
}

type pickClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type pickMsg struct {
	Hwnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       pickPoint
	LPrivate uint32
}

type winLivePicker struct {
	req          capturePickRequest
	hwnd         atomic.Uintptr
	targetBounds image.Rectangle
	winW         int
	winH         int
	windows      []utils.WindowInfo

	screenDC uintptr
	layerDC  uintptr
	layerBuf []byte
	pillDC   uintptr
	pillBuf  []byte
	uiFont   uintptr

	hovered    *utils.WindowInfo
	startX     int
	startY     int
	currX      int
	currY      int
	dragging   bool
	submitted  bool
	hasResult  bool
	pickResult capturePickResult
	superseded atomic.Bool
	closed     atomic.Bool
}

func extractMouseXY(lParam uintptr) (int, int) {
	x := int(int16(uint16(lParam & 0xFFFF)))
	y := int(int16(uint16((lParam >> 16) & 0xFFFF)))
	return x, y
}

func ensurePickerClass(hInst uintptr, className *uint16) error {
	pickerClassOnce.Do(func() {
		pickerWndProc = syscall.NewCallback(livePickerWndProc)
		cursor, _, _ := procPickLoadCursorW.Call(0, uintptr(pickIdcCross))
		wc := pickClassExW{
			CbSize:        uint32(unsafe.Sizeof(pickClassExW{})),
			LpfnWndProc:   pickerWndProc,
			HInstance:     hInst,
			HCursor:       cursor,
			HbrBackground: 0,
			LpszClassName: className,
		}
		ret, _, callErr := procPickRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if ret == 0 {
			pickerClassErr = callErr
		}
	})
	return pickerClassErr
}

func createPickerDIB(screenDC uintptr, w, h int) (dc, bmp, oldBmp uintptr, bits unsafe.Pointer, err error) {
	byteLen64 := int64(w) * int64(h) * 4
	if w <= 0 || h <= 0 || byteLen64 <= 0 || byteLen64 > math.MaxInt32 {
		return 0, 0, 0, nil, fmt.Errorf("图层尺寸无效: %dx%d", w, h)
	}
	dc, _, callErr := procPickCreateCompatibleDC.Call(screenDC)
	if dc == 0 {
		return 0, 0, 0, nil, fmt.Errorf("CreateCompatibleDC 失败: %v", callErr)
	}
	var bi pickBitmapInfo
	bi.BmiHeader = pickBitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(pickBitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h),
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: pickBiRGB,
	}
	bmp, _, callErr = procPickCreateDIBSection.Call(
		dc,
		uintptr(unsafe.Pointer(&bi)),
		pickDibRGBColors,
		uintptr(unsafe.Pointer(&bits)),
		0, 0,
	)
	if bmp == 0 || bits == nil {
		if bmp != 0 {
			procPickDeleteObject.Call(bmp)
		}
		procPickDeleteDC.Call(dc)
		return 0, 0, 0, nil, fmt.Errorf("CreateDIBSection 失败: %v", callErr)
	}
	oldBmp, _, callErr = procPickSelectObject.Call(dc, bmp)
	if oldBmp == 0 {
		procPickDeleteObject.Call(bmp)
		procPickDeleteDC.Call(dc)
		return 0, 0, 0, nil, fmt.Errorf("SelectObject 失败: %v", callErr)
	}
	return dc, bmp, oldBmp, bits, nil
}

func (p *winLivePicker) closeWindow(hwnd uintptr) {
	if p.closed.CompareAndSwap(false, true) {
		procPickDestroyWindow.Call(hwnd)
	}
}

func (p *winLivePicker) drawPill(x, y int, text string) {
	if text == "" || p.pillDC == 0 || len(p.pillBuf) < pickPillMaxW*pickPillH*4 {
		return
	}
	u16, err := windows.UTF16FromString(text)
	if err != nil || len(u16) <= 1 {
		return
	}
	oldFont := uintptr(0)
	if p.uiFont != 0 {
		oldFont, _, _ = procPickSelectObject.Call(p.pillDC, p.uiFont)
		defer procPickSelectObject.Call(p.pillDC, oldFont)
	}

	calc := pickRect{Left: 0, Top: 0, Right: pickPillMaxW - 24, Bottom: pickPillH}
	procPickDrawTextW.Call(
		p.pillDC,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)-1),
		uintptr(unsafe.Pointer(&calc)),
		pickDtCalcRect|pickDtSingleLine|pickDtNoPrefix,
	)
	pw := min(pickPillMaxW, max(72, int(calc.Right-calc.Left)+24))
	ph := pickPillH

	if x+pw > p.winW-8 {
		x = p.winW - pw - 8
	}
	if x < 8 {
		x = 8
	}
	if y+ph > p.winH-8 {
		y = p.winH - ph - 8
	}
	if y < 8 {
		y = 8
	}

	for py := 0; py < ph; py++ {
		row := py * pickPillMaxW * 4
		clear(p.pillBuf[row : row+pw*4])
	}
	procPickSetBkMode.Call(p.pillDC, pickTransparentBk)
	procPickSetTextColor.Call(p.pillDC, 0x00FFFFFF)
	rc := pickRect{Left: 8, Top: 0, Right: int32(pw - 8), Bottom: int32(ph)}
	procPickDrawTextW.Call(
		p.pillDC,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)-1),
		uintptr(unsafe.Pointer(&rc)),
		pickDtCenter|pickDtVCenter|pickDtSingleLine|pickDtNoPrefix,
	)
	procPickGdiFlush.Call()

	compositeTextPillBGRA(p.layerBuf, p.winW, p.winH, p.pillBuf, pickPillMaxW, pw, ph, x, y, 232)
}

func (p *winLivePicker) render(hwnd uintptr) {
	// BGRA(0,0,0,2): ~0.8% 不透明度，肉眼不可见但保留鼠标命中检测，画面完全实时穿透可见。
	fillPremultipliedBGRA(p.layerBuf, 0, 0, 0, 2)

	if p.dragging {
		if p.hovered != nil {
			local := p.hovered.HitRect().Sub(p.targetBounds.Min)
			drawBorderBGRA(p.layerBuf, p.winW, p.winH, local, 0, 180, 0, 140, 2)
		}
		sel := normalizeSelectionRect(p.startX, p.startY, p.currX, p.currY, p.winW, p.winH)
		if !sel.Empty() {
			drawBorderBGRA(p.layerBuf, p.winW, p.winH, sel, 255, 220, 0, 255, 3)
			badgeY := sel.Min.Y - pickPillH - 6
			if badgeY < 8 {
				badgeY = sel.Min.Y + 6
			}
			p.drawPill(sel.Min.X, badgeY, fmt.Sprintf("%d × %d  (松开确认)", sel.Dx(), sel.Dy()))
		}
	} else if p.hovered != nil {
		local := p.hovered.HitRect().Sub(p.targetBounds.Min)
		drawBorderBGRA(p.layerBuf, p.winW, p.winH, local, 64, 225, 0, 255, 3)
		labelY := local.Min.Y + 8
		if labelY < 48 {
			labelY = 52
		}
		p.drawPill(max(8, local.Min.X+8), labelY, p.hovered.DisplayLabel())
	}

	p.drawPill((p.winW-420)/2, 12, "单击绑定高亮窗口  |  拖拽框选区域  |  右键 / Esc 取消")

	ptDst := pickPoint{X: int32(p.targetBounds.Min.X), Y: int32(p.targetBounds.Min.Y)}
	size := pickSize{CX: int32(p.winW), CY: int32(p.winH)}
	ptSrc := pickPoint{X: 0, Y: 0}
	blend := pickBlendFunc{
		BlendOp:             pickAcSrcOver,
		BlendFlags:          0,
		SourceConstantAlpha: 255,
		AlphaFormat:         pickAcSrcAlpha,
	}
	procPickUpdateLayeredWindow.Call(
		hwnd,
		p.screenDC,
		uintptr(unsafe.Pointer(&ptDst)),
		uintptr(unsafe.Pointer(&size)),
		p.layerDC,
		uintptr(unsafe.Pointer(&ptSrc)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		pickUlwAlpha,
	)
}

func (p *winLivePicker) updateHover(x, y int) bool {
	screenPt := image.Pt(p.targetBounds.Min.X+x, p.targetBounds.Min.Y+y)
	next := findWindowAtPoint(p.windows, screenPt)
	if (p.hovered == nil && next == nil) || (p.hovered != nil && next != nil && p.hovered.Handle == next.Handle) {
		return false
	}
	p.hovered = next
	return true
}

func livePickerWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if v, ok := pickerRegistry.Load(hwnd); ok {
		p := v.(*winLivePicker)
		switch msg {
		case pickWmEraseBkgnd:
			return 1
		case pickWmDpiChanged:
			return 0
		case pickWmPaint:
			return 0
		case pickWmMouseMove:
			if p.submitted {
				return 0
			}
			x, y := extractMouseXY(lParam)
			if p.dragging {
				p.currX, p.currY = x, y
				p.render(hwnd)
			} else if p.updateHover(x, y) {
				p.render(hwnd)
			}
			return 0
		case pickWmLButtonDown:
			if p.submitted {
				return 0
			}
			x, y := extractMouseXY(lParam)
			p.updateHover(x, y)
			p.startX, p.startY = x, y
			p.currX, p.currY = x, y
			p.dragging = true
			procPickSetCapture.Call(hwnd)
			return 0
		case pickWmLButtonUp:
			if !p.dragging || p.submitted {
				return 0
			}
			x, y := extractMouseXY(lParam)
			p.currX, p.currY = x, y
			p.dragging = false
			procPickReleaseCapture.Call()

			sel := normalizeSelectionRect(p.startX, p.startY, p.currX, p.currY, p.winW, p.winH)
			if sel.Dx() < 5 || sel.Dy() < 5 {
				// 单击：直接绑定当前高亮窗口（类似 OBS 点选窗口源）。
				if p.hovered == nil {
					p.updateHover(x, y)
				}
				if p.hovered == nil {
					p.render(hwnd)
					return 0
				}
				p.submitted = true
				p.hasResult = true
				p.pickResult = capturePickResult{
					IsWindow:   true,
					Window:     *p.hovered,
					ScreenRect: p.hovered.HitRect(),
				}
				p.closeWindow(hwnd)
				return 0
			}

			// 拖拽框选：若选区中心落在某个窗口内，自动绑定该窗口并记录相对比例子区域，窗口移动时可跟随。
			screenSel := sel.Add(p.targetBounds.Min)
			center := image.Pt((screenSel.Min.X+screenSel.Max.X)/2, (screenSel.Min.Y+screenSel.Max.Y)/2)
			res := capturePickResult{ScreenRect: screenSel}
			if owner := findWindowAtPoint(p.windows, center); owner != nil {
				if rx, ry, rw, rh, ok := utils.ComputeRelativeSubRect(owner.HitRect(), screenSel); ok {
					res.IsWindow = true
					res.Window = *owner
					res.HasSubRect = true
					res.SubRelX = rx
					res.SubRelY = ry
					res.SubRelW = rw
					res.SubRelH = rh
				}
			}
			p.submitted = true
			p.hasResult = true
			p.pickResult = res
			p.closeWindow(hwnd)
			return 0
		case pickWmCaptureChanged:
			if p.dragging && !p.submitted {
				p.dragging = false
				p.render(hwnd)
			}
			return 0
		case pickWmRButtonUp:
			if !p.submitted {
				p.closeWindow(hwnd)
			}
			return 0
		case pickWmKeyDown:
			if wParam == pickVkEscape && !p.submitted {
				p.closeWindow(hwnd)
			}
			return 0
		case pickWmClose, pickWmAppClose:
			p.closeWindow(hwnd)
			return 0
		case pickWmDestroy:
			p.closed.Store(true)
			pickerRegistry.Delete(hwnd)
			procPickPostQuitMessage.Call(0)
			return 0
		}
	}
	ret, _, _ := procPickDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

// startCapturePicker 在 Windows 上启动无冻结、全透明实时高亮选窗/框选器：
// 单击高亮窗口直接绑定（OBS 式），拖拽则框选子区域或屏幕区域，彻底消除全屏冻结与黑屏闪烁。
func (mw *MainWindow) startCapturePicker(req capturePickRequest) {
	if req.targetBounds.Empty() {
		logHelper.Error("启动选窗器失败: 目标显示器边界无效")
		if req.onCancel != nil {
			req.onCancel()
		}
		return
	}

	windowsSnap, err := utils.ListCapturableWindows()
	if err != nil {
		logHelper.Warn("枚举窗口失败，将仅支持框选区域: %v", err)
	}

	picker := &winLivePicker{
		req:          req,
		targetBounds: req.targetBounds,
		winW:         req.targetBounds.Dx(),
		winH:         req.targetBounds.Dy(),
		windows:      windowsSnap,
	}

	mw.captureMu.Lock()
	if mw.cancelCaptureFn != nil {
		mw.cancelCaptureFn()
	}
	mySeq := mw.captureSeq + 1
	mw.captureSeq = mySeq
	mw.cancelCaptureFn = func() {
		picker.superseded.Store(true)
		if h := picker.hwnd.Load(); h != 0 && !picker.closed.Load() {
			procPickPostMessageW.Call(h, pickWmAppClose, 0, 0)
		}
	}
	mw.captureMu.Unlock()

	clearActive := func() {
		mw.captureMu.Lock()
		if mw.captureSeq == mySeq {
			mw.cancelCaptureFn = nil
		}
		mw.captureMu.Unlock()
	}

	go func() {
		defer logHelper.RecoverPanic("win32-live-picker")
		defer clearActive()

		var finishErr error
		func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()

			if procPickSetThreadDpiAwareCtx.Find() == nil {
				procPickSetThreadDpiAwareCtx.Call(^uintptr(3))
			}

			className, err := windows.UTF16PtrFromString("llmTranslatorLivePickerClass")
			if err != nil {
				finishErr = err
				return
			}
			title, err := windows.UTF16PtrFromString("llmTranslatorLivePicker")
			if err != nil {
				finishErr = err
				return
			}
			hInst, _, _ := procPickGetModuleHandleW.Call(0)
			if err := ensurePickerClass(hInst, className); err != nil {
				finishErr = fmt.Errorf("RegisterClassExW 失败: %w", err)
				return
			}

			screenDC, _, callErr := procPickGetDC.Call(0)
			if screenDC == 0 {
				finishErr = fmt.Errorf("GetDC 失败: %v", callErr)
				return
			}
			defer procPickReleaseDC.Call(0, screenDC)

			layerDC, layerBmp, layerOld, layerBits, err := createPickerDIB(screenDC, picker.winW, picker.winH)
			if err != nil {
				finishErr = fmt.Errorf("创建透明图层失败: %w", err)
				return
			}
			defer func() {
				procPickSelectObject.Call(layerDC, layerOld)
				procPickDeleteObject.Call(layerBmp)
				procPickDeleteDC.Call(layerDC)
			}()

			pillDC, pillBmp, pillOld, pillBits, err := createPickerDIB(screenDC, pickPillMaxW, pickPillH)
			if err != nil {
				finishErr = fmt.Errorf("创建提示条缓冲失败: %w", err)
				return
			}
			defer func() {
				procPickSelectObject.Call(pillDC, pillOld)
				procPickDeleteObject.Call(pillBmp)
				procPickDeleteDC.Call(pillDC)
			}()

			uiFont, _, _ := procPickGetStockObject.Call(pickDefaultGuiFont)

			picker.screenDC = screenDC
			picker.layerDC = layerDC
			picker.layerBuf = unsafe.Slice((*byte)(layerBits), picker.winW*picker.winH*4)
			picker.pillDC = pillDC
			picker.pillBuf = unsafe.Slice((*byte)(pillBits), pickPillMaxW*pickPillH*4)
			picker.uiFont = uiFont

			if cur, cErr := utils.GetCursorPos(); cErr == nil {
				picker.hovered = findWindowAtPoint(picker.windows, cur)
			}

			if picker.superseded.Load() {
				return
			}

			exStyle := uintptr(pickWsExLayered | pickWsExTopmost | pickWsExToolWin)
			hwnd, _, callErr := procPickCreateWindowExW.Call(
				exStyle,
				uintptr(unsafe.Pointer(className)),
				uintptr(unsafe.Pointer(title)),
				pickWsPopup,
				uintptr(int32(req.targetBounds.Min.X)),
				uintptr(int32(req.targetBounds.Min.Y)),
				uintptr(int32(picker.winW)),
				uintptr(int32(picker.winH)),
				0, 0, hInst, 0,
			)
			if hwnd == 0 {
				finishErr = fmt.Errorf("CreateWindowExW 失败: %v", callErr)
				return
			}

			picker.hwnd.Store(hwnd)
			pickerRegistry.Store(hwnd, picker)
			defer pickerRegistry.Delete(hwnd)
			if picker.superseded.Load() {
				picker.closeWindow(hwnd)
				return
			}

			picker.render(hwnd)
			procPickSetWindowPos.Call(
				hwnd,
				pickHwndTopmost,
				uintptr(int32(req.targetBounds.Min.X)),
				uintptr(int32(req.targetBounds.Min.Y)),
				uintptr(int32(picker.winW)),
				uintptr(int32(picker.winH)),
				pickSwpShowWindow,
			)
			procPickShowWindow.Call(hwnd, pickSwShow)
			procPickSetForegroundWindow.Call(hwnd)
			procPickSetFocus.Call(hwnd)
			logHelper.WriteInfo("实时选窗器已打开: bounds=%v windows=%d", req.targetBounds, len(picker.windows))

			var msg pickMsg
			for {
				ret, _, _ := procPickGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(ret) <= 0 {
					break
				}
				procPickTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
				procPickDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
			}
		}()

		if finishErr != nil {
			logHelper.Error("实时选窗器失败: %v", finishErr)
		}
		if picker.superseded.Load() {
			return
		}
		if picker.hasResult && req.onPicked != nil {
			req.onPicked(picker.pickResult)
			return
		}
		if req.onCancel != nil {
			req.onCancel()
		}
	}()
}
