//go:build windows

package ui

import (
	"fmt"
	"image"
	"llmTranslator/logHelper"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"fyne.io/fyne/v2"
	"golang.org/x/sys/windows"
)

const (
	capWsPopup        = 0x80000000
	capWsExTopmost    = 0x00000008
	capWsExToolWindow = 0x00000080
	capSwShow         = 5
	capHwndTopmost    = ^uintptr(0) // (HWND)-1
	capSwpShowWindow  = 0x0040

	capWmDestroy        = 0x0002
	capWmPaint          = 0x000F
	capWmClose          = 0x0010
	capWmEraseBkgnd     = 0x0014
	capWmKeyDown        = 0x0100
	capWmMouseMove      = 0x0200
	capWmLButtonDown    = 0x0201
	capWmLButtonUp      = 0x0202
	capWmRButtonUp      = 0x0205
	capWmCaptureChanged = 0x0215
	capWmDpiChanged     = 0x02E0
	capWmAppClose       = 0x8001
	capWmAppConfirm     = 0x8002

	capVkEscape       = 0x1B
	capIdcCross       = 32515
	capSrcCopy        = 0x00CC0020
	capDibRGBColors   = 0
	capBiRGB          = 0
	capPsSolid        = 0
	capNullBrush      = 5
	capDefaultGuiFont = 17
	capTransparentBk  = 1

	capDtCenter     = 0x00000001
	capDtVCenter    = 0x00000004
	capDtSingleLine = 0x00000020
	capDtNoPrefix   = 0x00000800

	capMbYesNo         = 0x00000004
	capMbIconQuestion  = 0x00000020
	capMbSetForeground = 0x00010000
	capMbTopmost       = 0x00040000
	capIdYes           = 6
)

var (
	uiUser32   = windows.NewLazySystemDLL("user32.dll")
	uiGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	uiKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procCapRegisterClassExW     = uiUser32.NewProc("RegisterClassExW")
	procCapCreateWindowExW      = uiUser32.NewProc("CreateWindowExW")
	procCapDefWindowProcW       = uiUser32.NewProc("DefWindowProcW")
	procCapDestroyWindow        = uiUser32.NewProc("DestroyWindow")
	procCapShowWindow           = uiUser32.NewProc("ShowWindow")
	procCapUpdateWindow         = uiUser32.NewProc("UpdateWindow")
	procCapSetWindowPos         = uiUser32.NewProc("SetWindowPos")
	procCapSetForegroundWindow  = uiUser32.NewProc("SetForegroundWindow")
	procCapSetFocus             = uiUser32.NewProc("SetFocus")
	procCapGetDC                = uiUser32.NewProc("GetDC")
	procCapReleaseDC            = uiUser32.NewProc("ReleaseDC")
	procCapBeginPaint           = uiUser32.NewProc("BeginPaint")
	procCapEndPaint             = uiUser32.NewProc("EndPaint")
	procCapInvalidateRect       = uiUser32.NewProc("InvalidateRect")
	procCapFillRect             = uiUser32.NewProc("FillRect")
	procCapDrawTextW            = uiUser32.NewProc("DrawTextW")
	procCapSetCapture           = uiUser32.NewProc("SetCapture")
	procCapReleaseCapture       = uiUser32.NewProc("ReleaseCapture")
	procCapLoadCursorW          = uiUser32.NewProc("LoadCursorW")
	procCapMessageBoxW          = uiUser32.NewProc("MessageBoxW")
	procCapGetMessageW          = uiUser32.NewProc("GetMessageW")
	procCapTranslateMessage     = uiUser32.NewProc("TranslateMessage")
	procCapDispatchMessageW     = uiUser32.NewProc("DispatchMessageW")
	procCapPostMessageW         = uiUser32.NewProc("PostMessageW")
	procCapPostQuitMessage      = uiUser32.NewProc("PostQuitMessage")
	procCapSetThreadDpiAwareCtx = uiUser32.NewProc("SetThreadDpiAwarenessContext")

	procCapCreateCompatibleDC = uiGdi32.NewProc("CreateCompatibleDC")
	procCapDeleteDC           = uiGdi32.NewProc("DeleteDC")
	procCapCreateDIBSection   = uiGdi32.NewProc("CreateDIBSection")
	procCapSelectObject       = uiGdi32.NewProc("SelectObject")
	procCapDeleteObject       = uiGdi32.NewProc("DeleteObject")
	procCapBitBlt             = uiGdi32.NewProc("BitBlt")
	procCapCreatePen          = uiGdi32.NewProc("CreatePen")
	procCapCreateSolidBrush   = uiGdi32.NewProc("CreateSolidBrush")
	procCapGetStockObject     = uiGdi32.NewProc("GetStockObject")
	procCapRectangle          = uiGdi32.NewProc("Rectangle")
	procCapSetBkMode          = uiGdi32.NewProc("SetBkMode")
	procCapSetTextColor       = uiGdi32.NewProc("SetTextColor")

	procCapGetModuleHandleW = uiKernel32.NewProc("GetModuleHandleW")

	captureClassOnce sync.Once
	captureClassErr  error
	captureWndProc   uintptr
	captureRegistry  sync.Map // hwnd(uintptr) -> *winCaptureSelector
)

type capWinPoint struct {
	X int32
	Y int32
}

type capWinRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type capWinPaintStruct struct {
	HDC         uintptr
	FErase      int32
	RcPaint     capWinRect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type capWinBitmapInfoHeader struct {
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

type capWinBitmapInfo struct {
	BmiHeader capWinBitmapInfoHeader
	BmiColors [1]uint32
}

type capWinClassExW struct {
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

type capWinMsg struct {
	Hwnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       capWinPoint
	LPrivate uint32
}

type winCaptureSelector struct {
	req  captureRequest
	hwnd atomic.Uintptr
	winW int
	winH int
	imgW int
	imgH int

	srcDC     uintptr
	dimDC     uintptr
	backDC    uintptr
	greenPen  uintptr
	pillBrush uintptr
	nullBrush uintptr
	uiFont    uintptr

	startX         int
	startY         int
	currX          int
	currY          int
	selecting      bool
	submitted      bool
	confirming     bool
	hasResult      bool
	selectedLocal  image.Rectangle
	selectedScreen image.Rectangle

	superseded atomic.Bool
	closed     atomic.Bool
}

func extractMouseXY(lParam uintptr) (int, int) {
	x := int(int16(uint16(lParam & 0xFFFF)))
	y := int(int16(uint16((lParam >> 16) & 0xFFFF)))
	return x, y
}

func ensureCaptureClass(hInst uintptr, className *uint16) error {
	captureClassOnce.Do(func() {
		captureWndProc = syscall.NewCallback(captureSelectorWndProc)
		cursor, _, _ := procCapLoadCursorW.Call(0, uintptr(capIdcCross))
		wc := capWinClassExW{
			CbSize:        uint32(unsafe.Sizeof(capWinClassExW{})),
			LpfnWndProc:   captureWndProc,
			HInstance:     hInst,
			HCursor:       cursor,
			HbrBackground: 0, // 禁止系统擦除背景，避免首帧黑/白屏闪烁
			LpszClassName: className,
		}
		ret, _, callErr := procCapRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if ret == 0 {
			captureClassErr = callErr
		}
	})
	return captureClassErr
}

func createDIBSurface(screenDC uintptr, w, h int) (dc, bmp, oldBmp uintptr, bits unsafe.Pointer, err error) {
	byteLen64 := int64(w) * int64(h) * 4
	if w <= 0 || h <= 0 || byteLen64 <= 0 || byteLen64 > math.MaxInt32 {
		return 0, 0, 0, nil, fmt.Errorf("位图尺寸无效: %dx%d", w, h)
	}
	dc, _, callErr := procCapCreateCompatibleDC.Call(screenDC)
	if dc == 0 {
		return 0, 0, 0, nil, fmt.Errorf("CreateCompatibleDC 失败: %v", callErr)
	}
	var bi capWinBitmapInfo
	bi.BmiHeader = capWinBitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(capWinBitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h),
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: capBiRGB,
	}
	bmp, _, callErr = procCapCreateDIBSection.Call(
		dc,
		uintptr(unsafe.Pointer(&bi)),
		capDibRGBColors,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if bmp == 0 || bits == nil {
		if bmp != 0 {
			procCapDeleteObject.Call(bmp)
		}
		procCapDeleteDC.Call(dc)
		return 0, 0, 0, nil, fmt.Errorf("CreateDIBSection 失败: %v", callErr)
	}
	oldBmp, _, callErr = procCapSelectObject.Call(dc, bmp)
	if oldBmp == 0 {
		procCapDeleteObject.Call(bmp)
		procCapDeleteDC.Call(dc)
		return 0, 0, 0, nil, fmt.Errorf("SelectObject 失败: %v", callErr)
	}
	return dc, bmp, oldBmp, bits, nil
}

func captureSelectorWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if v, ok := captureRegistry.Load(hwnd); ok {
		s := v.(*winCaptureSelector)
		switch msg {
		case capWmEraseBkgnd:
			return 1
		case capWmDpiChanged:
			// 已使用 PER_MONITOR_AWARE_V2 物理像素创建窗口，忽略 DPI 重排防止缩放错位与递归 SetWindowPos。
			return 0
		case capWmPaint:
			s.paint(hwnd)
			return 0
		case capWmLButtonDown:
			if s.submitted {
				return 0
			}
			x, y := extractMouseXY(lParam)
			s.startX = x
			s.startY = y
			s.currX = x
			s.currY = y
			s.selecting = true
			procCapSetCapture.Call(hwnd)
			procCapInvalidateRect.Call(hwnd, 0, 0)
			return 0
		case capWmMouseMove:
			if !s.selecting || s.submitted {
				return 0
			}
			s.currX, s.currY = extractMouseXY(lParam)
			procCapInvalidateRect.Call(hwnd, 0, 0)
			return 0
		case capWmLButtonUp:
			if !s.selecting || s.submitted {
				return 0
			}
			s.currX, s.currY = extractMouseXY(lParam)
			s.selecting = false
			procCapReleaseCapture.Call()

			sel := normalizeSelectionRect(s.startX, s.startY, s.currX, s.currY, s.winW, s.winH)
			if sel.Dx() < 5 || sel.Dy() < 5 {
				procCapInvalidateRect.Call(hwnd, 0, 0)
				return 0
			}
			s.submitted = true
			procCapInvalidateRect.Call(hwnd, 0, 0)
			procCapUpdateWindow.Call(hwnd)

			localSel, screenSel := mapSelectionToScreen(
				sel,
				fyne.NewSize(float32(s.winW), float32(s.winH)),
				s.req.targetBounds,
			)
			if localSel.Empty() || screenSel.Empty() {
				s.closeWindow(hwnd)
				return 0
			}
			s.selectedLocal = localSel
			s.selectedScreen = screenSel

			if s.req.confirm {
				procCapPostMessageW.Call(hwnd, capWmAppConfirm, 0, 0)
			} else {
				s.hasResult = true
				s.closeWindow(hwnd)
			}
			return 0
		case capWmAppConfirm:
			if s.closed.Load() || s.superseded.Load() {
				s.closeWindow(hwnd)
				return 0
			}
			s.confirming = true
			text, _ := windows.UTF16PtrFromString(fmt.Sprintf("是否使用坐标 %v ？", s.selectedScreen))
			title, _ := windows.UTF16PtrFromString("确认选区")
			ret, _, _ := procCapMessageBoxW.Call(
				hwnd,
				uintptr(unsafe.Pointer(text)),
				uintptr(unsafe.Pointer(title)),
				capMbYesNo|capMbIconQuestion|capMbTopmost|capMbSetForeground,
			)
			s.confirming = false
			if ret == capIdYes && !s.superseded.Load() {
				s.hasResult = true
			}
			s.closeWindow(hwnd)
			return 0
		case capWmCaptureChanged:
			if s.selecting && !s.submitted {
				s.selecting = false
				procCapInvalidateRect.Call(hwnd, 0, 0)
			}
			return 0
		case capWmRButtonUp:
			if s.submitted {
				return 0
			}
			s.closeWindow(hwnd)
			return 0
		case capWmKeyDown:
			if wParam == capVkEscape && !s.submitted {
				s.closeWindow(hwnd)
			}
			return 0
		case capWmClose, capWmAppClose:
			if !s.confirming {
				s.closeWindow(hwnd)
			}
			return 0
		case capWmDestroy:
			s.closed.Store(true)
			captureRegistry.Delete(hwnd)
			procCapPostQuitMessage.Call(0)
			return 0
		}
	}
	ret, _, _ := procCapDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (s *winCaptureSelector) closeWindow(hwnd uintptr) {
	if s.closed.CompareAndSwap(false, true) {
		procCapDestroyWindow.Call(hwnd)
	}
}

func (s *winCaptureSelector) drawBadge(hdc uintptr, text string, rect capWinRect) {
	if s.pillBrush != 0 {
		procCapFillRect.Call(hdc, uintptr(unsafe.Pointer(&rect)), s.pillBrush)
	}
	oldFont := uintptr(0)
	if s.uiFont != 0 {
		oldFont, _, _ = procCapSelectObject.Call(hdc, s.uiFont)
		defer procCapSelectObject.Call(hdc, oldFont)
	}
	procCapSetBkMode.Call(hdc, capTransparentBk)
	procCapSetTextColor.Call(hdc, 0x00FFFFFF)
	u16, err := windows.UTF16FromString(text)
	if err != nil || len(u16) <= 1 {
		return
	}
	procCapDrawTextW.Call(
		hdc,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)-1),
		uintptr(unsafe.Pointer(&rect)),
		capDtCenter|capDtVCenter|capDtSingleLine|capDtNoPrefix,
	)
}

func (s *winCaptureSelector) paint(hwnd uintptr) {
	var ps capWinPaintStruct
	hdc, _, _ := procCapBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procCapEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	procCapBitBlt.Call(
		s.backDC, 0, 0,
		uintptr(int32(s.winW)), uintptr(int32(s.winH)),
		s.dimDC, 0, 0,
		capSrcCopy,
	)

	if s.selecting || s.submitted {
		sel := normalizeSelectionRect(s.startX, s.startY, s.currX, s.currY, s.winW, s.winH)
		if !sel.Empty() {
			procCapBitBlt.Call(
				s.backDC,
				uintptr(int32(sel.Min.X)), uintptr(int32(sel.Min.Y)),
				uintptr(int32(sel.Dx())), uintptr(int32(sel.Dy())),
				s.srcDC,
				uintptr(int32(sel.Min.X)), uintptr(int32(sel.Min.Y)),
				capSrcCopy,
			)
			var oldPen uintptr
			if s.greenPen != 0 {
				oldPen, _, _ = procCapSelectObject.Call(s.backDC, s.greenPen)
			}
			oldBrush, _, _ := procCapSelectObject.Call(s.backDC, s.nullBrush)
			if s.greenPen != 0 {
				procCapRectangle.Call(
					s.backDC,
					uintptr(int32(sel.Min.X)),
					uintptr(int32(sel.Min.Y)),
					uintptr(int32(sel.Max.X)),
					uintptr(int32(sel.Max.Y)),
				)
			}
			if oldBrush != 0 {
				procCapSelectObject.Call(s.backDC, oldBrush)
			}
			if oldPen != 0 {
				procCapSelectObject.Call(s.backDC, oldPen)
			}

			badgeTop := sel.Min.Y - 28
			if badgeTop < 4 {
				badgeTop = sel.Min.Y + 4
			}
			badgeRect := capWinRect{
				Left:   int32(sel.Min.X),
				Top:    int32(badgeTop),
				Right:  int32(min(sel.Min.X+120, s.winW-4)),
				Bottom: int32(min(badgeTop+24, s.winH-4)),
			}
			s.drawBadge(s.backDC, fmt.Sprintf("%d × %d", sel.Dx(), sel.Dy()), badgeRect)
		}
	} else {
		pillW := min(320, s.winW-16)
		left := (s.winW - pillW) / 2
		s.drawBadge(s.backDC, "拖拽框选区域  |  右键 / Esc 取消", capWinRect{
			Left:   int32(left),
			Top:    16,
			Right:  int32(left + pillW),
			Bottom: 46,
		})
	}

	procCapBitBlt.Call(
		hdc, 0, 0,
		uintptr(int32(s.winW)), uintptr(int32(s.winH)),
		s.backDC, 0, 0,
		capSrcCopy,
	)
}

// startCaptureSelector 在独立的纯 Win32 线程中打开零闪烁置顶截图选区窗口，
// 彻底绕开 Fyne/GLFW Splash 窗口与 SetWindowPos 跨 DPI 重入导致的黑屏闪退。
func (mw *MainWindow) startCaptureSelector(req captureRequest) {
	if req.img == nil || req.img.Bounds().Empty() || req.targetBounds.Empty() {
		logHelper.Error("启动框选失败: 截图或显示器边界无效 bounds=%v", req.targetBounds)
		if req.onCancel != nil {
			req.onCancel()
		}
		return
	}

	sel := &winCaptureSelector{
		req:  req,
		winW: req.targetBounds.Dx(),
		winH: req.targetBounds.Dy(),
		imgW: req.img.Bounds().Dx(),
		imgH: req.img.Bounds().Dy(),
	}

	mw.captureMu.Lock()
	if mw.cancelCaptureFn != nil {
		mw.cancelCaptureFn()
	}
	mySeq := mw.captureSeq + 1
	mw.captureSeq = mySeq
	mw.cancelCaptureFn = func() {
		sel.superseded.Store(true)
		if h := sel.hwnd.Load(); h != 0 && !sel.closed.Load() {
			procCapPostMessageW.Call(h, capWmAppClose, 0, 0)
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
		defer logHelper.RecoverPanic("win32-capture-selector")
		defer clearActive()

		var finishErr error
		func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()

			if procCapSetThreadDpiAwareCtx.Find() == nil {
				procCapSetThreadDpiAwareCtx.Call(^uintptr(3))
			}

			className, err := windows.UTF16PtrFromString("llmTranslatorCaptureClass")
			if err != nil {
				finishErr = err
				return
			}
			title, err := windows.UTF16PtrFromString("llmTranslatorCapture")
			if err != nil {
				finishErr = err
				return
			}
			hInst, _, _ := procCapGetModuleHandleW.Call(0)
			if err := ensureCaptureClass(hInst, className); err != nil {
				finishErr = fmt.Errorf("RegisterClassExW 失败: %w", err)
				return
			}

			screenDC, _, callErr := procCapGetDC.Call(0)
			if screenDC == 0 {
				finishErr = fmt.Errorf("GetDC 失败: %v", callErr)
				return
			}
			defer procCapReleaseDC.Call(0, screenDC)

			srcDC, srcBmp, srcOld, srcBits, err := createDIBSurface(screenDC, sel.winW, sel.winH)
			if err != nil {
				finishErr = fmt.Errorf("创建原图缓冲失败: %w", err)
				return
			}
			defer func() {
				procCapSelectObject.Call(srcDC, srcOld)
				procCapDeleteObject.Call(srcBmp)
				procCapDeleteDC.Call(srcDC)
			}()

			dimDC, dimBmp, dimOld, dimBits, err := createDIBSurface(screenDC, sel.winW, sel.winH)
			if err != nil {
				finishErr = fmt.Errorf("创建遮罩缓冲失败: %w", err)
				return
			}
			defer func() {
				procCapSelectObject.Call(dimDC, dimOld)
				procCapDeleteObject.Call(dimBmp)
				procCapDeleteDC.Call(dimDC)
			}()

			backDC, backBmp, backOld, _, err := createDIBSurface(screenDC, sel.winW, sel.winH)
			if err != nil {
				finishErr = fmt.Errorf("创建双缓冲失败: %w", err)
				return
			}
			defer func() {
				procCapSelectObject.Call(backDC, backOld)
				procCapDeleteObject.Call(backBmp)
				procCapDeleteDC.Call(backDC)
			}()

			byteLen := sel.winW * sel.winH * 4
			srcSlice := unsafe.Slice((*byte)(srcBits), byteLen)
			dimSlice := unsafe.Slice((*byte)(dimBits), byteLen)
			if sel.imgW == sel.winW && sel.imgH == sel.winH {
				rgbaToBGRA(req.img, srcSlice, false)
				rgbaToBGRA(req.img, dimSlice, true)
			} else {
				rgbaToBGRAStretched(req.img, sel.winW, sel.winH, srcSlice, false)
				rgbaToBGRAStretched(req.img, sel.winW, sel.winH, dimSlice, true)
			}

			greenPen, _, _ := procCapCreatePen.Call(capPsSolid, 2, 0x0000FF00)
			if greenPen != 0 {
				defer procCapDeleteObject.Call(greenPen)
			}
			pillBrush, _, _ := procCapCreateSolidBrush.Call(0x001E1E1E)
			if pillBrush != 0 {
				defer procCapDeleteObject.Call(pillBrush)
			}
			nullBrush, _, _ := procCapGetStockObject.Call(capNullBrush)
			uiFont, _, _ := procCapGetStockObject.Call(capDefaultGuiFont)

			sel.srcDC = srcDC
			sel.dimDC = dimDC
			sel.backDC = backDC
			sel.greenPen = greenPen
			sel.pillBrush = pillBrush
			sel.nullBrush = nullBrush
			sel.uiFont = uiFont

			if sel.superseded.Load() {
				return
			}

			exStyle := uintptr(capWsExTopmost | capWsExToolWindow)
			hwnd, _, callErr := procCapCreateWindowExW.Call(
				exStyle,
				uintptr(unsafe.Pointer(className)),
				uintptr(unsafe.Pointer(title)),
				capWsPopup,
				uintptr(int32(req.targetBounds.Min.X)),
				uintptr(int32(req.targetBounds.Min.Y)),
				uintptr(int32(sel.winW)),
				uintptr(int32(sel.winH)),
				0, 0, hInst, 0,
			)
			if hwnd == 0 {
				finishErr = fmt.Errorf("CreateWindowExW 失败: %v", callErr)
				return
			}

			sel.hwnd.Store(hwnd)
			captureRegistry.Store(hwnd, sel)
			defer captureRegistry.Delete(hwnd)
			if sel.superseded.Load() {
				sel.closeWindow(hwnd)
				return
			}

			if ret, _, swpErr := procCapSetWindowPos.Call(
				hwnd,
				capHwndTopmost,
				uintptr(int32(req.targetBounds.Min.X)),
				uintptr(int32(req.targetBounds.Min.Y)),
				uintptr(int32(sel.winW)),
				uintptr(int32(sel.winH)),
				capSwpShowWindow,
			); ret == 0 {
				logHelper.Error("原生框选窗口 SetWindowPos 失败 (bounds=%v): %v", req.targetBounds, swpErr)
			}
			procCapShowWindow.Call(hwnd, capSwShow)
			procCapUpdateWindow.Call(hwnd)
			procCapSetForegroundWindow.Call(hwnd)
			procCapSetFocus.Call(hwnd)
			logHelper.WriteInfo("原生框选窗口已打开: bounds=%v", req.targetBounds)

			var msg capWinMsg
			for {
				ret, _, _ := procCapGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(ret) <= 0 {
					break
				}
				procCapTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
				procCapDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
			}
		}()

		if finishErr != nil {
			logHelper.Error("原生框选窗口失败: %v", finishErr)
		}
		if sel.superseded.Load() {
			return
		}
		if sel.hasResult && req.onSelect != nil {
			req.onSelect(req.img, sel.selectedLocal, sel.selectedScreen)
			return
		}
		if req.onCancel != nil {
			req.onCancel()
		}
	}()
}
