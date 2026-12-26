package llm

import "context"

const (
	ProtocolOpenAI    = "openai"
	ProtocolAnthropic = "anthropic"

	ModeText            = "text"
	ModeImageSubtitle   = "image_subtitle"
	ModeImageReplace    = "image_replace"
	ModeImageReplaceSoM = "image_replace_som"
)

// HistoryTurn 记录一轮纯文本对话上下文（不重复发送历史图片）。
type HistoryTurn struct {
	Original    string
	Translation string
}

// Request 描述一次通用的文本或多模态翻译请求。
type Request struct {
	Mode         string
	Text         string
	ImageData    []byte
	ImageMIME    string
	RegionCount  int
	SourceLang   string
	TargetLang   string
	SystemPrompt string
	ShowRawText  bool
	History      []HistoryTurn
	Temperature  float32
	MaxTokens    int
	Stream       bool
	OnDelta      func(string)
}

// RegionBlock 描述一个需要原位覆盖替换的文本区域。
// Box 使用 [left, top, right, bottom]，范围统一归一化到 0..1000。
type RegionBlock struct {
	Box        [4]int `json:"box"`
	Text       string `json:"text"`
	Original   string `json:"original,omitempty"`
	IsFreeText bool   `json:"is_free_text,omitempty"`
}

// IDBlock 描述 Set-of-Mark 模式下按编号返回的译文块（无需模型预测坐标）。
type IDBlock struct {
	ID       int    `json:"id"`
	Text     string `json:"text"`
	Original string `json:"original,omitempty"`
}

// Client 为 OpenAI / Anthropic 兼容协议的统一客户端接口。
type Client interface {
	Chat(ctx context.Context, req Request) (string, error)
	TestConnection(ctx context.Context) error
	ListModels(ctx context.Context) ([]string, error)
}
