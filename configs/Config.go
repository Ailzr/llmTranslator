package configs

import (
	"encoding/json"
	"fmt"
	"llmTranslator/langMap"
	"llmTranslator/logHelper"
	"os"
	"path/filepath"
	"sync"
)

const (
	DisplayModeOverlayReplace  = "overlay_replace"
	DisplayModeOverlaySubtitle = "overlay_subtitle"
	DisplayModeWindow          = "window"

	ProtocolOpenAI    = "openai"
	ProtocolAnthropic = "anthropic"

	CaptureModeRegion = "region"
	CaptureModeWindow = "window"

	FreeTextStyleTranslucentOutline = "translucent_outline"
	FreeTextStyleOutline            = "outline"
	FreeTextStyleSkip               = "skip"
	FreeTextStyleOpaque             = "opaque"

	SceneModeAuto  = "auto"
	SceneModeManga = "manga"
	SceneModeGame  = "game"

	ThinkingModeDefault = "default"
	ThinkingModeOff     = "off"
	ThinkingModeLow     = "low"
	ThinkingModeMedium  = "medium"
	ThinkingModeHigh    = "high"

	CurrentConfigVersion = "2.2.0"
)

var (
	configMu       sync.RWMutex
	configFilePath = filepath.Join("configs", "setting.json")
)

type Config struct {
	Capture    Capture    `json:"capture"`
	LLM        LLM        `json:"llm"`
	UI         UI         `json:"ui"`
	HotKey     HotKey     `json:"hotkey"`
	AppSetting AppSetting `json:"app_setting"`
	Version    string     `json:"version"`
}

type Capture struct {
	Mode          string  `json:"mode,omitempty"`           // "window" | "region"
	WindowTitle   string  `json:"window_title,omitempty"`   // 绑定窗口标题（重启后用于严格重连）
	WindowClass   string  `json:"window_class,omitempty"`   // 绑定窗口类名
	WindowProcess string  `json:"window_process,omitempty"` // 绑定进程名（防止 Chrome_WidgetWin_1 跨应用误绑）
	StartX        int     `json:"start_x"`
	StartY        int     `json:"start_y"`
	EndX          int     `json:"end_x"`
	EndY          int     `json:"end_y"`
	HasSubRect    bool    `json:"has_sub_rect,omitempty"` // 窗口模式下是否只截取客户区相对子区域
	SubRelX       float64 `json:"sub_rel_x,omitempty"`
	SubRelY       float64 `json:"sub_rel_y,omitempty"`
	SubRelW       float64 `json:"sub_rel_w,omitempty"`
	SubRelH       float64 `json:"sub_rel_h,omitempty"`
	DetectedScene string  `json:"detected_scene,omitempty"` // "" | "manga" | "game"
	HasFocusRect  bool    `json:"has_focus_rect,omitempty"` // 游戏重点权重监测区（相对当前捕捉画面 0..1）
	FocusRelX     float64 `json:"focus_rel_x,omitempty"`
	FocusRelY     float64 `json:"focus_rel_y,omitempty"`
	FocusRelW     float64 `json:"focus_rel_w,omitempty"`
	FocusRelH     float64 `json:"focus_rel_h,omitempty"`
}

type LLMProfile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	BaseURL  string `json:"base_url"`
	APIKey   string `json:"api_key"`
	Model    string `json:"model"`
}

type LLM struct {
	ActiveProfileID string       `json:"active_profile_id"`
	Profiles        []LLMProfile `json:"profiles"`
	MaxResponseTime int          `json:"max_response_time"`
	MaxTokens       int          `json:"max_tokens"`
	Temperature     float32      `json:"temperature"`
	SystemPrompt    string       `json:"system_prompt"`
	ContextTurns    int          `json:"context_turns"`
	MaxImageEdge    int          `json:"max_image_edge"`
	ThinkingMode    string       `json:"thinking_mode"`
}

type UI struct {
	Theme string `json:"theme"`
}

type HotKey struct {
	Translate          string `json:"translate"`
	Capture            string `json:"capture"`
	CaptureTranslate   string `json:"capture_translate"`
	ToggleOverlay      string `json:"toggle_overlay"`
	ToggleAutoWatch    string `json:"toggle_auto_watch"`
	CaptureToClipboard string `json:"capture_to_clipboard"`
}

type AppSetting struct {
	DefaultTray       bool    `json:"default_tray"`
	ShowRawText       bool    `json:"show_raw_text"`
	SourceLang        string  `json:"source_lang"`
	TargetLang        string  `json:"target_lang"`
	DisplayMode       string  `json:"display_mode"`
	OverlayOpacity    float32 `json:"overlay_opacity"`
	FontPath          string  `json:"font_path"`
	FontScale         float32 `json:"font_scale"`
	AutoWatchMs       int     `json:"auto_watch_ms"`
	UseBubbleDetector bool    `json:"use_bubble_detector"`
	FreeTextStyle     string  `json:"free_text_style"`
	SceneMode         string  `json:"scene_mode"`
}

// DefaultProfiles 返回内置的 Strata、DeepSeek、阿里云百炼与自定义双协议预设。
func DefaultProfiles() []LLMProfile {
	return []LLMProfile{
		{
			ID:       "strata-local",
			Name:     "Strata 本地 (OpenAI)",
			Protocol: ProtocolOpenAI,
			BaseURL:  "http://127.0.0.1:8080/v1",
			APIKey:   "",
			Model:    "strata",
		},
		{
			ID:       "deepseek-openai",
			Name:     "DeepSeek 官方 (OpenAI)",
			Protocol: ProtocolOpenAI,
			BaseURL:  "https://api.deepseek.com",
			APIKey:   "",
			Model:    "deepseek-flash",
		},
		{
			ID:       "deepseek-anthropic",
			Name:     "DeepSeek 官方 (Anthropic)",
			Protocol: ProtocolAnthropic,
			BaseURL:  "https://api.deepseek.com/anthropic",
			APIKey:   "",
			Model:    "deepseek-flash",
		},
		{
			ID:       "bailian-openai",
			Name:     "阿里云百炼 (OpenAI)",
			Protocol: ProtocolOpenAI,
			BaseURL:  "https://dashscope.aliyuncs.com/compatible-mode/v1",
			APIKey:   "",
			Model:    "qwen3-vl-plus",
		},
		{
			ID:       "bailian-anthropic",
			Name:     "阿里云百炼 (Anthropic)",
			Protocol: ProtocolAnthropic,
			BaseURL:  "https://dashscope.aliyuncs.com/apps/anthropic",
			APIKey:   "",
			Model:    "qwen3-vl-plus",
		},
		{
			ID:       "openai-custom",
			Name:     "OpenAI 兼容自定义",
			Protocol: ProtocolOpenAI,
			BaseURL:  "https://api.openai.com/v1",
			APIKey:   "",
			Model:    "gpt-4o-mini",
		},
		{
			ID:       "anthropic-custom",
			Name:     "Anthropic 兼容自定义",
			Protocol: ProtocolAnthropic,
			BaseURL:  "https://api.anthropic.com",
			APIKey:   "",
			Model:    "claude-sonnet-4-5",
		},
	}
}

// DefaultConfig 返回全新的默认配置副本。
func DefaultConfig() Config {
	return Config{
		Capture: Capture{
			StartX: 0,
			StartY: 0,
			EndX:   0,
			EndY:   0,
		},
		LLM: LLM{
			ActiveProfileID: "strata-local",
			Profiles:        DefaultProfiles(),
			MaxResponseTime: 60,
			MaxTokens:       2048,
			Temperature:     0.2,
			SystemPrompt:    "",
			ContextTurns:    3,
			MaxImageEdge:    1600,
			ThinkingMode:    ThinkingModeOff,
		},
		UI: UI{
			Theme: "dark",
		},
		HotKey: HotKey{
			Translate:          "Ctrl+Shift+T",
			Capture:            "Ctrl+Shift+O",
			CaptureTranslate:   "Ctrl+Shift+P",
			ToggleOverlay:      "Ctrl+Shift+H",
			ToggleAutoWatch:    "Ctrl+Shift+A",
			CaptureToClipboard: "Ctrl+Shift+Q",
		},
		AppSetting: AppSetting{
			DefaultTray:       false,
			ShowRawText:       false,
			SourceLang:        "auto",
			TargetLang:        "zh-CN",
			DisplayMode:       DisplayModeOverlayReplace,
			OverlayOpacity:    0.92,
			FontPath:          "",
			FontScale:         1.0,
			AutoWatchMs:       400,
			UseBubbleDetector: true,
			FreeTextStyle:     FreeTextStyleTranslucentOutline,
			SceneMode:         SceneModeAuto,
		},
		Version: CurrentConfigVersion,
	}
}

// NormalizeConfig 校验并补齐缺失字段，同时平滑迁移旧版 v1 配置。
func NormalizeConfig(cfg *Config) {
	defaults := DefaultConfig()

	if len(cfg.LLM.Profiles) == 0 {
		cfg.LLM.Profiles = defaults.LLM.Profiles
	}
	for i := range cfg.LLM.Profiles {
		if cfg.LLM.Profiles[i].Protocol != ProtocolAnthropic {
			cfg.LLM.Profiles[i].Protocol = ProtocolOpenAI
		}
		if cfg.LLM.Profiles[i].ID == "" {
			cfg.LLM.Profiles[i].ID = fmt.Sprintf("profile-%d", i+1)
		}
	}

	foundActive := false
	for _, p := range cfg.LLM.Profiles {
		if p.ID == cfg.LLM.ActiveProfileID {
			foundActive = true
			break
		}
	}
	if !foundActive {
		cfg.LLM.ActiveProfileID = cfg.LLM.Profiles[0].ID
	}

	if cfg.LLM.MaxResponseTime <= 0 {
		cfg.LLM.MaxResponseTime = defaults.LLM.MaxResponseTime
	}
	if cfg.LLM.MaxTokens <= 0 {
		cfg.LLM.MaxTokens = defaults.LLM.MaxTokens
	}
	if cfg.LLM.Temperature < 0 {
		cfg.LLM.Temperature = 0
	} else if cfg.LLM.Temperature > 2 {
		cfg.LLM.Temperature = 2
	}
	if cfg.LLM.ContextTurns < 0 {
		cfg.LLM.ContextTurns = 0
	} else if cfg.LLM.ContextTurns > 10 {
		cfg.LLM.ContextTurns = 10
	}
	if cfg.LLM.MaxImageEdge < 512 {
		cfg.LLM.MaxImageEdge = defaults.LLM.MaxImageEdge
	}

	switch cfg.LLM.ThinkingMode {
	case ThinkingModeDefault, ThinkingModeOff, ThinkingModeLow, ThinkingModeMedium, ThinkingModeHigh:
	default:
		cfg.LLM.ThinkingMode = defaults.LLM.ThinkingMode
	}

	if cfg.UI.Theme == "" {
		cfg.UI.Theme = defaults.UI.Theme
	}

	if cfg.HotKey.Translate == "" {
		cfg.HotKey.Translate = defaults.HotKey.Translate
	}
	if cfg.HotKey.Capture == "" {
		cfg.HotKey.Capture = defaults.HotKey.Capture
	}
	if cfg.HotKey.CaptureTranslate == "" {
		cfg.HotKey.CaptureTranslate = defaults.HotKey.CaptureTranslate
	}
	if cfg.HotKey.ToggleOverlay == "" {
		cfg.HotKey.ToggleOverlay = defaults.HotKey.ToggleOverlay
	}
	if cfg.HotKey.ToggleAutoWatch == "" {
		cfg.HotKey.ToggleAutoWatch = defaults.HotKey.ToggleAutoWatch
	}
	if cfg.HotKey.CaptureToClipboard == "" {
		cfg.HotKey.CaptureToClipboard = defaults.HotKey.CaptureToClipboard
	}

	cfg.AppSetting.SourceLang = langMap.NormalizeCode(cfg.AppSetting.SourceLang, defaults.AppSetting.SourceLang)
	cfg.AppSetting.TargetLang = langMap.NormalizeCode(cfg.AppSetting.TargetLang, defaults.AppSetting.TargetLang)

	switch cfg.AppSetting.DisplayMode {
	case DisplayModeOverlayReplace, DisplayModeOverlaySubtitle, DisplayModeWindow:
	default:
		cfg.AppSetting.DisplayMode = defaults.AppSetting.DisplayMode
	}

	if cfg.AppSetting.OverlayOpacity <= 0 {
		cfg.AppSetting.OverlayOpacity = defaults.AppSetting.OverlayOpacity
	} else if cfg.AppSetting.OverlayOpacity < 0.5 {
		cfg.AppSetting.OverlayOpacity = 0.5
	} else if cfg.AppSetting.OverlayOpacity > 1.0 {
		cfg.AppSetting.OverlayOpacity = 1.0
	}

	if cfg.AppSetting.FontScale <= 0 {
		cfg.AppSetting.FontScale = defaults.AppSetting.FontScale
	} else if cfg.AppSetting.FontScale < 0.7 {
		cfg.AppSetting.FontScale = 0.7
	} else if cfg.AppSetting.FontScale > 1.6 {
		cfg.AppSetting.FontScale = 1.6
	}

	if cfg.AppSetting.AutoWatchMs < 250 {
		cfg.AppSetting.AutoWatchMs = defaults.AppSetting.AutoWatchMs
	}

	switch cfg.AppSetting.FreeTextStyle {
	case FreeTextStyleTranslucentOutline, FreeTextStyleOutline, FreeTextStyleSkip, FreeTextStyleOpaque:
	default:
		cfg.AppSetting.FreeTextStyle = defaults.AppSetting.FreeTextStyle
	}

	switch cfg.AppSetting.SceneMode {
	case SceneModeAuto, SceneModeManga, SceneModeGame:
	default:
		cfg.AppSetting.SceneMode = defaults.AppSetting.SceneMode
	}

	switch cfg.Capture.DetectedScene {
	case "", SceneModeManga, SceneModeGame:
	default:
		cfg.Capture.DetectedScene = ""
	}

	if cfg.Capture.HasFocusRect && (cfg.Capture.FocusRelW <= 0 || cfg.Capture.FocusRelH <= 0) {
		cfg.Capture.HasFocusRect = false
		cfg.Capture.FocusRelX, cfg.Capture.FocusRelY, cfg.Capture.FocusRelW, cfg.Capture.FocusRelH = 0, 0, 0, 0
	}

	switch cfg.Capture.Mode {
	case CaptureModeWindow, CaptureModeRegion:
	default:
		if cfg.Capture.WindowTitle != "" || cfg.Capture.WindowClass != "" {
			cfg.Capture.Mode = CaptureModeWindow
		} else {
			cfg.Capture.Mode = CaptureModeRegion
		}
	}
	if cfg.Capture.HasSubRect && (cfg.Capture.SubRelW <= 0 || cfg.Capture.SubRelH <= 0) {
		cfg.Capture.HasSubRect = false
		cfg.Capture.SubRelX, cfg.Capture.SubRelY, cfg.Capture.SubRelW, cfg.Capture.SubRelH = 0, 0, 0, 0
	}

	cfg.Version = CurrentConfigVersion
}

// SceneState 为线程安全的场景模式与重点权重区快照。
type SceneState struct {
	ConfiguredMode string // "auto" | "manga" | "game"
	DetectedScene  string // "" | "manga" | "game"
	EffectiveScene string // "" | "manga" | "game"
	HasFocusRect   bool
	FocusRelX      float64
	FocusRelY      float64
	FocusRelW      float64
	FocusRelH      float64
}

// GetSceneState 返回当前场景模式与重点权重区域的线程安全快照。
func GetSceneState() SceneState {
	configMu.RLock()
	defer configMu.RUnlock()

	mode := Setting.AppSetting.SceneMode
	if mode != SceneModeManga && mode != SceneModeGame {
		mode = SceneModeAuto
	}
	det := Setting.Capture.DetectedScene
	if det != SceneModeManga && det != SceneModeGame {
		det = ""
	}
	eff := mode
	if mode == SceneModeAuto {
		eff = det
	}
	hasFocus := Setting.Capture.HasFocusRect && Setting.Capture.FocusRelW > 0 && Setting.Capture.FocusRelH > 0
	// 漫画（排除浏览器标签栏/侧边栏）与游戏（锁定对话框区）均支持重点权重区域。
	if eff != SceneModeGame && eff != SceneModeManga {
		hasFocus = false
	}
	return SceneState{
		ConfiguredMode: mode,
		DetectedScene:  det,
		EffectiveScene: eff,
		HasFocusRect:   hasFocus,
		FocusRelX:      Setting.Capture.FocusRelX,
		FocusRelY:      Setting.Capture.FocusRelY,
		FocusRelW:      Setting.Capture.FocusRelW,
		FocusRelH:      Setting.Capture.FocusRelH,
	}
}

// SetSceneMode 线程安全地更新场景模式配置。
func SetSceneMode(mode string) {
	configMu.Lock()
	defer configMu.Unlock()
	switch mode {
	case SceneModeManga, SceneModeGame:
		Setting.AppSetting.SceneMode = mode
	default:
		Setting.AppSetting.SceneMode = SceneModeAuto
	}
}

// SetDetectedScene 线程安全地更新当前绑定目标的自动识别场景及重点权重区域。
func SetDetectedScene(scene string, hasFocus bool, rx, ry, rw, rh float64) {
	configMu.Lock()
	defer configMu.Unlock()
	if scene != SceneModeManga && scene != SceneModeGame {
		scene = ""
	}
	Setting.Capture.DetectedScene = scene
	if (scene == SceneModeGame || scene == SceneModeManga) && hasFocus && rw > 0 && rh > 0 {
		Setting.Capture.HasFocusRect = true
		Setting.Capture.FocusRelX = rx
		Setting.Capture.FocusRelY = ry
		Setting.Capture.FocusRelW = rw
		Setting.Capture.FocusRelH = rh
	} else {
		Setting.Capture.HasFocusRect = false
		Setting.Capture.FocusRelX, Setting.Capture.FocusRelY, Setting.Capture.FocusRelW, Setting.Capture.FocusRelH = 0, 0, 0, 0
	}
}

// ClearDetectedScene 清除当前绑定目标的识别场景与重点权重区。
func ClearDetectedScene() {
	SetDetectedScene("", false, 0, 0, 0, 0)
}

// ActiveProfile 返回当前选中的 LLM 配置，不存在时回退至第一条。
func ActiveProfile() (LLMProfile, bool) {
	configMu.RLock()
	defer configMu.RUnlock()

	if len(Setting.LLM.Profiles) == 0 {
		return LLMProfile{}, false
	}
	for _, p := range Setting.LLM.Profiles {
		if p.ID == Setting.LLM.ActiveProfileID {
			return p, true
		}
	}
	return Setting.LLM.Profiles[0], true
}

// UpsertProfile 新增或更新指定 ID 的配置。
func UpsertProfile(p LLMProfile) {
	configMu.Lock()
	defer configMu.Unlock()

	for i := range Setting.LLM.Profiles {
		if Setting.LLM.Profiles[i].ID == p.ID {
			Setting.LLM.Profiles[i] = p
			return
		}
	}
	Setting.LLM.Profiles = append(Setting.LLM.Profiles, p)
}

// DeleteProfile 删除指定 ID 的配置（至少保留一条）。
func DeleteProfile(id string) bool {
	configMu.Lock()
	defer configMu.Unlock()

	if len(Setting.LLM.Profiles) <= 1 {
		return false
	}
	idx := -1
	for i, p := range Setting.LLM.Profiles {
		if p.ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return false
	}
	Setting.LLM.Profiles = append(Setting.LLM.Profiles[:idx], Setting.LLM.Profiles[idx+1:]...)
	if Setting.LLM.ActiveProfileID == id {
		Setting.LLM.ActiveProfileID = Setting.LLM.Profiles[0].ID
	}
	return true
}

func createDefaultConfig() {
	WriteSettingToFile()
}

func LoadSettingByFile() {
	configMu.Lock()
	defer configMu.Unlock()

	data, err := os.ReadFile(configFilePath)
	if err != nil {
		logHelper.Error("读取配置文件错误: %v", err)
		return
	}

	loaded := DefaultConfig()
	if err := json.Unmarshal(data, &loaded); err != nil {
		logHelper.Error("配置解析失败，将使用默认配置: %v", err)
		Setting = DefaultConfig()
		return
	}
	NormalizeConfig(&loaded)
	Setting = loaded
}

func WriteSettingToFile() {
	configMu.Lock()
	defer configMu.Unlock()

	dir := filepath.Dir(configFilePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		logHelper.Error("创建配置目录错误: %v", err)
		return
	}

	marshal, err := json.MarshalIndent(Setting, "", "  ")
	if err != nil {
		logHelper.Error("配置JSON序列化失败: %v", err)
		return
	}

	tmpFile, err := os.CreateTemp(dir, "setting-*.json.tmp")
	if err != nil {
		logHelper.Error("创建临时配置文件错误: %v", err)
		return
	}
	tmpPath := tmpFile.Name()

	if _, err = tmpFile.Write(marshal); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		logHelper.Error("写入临时配置文件错误: %v", err)
		return
	}
	if err = tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		logHelper.Error("关闭临时配置文件错误: %v", err)
		return
	}
	if err = os.Rename(tmpPath, configFilePath); err != nil {
		_ = os.Remove(tmpPath)
		logHelper.Error("替换配置文件错误: %v", err)
		return
	}
}
