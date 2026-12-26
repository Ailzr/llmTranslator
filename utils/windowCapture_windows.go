//go:build windows

package utils

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wcGwlpExStyle             = ^uintptr(19) // -20
	wcWsExToolWindow          = 0x00000080
	wcWsExTransparent         = 0x00000020
	wcWsExLayered             = 0x00080000
	wcGwHwndPrev              = 3
	wcMonitorDefaultToNearest = 2
	wcDwmwaCloaked            = 14
	wcProcessQueryLimitedInfo = 0x1000
	wcPwRenderFullContent     = 0x00000002
	wcCapSrcCopy              = 0x00CC0020
	wcDIBRGBColors            = 0
	wcBiRGB                   = 0
)

var (
	dwmapiDLL = windows.NewLazySystemDLL("dwmapi.dll")

	procEnumWindows              = user32DLL.NewProc("EnumWindows")
	procIsWindow                 = user32DLL.NewProc("IsWindow")
	procIsWindowVisible          = user32DLL.NewProc("IsWindowVisible")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procGetWindow                = user32DLL.NewProc("GetWindow")
	procGetWindowTextW           = user32DLL.NewProc("GetWindowTextW")
	procGetWindowTextLengthW     = user32DLL.NewProc("GetWindowTextLengthW")
	procGetClassNameW            = user32DLL.NewProc("GetClassNameW")
	procGetWindowRect            = user32DLL.NewProc("GetWindowRect")
	procGetClientRect            = user32DLL.NewProc("GetClientRect")
	procClientToScreen           = user32DLL.NewProc("ClientToScreen")
	procGetWindowThreadProcessId = user32DLL.NewProc("GetWindowThreadProcessId")
	procGetWindowLongPtrW        = user32DLL.NewProc("GetWindowLongPtrW")
	procGetForegroundWindow      = user32DLL.NewProc("GetForegroundWindow")
	procPrintWindow              = user32DLL.NewProc("PrintWindow")
	procMonitorFromWindow        = user32DLL.NewProc("MonitorFromWindow")
	procGetMonitorInfoW          = user32DLL.NewProc("GetMonitorInfoW")

	procDwmGetWindowAttribute = dwmapiDLL.NewProc("DwmGetWindowAttribute")

	kernel32DLL                    = windows.NewLazySystemDLL("kernel32.dll")
	procOpenProcess                = kernel32DLL.NewProc("OpenProcess")
	procCloseHandle                = kernel32DLL.NewProc("CloseHandle")
	procQueryFullProcessImageNameW = kernel32DLL.NewProc("QueryFullProcessImageNameW")

	enumWinOnce     sync.Once
	enumWinCallback uintptr
	enumWinMu       sync.Mutex
	enumWinResults  []WindowInfo

	pwFallback printWindowFallbackTracker
)

type wcRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type wcPoint struct {
	X int32
	Y int32
}

func readProcessBaseName(pid uint32) string {
	if pid == 0 {
		return ""
	}
	hProc, _, _ := procOpenProcess.Call(wcProcessQueryLimitedInfo, 0, uintptr(pid))
	if hProc == 0 {
		return ""
	}
	defer procCloseHandle.Call(hProc)

	buf := make([]uint16, 260)
	size := uint32(len(buf))
	ret, _, _ := procQueryFullProcessImageNameW.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ret == 0 || size == 0 {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(buf[:size]))
}

func isWindowCloaked(hwnd uintptr) bool {
	if procDwmGetWindowAttribute.Find() != nil {
		return false
	}
	var cloaked uint32
	ret, _, _ := procDwmGetWindowAttribute.Call(hwnd, wcDwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
	return ret == 0 && cloaked != 0
}

func readWindowInfo(hwnd uintptr) (WindowInfo, bool) {
	if hwnd == 0 {
		return WindowInfo{}, false
	}
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return WindowInfo{}, false
	}
	if r, _, _ := procIsWindowVisible.Call(hwnd); r == 0 {
		return WindowInfo{}, false
	}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		return WindowInfo{}, false
	}
	if isWindowCloaked(hwnd) {
		return WindowInfo{}, false
	}

	titleLen, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if titleLen == 0 {
		return WindowInfo{}, false
	}
	titleBuf := make([]uint16, titleLen+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf)))
	title := windows.UTF16ToString(titleBuf)

	classBuf := make([]uint16, 256)
	cLen, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&classBuf[0])), uintptr(len(classBuf)))
	className := windows.UTF16ToString(classBuf[:cLen])

	var wr wcRect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return WindowInfo{}, false
	}
	bounds := image.Rect(int(wr.Left), int(wr.Top), int(wr.Right), int(wr.Bottom))

	var cr wcRect
	clientBounds := bounds
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); r != 0 {
		pt := wcPoint{X: 0, Y: 0}
		if r2, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt))); r2 != 0 {
			cb := image.Rect(int(pt.X), int(pt.Y), int(pt.X)+int(cr.Right-cr.Left), int(pt.Y)+int(cr.Bottom-cr.Top))
			if !cb.Empty() {
				clientBounds = cb
			}
		}
	}

	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))

	return WindowInfo{
		Handle:       hwnd,
		Title:        title,
		Class:        className,
		Process:      readProcessBaseName(pid),
		PID:          pid,
		Bounds:       bounds,
		ClientBounds: clientBounds,
	}, true
}

func enumWindowsProc(hwnd, _ uintptr) uintptr {
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, wcGwlpExStyle)
	if exStyle&wcWsExToolWindow != 0 {
		return 1
	}
	if info, ok := readWindowInfo(hwnd); ok {
		enumWinResults = append(enumWinResults, info)
	}
	return 1
}

// ListCapturableWindows 按 Z 序（从前到后）枚举当前所有可捕捉的可见顶层窗口。
func ListCapturableWindows() ([]WindowInfo, error) {
	enumWinOnce.Do(func() {
		enumWinCallback = syscall.NewCallback(enumWindowsProc)
	})

	enumWinMu.Lock()
	enumWinResults = enumWinResults[:0]
	ret, _, callErr := procEnumWindows.Call(enumWinCallback, 0)
	copied := make([]WindowInfo, len(enumWinResults))
	copy(copied, enumWinResults)
	enumWinMu.Unlock()

	if ret == 0 && callErr != nil && callErr != windows.ERROR_SUCCESS {
		return nil, fmt.Errorf("EnumWindows 失败: %v", callErr)
	}
	return FilterCapturableWindows(copied, uint32(os.Getpid())), nil
}

// IsWindowAlive 判断指定窗口句柄是否仍然存在（最小化/暂隐仍返回 true，关闭销毁返回 false）。
func IsWindowAlive(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := procIsWindow.Call(hwnd)
	return r != 0
}

// GetWindowBounds 刷新并返回指定 HWND 当前的窗口与客户区物理坐标。
func GetWindowBounds(hwnd uintptr) (WindowInfo, error) {
	info, ok := readWindowInfo(hwnd)
	if !ok {
		return WindowInfo{}, errors.New("目标窗口已关闭、隐藏或最小化")
	}
	return info, nil
}

// ForegroundWindow 返回当前活动前景窗口（排除当前进程自身）。
func ForegroundWindow() (WindowInfo, error) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	info, ok := readWindowInfo(hwnd)
	if !ok {
		return WindowInfo{}, errors.New("未找到有效的前景窗口")
	}
	if info.PID == uint32(os.Getpid()) {
		return WindowInfo{}, errors.New("当前前景窗口是程序自身，请先切到目标窗口")
	}
	return info, nil
}

type wcMonitorInfo struct {
	CbSize    uint32
	RcMonitor wcRect
	RcWork    wcRect
	DwFlags   uint32
}

func isFullscreenAndUnobstructed(hwnd uintptr, clientBounds image.Rectangle) bool {
	if hwnd == 0 || clientBounds.Empty() || procMonitorFromWindow.Find() != nil || procGetMonitorInfoW.Find() != nil {
		return false
	}
	var wr wcRect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return false
	}
	winBounds := image.Rect(int(wr.Left), int(wr.Top), int(wr.Right), int(wr.Bottom))
	hMon, _, _ := procMonitorFromWindow.Call(hwnd, wcMonitorDefaultToNearest)
	if hMon == 0 {
		return false
	}
	mi := wcMonitorInfo{CbSize: uint32(unsafe.Sizeof(wcMonitorInfo{}))}
	if r, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return false
	}
	monBounds := image.Rect(int(mi.RcMonitor.Left), int(mi.RcMonitor.Top), int(mi.RcMonitor.Right), int(mi.RcMonitor.Bottom))
	if !IsRectCoveringMonitor(winBounds, monBounds) {
		return false
	}

	selfPID := uint32(os.Getpid())
	cand, _, _ := procGetWindow.Call(hwnd, wcGwHwndPrev)
	for i := 0; i < 256 && cand != 0; i++ {
		if r, _, _ := procIsWindowVisible.Call(cand); r != 0 {
			if r2, _, _ := procIsIconic.Call(cand); r2 == 0 && !isWindowCloaked(cand) {
				var pid uint32
				procGetWindowThreadProcessId.Call(cand, uintptr(unsafe.Pointer(&pid)))
				exStyle, _, _ := procGetWindowLongPtrW.Call(cand, wcGwlpExStyle)
				isClickThroughLayer := (exStyle & (wcWsExTransparent | wcWsExLayered)) == (wcWsExTransparent | wcWsExLayered)
				if pid != selfPID && !isClickThroughLayer {
					var cr wcRect
					if r3, _, _ := procGetWindowRect.Call(cand, uintptr(unsafe.Pointer(&cr))); r3 != 0 {
						inter := image.Rect(int(cr.Left), int(cr.Top), int(cr.Right), int(cr.Bottom)).Intersect(clientBounds)
						if inter.Dx() >= 16 && inter.Dy() >= 16 {
							return false
						}
					}
				}
			}
		}
		cand, _, _ = procGetWindow.Call(cand, wcGwHwndPrev)
	}
	return true
}

// CaptureWindowImage 优先使用 PrintWindow(PW_RENDERFULLCONTENT) 后台抓取指定窗口客户区，
// 可绕过部分遮挡与自身覆盖层；若失败或返回纯黑帧（常见于硬件独占游戏），自动回退到桌面 BitBlt。
func CaptureWindowImage(hwnd uintptr, clientBounds image.Rectangle) (*image.RGBA, error) {
	return CaptureWindowImageEx(hwnd, clientBounds, false)
}

// CaptureWindowImageEx 在 allowDirectBitBlt 为 true（覆盖层已通过 WDA_EXCLUDEFROMCAPTURE 排除截屏）时：
// - 若目标窗口为无遮挡全屏/无边框全屏游戏，直接走桌面 BitBlt，避免 PrintWindow 触发 DWM/交换链闪烁；
// - 若某 HWND 的 PrintWindow 曾失败或返回纯黑帧，冷却期内直接走 BitBlt，避免每 400ms 重复闪烁。
func CaptureWindowImageEx(hwnd uintptr, clientBounds image.Rectangle, allowDirectBitBlt bool) (*image.RGBA, error) {
	if clientBounds.Empty() {
		return nil, errors.New("目标窗口客户区无效")
	}
	if hwnd != 0 {
		if allowDirectBitBlt && isFullscreenAndUnobstructed(hwnd, clientBounds) {
			return captureRectPlatform(clientBounds)
		}
		now := time.Now()
		if !pwFallback.ShouldSkipPrintWindow(hwnd, clientBounds, now) {
			if img, err := captureWithPrintWindow(hwnd, clientBounds); err == nil && !IsImageAllBlack(img) {
				pwFallback.RecordSuccess(hwnd)
				return img, nil
			}
			pwFallback.RecordFailure(hwnd, clientBounds, now)
		}
	}
	return captureRectPlatform(clientBounds)
}

func captureWithPrintWindow(hwnd uintptr, clientBounds image.Rectangle) (*image.RGBA, error) {
	var wr wcRect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return nil, errors.New("GetWindowRect 失败")
	}
	winBounds := image.Rect(int(wr.Left), int(wr.Top), int(wr.Right), int(wr.Bottom))
	w := winBounds.Dx()
	h := winBounds.Dy()
	byteLen64 := int64(w) * int64(h) * 4
	if w <= 0 || h <= 0 || byteLen64 <= 0 || byteLen64 > math.MaxInt32 {
		return nil, fmt.Errorf("窗口尺寸无效: %dx%d", w, h)
	}

	screenDC, _, callErr := procCapGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("GetDC 失败: %v", callErr)
	}
	defer procCapReleaseDC.Call(0, screenDC)

	memDC, _, callErr := procCapCreateCompatDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC 失败: %v", callErr)
	}
	defer procCapDeleteDC.Call(memDC)

	var bi capBitmapInfo
	bi.BmiHeader = capBitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(capBitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h),
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: wcBiRGB,
	}

	var bits unsafe.Pointer
	hBmp, _, callErr := procCapCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bi)),
		wcDIBRGBColors,
		uintptr(unsafe.Pointer(&bits)),
		0, 0,
	)
	if hBmp == 0 || bits == nil {
		if hBmp != 0 {
			procCapDeleteObject.Call(hBmp)
		}
		return nil, fmt.Errorf("CreateDIBSection 失败: %v", callErr)
	}
	defer procCapDeleteObject.Call(hBmp)

	oldBmp, _, callErr := procCapSelectObject.Call(memDC, hBmp)
	if oldBmp == 0 {
		return nil, fmt.Errorf("SelectObject 失败: %v", callErr)
	}
	defer procCapSelectObject.Call(memDC, oldBmp)

	ok, _, callErr := procPrintWindow.Call(hwnd, memDC, wcPwRenderFullContent)
	if ok == 0 {
		return nil, fmt.Errorf("PrintWindow 失败: %v", callErr)
	}
	procCapGdiFlush.Call()

	src := unsafe.Slice((*byte)(bits), int(byteLen64))
	fullImg := image.NewRGBA(image.Rect(0, 0, w, h))
	bgraToOpaqueRGBA(src, fullImg.Pix)

	offset := clientBounds.Sub(winBounds.Min).Intersect(fullImg.Bounds())
	if offset.Empty() {
		return fullImg, nil
	}
	return ToRGBA(fullImg.SubImage(offset)), nil
}
