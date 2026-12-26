package llm

import (
	"encoding/json"
	"io"
	"llmTranslator/configs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFormatPrompt(t *testing.T) {
	got := FormatPrompt("translate to %s: %s", "简体中文", "100% done")
	want := "translate to 简体中文: 100% done"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	fallback := FormatPrompt("broken template", "简体中文", "hello")
	if !strings.Contains(fallback, "简体中文") || !strings.Contains(fallback, "hello") {
		t.Fatalf("fallback prompt missing targetLang or text: %q", fallback)
	}
}

func TestStripThinkTags(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"single", "<think>reasoning</think>\n你好", "你好"},
		{"multiple", "<think>a</think> 你 <think>b</think> 好", "你  好"},
		{"none", "你好世界", "你好世界"},
		{"unclosed", "<think>partial", "<think>partial"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := stripThinkTags(tc.in); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOllamaTestLLMAndTranslate(t *testing.T) {
	origLLM := configs.Setting.LLM
	origApp := configs.Setting.AppSetting
	defer func() {
		configs.Setting.LLM = origLLM
		configs.Setting.AppSetting = origApp
	}()

	var captured map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"deepseek-r1:8b"}]}`))
		case "/api/generate":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &captured)
			_, _ = w.Write([]byte(`{"response":"<think>hmm</think>\n你好","done":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	configs.Setting.LLM.Provider = "ollama"
	configs.Setting.LLM.BaseUrl = map[string]string{"ollama": srv.URL + "/"}
	configs.Setting.LLM.Model = "deepseek-r1:8b"
	configs.Setting.LLM.Temperature = 0
	configs.Setting.LLM.MaxResponseTime = 5
	configs.Setting.AppSetting.TargetLang = "zh-CN"

	o := &OllamaLLM{}
	if !o.TestLLM() {
		t.Fatalf("expected TestLLM to succeed when model exists")
	}

	configs.Setting.LLM.Model = "missing-model"
	if o.TestLLM() {
		t.Fatalf("expected TestLLM to fail when model is missing")
	}

	configs.Setting.LLM.Model = "deepseek-r1:8b"
	got, err := o.Translate("hello")
	if err != nil {
		t.Fatalf("unexpected translate error: %v", err)
	}
	if got != "你好" {
		t.Fatalf("got %q, want %q", got, "你好")
	}
	opts, ok := captured["options"].(map[string]any)
	if !ok {
		t.Fatalf("expected options in request body, got %#v", captured)
	}
	temp, exists := opts["temperature"]
	if !exists || temp.(float64) != 0 {
		t.Fatalf("expected explicit temperature=0 in request options, got %#v", opts)
	}

	// Empty input should short-circuit without making a network request.
	captured = nil
	got, err = o.Translate("   ")
	if err != nil || got != "" || captured != nil {
		t.Fatalf("expected empty input short-circuit, got (%q, %v, captured=%#v)", got, err, captured)
	}
}
