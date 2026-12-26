package configs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeConfigMigratesLegacyV1(t *testing.T) {
	legacyJSON := `{
		"capture": {"start_x": 100, "start_y": 200, "end_x": 900, "end_y": 500},
		"hotkey": {"translate": "Ctrl+Shift+Z"},
		"ocr": {"provider": "dango", "lang": "japan"},
		"app_setting": {"default_tray": true, "show_raw_text": true, "target_lang": "zh-CN"}
	}`

	cfg := DefaultConfig()
	if err := json.Unmarshal([]byte(legacyJSON), &cfg); err != nil {
		t.Fatalf("unmarshal legacy json: %v", err)
	}
	NormalizeConfig(&cfg)

	if cfg.Capture.StartX != 100 || cfg.Capture.EndX != 900 {
		t.Fatalf("capture not preserved: %+v", cfg.Capture)
	}
	if cfg.HotKey.Translate != "Ctrl+Shift+Z" {
		t.Fatalf("custom translate hotkey not preserved: %q", cfg.HotKey.Translate)
	}
	if cfg.HotKey.ToggleOverlay != "Ctrl+Shift+H" || cfg.HotKey.ToggleAutoWatch != "Ctrl+Shift+A" {
		t.Fatalf("new hotkeys not defaulted: %+v", cfg.HotKey)
	}
	if len(cfg.LLM.Profiles) < 5 {
		t.Fatalf("expected built-in presets to be populated, got %d", len(cfg.LLM.Profiles))
	}
	if cfg.LLM.ActiveProfileID != "strata-local" {
		t.Fatalf("expected default active profile strata-local, got %q", cfg.LLM.ActiveProfileID)
	}
	if cfg.AppSetting.DisplayMode != DisplayModeOverlayReplace {
		t.Fatalf("expected default overlay_replace mode, got %q", cfg.AppSetting.DisplayMode)
	}
	if cfg.AppSetting.FreeTextStyle != FreeTextStyleTranslucentOutline {
		t.Fatalf("expected default free_text_style %q, got %q", FreeTextStyleTranslucentOutline, cfg.AppSetting.FreeTextStyle)
	}
	if cfg.Version != CurrentConfigVersion {
		t.Fatalf("expected version %q, got %q", CurrentConfigVersion, cfg.Version)
	}
	if cfg.Capture.Mode != CaptureModeRegion {
		t.Fatalf("expected legacy capture mode %q, got %q", CaptureModeRegion, cfg.Capture.Mode)
	}

	// Verify window title auto-infers window mode and invalid sub-rect resets cleanly.
	winCfg := DefaultConfig()
	winCfg.Capture.Mode = ""
	winCfg.Capture.WindowTitle = "Manga Reader"
	winCfg.Capture.HasSubRect = true
	winCfg.Capture.SubRelW = 0
	NormalizeConfig(&winCfg)
	if winCfg.Capture.Mode != CaptureModeWindow || winCfg.Capture.HasSubRect {
		t.Fatalf("unexpected window capture normalization: %+v", winCfg.Capture)
	}

	// Verify legacy "japan" language code and invalid free_text_style normalize cleanly.
	cfg.AppSetting.SourceLang = "japan"
	cfg.AppSetting.FreeTextStyle = "unknown_style"
	NormalizeConfig(&cfg)
	if cfg.AppSetting.SourceLang != "ja" {
		t.Fatalf("expected japan -> ja, got %q", cfg.AppSetting.SourceLang)
	}
	if cfg.AppSetting.FreeTextStyle != FreeTextStyleTranslucentOutline {
		t.Fatalf("expected invalid free_text_style to fall back to %q, got %q", FreeTextStyleTranslucentOutline, cfg.AppSetting.FreeTextStyle)
	}
	cfg.AppSetting.SceneMode = "invalid_scene"
	cfg.Capture.DetectedScene = "game"
	cfg.Capture.HasFocusRect = true
	cfg.Capture.FocusRelW = 0
	NormalizeConfig(&cfg)
	if cfg.AppSetting.SceneMode != SceneModeAuto || cfg.Capture.HasFocusRect {
		t.Fatalf("unexpected scene normalization: mode=%q hasFocus=%v", cfg.AppSetting.SceneMode, cfg.Capture.HasFocusRect)
	}
	cfg.LLM.ThinkingMode = "invalid_thinking"
	NormalizeConfig(&cfg)
	if cfg.LLM.ThinkingMode != ThinkingModeOff {
		t.Fatalf("expected invalid thinking_mode to fall back to %q, got %q", ThinkingModeOff, cfg.LLM.ThinkingMode)
	}
}

func TestWriteAndLoadRoundTrip(t *testing.T) {
	origPath := configFilePath
	origSetting := Setting
	defer func() {
		configFilePath = origPath
		Setting = origSetting
	}()

	tmpDir := t.TempDir()
	configFilePath = filepath.Join(tmpDir, "setting.json")
	Setting = DefaultConfig()
	UpsertProfile(LLMProfile{
		ID:       "my-strata",
		Name:     "My Strata",
		Protocol: ProtocolOpenAI,
		BaseURL:  "http://127.0.0.1:8080/v1",
		Model:    "Qwen4-35B-A3B",
	})
	Setting.LLM.ActiveProfileID = "my-strata"
	WriteSettingToFile()

	Setting = DefaultConfig()
	LoadSettingByFile()

	p, ok := ActiveProfile()
	if !ok || p.ID != "my-strata" || p.Model != "Qwen4-35B-A3B" {
		t.Fatalf("round-trip active profile mismatch: ok=%v profile=%+v", ok, p)
	}
	if _, err := os.Stat(configFilePath); err != nil {
		t.Fatalf("expected config file to exist: %v", err)
	}
}
