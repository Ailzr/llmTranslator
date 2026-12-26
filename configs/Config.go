package configs

import (
	"encoding/json"
	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"
	"llmTranslator/logHelper"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	configMu       sync.Mutex
	configFilePath = filepath.Join("configs", "setting.json")
)

type Config struct {
	Capture    Capture    `json:"capture" mapstructure:"capture"`
	LLM        LLM        `json:"llm" mapstructure:"llm"`
	OCR        OCR        `json:"ocr" mapstructure:"ocr"`
	UI         UI         `json:"ui" mapstructure:"ui"`
	HotKey     HotKey     `json:"hotkey" mapstructure:"hotkey"`
	AppSetting AppSetting `json:"app_setting" mapstructure:"app_setting"`
	Version    string     `json:"version" mapstructure:"version"`
}

type Capture struct {
	StartX int `json:"start_x" mapstructure:"start_x"`
	StartY int `json:"start_y" mapstructure:"start_y"`
	EndX   int `json:"end_x" mapstructure:"end_x"`
	EndY   int `json:"end_y" mapstructure:"end_y"`
}

type LLM struct {
	BaseUrl         map[string]string `json:"base_url" mapstructure:"base_url"`
	MaxResponseTime int               `json:"max_response_time" mapstructure:"max_response_time"`
	MaxTokens       int               `json:"max_tokens" mapstructure:"max_tokens"`
	Model           string            `json:"model" mapstructure:"model"`
	Provider        string            `json:"provider" mapstructure:"provider"`
	Support         []string          `json:"support" mapstructure:"support"`
	Temperature     float32           `json:"temperature" mapstructure:"temperature"`
	Prompt          string            `json:"prompt" mapstructure:"prompt"`
}

type OCR struct {
	BaseUrl  map[string]string `json:"base_url" mapstructure:"base_url"`
	Provider string            `json:"provider" mapstructure:"provider"`
	Lang     string            `json:"lang" mapstructure:"lang"`
	Baidu    Baidu             `json:"baidu" mapstructure:"baidu"`
}

type UI struct {
	Theme string `json:"theme" mapstructure:"theme"`
}

type HotKey struct {
	Translate          string `json:"translate" mapstructure:"translate"`
	Capture            string `json:"capture" mapstructure:"capture"`
	CaptureTranslate   string `json:"capture_translate" mapstructure:"capture_translate"`
	CaptureToClipboard string `json:"capture_to_clipboard" mapstructure:"capture_to_clipboard"`
}

type Baidu struct {
	AccessToken  string    `json:"access_token" mapstructure:"access_token"`
	GenerateTime time.Time `json:"generate_time" mapstructure:"generate_time"`
	APIKey       string    `json:"api_key" mapstructure:"api_key"`
	APISecret    string    `json:"api_secret" mapstructure:"api_secret"`
}

type AppSetting struct {
	DefaultTray bool   `json:"default_tray" mapstructure:"default_tray"`
	ShowRawText bool   `json:"show_raw_text" mapstructure:"show_raw_text"`
	TargetLang  string `json:"target_lang" mapstructure:"target_lang"`
}

func createDefaultConfig() {
	WriteSettingToFile()
}

func LoadSettingByFile() {
	configMu.Lock()
	defer configMu.Unlock()

	if err := viper.ReadInConfig(); err != nil {
		logHelper.Error("读取配置文件错误: %v", err)
		return
	}
	decodeHook := mapstructure.ComposeDecodeHookFunc(
		mapstructure.StringToTimeHookFunc(time.RFC3339Nano),
		mapstructure.StringToTimeHookFunc(time.RFC3339),
	)
	if err := viper.Unmarshal(&Setting, viper.DecodeHook(decodeHook)); err != nil {
		logHelper.Error("配置解析失败: %v", err)
		return
	}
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
