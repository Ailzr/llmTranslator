//go:build windows

package detector

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Verified directly against Microsoft onnxruntime-win-x64-1.32.0 include/onnxruntime_c_api.h.
const (
	ortSlotGetErrorMessage                = 2
	ortSlotCreateEnv                      = 3
	ortSlotCreateSession                  = 7
	ortSlotRun                            = 9
	ortSlotCreateSessionOptions           = 10
	ortSlotSetSessionGraphOptLevel        = 23
	ortSlotSetIntraOpNumThreads           = 24
	ortSlotCreateTensorWithDataAsOrtValue = 49
	ortSlotGetTensorMutableData           = 51
	ortSlotGetDimensionsCount             = 61
	ortSlotGetDimensions                  = 62
	ortSlotGetTensorTypeAndShape          = 65
	ortSlotCreateCpuMemoryInfo            = 69
	ortSlotReleaseEnv                     = 92
	ortSlotReleaseStatus                  = 93
	ortSlotReleaseMemoryInfo              = 94
	ortSlotReleaseSession                 = 95
	ortSlotReleaseValue                   = 96
	ortSlotReleaseTensorTypeAndShapeInfo  = 99
	ortSlotReleaseSessionOptions          = 100

	ortLoggingLevelError = 3
	ortEnableAll         = 99
	ortArenaAllocator    = 1
	ortMemTypeDefault    = 0
	onnxElemFloat        = 1
	onnxElemInt64        = 7

	loadWithAlteredSearchPath = 0x00000008
)

var (
	ortMu       sync.Mutex
	ortHandle   windows.Handle
	ortAPITable [128]uintptr
	ortAPIReady bool
	ortEnv      uintptr
	ortMemInfo  uintptr
	ortSession  uintptr
	ortLoadedMP string
	ortLastErr  string

	ortKernel32       = windows.NewLazySystemDLL("kernel32.dll")
	procRtlMoveMemory = ortKernel32.NewProc("RtlMoveMemory")
	procLstrlenA      = ortKernel32.NewProc("lstrlenA")
)

func ortCall(slot int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(ortAPITable[slot], args...)
	return r
}

func readCString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	n, _, _ := procLstrlenA.Call(ptr)
	if n == 0 {
		return ""
	}
	if n > 1024 {
		n = 1024
	}
	buf := make([]byte, n)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, n)
	return string(buf)
}

func ortStatusErr(status uintptr) error {
	if status == 0 {
		return nil
	}
	defer ortCall(ortSlotReleaseStatus, status)
	msg := readCString(ortCall(ortSlotGetErrorMessage, status))
	if msg == "" {
		return errors.New("ONNX Runtime 调用失败")
	}
	return errors.New(msg)
}

func cStringBytes(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

// GetStatus 返回当前检测模型与 ONNX Runtime 的就绪状态。
func GetStatus() Status {
	dir, mp, dp, hasModel, hasDLL := ResolveModelFiles()
	ortMu.Lock()
	loaded := ortSession != 0 && ortLoadedMP == mp
	lastErr := ortLastErr
	ortMu.Unlock()
	return Status{
		Dir:        dir,
		ModelPath:  mp,
		DLLPath:    dp,
		HasModel:   hasModel,
		HasDLL:     hasDLL,
		Loaded:     loaded,
		Supported:  true,
		LastErrStr: lastErr,
	}
}

// Reset 释放已加载的会话与模型状态（用于重新下载或升级模型后热加载）。
func Reset() {
	ortMu.Lock()
	defer ortMu.Unlock()
	if ortSession != 0 && ortAPIReady {
		ortCall(ortSlotReleaseSession, ortSession)
		ortSession = 0
	}
	ortLoadedMP = ""
	ortLastErr = ""
}

func ensureLoadedLocked() error {
	_, mp, dp, hasModel, hasDLL := ResolveModelFiles()
	if !hasDLL {
		err := fmt.Errorf("未找到 %s（请放置于 %s）", ORTDLLFileName, DefaultModelsDir())
		ortLastErr = err.Error()
		return err
	}
	if !hasModel {
		err := fmt.Errorf("未找到 %s（请放置于 %s）", ModelFileName, DefaultModelsDir())
		ortLastErr = err.Error()
		return err
	}
	if ortSession != 0 && ortLoadedMP == mp {
		return nil
	}

	if ortHandle == 0 {
		h, err := windows.LoadLibraryEx(dp, 0, loadWithAlteredSearchPath)
		if err != nil {
			wrap := fmt.Errorf("加载 %s 失败（若提示缺少 VCRUNTIME140.dll 请安装 VC++ 运行库）: %w", ORTDLLFileName, err)
			ortLastErr = wrap.Error()
			return wrap
		}
		ortHandle = h
	}

	if !ortAPIReady {
		procAddr, err := windows.GetProcAddress(ortHandle, "OrtGetApiBase")
		if err != nil {
			ortLastErr = err.Error()
			return fmt.Errorf("查找 OrtGetApiBase 失败: %w", err)
		}
		basePtr, _, _ := syscall.SyscallN(procAddr)
		if basePtr == 0 {
			err := errors.New("OrtGetApiBase 返回空指针")
			ortLastErr = err.Error()
			return err
		}
		var getAPIFn uintptr
		procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&getAPIFn)), basePtr, unsafe.Sizeof(getAPIFn))
		var api uintptr
		for _, ver := range []uintptr{17, 14, 12} {
			api, _, _ = syscall.SyscallN(getAPIFn, ver)
			if api != 0 {
				break
			}
		}
		if api == 0 {
			err := errors.New("当前 onnxruntime.dll 版本过旧，无法获取兼容 OrtApi")
			ortLastErr = err.Error()
			return err
		}
		procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&ortAPITable[0])), api, uintptr(len(ortAPITable))*unsafe.Sizeof(uintptr(0)))
		ortAPIReady = true
	}

	if ortEnv == 0 {
		logID := cStringBytes("llmTranslator")
		var env uintptr
		if err := ortStatusErr(ortCall(ortSlotCreateEnv, ortLoggingLevelError, uintptr(unsafe.Pointer(&logID[0])), uintptr(unsafe.Pointer(&env)))); err != nil {
			ortLastErr = err.Error()
			return fmt.Errorf("CreateEnv 失败: %w", err)
		}
		runtime.KeepAlive(logID)
		ortEnv = env
	}

	if ortMemInfo == 0 {
		var mem uintptr
		if err := ortStatusErr(ortCall(ortSlotCreateCpuMemoryInfo, ortArenaAllocator, ortMemTypeDefault, uintptr(unsafe.Pointer(&mem)))); err != nil {
			ortLastErr = err.Error()
			return fmt.Errorf("CreateCpuMemoryInfo 失败: %w", err)
		}
		ortMemInfo = mem
	}

	if ortSession != 0 {
		ortCall(ortSlotReleaseSession, ortSession)
		ortSession = 0
	}

	var opts uintptr
	if err := ortStatusErr(ortCall(ortSlotCreateSessionOptions, uintptr(unsafe.Pointer(&opts)))); err != nil {
		ortLastErr = err.Error()
		return fmt.Errorf("CreateSessionOptions 失败: %w", err)
	}
	defer ortCall(ortSlotReleaseSessionOptions, opts)

	threads := runtime.NumCPU() / 2
	if threads < 1 {
		threads = 1
	} else if threads > 4 {
		threads = 4
	}
	_ = ortStatusErr(ortCall(ortSlotSetIntraOpNumThreads, opts, uintptr(threads)))
	_ = ortStatusErr(ortCall(ortSlotSetSessionGraphOptLevel, opts, ortEnableAll))

	wPath, err := windows.UTF16PtrFromString(mp)
	if err != nil {
		ortLastErr = err.Error()
		return err
	}
	var sess uintptr
	if err := ortStatusErr(ortCall(ortSlotCreateSession, ortEnv, uintptr(unsafe.Pointer(wPath)), opts, uintptr(unsafe.Pointer(&sess)))); err != nil {
		ortLastErr = err.Error()
		return fmt.Errorf("加载模型 %s 失败: %w", ModelFileName, err)
	}
	runtime.KeepAlive(wPath)

	ortSession = sess
	ortLoadedMP = mp
	ortLastErr = ""
	return nil
}

// Detect 使用本地 ogkalu RT-DETR-v2 模型检测图像中的气泡文字区域，并按日漫阅读顺序编号（1..N）。
func Detect(img image.Image) ([]Box, error) {
	if img == nil || img.Bounds().Empty() {
		return nil, nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	imgTensor := PreprocessStretchRGB(img)
	origSizes := [2]int64{int64(w), int64(h)}
	imgShape := [4]int64{1, 3, InputSize, InputSize}
	sizeShape := [2]int64{1, 2}

	ortMu.Lock()
	defer ortMu.Unlock()
	if err := ensureLoadedLocked(); err != nil {
		return nil, err
	}

	var inImages, inSizes uintptr
	if err := ortStatusErr(ortCall(
		ortSlotCreateTensorWithDataAsOrtValue,
		ortMemInfo,
		uintptr(unsafe.Pointer(&imgTensor[0])),
		uintptr(len(imgTensor)*4),
		uintptr(unsafe.Pointer(&imgShape[0])),
		uintptr(len(imgShape)),
		onnxElemFloat,
		uintptr(unsafe.Pointer(&inImages)),
	)); err != nil {
		return nil, fmt.Errorf("创建 images 张量失败: %w", err)
	}
	defer ortCall(ortSlotReleaseValue, inImages)

	if err := ortStatusErr(ortCall(
		ortSlotCreateTensorWithDataAsOrtValue,
		ortMemInfo,
		uintptr(unsafe.Pointer(&origSizes[0])),
		uintptr(len(origSizes)*8),
		uintptr(unsafe.Pointer(&sizeShape[0])),
		uintptr(len(sizeShape)),
		onnxElemInt64,
		uintptr(unsafe.Pointer(&inSizes)),
	)); err != nil {
		return nil, fmt.Errorf("创建 orig_target_sizes 张量失败: %w", err)
	}
	defer ortCall(ortSlotReleaseValue, inSizes)

	nameImages := cStringBytes("images")
	nameSizes := cStringBytes("orig_target_sizes")
	nameLabels := cStringBytes("labels")
	nameBoxes := cStringBytes("boxes")
	nameScores := cStringBytes("scores")

	inNames := [2]uintptr{uintptr(unsafe.Pointer(&nameImages[0])), uintptr(unsafe.Pointer(&nameSizes[0]))}
	inputs := [2]uintptr{inImages, inSizes}
	outNames := [3]uintptr{
		uintptr(unsafe.Pointer(&nameLabels[0])),
		uintptr(unsafe.Pointer(&nameBoxes[0])),
		uintptr(unsafe.Pointer(&nameScores[0])),
	}
	var outputs [3]uintptr

	if err := ortStatusErr(ortCall(
		ortSlotRun,
		ortSession,
		0,
		uintptr(unsafe.Pointer(&inNames[0])),
		uintptr(unsafe.Pointer(&inputs[0])),
		2,
		uintptr(unsafe.Pointer(&outNames[0])),
		3,
		uintptr(unsafe.Pointer(&outputs[0])),
	)); err != nil {
		return nil, fmt.Errorf("RT-DETR 推理失败: %w", err)
	}
	defer func() {
		for _, v := range outputs {
			if v != 0 {
				ortCall(ortSlotReleaseValue, v)
			}
		}
	}()

	runtime.KeepAlive(imgTensor)
	runtime.KeepAlive(origSizes)
	runtime.KeepAlive(imgShape)
	runtime.KeepAlive(sizeShape)
	runtime.KeepAlive(nameImages)
	runtime.KeepAlive(nameSizes)
	runtime.KeepAlive(nameLabels)
	runtime.KeepAlive(nameBoxes)
	runtime.KeepAlive(nameScores)
	runtime.KeepAlive(inNames)
	runtime.KeepAlive(inputs)
	runtime.KeepAlive(outNames)

	if outputs[0] == 0 || outputs[1] == 0 || outputs[2] == 0 {
		return nil, errors.New("RT-DETR 返回空输出张量")
	}

	var info uintptr
	if err := ortStatusErr(ortCall(ortSlotGetTensorTypeAndShape, outputs[2], uintptr(unsafe.Pointer(&info)))); err != nil {
		return nil, fmt.Errorf("读取 scores 形状失败: %w", err)
	}
	defer ortCall(ortSlotReleaseTensorTypeAndShapeInfo, info)

	var ndim uintptr
	if err := ortStatusErr(ortCall(ortSlotGetDimensionsCount, info, uintptr(unsafe.Pointer(&ndim)))); err != nil {
		return nil, err
	}
	if ndim < 2 || ndim > 4 {
		return nil, fmt.Errorf("非预期的 scores 维度数: %d", ndim)
	}
	dims := make([]int64, ndim)
	if err := ortStatusErr(ortCall(ortSlotGetDimensions, info, uintptr(unsafe.Pointer(&dims[0])), ndim)); err != nil {
		return nil, err
	}
	numQ := int(dims[1])
	if numQ <= 0 || numQ > 2000 {
		return nil, fmt.Errorf("非预期的检测框数量: %d", numQ)
	}

	var lblPtr, boxPtr, scrPtr unsafe.Pointer
	if err := ortStatusErr(ortCall(ortSlotGetTensorMutableData, outputs[0], uintptr(unsafe.Pointer(&lblPtr)))); err != nil {
		return nil, err
	}
	if err := ortStatusErr(ortCall(ortSlotGetTensorMutableData, outputs[1], uintptr(unsafe.Pointer(&boxPtr)))); err != nil {
		return nil, err
	}
	if err := ortStatusErr(ortCall(ortSlotGetTensorMutableData, outputs[2], uintptr(unsafe.Pointer(&scrPtr)))); err != nil {
		return nil, err
	}

	labels := unsafe.Slice((*int64)(lblPtr), numQ)
	boxes := unsafe.Slice((*float32)(boxPtr), numQ*4)
	scores := unsafe.Slice((*float32)(scrPtr), numQ)

	raw := make([]RawDetection, 0, 32)
	for i := 0; i < numQ; i++ {
		sc := scores[i]
		if sc < 0.25 {
			continue
		}
		base := i * 4
		raw = append(raw, RawDetection{
			Class: int(labels[i]),
			Score: sc,
			X1:    boxes[base],
			Y1:    boxes[base+1],
			X2:    boxes[base+2],
			Y2:    boxes[base+3],
		})
	}
	return PostprocessDetections(raw, image.Rect(0, 0, w, h)), nil
}
