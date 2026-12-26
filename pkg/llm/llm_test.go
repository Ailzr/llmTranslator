package llm

import (
	"context"
	"encoding/json"
	"io"
	"llmTranslator/configs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestThinkFilterChunkBoundaries(t *testing.T) {
	chunks := []string{"前", "<th", "ink>推理", "内容</t", "hink>", "后<thi", "nk>二", "</think>", "尾"}
	var f ThinkFilter
	var out strings.Builder
	for _, ch := range chunks {
		out.WriteString(f.Push(ch))
	}
	out.WriteString(f.Flush())
	if got := out.String(); got != "前后尾" {
		t.Fatalf("got %q, want %q", got, "前后尾")
	}

	// Partial '<' that never forms <think> should be flushed cleanly.
	var f2 ThinkFilter
	got := f2.Push("1 < 2") + f2.Flush()
	if got != "1 < 2" {
		t.Fatalf("got %q, want %q", got, "1 < 2")
	}
}

func TestParseRegionBlocks(t *testing.T) {
	cases := []struct {
		name           string
		raw            string
		w, h           int
		wantStructured bool
		wantCount      int
		wantFirstBox   [4]int
		wantFirstText  string
	}{
		{
			name:           "standard fenced json with think tag",
			raw:            "<think>plan</think>\n```json\n{\"blocks\":[{\"box\":[100,200,500,400],\"text\":\"你好\"}]}\n```",
			w:              1000,
			h:              1000,
			wantStructured: true,
			wantCount:      1,
			wantFirstBox:   [4]int{100, 200, 500, 400},
			wantFirstText:  "你好",
		},
		{
			name:           "normalized 0..1 array alias",
			raw:            `[{"bbox":[0.1,0.2,0.5,0.6],"translation":"测试"}]`,
			w:              1280,
			h:              720,
			wantStructured: true,
			wantCount:      1,
			wantFirstBox:   [4]int{100, 200, 500, 600},
			wantFirstText:  "测试",
		},
		{
			name:           "pixel coordinates",
			raw:            `{"regions":[{"bbox_2d":[200,100,1200,500],"zh":"游戏字幕"}]}`,
			w:              2000,
			h:              1000,
			wantStructured: true,
			wantCount:      1,
			wantFirstBox:   [4]int{100, 100, 600, 500},
			wantFirstText:  "游戏字幕",
		},
		{
			name:           "empty blocks valid",
			raw:            `{"blocks":[]}`,
			w:              1000,
			h:              1000,
			wantStructured: true,
			wantCount:      0,
		},
		{
			name:           "plain text fallback",
			raw:            "这是一段普通译文，不是JSON。",
			w:              1000,
			h:              1000,
			wantStructured: false,
			wantCount:      0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			blocks, structured := ParseRegionBlocks(tc.raw, tc.w, tc.h)
			if structured != tc.wantStructured {
				t.Fatalf("structured=%v, want %v", structured, tc.wantStructured)
			}
			if len(blocks) != tc.wantCount {
				t.Fatalf("len(blocks)=%d, want %d (%+v)", len(blocks), tc.wantCount, blocks)
			}
			if tc.wantCount > 0 {
				if blocks[0].Box != tc.wantFirstBox {
					t.Fatalf("box=%v, want %v", blocks[0].Box, tc.wantFirstBox)
				}
				if blocks[0].Text != tc.wantFirstText {
					t.Fatalf("text=%q, want %q", blocks[0].Text, tc.wantFirstText)
				}
			}
		})
	}
}

func TestOpenAIClientURLAndProtocols(t *testing.T) {
	if got := openAIChatURL("http://127.0.0.1:8080/v1/"); got != "http://127.0.0.1:8080/v1/chat/completions" {
		t.Fatalf("got %q", got)
	}
	if got := openAIChatURL("https://api.deepseek.com/chat/completions"); got != "https://api.deepseek.com/chat/completions" {
		t.Fatalf("got %q", got)
	}
	if got := openAIModelsURL("https://api.deepseek.com/chat/completions/"); got != "https://api.deepseek.com/models" {
		t.Fatalf("got %q", got)
	}

	var (
		gotAuth       string
		capturedReq   map[string]any
		modelsStatus  = http.StatusOK
		modelsPayload = `{"data":[{"id":"b-model"},{"id":"a-model"}]}`
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/models":
			w.WriteHeader(modelsStatus)
			if modelsStatus == http.StatusOK {
				_, _ = w.Write([]byte(modelsPayload))
			}
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &capturedReq)
			if stream, _ := capturedReq["stream"].(bool); stream {
				w.Header().Set("Content-Type", "text/event-stream")
				flusher, _ := w.(http.Flusher)
				lines := []string{
					`data: {"choices":[{"delta":{"reasoning_content":"secret reasoning"}}]}`,
					`data: {"choices":[{"delta":{"content":"<thi"}}]}`,
					`data: {"choices":[{"delta":{"content":"nk>skip</think>你"}}]}`,
					`data: {"choices":[{"delta":{"content":"好"}}]}`,
					`data: [DONE]`,
				}
				for _, l := range lines {
					_, _ = w.Write([]byte(l + "\n\n"))
					if flusher != nil {
						flusher.Flush()
					}
				}
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &OpenAIClient{Profile: configs.LLMProfile{
		Protocol: ProtocolOpenAI,
		BaseURL:  srv.URL + "/v1",
		APIKey:   "sk-test",
		Model:    "deepseek-flash",
	}}

	models, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels failed: %v", err)
	}
	if len(models) != 2 || models[0] != "a-model" || models[1] != "b-model" {
		t.Fatalf("unexpected models: %v", models)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("got auth %q", gotAuth)
	}

	if err := c.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection 200 failed: %v", err)
	}
	modelsStatus = http.StatusNotFound
	if err := c.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection 404 fallback failed: %v", err)
	}
	modelsStatus = http.StatusUnauthorized
	if err := c.TestConnection(context.Background()); err == nil {
		t.Fatalf("expected TestConnection 401 to fail immediately")
	}

	var deltas strings.Builder
	got, err := c.Chat(context.Background(), Request{
		Mode:        ModeImageSubtitle,
		ImageData:   []byte("png"),
		ImageMIME:   "image/png",
		TargetLang:  "zh-CN",
		Temperature: 0,
		MaxTokens:   128,
		Stream:      true,
		OnDelta:     func(s string) { deltas.WriteString(s) },
	})
	if err != nil {
		t.Fatalf("streaming chat failed: %v", err)
	}
	if got != "你好" || deltas.String() != "你好" {
		t.Fatalf("got=(%q, deltas=%q), want 你好", got, deltas.String())
	}
	if temp, ok := capturedReq["temperature"].(float64); !ok || temp != 0 {
		t.Fatalf("expected explicit temperature=0, got %#v", capturedReq["temperature"])
	}
}

func TestAnthropicClientURLAndStreaming(t *testing.T) {
	cases := map[string]string{
		"https://api.anthropic.com":                        "https://api.anthropic.com/v1/messages",
		"https://api.deepseek.com/anthropic":               "https://api.deepseek.com/anthropic/v1/messages",
		"https://dashscope.aliyuncs.com/apps/anthropic/":   "https://dashscope.aliyuncs.com/apps/anthropic/v1/messages",
		"http://127.0.0.1:8080/v1":                         "http://127.0.0.1:8080/v1/messages",
		"http://127.0.0.1:8080/v1/messages":                "http://127.0.0.1:8080/v1/messages",
		"https://dashscope.aliyuncs.com/apps/anthropic/v1": "https://dashscope.aliyuncs.com/apps/anthropic/v1/messages",
	}
	for in, want := range cases {
		if got := anthropicMessagesURL(in); got != want {
			t.Fatalf("anthropicMessagesURL(%q) = %q, want %q", in, got, want)
		}
	}

	var (
		gotKey     string
		gotVersion string
		gotBody    map[string]any
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apps/anthropic/v1/messages" {
			http.NotFound(w, r)
			return
		}
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)

		if stream, _ := gotBody["stream"].(bool); stream {
			w.Header().Set("Content-Type", "text/event-stream")
			lines := []string{
				`data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"hidden"}}`,
				`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"世界"}}`,
				`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"你好"}}`,
				`data: {"type":"message_stop"}`,
			}
			for _, l := range lines {
				_, _ = w.Write([]byte(l + "\n\n"))
			}
			return
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"thinking","text":"ignore"},{"type":"text","text":"pong"}]}`))
	}))
	defer srv.Close()

	c := &AnthropicClient{Profile: configs.LLMProfile{
		Protocol: ProtocolAnthropic,
		BaseURL:  srv.URL + "/apps/anthropic",
		APIKey:   "ak-test",
		Model:    "qwen3-vl-plus",
	}}

	if err := c.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection failed: %v", err)
	}
	if gotKey != "ak-test" || gotVersion != anthropicVersion {
		t.Fatalf("unexpected headers: key=%q ver=%q", gotKey, gotVersion)
	}

	var deltas strings.Builder
	got, err := c.Chat(context.Background(), Request{
		Mode:        ModeImageSubtitle,
		ImageData:   []byte("jpegbytes"),
		ImageMIME:   "image/jpeg",
		TargetLang:  "zh-CN",
		Temperature: 0.2,
		MaxTokens:   100,
		Stream:      true,
		OnDelta:     func(s string) { deltas.WriteString(s) },
	})
	if err != nil {
		t.Fatalf("streaming anthropic chat failed: %v", err)
	}
	if got != "世界你好" || deltas.String() != "世界你好" {
		t.Fatalf("got=(%q, deltas=%q), want 世界你好", got, deltas.String())
	}

	msgs, _ := gotBody["messages"].([]any)
	firstMsg, _ := msgs[0].(map[string]any)
	parts, _ := firstMsg["content"].([]any)
	if len(parts) != 2 {
		t.Fatalf("expected image+text blocks, got %#v", parts)
	}
	imgBlock, _ := parts[0].(map[string]any)
	if imgBlock["type"] != "image" {
		t.Fatalf("expected first block type=image, got %#v", imgBlock)
	}
}

func TestBuildMessagesCapsHistory(t *testing.T) {
	big := strings.Repeat("甲", 400)
	_, usr := BuildMessages(Request{
		Mode: ModeImageReplace,
		History: []HistoryTurn{
			{Translation: `{"blocks":[{"box":[0,0,10,10],"text":"bad"}]}`},
			{Translation: big},
			{Translation: big},
		},
	})
	if strings.Contains(usr, `"blocks"`) {
		t.Fatalf("JSON blob must not be injected into prompt history: %q", usr)
	}
	if len([]rune(usr)) > 700 {
		t.Fatalf("expected history budget to cap user prompt, got %d runes", len([]rune(usr)))
	}
}

func TestStreamingBlockParser(t *testing.T) {
	p := NewStreamingBlockParser(1000, 1000)
	chunks := []string{
		"```json\n{\"blo",
		"cks\":[{\"box\":[700,100,",
		"850,350],\"text\":\"第一\\\"句{嵌套}\"}",
		",{\"bbox\":[0.2,0.3,0.4,0.5],\"zh\":\"第二句\"}",
		",{\"box\":[10,10,50,50],\"text\":\"被截断未闭",
	}
	var got []RegionBlock
	for idx, ch := range chunks {
		emitted := p.Push(ch)
		got = append(got, emitted...)
		if idx == 2 && len(got) != 1 {
			t.Fatalf("expected first bubble emitted immediately on chunk 2, got %d (%+v)", len(got), got)
		}
		if idx == 3 && len(got) != 2 {
			t.Fatalf("expected second bubble emitted immediately on chunk 3, got %d (%+v)", len(got), got)
		}
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 complete blocks, got %d (%+v)", len(got), got)
	}
	if got[0].Box != [4]int{700, 100, 850, 350} || got[0].Text != `第一"句{嵌套}` {
		t.Fatalf("unexpected block 0: %+v", got[0])
	}
	if got[1].Box != [4]int{200, 300, 400, 500} || got[1].Text != "第二句" {
		t.Fatalf("unexpected block 1: %+v", got[1])
	}

	// Plain text with brackets should emit nothing.
	plain := NewStreamingBlockParser(800, 600)
	if res := plain.Push("这是一段普通译文 [备注] {无关}"); len(res) != 0 {
		t.Fatalf("expected plain text to emit 0 blocks, got %+v", res)
	}
}

func TestIDBlockParsers(t *testing.T) {
	p := NewStreamingIDBlockParser()
	chunks := []string{
		`{"blocks":[{"id":1,`,
		`"text":"嘛，能否如实重现"},{"id":2,"text":""},`,
		`{"num":3,"zh":"现金这种东西"},{"id":0,"text":"invalid"}]}`,
	}
	var streamed []IDBlock
	for idx, ch := range chunks {
		streamed = append(streamed, p.Push(ch)...)
		if idx == 1 && len(streamed) != 1 {
			t.Fatalf("expected id=1 emitted on chunk 1 (empty id=2 skipped), got %+v", streamed)
		}
	}
	if len(streamed) != 2 || streamed[0].ID != 1 || streamed[1].ID != 3 || streamed[1].Text != "现金这种东西" {
		t.Fatalf("unexpected streamed ID blocks: %+v", streamed)
	}

	parsed, ok := ParseIDBlocks("```json\n" + `{"blocks":[{"id":2,"text":"你好"},{"id":5,"text":"世界"}]}` + "\n```")
	if !ok || len(parsed) != 2 || parsed[0].ID != 2 || parsed[1].ID != 5 {
		t.Fatalf("unexpected ParseIDBlocks result: ok=%v blocks=%+v", ok, parsed)
	}
}

func TestThinkingPayloadMapping(t *testing.T) {
	temp := float32(0.2)

	// 1. default: omit all thinking parameters.
	pDef := openAIChatRequest{Model: "m", Temperature: &temp, MaxTokens: 1024}
	applyOpenAIThinking(&pDef, "http://127.0.0.1:8080/v1", ThinkingDefault)
	if pDef.ReasoningEffort != "" || pDef.EnableThinking != nil || pDef.Thinking != nil || pDef.ChatTemplateKwargs != nil {
		t.Fatalf("expected default mode to omit all thinking params, got %+v", pDef)
	}

	// 2. Strata / local off: send both reasoning_effort=none and chat_template_kwargs.enable_thinking=false.
	pLocalOff := openAIChatRequest{Model: "strata", Temperature: &temp, MaxTokens: 1024}
	applyOpenAIThinking(&pLocalOff, "http://127.0.0.1:8090/v1", ThinkingOff)
	if pLocalOff.ReasoningEffort != "none" || pLocalOff.ChatTemplateKwargs["enable_thinking"] != false {
		t.Fatalf("unexpected local off payload: %+v", pLocalOff)
	}

	// 3. DeepSeek OpenAI: thinking.type=disabled on off; medium maps to high.
	pDSOff := openAIChatRequest{Model: "deepseek-flash"}
	applyOpenAIThinking(&pDSOff, "https://api.deepseek.com", ThinkingOff)
	if pDSOff.Thinking == nil || pDSOff.Thinking.Type != "disabled" {
		t.Fatalf("unexpected DeepSeek off payload: %+v", pDSOff)
	}
	pDSMed := openAIChatRequest{Model: "deepseek-flash"}
	applyOpenAIThinking(&pDSMed, "https://api.deepseek.com", ThinkingMedium)
	if pDSMed.Thinking == nil || pDSMed.Thinking.Type != "enabled" || pDSMed.ReasoningEffort != "high" {
		t.Fatalf("unexpected DeepSeek medium payload: %+v", pDSMed)
	}

	// 4. Aliyun Bailian / DashScope: top-level enable_thinking + thinking_budget.
	pQOff := openAIChatRequest{Model: "qwen3-vl-plus"}
	applyOpenAIThinking(&pQOff, "https://dashscope.aliyuncs.com/compatible-mode/v1", ThinkingOff)
	if pQOff.EnableThinking == nil || *pQOff.EnableThinking != false {
		t.Fatalf("unexpected DashScope off payload: %+v", pQOff)
	}
	pQLow := openAIChatRequest{Model: "qwen3-vl-plus"}
	applyOpenAIThinking(&pQLow, "https://dashscope.aliyuncs.com/compatible-mode/v1", ThinkingLow)
	if pQLow.EnableThinking == nil || !*pQLow.EnableThinking || pQLow.ThinkingBudget != 512 {
		t.Fatalf("unexpected DashScope low payload: %+v", pQLow)
	}

	// 5. Generic OpenAI remote.
	pGen := openAIChatRequest{Model: "gpt-4o-mini"}
	applyOpenAIThinking(&pGen, "https://api.openai.com/v1", ThinkingLow)
	if pGen.ReasoningEffort != "low" || pGen.ChatTemplateKwargs != nil {
		t.Fatalf("unexpected generic OpenAI low payload: %+v", pGen)
	}

	// 6. Anthropic official adaptive thinking + output_config.effort, omits temperature.
	aOff := anthropicRequest{Model: "claude-sonnet-4-5", Temperature: &temp, MaxTokens: 1024}
	applyAnthropicThinking(&aOff, "https://api.anthropic.com", ThinkingOff)
	if aOff.Thinking == nil || aOff.Thinking.Type != "disabled" {
		t.Fatalf("unexpected Anthropic off payload: %+v", aOff)
	}
	aHigh := anthropicRequest{Model: "claude-sonnet-4-5", Temperature: &temp, MaxTokens: 1024}
	applyAnthropicThinking(&aHigh, "https://api.anthropic.com", ThinkingHigh)
	if aHigh.Thinking == nil || aHigh.Thinking.Type != "adaptive" || aHigh.OutputConfig == nil || aHigh.OutputConfig.Effort != "high" || aHigh.Temperature != nil {
		t.Fatalf("unexpected Anthropic official high payload: %+v", aHigh)
	}

	// 7. Anthropic compatible (DeepSeek/DashScope): enabled + budget_tokens, auto-bumps max_tokens.
	aCompat := anthropicRequest{Model: "deepseek-flash", Temperature: &temp, MaxTokens: 1024}
	applyAnthropicThinking(&aCompat, "https://api.deepseek.com/anthropic", ThinkingHigh)
	if aCompat.Thinking == nil || aCompat.Thinking.Type != "enabled" || aCompat.Thinking.BudgetTokens != 4096 || aCompat.MaxTokens <= 4096 || aCompat.Temperature != nil {
		t.Fatalf("unexpected Anthropic compat high payload: %+v", aCompat)
	}
}
