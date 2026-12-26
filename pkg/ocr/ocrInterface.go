package ocr

import (
	"fmt"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"path/filepath"
)

type InterfaceOCR interface {
	GetOCR(filePath string) (string, error)
	TestOCR(testFilePath string) bool
}

var (
	tmpFilePath = filepath.Join("tmp_img", "tmp.png")
	testFileDir = "ocrTest"
)

var LocalOCR = []string{"paddle", "dango"}

func NewOCRTool(provider string) (InterfaceOCR, error) {
	switch provider {
	case "paddle":
		return &PaddleOCR{}, nil
	case "dango":
		return &DangoOCR{}, nil
	case "baidu":
		return &BaiduOCR{}, nil
	default:
		return nil, fmt.Errorf("不支持的ocr供应商: %s", provider)
	}
}

func GetOCRResult() (string, error) {
	ocr, err := NewOCRTool(configs.Setting.OCR.Provider)
	if err != nil {
		logHelper.Error("%v", err)
		return "", err
	}
	text, err := ocr.GetOCR(tmpFilePath)
	if err != nil {
		logHelper.Error("%v", err)
		return "", err
	}
	return text, nil
}

func OCRTest() bool {
	ocr, err := NewOCRTool(configs.Setting.OCR.Provider)
	if err != nil {
		logHelper.Error("%v", err)
		return false
	}
	testFilePath := filepath.Join(testFileDir, fmt.Sprintf("test_%s.png", configs.Setting.OCR.Lang))
	return ocr.TestOCR(testFilePath)
}
