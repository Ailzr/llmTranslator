package llm

import (
	"context"
	"errors"
	"fmt"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"strings"
	"time"
)

// NewClient 根据配置协议创建对应的 OpenAI 或 Anthropic 兼容客户端。
func NewClient(profile configs.LLMProfile) (Client, error) {
	proto := strings.ToLower(strings.TrimSpace(profile.Protocol))
	if proto == "" {
		proto = ProtocolOpenAI
	}
	switch proto {
	case ProtocolOpenAI:
		return &OpenAIClient{Profile: profile}, nil
	case ProtocolAnthropic:
		return &AnthropicClient{Profile: profile}, nil
	default:
		return nil, fmt.Errorf("不支持的协议: %s", profile.Protocol)
	}
}

func timeoutFromConfig() time.Duration {
	if configs.Setting.LLM.MaxResponseTime > 0 {
		return time.Duration(configs.Setting.LLM.MaxResponseTime) * time.Second
	}
	return 60 * time.Second
}

func ensureContextTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeoutFromConfig())
}

func activeClient() (Client, error) {
	profile, ok := configs.ActiveProfile()
	if !ok {
		return nil, fmt.Errorf("未配置任何 LLM 接口")
	}
	return NewClient(profile)
}

func baseRequest(mode string) Request {
	cfg := configs.Setting
	maxTokens := cfg.LLM.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 2048
	}
	return Request{
		Mode:         mode,
		SourceLang:   cfg.AppSetting.SourceLang,
		TargetLang:   cfg.AppSetting.TargetLang,
		SystemPrompt: cfg.LLM.SystemPrompt,
		ShowRawText:  cfg.AppSetting.ShowRawText,
		Temperature:  cfg.LLM.Temperature,
		MaxTokens:    maxTokens,
		ThinkingMode: cfg.LLM.ThinkingMode,
	}
}

// TranslateText 使用当前激活配置翻译纯文本（支持流式回调）。
func TranslateText(ctx context.Context, text string, onDelta func(string)) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	client, err := activeClient()
	if err != nil {
		logHelper.Error("%v", err)
		return "", err
	}
	req := baseRequest(ModeText)
	req.Text = text
	req.Stream = onDelta != nil
	req.OnDelta = onDelta

	cctx, cancel := ensureContextTimeout(ctx)
	defer cancel()

	res, err := client.Chat(cctx, req)
	if err != nil {
		logHelper.Error("文本翻译失败: %v", err)
		return "", err
	}
	return res, nil
}

// TranslateImageSubtitle 使用当前激活配置以流式字幕模式翻译截图。
func TranslateImageSubtitle(ctx context.Context, imgData []byte, mime string, history []HistoryTurn, onDelta func(string)) (string, error) {
	if len(imgData) == 0 {
		return "", fmt.Errorf("截图数据为空")
	}
	client, err := activeClient()
	if err != nil {
		logHelper.Error("%v", err)
		return "", err
	}
	req := baseRequest(ModeImageSubtitle)
	req.ImageData = imgData
	req.ImageMIME = mime
	req.History = trimHistory(history, configs.Setting.LLM.ContextTurns)
	req.Stream = onDelta != nil
	req.OnDelta = onDelta

	cctx, cancel := ensureContextTimeout(ctx)
	defer cancel()

	res, err := client.Chat(cctx, req)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			logHelper.Error("截图字幕翻译失败: %v", err)
		} else {
			logHelper.Debug("截图字幕翻译已取消（画面已切换）")
		}
		return "", err
	}
	return res, nil
}

// TranslateImageRegions 请求 VLM 输出带坐标的译文块 JSON，用于漫画/游戏画面原位替换。
// 当提供 onBlock 回调时，启用单次请求 SSE 流式解析，每闭合一个气泡 JSON 即刻回调上屏。
func TranslateImageRegions(ctx context.Context, imgData []byte, mime string, imgW, imgH int, history []HistoryTurn, onBlock func(RegionBlock)) ([]RegionBlock, string, error) {
	if len(imgData) == 0 {
		return nil, "", fmt.Errorf("截图数据为空")
	}
	client, err := activeClient()
	if err != nil {
		logHelper.Error("%v", err)
		return nil, "", err
	}
	req := baseRequest(ModeImageReplace)
	req.ImageData = imgData
	req.ImageMIME = mime
	req.History = trimHistory(history, configs.Setting.LLM.ContextTurns)

	var (
		parser   *StreamingBlockParser
		streamed []RegionBlock
	)
	if onBlock != nil {
		parser = NewStreamingBlockParser(imgW, imgH)
		req.Stream = true
		req.OnDelta = func(delta string) {
			for _, blk := range parser.Push(delta) {
				streamed = append(streamed, blk)
				onBlock(blk)
			}
		}
	} else {
		req.Stream = false
	}

	cctx, cancel := ensureContextTimeout(ctx)
	defer cancel()

	raw, err := client.Chat(cctx, req)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			logHelper.Error("截图区域翻译失败: %v", err)
		} else {
			logHelper.Debug("截图区域翻译已取消（画面已切换）")
		}
		return nil, "", err
	}
	blocks, structured := ParseRegionBlocks(raw, imgW, imgH)
	if structured {
		return blocks, raw, nil
	}
	if len(streamed) > 0 {
		logHelper.Warn("区域 JSON 尾段可能被截断，已保留流式解析出的 %d 个完整块", len(streamed))
		return streamed, raw, nil
	}
	return nil, strings.TrimSpace(raw), nil
}

// TranslateImageRegionsByID 以 Set-of-Mark 方式将带编号框的截图发给 VLM，流式返回按 id 对应的译文。
func TranslateImageRegionsByID(ctx context.Context, imgData []byte, mime string, regionCount int, history []HistoryTurn, onBlock func(IDBlock)) ([]IDBlock, string, error) {
	if len(imgData) == 0 {
		return nil, "", fmt.Errorf("截图数据为空")
	}
	client, err := activeClient()
	if err != nil {
		logHelper.Error("%v", err)
		return nil, "", err
	}
	req := baseRequest(ModeImageReplaceSoM)
	req.ImageData = imgData
	req.ImageMIME = mime
	req.RegionCount = regionCount
	req.History = trimHistory(history, configs.Setting.LLM.ContextTurns)

	var (
		parser   *StreamingIDBlockParser
		streamed []IDBlock
	)
	if onBlock != nil {
		parser = NewStreamingIDBlockParser()
		req.Stream = true
		req.OnDelta = func(delta string) {
			for _, blk := range parser.Push(delta) {
				streamed = append(streamed, blk)
				onBlock(blk)
			}
		}
	} else {
		req.Stream = false
	}

	cctx, cancel := ensureContextTimeout(ctx)
	defer cancel()

	raw, err := client.Chat(cctx, req)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			logHelper.Error("编号区域翻译失败: %v", err)
		} else {
			logHelper.Debug("编号区域翻译已取消（画面已切换）")
		}
		return nil, "", err
	}
	blocks, structured := ParseIDBlocks(raw)
	if structured {
		return blocks, raw, nil
	}
	if len(streamed) > 0 {
		logHelper.Warn("编号区域 JSON 尾段可能被截断，已保留流式解析出的 %d 个完整块", len(streamed))
		return streamed, raw, nil
	}
	return nil, strings.TrimSpace(raw), nil
}

// TestProfile 测试指定配置的连通性。
func TestProfile(ctx context.Context, profile configs.LLMProfile) error {
	client, err := NewClient(profile)
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	return client.TestConnection(ctx)
}

// ListProfileModels 拉取指定配置的可用模型列表。
func ListProfileModels(ctx context.Context, profile configs.LLMProfile) ([]string, error) {
	client, err := NewClient(profile)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	return client.ListModels(ctx)
}

func trimHistory(history []HistoryTurn, maxTurns int) []HistoryTurn {
	if maxTurns <= 0 || len(history) == 0 {
		return nil
	}
	if len(history) <= maxTurns {
		return history
	}
	return history[len(history)-maxTurns:]
}
