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
	hwndTopmost      = ^uintptr(0) // (HWND)-1
	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	swpNoActivate    = 0x0010
	swpShowWindow    = 0x0040
	ulwAlpha         = 0x00000002
	acSrcOver        = 0x00
	acSrcAlpha       = 0x01
	dibRGBColors     = 0
	biRGB            = 0
	wdaExcludeCapt   = 0x00000011

	wmDestroy   = 0x0002
	wmAppRender = 0x8001
	wmAppHide   = 0x8002
	wmAppClose  = 0x8003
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
	overlayRegistry  sync.Map // hwnd(uintptr) -> *winOverlay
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
	hwnd     uintptr
	visible  atomic.Bool
	excluded atomic.Bool
	closed   atomic.Bool
	done     chan struct{}

	mu      sync.Mutex
	pending *overlayFrame
}

func sharedWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if v, ok := overlayRegistry.Load(hwnd); ok {
		ov := v.(*winOverlay)
		switch msg {
		case wmAppRender:
			ov.renderPending()
			return 0
		case wmAppHide:
			procShowWindow.Call(hwnd, swHide)
			ov.visible.Store(false)
			return 0
		case wmAppClose:
			procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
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

		exStyle := uintptr(wsExLayered | wsExTransparent | wsExTopmost | wsExToolWindow | wsExNoActivate)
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
	procShowWindow.Call(ov.hwnd, swShowNoActivate)
	procSetWindowPos.Call(
		ov.hwnd,
		hwndTopmost,
		0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoActivate|swpShowWindow,
	)
	ov.visible.Store(true)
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
