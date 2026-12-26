package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"llmTranslator/configs"
	"llmTranslator/langMap"
	"llmTranslator/logHelper"
	"net/http"
	"strings"
	"time"
)

type OllamaLLM struct {
}

// Ollama 请求结构
type OllamaRequest struct {
	Model   string  `json:"model"`
	Prompt  string  `json:"prompt"`
	Stream  bool    `json:"stream"`
	Options Options `json:"options,omitempty"`
}

type Options struct {
	Temperature *float32 `json:"temperature,omitempty"`
	MaxTokens   int      `json:"num_predict,omitempty"`
}

// Ollama 响应结构
type OllamaResponse struct {
	Response string `json:"response"`
	Done     bool   `json:"done"`
	Error    string `json:"error,omitempty"`
}

type ollamaTagsResponse struct {
	Models []struct {
		Name string `json:"name"`
	} `json:"models"`
}

var ollamaHTTPClient = &http.Client{}

func ollamaTimeout() time.Duration {
	if configs.Setting.LLM.MaxResponseTime > 0 {
		return time.Duration(configs.Setting.LLM.MaxResponseTime) * time.Second
	}
	return 60 * time.Second
}

func ollamaBaseURL() (string, error) {
	baseURL := strings.TrimRight(configs.Setting.LLM.BaseUrl["ollama"], "/")
	if baseURL == "" {
		return "", fmt.Errorf("Ollama BaseUrl 未配置")
	}
	return baseURL, nil
}

func (o *OllamaLLM) TestLLM() bool {
	baseURL, err := ollamaBaseURL()
	if err != nil {
		logHelper.Error("%v", err)
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", baseURL+"/api/tags", nil)
	if err != nil {
		logHelper.Error("创建请求失败: %v", err)
		return false
	}
	resp, err := ollamaHTTPClient.Do(req)
	if err != nil {
		logHelper.Error("API请求失败: %v", err)
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		logHelper.Error("API返回错误: %s", resp.Status)
		return false
	}

	var tags ollamaTagsResponse
	if err = json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		logHelper.Error("JSON解析失败: %v", err)
		return false
	}

	targetModel := configs.Setting.LLM.Model
	if targetModel != "" {
		found := false
		for _, m := range tags.Models {
			if m.Name == targetModel || m.Name == targetModel+":latest" {
				found = true
				break
			}
		}
		if !found {
			logHelper.Error("Ollama未找到模型: %s", targetModel)
			return false
		}
	}

	logHelper.Info("ollama接口正常")
	return true
}

func FormatPrompt(tpl, targetLang, text string) string {
	if strings.Count(tpl, "%s") == 2 {
		return fmt.Sprintf(tpl, targetLang, text)
	}
	return fmt.Sprintf("你是一个翻译助手，将以下文本翻译成%s，保持专业术语准确，保留数字和专有名词，不要回复其他内容，仅回复翻译出来的文本！需要翻译的内容：\n%s", targetLang, text)
}

func stripThinkTags(s string) string {
	for {
		start := strings.Index(s, "<think>")
		if start == -1 {
			break
		}
		end := strings.Index(s[start:], "</think>")
		if end == -1 {
			break
		}
		s = s[:start] + s[start+end+len("</think>"):]
	}
	return strings.TrimSpace(s)
}

func (o *OllamaLLM) Translate(text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", nil
	}

	baseURL, err := ollamaBaseURL()
	if err != nil {
		return "", err
	}

	// 设置目标语言
	targetLang, ok := langMap.LangMap[configs.Setting.AppSetting.TargetLang]
	if !ok || targetLang == "" {
		targetLang = configs.Setting.AppSetting.TargetLang
	}
	// 构造提示词
	prompt := FormatPrompt(configs.Setting.LLM.Prompt, targetLang, text)

	temp := configs.Setting.LLM.Temperature
	requestBody := OllamaRequest{
		Model:  configs.Setting.LLM.Model, // 替换实际使用的模型
		Prompt: prompt,
		Stream: false,
		Options: Options{
			Temperature: &temp,                         // 控制生成随机性（0-1），使用指针确保 0 也会被序列化
			MaxTokens:   configs.Setting.LLM.MaxTokens, // 最大输出长度
		},
	}

	jsonBody, err := json.Marshal(requestBody)
	if err != nil {
		return "", fmt.Errorf("JSON编码失败: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), ollamaTimeout())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/api/generate", bytes.NewBuffer(jsonBody))
	if err != nil {
		return "", fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := ollamaHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("API请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("API返回错误: %s (%d)", string(body), resp.StatusCode)
	}

	var result OllamaResponse
	if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("JSON解析失败: %w", err)
	}

	if result.Error != "" {
		return "", fmt.Errorf("模型错误: %s", result.Error)
	}

	return stripThinkTags(result.Response), nil
}
