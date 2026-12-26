//go:build windows

package utils

import (
	"errors"
	"fmt"
	"image"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	capSrcCopy      = 0x00CC0020
	capDibRGBColors = 0
	capBiRGB        = 0
)

var (
	gdi32DLL                = windows.NewLazySystemDLL("gdi32.dll")
	procCapGetDC            = user32DLL.NewProc("GetDC")
	procCapReleaseDC        = user32DLL.NewProc("ReleaseDC")
	procCapCreateCompatDC   = gdi32DLL.NewProc("CreateCompatibleDC")
	procCapDeleteDC         = gdi32DLL.NewProc("DeleteDC")
	procCapCreateDIBSection = gdi32DLL.NewProc("CreateDIBSection")
	procCapSelectObject     = gdi32DLL.NewProc("SelectObject")
	procCapDeleteObject     = gdi32DLL.NewProc("DeleteObject")
	procCapBitBlt           = gdi32DLL.NewProc("BitBlt")
	procCapGdiFlush         = gdi32DLL.NewProc("GdiFlush")
)

type capBitmapInfoHeader struct {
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

type capBitmapInfo struct {
	BmiHeader capBitmapInfoHeader
	BmiColors [1]uint32
}

// captureRectPlatform 使用 CreateDIBSection + BitBlt 截取虚拟桌面区域，
// 避免 kbinani/screenshot 在已选入 DC 的位图上调用 GetDIBits 及未判空 GlobalAlloc 导致的崩溃风险。
func captureRectPlatform(rect image.Rectangle) (*image.RGBA, error) {
	w := rect.Dx()
	h := rect.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("截屏区域尺寸无效")
	}
	byteLen64 := int64(w) * int64(h) * 4
	if byteLen64 <= 0 || byteLen64 > math.MaxInt32 {
		return nil, fmt.Errorf("截屏区域过大: %dx%d", w, h)
	}
	byteLen := int(byteLen64)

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
		BiHeight:      -int32(h), // 负值表示自顶向下 DIB
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: capBiRGB,
	}

	var bits unsafe.Pointer
	hBmp, _, callErr := procCapCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bi)),
		capDibRGBColors,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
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

	ok, _, callErr := procCapBitBlt.Call(
		memDC,
		0, 0,
		uintptr(int32(w)),
		uintptr(int32(h)),
		screenDC,
		uintptr(int32(rect.Min.X)),
		uintptr(int32(rect.Min.Y)),
		capSrcCopy,
	)
	if ok == 0 {
		return nil, fmt.Errorf("BitBlt(%v) 失败: %v", rect, callErr)
	}
	procCapGdiFlush.Call()

	src := unsafe.Slice((*byte)(bits), byteLen)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bgraToOpaqueRGBA(src, img.Pix)
	return img, nil
}
