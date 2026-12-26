package ocr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type PaddleOCR struct {
}

// API响应结构体
type OCRResponse struct {
	Text string `json:"text"`
}

var paddleHTTPClient = &http.Client{Timeout: 30 * time.Second}

func (p *PaddleOCR) TestOCR(testFilePath string) bool {
	text, err := p.GetOCR(testFilePath)
	if err != nil {
		logHelper.Error("PaddleOCR测试失败: %v", err)
		return false
	}
	return strings.TrimSpace(text) != ""
}

// 通过文件上传调用OCR
func (p *PaddleOCR) GetOCR(filePath string) (string, error) {
	baseURL := strings.TrimRight(configs.Setting.OCR.BaseUrl["paddle"], "/")
	if baseURL == "" {
		return "", fmt.Errorf("PaddleOCR BaseUrl 未配置")
	}

	file, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("打开文件失败: %w", err)
	}
	defer file.Close()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	// 添加文件字段
	part, err := writer.CreateFormFile("image", filepath.Base(file.Name()))
	if err != nil {
		return "", fmt.Errorf("创建表单文件失败: %w", err)
	}
	if _, err = io.Copy(part, file); err != nil {
		return "", fmt.Errorf("写入文件内容失败: %w", err)
	}

	// 添加语言参数
	if err = writer.WriteField("lang", configs.Setting.OCR.Lang); err != nil {
		return "", fmt.Errorf("写入语言参数失败: %w", err)
	}

	// 必须显式关闭才能生成正确的multipart内容
	if err = writer.Close(); err != nil {
		return "", fmt.Errorf("关闭multipart写入器失败: %w", err)
	}

	req, err := http.NewRequest("POST", baseURL+"/ocr", body)
	if err != nil {
		return "", fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := sendRequest(req)
	if err != nil {
		return "", fmt.Errorf("OCR请求失败: %w", err)
	}

	return resp.Text, nil
}

// 公共请求发送方法
func sendRequest(req *http.Request) (*OCRResponse, error) {
	resp, err := paddleHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求发送失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errorBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API返回错误: %s (%d)", string(errorBody), resp.StatusCode)
	}

	var result OCRResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("JSON解析失败: %w", err)
	}

	return &result, nil
}
