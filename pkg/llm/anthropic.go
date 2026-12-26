package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"llmTranslator/configs"
	"net/http"
	"sort"
	"strings"
)

const anthropicVersion = "2023-06-01"

// AnthropicClient 适配所有 Anthropic Messages 兼容接口（Anthropic、DeepSeek、阿里云百炼、Strata 等）。
type AnthropicClient struct {
	Profile configs.LLMProfile
}

func anthropicMessagesURL(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/messages") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + "/v1/messages"
}

func anthropicModelsURL(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/v1/messages") {
		return strings.TrimSuffix(b, "/messages") + "/models"
	}
	if strings.HasSuffix(b, "/messages") {
		return strings.TrimSuffix(b, "/messages") + "/models"
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/models"
	}
	return b + "/v1/models"
}

type anthropicThinkingParam struct {
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens,omitempty"`
}

type anthropicOutputConfig struct {
	Effort string `json:"effort,omitempty"`
}

type anthropicRequest struct {
	Model        string                  `json:"model"`
	System       string                  `json:"system,omitempty"`
	Messages     []anthropicMessage      `json:"messages"`
	MaxTokens    int                     `json:"max_tokens"`
	Temperature  *float32                `json:"temperature,omitempty"`
	Stream       bool                    `json:"stream"`
	Thinking     *anthropicThinkingParam `json:"thinking,omitempty"`
	OutputConfig *anthropicOutputConfig  `json:"output_config,omitempty"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicContentBlock struct {
	Type   string                `json:"type"`
	Text   string                `json:"text,omitempty"`
	Source *anthropicImageSource `json:"source,omitempty"`
}

type anthropicImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

type anthropicResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type anthropicStreamEvent struct {
	Type  string `json:"type"`
	Delta *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta,omitempty"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *AnthropicClient) applyHeaders(req *http.Request) {
	req.Header.Set("anthropic-version", anthropicVersion)
	if key := strings.TrimSpace(c.Profile.APIKey); key != "" {
		req.Header.Set("x-api-key", key)
	}
}

func (c *AnthropicClient) Chat(ctx context.Context, req Request) (string, error) {
	baseURL := strings.TrimSpace(c.Profile.BaseURL)
	if baseURL == "" {
		return "", errors.New("BaseURL 未配置")
	}
	model := strings.TrimSpace(c.Profile.Model)
	if model == "" {
		return "", errors.New("模型名称未配置")
	}

	sysPrompt, usrPrompt := BuildMessages(req)
	var userContent any
	if len(req.ImageData) > 0 {
		mime := req.ImageMIME
		if mime == "" {
			mime = "image/png"
		}
		userContent = []anthropicContentBlock{
			{
				Type: "image",
				Source: &anthropicImageSource{
					Type:      "base64",
					MediaType: mime,
					Data:      base64.StdEncoding.EncodeToString(req.ImageData),
				},
			},
			{
				Type: "text",
				Text: usrPrompt,
			},
		}
	} else {
		userContent = usrPrompt
	}

	temp := req.Temperature
	if temp < 0 {
		temp = 0
	} else if temp > 1 {
		temp = 1
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 2048
	}

	payload := anthropicRequest{
		Model:  model,
		System: sysPrompt,
		Messages: []anthropicMessage{
			{Role: "user", Content: userContent},
		},
		MaxTokens:   maxTokens,
		Temperature: &temp,
		Stream:      req.Stream,
	}
	applyAnthropicThinking(&payload, baseURL, req.ThinkingMode)

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("JSON编码失败: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicMessagesURL(baseURL), bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("创建请求失败: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	c.applyHeaders(httpReq)

	resp, err := sharedHTTPClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", &apiStatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(errBody))}
	}

	if req.Stream {
		return parseAnthropicStream(resp.Body, req.OnDelta)
	}

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取响应失败: %w", err)
	}
	var parsed anthropicResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("解析响应失败: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("模型返回错误: %s", parsed.Error.Message)
	}

	var out strings.Builder
	for _, block := range parsed.Content {
		if block.Type == "text" {
			out.WriteString(block.Text)
		}
	}
	return StripThinkTags(out.String()), nil
}

func parseAnthropicStream(r io.Reader, onDelta func(string)) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var filter ThinkFilter
	var full strings.Builder

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}

		var ev anthropicStreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		if ev.Type == "error" || (ev.Error != nil && ev.Error.Message != "") {
			msg := "未知错误"
			if ev.Error != nil && ev.Error.Message != "" {
				msg = ev.Error.Message
			}
			return "", fmt.Errorf("流式返回错误: %s", msg)
		}
		if ev.Type != "content_block_delta" || ev.Delta == nil || ev.Delta.Type != "text_delta" {
			continue
		}
		if ev.Delta.Text == "" {
			continue
		}
		visible := filter.Push(ev.Delta.Text)
		if visible != "" {
			full.WriteString(visible)
			if onDelta != nil {
				onDelta(visible)
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("读取流式响应失败: %w", err)
	}
	if rest := filter.Flush(); rest != "" {
		full.WriteString(rest)
		if onDelta != nil {
			onDelta(rest)
		}
	}
	return strings.TrimSpace(full.String()), nil
}

func (c *AnthropicClient) ListModels(ctx context.Context) ([]string, error) {
	baseURL := strings.TrimSpace(c.Profile.BaseURL)
	if baseURL == "" {
		return nil, errors.New("BaseURL 未配置")
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, anthropicModelsURL(baseURL), nil)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}
	c.applyHeaders(httpReq)

	resp, err := sharedHTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return nil, errors.New("当前 Anthropic 兼容接口不支持拉取模型列表，请手动填写模型名称")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, &apiStatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(errBody))}
	}

	var parsed openAIModelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("解析模型列表失败: %w", err)
	}
	models := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if id := strings.TrimSpace(m.ID); id != "" {
			models = append(models, id)
		}
	}
	sort.Strings(models)
	return models, nil
}

func (c *AnthropicClient) TestConnection(ctx context.Context) error {
	// 阿里云百炼 /apps/anthropic 等端点未提供 /v1/models，直接使用最小消息探测。
	_, err := c.Chat(ctx, Request{
		Mode:        ModeText,
		Text:        "hi",
		TargetLang:  "en",
		Temperature: 0,
		MaxTokens:   4,
		Stream:      false,
	})
	return err
}

func applyAnthropicThinking(payload *anthropicRequest, baseURL, mode string) {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case ThinkingOff, ThinkingLow, ThinkingMedium, ThinkingHigh:
	default:
		return
	}

	if m == ThinkingOff {
		payload.Thinking = &anthropicThinkingParam{Type: "disabled"}
		return
	}

	// 开启思考模式时省略固定 temperature，避免官方/兼容端点因 temperature != 1 返回 400。
	payload.Temperature = nil
	lowerURL := strings.ToLower(baseURL)
	if strings.Contains(lowerURL, "api.anthropic.com") {
		payload.Thinking = &anthropicThinkingParam{Type: "adaptive"}
		payload.OutputConfig = &anthropicOutputConfig{Effort: m}
		return
	}

	budget := 2048
	switch m {
	case ThinkingLow:
		budget = 1024
	case ThinkingMedium:
		budget = 2048
	case ThinkingHigh:
		budget = 4096
	}
	if payload.MaxTokens <= budget {
		payload.MaxTokens = budget + 1024
	}
	payload.Thinking = &anthropicThinkingParam{
		Type:         "enabled",
		BudgetTokens: budget,
	}
}
