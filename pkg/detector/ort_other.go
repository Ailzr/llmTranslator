//go:build !windows

package detector

import (
	"errors"
	"image"
)

func GetStatus() Status {
	dir, mp, dp, hasModel, hasDLL := ResolveModelFiles()
	return Status{
		Dir:       dir,
		ModelPath: mp,
		DLLPath:   dp,
		HasModel:  hasModel,
		HasDLL:    hasDLL,
		Supported: false,
	}
}

func Reset() {}

func Detect(_ image.Image) ([]Box, error) {
	return nil, errors.New("当前平台暂未启用本地 ONNX 检测器，将使用纯 VLM 模式")
}
