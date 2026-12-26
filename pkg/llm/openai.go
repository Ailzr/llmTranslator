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
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

var sharedHTTPClient = &http.Client{}

// OpenAIClient 适配所有 OpenAI Chat Completions 兼容接口（Strata、DeepSeek、阿里云百炼、vLLM 等）。
type OpenAIClient struct {
	Profile configs.LLMProfile
}

type apiStatusError struct {
	StatusCode int
	Body       string
}

func (e *apiStatusError) Error() string {
	return fmt.Sprintf("API返回错误(%d): %s", e.StatusCode, e.Body)
}

func openAIChatURL(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

func openAIModelsURL(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return strings.TrimSuffix(b, "/chat/completions") + "/models"
	}
	return b + "/models"
}

type thinkingTypeParam struct {
	Type string `json:"type"`
}

type openAIChatRequest struct {
	Model              string             `json:"model"`
	Messages           []openAIMessage    `json:"messages"`
	Temperature        *float32           `json:"temperature,omitempty"`
	MaxTokens          int                `json:"max_tokens,omitempty"`
	Stream             bool               `json:"stream"`
	ReasoningEffort    string             `json:"reasoning_effort,omitempty"`
	EnableThinking     *bool              `json:"enable_thinking,omitempty"`
	ThinkingBudget     int                `json:"thinking_budget,omitempty"`
	Thinking           *thinkingTypeParam `json:"thinking,omitempty"`
	ChatTemplateKwargs map[string]any     `json:"chat_template_kwargs,omitempty"`
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type openAIContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *openAIImageURL `json:"image_url,omitempty"`
}

type openAIImageURL struct {
	URL string `json:"url"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type openAIModelsResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

func (c *OpenAIClient) applyAuth(req *http.Request) {
	if key := strings.TrimSpace(c.Profile.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
}

func (c *OpenAIClient) Chat(ctx context.Context, req Request) (string, error) {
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
		dataURL := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(req.ImageData)
		userContent = []openAIContentPart{
			{Type: "text", Text: usrPrompt},
			{Type: "image_url", ImageURL: &openAIImageURL{URL: dataURL}},
		}
	} else {
		userContent = usrPrompt
	}

	temp := req.Temperature
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 2048
	}

	payload := openAIChatRequest{
		Model: model,
		Messages: []openAIMessage{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: userContent},
		},
		Temperature: &temp,
		MaxTokens:   maxTokens,
		Stream:      req.Stream,
	}
	applyOpenAIThinking(&payload, baseURL, req.ThinkingMode)

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("JSON编码失败: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, openAIChatURL(baseURL), bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("创建请求失败: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	c.applyAuth(httpReq)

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
		return parseOpenAIStream(resp.Body, req.OnDelta)
	}

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取响应失败: %w", err)
	}
	var parsed openAIChatResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("解析响应失败: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("模型返回错误: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("API返回空choices")
	}
	return StripThinkTags(parsed.Choices[0].Message.Content), nil
}

func parseOpenAIStream(r io.Reader, onDelta func(string)) (string, error) {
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
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}

		var chunk openAIChatResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return "", fmt.Errorf("流式返回错误: %s", chunk.Error.Message)
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta.Content
		if delta == "" {
			continue
		}
		visible := filter.Push(delta)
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

func (c *OpenAIClient) ListModels(ctx context.Context) ([]string, error) {
	baseURL := strings.TrimSpace(c.Profile.BaseURL)
	if baseURL == "" {
		return nil, errors.New("BaseURL 未配置")
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, openAIModelsURL(baseURL), nil)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}
	c.applyAuth(httpReq)

	resp, err := sharedHTTPClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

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

func (c *OpenAIClient) TestConnection(ctx context.Context) error {
	_, err := c.ListModels(ctx)
	if err == nil {
		return nil
	}
	var statusErr *apiStatusError
	if errors.As(err, &statusErr) {
		if statusErr.StatusCode == http.StatusUnauthorized || statusErr.StatusCode == http.StatusForbidden {
			return err
		}
		if statusErr.StatusCode != http.StatusNotFound && statusErr.StatusCode != http.StatusMethodNotAllowed {
			return err
		}
	} else {
		return err
	}

	// 部分兼容端未提供 /models，回退到最小 chat 探测。
	_, pingErr := c.Chat(ctx, Request{
		Mode:        ModeText,
		Text:        "hi",
		TargetLang:  "en",
		Temperature: 0,
		MaxTokens:   4,
		Stream:      false,
	})
	return pingErr
}

func boolPtr(v bool) *bool { return &v }

func isLocalEndpoint(baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return false
}

func applyOpenAIThinking(payload *openAIChatRequest, baseURL, mode string) {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case ThinkingOff, ThinkingLow, ThinkingMedium, ThinkingHigh:
	default:
		// default 或空值：不附加任何非标准字段，完全跟随服务端默认行为。
		return
	}

	lowerURL := strings.ToLower(baseURL)
	switch {
	case strings.Contains(lowerURL, "deepseek.com"):
		if m == ThinkingOff {
			payload.Thinking = &thinkingTypeParam{Type: "disabled"}
			return
		}
		payload.Thinking = &thinkingTypeParam{Type: "enabled"}
		if m == ThinkingLow {
			payload.ReasoningEffort = "low"
		} else {
			// DeepSeek OpenAI 接口仅接受 low / high / max，将 medium 映射为 high 避免 400。
			payload.ReasoningEffort = "high"
		}
	case strings.Contains(lowerURL, "dashscope"):
		if m == ThinkingOff {
			payload.EnableThinking = boolPtr(false)
			return
		}
		payload.EnableThinking = boolPtr(true)
		switch m {
		case ThinkingLow:
			payload.ThinkingBudget = 512
		case ThinkingMedium:
			payload.ThinkingBudget = 2048
		case ThinkingHigh:
			payload.ThinkingBudget = 4096
		}
	case isLocalEndpoint(baseURL):
		// Strata / llama.cpp / vLLM / SGLang：同时传入标准 reasoning_effort 与 chat_template_kwargs 以确保 Qwen 等混合思考模型准确开关。
		if m == ThinkingOff {
			payload.ReasoningEffort = "none"
			payload.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
			return
		}
		payload.ReasoningEffort = m
		payload.ChatTemplateKwargs = map[string]any{"enable_thinking": true}
	default:
		if m == ThinkingOff {
			payload.ReasoningEffort = "none"
			return
		}
		payload.ReasoningEffort = m
	}
}
