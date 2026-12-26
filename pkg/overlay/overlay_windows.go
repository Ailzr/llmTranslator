//go:build windows

package overlay

import (
	"errors"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wsPopup          = 0x80000000
	wsExLayered      = 0x00080000
	wsExTransparent  = 0x00000020
	wsExTopmost      = 0x00000008
	wsExToolWindow   = 0x00000080
	wsExNoActivate   = 0x08000000
	swHide           = 0
	swShowNoActivate = 4
	hwndTop          = uintptr(0)
	hwndTopmost      = ^uintptr(0) // (HWND)-1
	hwndNotopmost    = ^uintptr(1) // (HWND)-2
	gwlpExStyle      = ^uintptr(19)
	gwHwndPrev       = 3
	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	swpNoRedraw      = 0x0008
	swpNoActivate    = 0x0010
	swpShowWindow    = 0x0040
	swpNoSendChg     = 0x0400
	ulwAlpha         = 0x00000002
	acSrcOver        = 0x00
	acSrcAlpha       = 0x01
	dibRGBColors     = 0
	biRGB            = 0
	wdaExcludeCapt   = 0x00000011

	wmDestroy       = 0x0002
	wmTimer         = 0x0113
	wmAppRender     = 0x8001
	wmAppHide       = 0x8002
	wmAppClose      = 0x8003
	wmAppSyncZOrder = 0x8004

	timerIDZOrder = 1
	timerZOrderMs = 500

	eventSystemForeground    = 0x0003
	eventSystemMoveSizeEnd   = 0x000B
	eventSystemMinimizeStart = 0x0016
	eventSystemMinimizeEnd   = 0x0017
	winEventOutOfContext     = 0x0000
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
	procCreateWindowExW          = user32.NewProc("CreateWindowExW")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procDestroyWindow            = user32.NewProc("DestroyWindow")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procGetWindow                = user32.NewProc("GetWindow")
	procGetWindowLongPtrW        = user32.NewProc("GetWindowLongPtrW")
	procIsWindow                 = user32.NewProc("IsWindow")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsIconic                 = user32.NewProc("IsIconic")
	procSetTimer                 = user32.NewProc("SetTimer")
	procKillTimer                = user32.NewProc("KillTimer")
	procSetWinEventHook          = user32.NewProc("SetWinEventHook")
	procUnhookWinEvent           = user32.NewProc("UnhookWinEvent")
	procUpdateLayeredWindow      = user32.NewProc("UpdateLayeredWindow")
	procSetWindowDisplayAffinity = user32.NewProc("SetWindowDisplayAffinity")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procTranslateMessage         = user32.NewProc("TranslateMessage")
	procDispatchMessageW         = user32.NewProc("DispatchMessageW")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procPostQuitMessage          = user32.NewProc("PostQuitMessage")
	procSetThreadDpiAwarenessCtx = user32.NewProc("SetThreadDpiAwarenessContext")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")

	overlayClassOnce sync.Once
	overlayClassErr  error
	overlayWndProc   uintptr
	overlayWinEvProc uintptr
	overlayRegistry  sync.Map // hwnd(uintptr) -> *winOverlay
	winEventRegistry sync.Map // hook(uintptr) -> *winOverlay
)

type winPoint struct {
	X int32
	Y int32
}

type winSize struct {
	CX int32
	CY int32
}

type winBlendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type winBitmapInfoHeader struct {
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

type winBitmapInfo struct {
	BmiHeader winBitmapInfoHeader
	BmiColors [1]uint32
}

type winClassExW struct {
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

type winMsg struct {
	Hwnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       winPoint
	LPrivate uint32
}

type overlayFrame struct {
	bounds image.Rectangle
	img    *image.RGBA
}

type winOverlay struct {
	hwnd          uintptr
	anchorHWND    atomic.Uintptr
	visible       atomic.Bool
	excluded      atomic.Bool
	closed        atomic.Bool
	done          chan struct{}
	eventHook     uintptr
	timerActive   bool
	syncingZOrder bool

	mu      sync.Mutex
	pending *overlayFrame
}

func sharedWinEventProc(hHook, event, hwnd, idObject, _, _, _ uintptr) uintptr {
	if idObject != 0 {
		return 0
	}
	switch event {
	case eventSystemForeground, eventSystemMoveSizeEnd, eventSystemMinimizeStart, eventSystemMinimizeEnd:
	default:
		return 0
	}
	if v, ok := winEventRegistry.Load(hHook); ok {
		ov := v.(*winOverlay)
		if hwnd != ov.hwnd && ov.visible.Load() && ov.anchorHWND.Load() != 0 {
			ov.applyZOrder(false)
			ov.updateZOrderTimer()
		}
	}
	return 0
}

func sharedWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if v, ok := overlayRegistry.Load(hwnd); ok {
		ov := v.(*winOverlay)
		switch msg {
		case wmAppRender:
			ov.renderPending()
			return 0
		case wmAppHide:
			ov.stopZOrderTimer()
			procShowWindow.Call(hwnd, swHide)
			ov.visible.Store(false)
			return 0
		case wmAppSyncZOrder:
			if ov.visible.Load() {
				ov.applyZOrder(false)
			}
			ov.updateZOrderTimer()
			return 0
		case wmTimer:
			if wParam == timerIDZOrder {
				if ov.visible.Load() && ov.anchorHWND.Load() != 0 {
					ov.applyZOrder(false)
				}
				ov.updateZOrderTimer()
				return 0
			}
		case wmAppClose:
			procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			ov.stopZOrderTimer()
			if ov.eventHook != 0 {
				winEventRegistry.Delete(ov.eventHook)
				procUnhookWinEvent.Call(ov.eventHook)
				ov.eventHook = 0
			}
			overlayRegistry.Delete(hwnd)
			procPostQuitMessage.Call(0)
			return 0
		}
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func ensureOverlayClass(hInst uintptr, className *uint16) error {
	overlayClassOnce.Do(func() {
		overlayWndProc = syscall.NewCallback(sharedWndProc)
		overlayWinEvProc = syscall.NewCallback(sharedWinEventProc)
		wc := winClassExW{
			CbSize:        uint32(unsafe.Sizeof(winClassExW{})),
			LpfnWndProc:   overlayWndProc,
			HInstance:     hInst,
			LpszClassName: className,
		}
		ret, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if ret == 0 {
			overlayClassErr = callErr
		}
	})
	return overlayClassErr
}

func newPlatformOverlay() (Window, error) {
	ov := &winOverlay{
		done: make(chan struct{}),
	}
	ready := make(chan error, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(ov.done)
		sentReady := false
		sendReady := func(err error) {
			if !sentReady {
				sentReady = true
				ready <- err
			}
		}
		defer func() {
			if r := recover(); r != nil {
				sendReady(errors.New("overlay 线程异常退出"))
			}
		}()

		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4，确保跨屏混合 DPI 下物理像素一一对应。
		if procSetThreadDpiAwarenessCtx.Find() == nil {
			procSetThreadDpiAwarenessCtx.Call(^uintptr(3))
		}

		className, err := windows.UTF16PtrFromString("llmTranslatorOverlayClass")
		if err != nil {
			sendReady(err)
			return
		}
		title, err := windows.UTF16PtrFromString("llmTranslatorOverlay")
		if err != nil {
			sendReady(err)
			return
		}
		hInst, _, _ := procGetModuleHandleW.Call(0)
		if err := ensureOverlayClass(hInst, className); err != nil {
			sendReady(err)
			return
		}

		// 不在创建时固定 WS_EX_TOPMOST；改为由 applyZOrder 根据是否锚定窗口动态置顶或跟随目标窗口 Z 序。
		exStyle := uintptr(wsExLayered | wsExTransparent | wsExToolWindow | wsExNoActivate)
		hwnd, _, callErr := procCreateWindowExW.Call(
			exStyle,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(title)),
			wsPopup,
			0, 0, 1, 1,
			0, 0, hInst, 0,
		)
		if hwnd == 0 {
			sendReady(callErr)
			return
		}

		ov.hwnd = hwnd
		overlayRegistry.Store(hwnd, ov)

		if procSetWinEventHook.Find() == nil {
			hook, _, _ := procSetWinEventHook.Call(
				eventSystemForeground,
				eventSystemMinimizeEnd,
				0,
				overlayWinEvProc,
				0,
				0,
				winEventOutOfContext,
			)
			if hook != 0 {
				ov.eventHook = hook
				winEventRegistry.Store(hook, ov)
			}
		}

		// Win10 2004+ 排除在截图与录屏之外，实现自动监测零闪烁、不污染 OCR/VLM 输入。
		if r, _, _ := procSetWindowDisplayAffinity.Call(hwnd, wdaExcludeCapt); r != 0 {
			ov.excluded.Store(true)
		}

		sendReady(nil)

		var msg winMsg
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()

	if err := <-ready; err != nil {
		return nil, err
	}
	return ov, nil
}

func (ov *winOverlay) stopZOrderTimer() {
	if ov.timerActive && ov.hwnd != 0 {
		procKillTimer.Call(ov.hwnd, timerIDZOrder)
		ov.timerActive = false
	}
}

func (ov *winOverlay) updateZOrderTimer() {
	want := ov.visible.Load() && ov.anchorHWND.Load() != 0 && ov.hwnd != 0
	if want && !ov.timerActive {
		procSetTimer.Call(ov.hwnd, timerIDZOrder, timerZOrderMs, 0)
		ov.timerActive = true
	} else if !want && ov.timerActive {
		ov.stopZOrderTimer()
	}
}

func winIsTopmost(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlpExStyle)
	return (exStyle & wsExTopmost) != 0
}

func winGetPrev(hwnd uintptr) uintptr {
	if hwnd == 0 {
		return 0
	}
	prev, _, _ := procGetWindow.Call(hwnd, gwHwndPrev)
	return prev
}

func winIsAnchorVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return false
	}
	if r, _, _ := procIsWindowVisible.Call(hwnd); r == 0 {
		return false
	}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		return false
	}
	return true
}

func (ov *winOverlay) applyZOrder(showIfValid bool) {
	if ov.hwnd == 0 || ov.syncingZOrder {
		return
	}
	ov.syncingZOrder = true
	defer func() { ov.syncingZOrder = false }()

	anchor := ov.anchorHWND.Load()
	if anchor != 0 && !winIsAnchorVisible(anchor) {
		ov.stopZOrderTimer()
		procShowWindow.Call(ov.hwnd, swHide)
		ov.visible.Store(false)
		return
	}
	if !ov.visible.Load() && !showIfValid {
		return
	}

	insertAfter, needDemote, needMove := computeZOrderInsertAfter(ov.hwnd, anchor, winGetPrev, winIsTopmost)
	wasVisible := ov.visible.Load()
	if needDemote {
		procSetWindowPos.Call(ov.hwnd, hwndNotopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoRedraw|swpNoActivate|swpNoSendChg)
	}
	if needMove {
		flags := uintptr(swpNoMove | swpNoSize | swpNoRedraw | swpNoActivate | swpNoSendChg)
		if showIfValid && !wasVisible {
			flags |= swpShowWindow
		}
		procSetWindowPos.Call(ov.hwnd, insertAfter, 0, 0, 0, 0, flags)
	} else if showIfValid && !wasVisible {
		procShowWindow.Call(ov.hwnd, swShowNoActivate)
	}
	if showIfValid {
		ov.visible.Store(true)
	}
}

func (ov *winOverlay) renderPending() {
	ov.mu.Lock()
	frame := ov.pending
	ov.pending = nil
	ov.mu.Unlock()

	if frame == nil || frame.img == nil || frame.bounds.Empty() {
		return
	}
	w, h := frame.bounds.Dx(), frame.bounds.Dy()
	if w <= 0 || h <= 0 {
		return
	}

	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return
	}
	defer procDeleteDC.Call(memDC)

	var bi winBitmapInfo
	bi.BmiHeader = winBitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(winBitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h), // 负值表示自顶向下 DIB
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: biRGB,
	}

	var bits unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hBmp == 0 || bits == nil {
		return
	}
	defer procDeleteObject.Call(hBmp)

	dst := unsafe.Slice((*byte)(bits), w*h*4)
	RGBAToPremultipliedBGRA(frame.img, dst)

	oldBmp, _, _ := procSelectObject.Call(memDC, hBmp)
	if oldBmp == 0 {
		return
	}
	defer procSelectObject.Call(memDC, oldBmp)

	ptDst := winPoint{X: int32(frame.bounds.Min.X), Y: int32(frame.bounds.Min.Y)}
	size := winSize{CX: int32(w), CY: int32(h)}
	ptSrc := winPoint{X: 0, Y: 0}
	blend := winBlendFunction{
		BlendOp:             acSrcOver,
		BlendFlags:          0,
		SourceConstantAlpha: 255,
		AlphaFormat:         acSrcAlpha,
	}

	procUpdateLayeredWindow.Call(
		ov.hwnd,
		screenDC,
		uintptr(unsafe.Pointer(&ptDst)),
		uintptr(unsafe.Pointer(&size)),
		memDC,
		uintptr(unsafe.Pointer(&ptSrc)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		ulwAlpha,
	)
	ov.applyZOrder(true)
	ov.updateZOrderTimer()
}

func (ov *winOverlay) Show(bounds image.Rectangle, img *image.RGBA) error {
	if ov.closed.Load() {
		return errors.New("覆盖层已关闭")
	}
	if img == nil || bounds.Empty() {
		ov.Hide()
		return nil
	}
	ov.mu.Lock()
	ov.pending = &overlayFrame{bounds: bounds, img: img}
	ov.mu.Unlock()

	ret, _, err := procPostMessageW.Call(ov.hwnd, wmAppRender, 0, 0)
	if ret == 0 {
		return err
	}
	return nil
}

func (ov *winOverlay) Hide() {
	if ov.closed.Load() {
		return
	}
	ov.mu.Lock()
	ov.pending = nil
	ov.mu.Unlock()
	procPostMessageW.Call(ov.hwnd, wmAppHide, 0, 0)
}

func (ov *winOverlay) SetAnchorWindow(hwnd uintptr) {
	if ov.anchorHWND.Swap(hwnd) == hwnd {
		return
	}
	if ov.closed.Load() || ov.hwnd == 0 {
		return
	}
	procPostMessageW.Call(ov.hwnd, wmAppSyncZOrder, 0, 0)
}

func (ov *winOverlay) IsVisible() bool {
	return ov.visible.Load()
}

func (ov *winOverlay) IsExcludedFromCapture() bool {
	return ov.excluded.Load()
}

func (ov *winOverlay) Close() {
	if !ov.closed.CompareAndSwap(false, true) {
		return
	}
	if ov.hwnd != 0 {
		procPostMessageW.Call(ov.hwnd, wmAppClose, 0, 0)
	}
	<-ov.done
}
