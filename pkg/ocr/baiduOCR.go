package ocr

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"llmTranslator/configs"
	"llmTranslator/langMap"
	"llmTranslator/logHelper"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type BaiduOCR struct {
}

type BaiduOCRResponse struct {
	WordsResult    []map[string]string `json:"words_result"`
	WordsResultNum int                 `json:"words_result_num"`
	LogId          int64               `json:"log_id"`
	ErrorCode      int                 `json:"error_code"`
	ErrorMsg       string              `json:"error_msg"`
}

type baiduTokenResponse struct {
	AccessToken      string `json:"access_token"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

var (
	baiduHTTPClient = &http.Client{Timeout: 30 * time.Second}
	baiduTokenMu    sync.Mutex
)

// InvalidateBaiduToken clears the cached Baidu OCR access token so it will be fetched again on next call.
func InvalidateBaiduToken() {
	baiduTokenMu.Lock()
	defer baiduTokenMu.Unlock()
	configs.Setting.OCR.Baidu.AccessToken = ""
	configs.Setting.OCR.Baidu.GenerateTime = time.Time{}
}

func (b *BaiduOCR) TestOCR(testFilePath string) bool {
	text, err := b.GetOCR(testFilePath)
	if err != nil {
		logHelper.Error("BaiduOCR测试失败: %v", err)
		return false
	}
	return strings.TrimSpace(text) != ""
}

func fetchAccessTokenLocked() error {
	apiKey := configs.Setting.OCR.Baidu.APIKey
	apiSecret := configs.Setting.OCR.Baidu.APISecret
	if apiKey == "" || apiSecret == "" {
		return fmt.Errorf("百度OCR API Key或Secret为空")
	}

	query := url.Values{}
	query.Set("grant_type", "client_credentials")
	query.Set("client_id", apiKey)
	query.Set("client_secret", apiSecret)
	accessUrl := "https://aip.baidubce.com/oauth/2.0/token?" + query.Encode()

	req, err := http.NewRequest("POST", accessUrl, nil)
	if err != nil {
		return err
	}
	req.Header.Add("Accept", "application/json")

	res, err := baiduHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("获取Token返回错误: %s (%d)", string(body), res.StatusCode)
	}

	var resp baiduTokenResponse
	if err = json.Unmarshal(body, &resp); err != nil {
		return fmt.Errorf("解析Token响应失败: %w", err)
	}
	if resp.Error != "" || resp.AccessToken == "" {
		return fmt.Errorf("百度Token接口错误: %s (%s)", resp.ErrorDescription, resp.Error)
	}

	configs.Setting.OCR.Baidu.AccessToken = resp.AccessToken
	configs.Setting.OCR.Baidu.GenerateTime = time.Now()
	configs.WriteSettingToFile()
	return nil
}

func ensureAccessToken(forceRefresh bool) (string, error) {
	baiduTokenMu.Lock()
	defer baiduTokenMu.Unlock()

	// 百度官方说有效期最长时间为30天，这里设置为时间超过25天判断为过期
	expired := configs.Setting.OCR.Baidu.GenerateTime.IsZero() ||
		time.Since(configs.Setting.OCR.Baidu.GenerateTime) > 24*25*time.Hour
	if forceRefresh || configs.Setting.OCR.Baidu.AccessToken == "" || expired {
		if err := fetchAccessTokenLocked(); err != nil {
			return "", fmt.Errorf("获取百度OCR API Token失败: %w", err)
		}
	}
	return configs.Setting.OCR.Baidu.AccessToken, nil
}

func jointOCRResult(ocrResult *BaiduOCRResponse) string {
	lines := make([]string, 0, len(ocrResult.WordsResult))
	for _, item := range ocrResult.WordsResult {
		if w := item["words"]; w != "" {
			lines = append(lines, w)
		}
	}
	return strings.Join(lines, "\n")
}

// 根据文件路径获取OCR结果
func (b *BaiduOCR) GetOCR(filePath string) (string, error) {
	baseURL := strings.TrimRight(configs.Setting.OCR.BaseUrl["baidu"], "/")
	if baseURL == "" {
		return "", fmt.Errorf("百度OCR BaseUrl 未配置")
	}
	lang, ok := langMap.LangMapToBaidu[configs.Setting.OCR.Lang]
	if !ok {
		return "", fmt.Errorf("百度OCR 不支持的语言: %s", configs.Setting.OCR.Lang)
	}

	imageBytes, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("读取图片失败: %w", err)
	}
	base64Image := base64.StdEncoding.EncodeToString(imageBytes)

	params := url.Values{}
	params.Add("image", base64Image)
	params.Add("language_type", lang)
	encodedParams := params.Encode()

	for attempt := 0; attempt < 2; attempt++ {
		token, err := ensureAccessToken(attempt > 0)
		if err != nil {
			return "", err
		}
		reqUrl := fmt.Sprintf("%s?access_token=%s", baseURL, url.QueryEscape(token))

		res, err := baiduHTTPClient.Post(reqUrl, "application/x-www-form-urlencoded", bytes.NewBufferString(encodedParams))
		if err != nil {
			return "", fmt.Errorf("发送请求失败: %w", err)
		}
		body, readErr := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if readErr != nil {
			return "", fmt.Errorf("读取响应失败: %w", readErr)
		}
		if res.StatusCode != http.StatusOK {
			return "", fmt.Errorf("百度OCR返回HTTP错误: %s (%d)", string(body), res.StatusCode)
		}

		data := &BaiduOCRResponse{}
		if err = json.Unmarshal(body, data); err != nil {
			return "", fmt.Errorf("解析响应失败: %w", err)
		}
		// 110: Access token invalid, 111: Access token expired
		if (data.ErrorCode == 110 || data.ErrorCode == 111) && attempt == 0 {
			continue
		}
		if data.ErrorCode != 0 {
			return "", fmt.Errorf("百度OCR接口错误(%d): %s", data.ErrorCode, data.ErrorMsg)
		}

		return jointOCRResult(data), nil
	}

	return "", fmt.Errorf("百度OCR请求失败")
}
