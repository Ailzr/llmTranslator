package detector

import (
	"image"
	"os"
	"path/filepath"
)

const (
	// RT-DETR-v2 (ogkalu/comic-text-and-bubble-detector) class IDs.
	ClassBubble     = 0
	ClassTextBubble = 1
	ClassTextFree   = 2

	InputSize = 640

	ModelFileName  = "detector_int8.onnx"
	ModelURL       = "https://huggingface.co/ogkalu/comic-text-and-bubble-detector/resolve/main/detector_int8.onnx"
	ModelSHA256    = "b5022ad46416b6fe4f88b0cc082cfd2ff5b1cfc624088c2f19879485493f5913"
	ORTDLLFileName = "onnxruntime.dll"
	ORTZipURL      = "https://github.com/microsoft/onnxruntime/releases/download/v1.32.0/onnxruntime-win-x64-1.32.0.zip"
)

// Box 描述检测出的单处气泡/文字区域（相对于输入检测图像的像素坐标）。
type Box struct {
	ID    int
	Class int
	Score float32
	Rect  image.Rectangle
}

// RawDetection 为 ONNX 模型原始输出条目。
type RawDetection struct {
	Class int
	Score float32
	X1    float32
	Y1    float32
	X2    float32
	Y2    float32
}

// Status 描述本地检测运行库与模型文件状态。
type Status struct {
	Dir        string
	ModelPath  string
	DLLPath    string
	HasModel   bool
	HasDLL     bool
	Loaded     bool
	Supported  bool
	LastErrStr string
}

// Ready 返回平台支持且模型与运行库均已就绪。
func (s Status) Ready() bool {
	return s.Supported && s.HasModel && s.HasDLL
}

// DefaultModelsDir 返回默认的本地模型目录（优先可执行文件同级 models/）。
func DefaultModelsDir() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		dir := filepath.Join(filepath.Dir(exe), "models")
		if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
			return dir
		}
		return dir
	}
	return "models"
}

// ResolveModelFiles 在可执行文件目录或当前工作目录下的 models/ 中查找模型与 onnxruntime.dll。
func ResolveModelFiles() (dir, modelPath, dllPath string, hasModel, hasDLL bool) {
	candidates := []string{DefaultModelsDir(), "models"}
	seen := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			abs = c
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		mp := filepath.Join(c, ModelFileName)
		dp := filepath.Join(c, ORTDLLFileName)
		_, mErr := os.Stat(mp)
		_, dErr := os.Stat(dp)
		if mErr == nil || dErr == nil {
			return c, mp, dp, mErr == nil, dErr == nil
		}
	}
	base := DefaultModelsDir()
	return base, filepath.Join(base, ModelFileName), filepath.Join(base, ORTDLLFileName), false, false
}
