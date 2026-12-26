package ocr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"llmTranslator/configs"
	"llmTranslator/langMap"
	"llmTranslator/logHelper"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

type DangoOCR struct {
}

type DangoResponse struct {
	Code      int
	Data      []dangoData
	Message   string
	RequestId string
}

type dangoData struct {
	Coordinate struct {
		LowerLeft  []float32
		LowerRight []float32
		UpperLeft  []float32
		UpperRight []float32
	}
	Score float64
	Words string
}

type dangoRequest struct {
	ImagePath string
	Language  string
}

var dangoHTTPClient = &http.Client{Timeout: 30 * time.Second}

func (d *DangoOCR) TestOCR(testFilePath string) bool {
	text, err := d.GetOCR(testFilePath)
	if err != nil {
		logHelper.Error("DangoOCR测试失败: %v", err)
		return false
	}
	return strings.TrimSpace(text) != ""
}

func parseDangoResponse(dangoResponse *DangoResponse) string {
	lines := make([]string, 0, len(dangoResponse.Data))
	for _, data := range dangoResponse.Data {
		if data.Words != "" {
			lines = append(lines, data.Words)
		}
	}
	return strings.Join(lines, "\n")
}

func (d *DangoOCR) GetOCR(filePath string) (string, error) {
	baseUrl := strings.TrimRight(configs.Setting.OCR.BaseUrl["dango"], "/")
	if baseUrl == "" {
		return "", fmt.Errorf("DangoOCR BaseUrl 未配置")
	}
	lang, ok := langMap.LangMapToDango[configs.Setting.OCR.Lang]
	if !ok {
		return "", fmt.Errorf("DangoOCR 不支持的语言: %s", configs.Setting.OCR.Lang)
	}
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return "", fmt.Errorf("获取图片绝对路径失败: %w", err)
	}

	req := &dangoRequest{
		ImagePath: absPath,
		Language:  lang,
	}

	reqBody, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("JSON序列化失败: %w", err)
	}
	apiURL := baseUrl + "/ocr/api"

	res, err := dangoHTTPClient.Post(apiURL, "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return "", fmt.Errorf("DangoOCR请求失败: %w", err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return "", fmt.Errorf("读取DangoOCR响应失败: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("DangoOCR返回错误: %s (%d)", string(body), res.StatusCode)
	}

	dangoResponse := &DangoResponse{}
	if err = json.Unmarshal(body, dangoResponse); err != nil {
		return "", fmt.Errorf("解析DangoOCR响应失败: %w", err)
	}
	if dangoResponse.Code != 0 {
		return "", fmt.Errorf("DangoOCR接口错误: %s", dangoResponse.Message)
	}

	return parseDangoResponse(dangoResponse), nil
}
