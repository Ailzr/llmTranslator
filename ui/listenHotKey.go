package ui

import (
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"sync"

	"golang.design/x/hotkey"
)

const (
	TranslateHotKey             = "translate"
	CaptureHotKey               = "capture"
	CaptureTranslateHotKey      = "translate_capture"
	ToggleOverlayHotKey         = "toggle_overlay"
	ToggleAutoWatchHotKey       = "toggle_auto_watch"
	CaptureImgToClipboardHotKey = "capture_clipboard"
)

var (
	hotkeyMu               sync.Mutex
	translateHotKey        *hotkey.Hotkey
	captureHotKey          *hotkey.Hotkey
	captureTranslateHotKey *hotkey.Hotkey
	toggleOverlayHotKey    *hotkey.Hotkey
	toggleAutoWatchHotKey  *hotkey.Hotkey
	captureImgToClipboard  *hotkey.Hotkey
	lastHotKeyErrors       map[string]error
)

func registerHotKeyLocked(name, combo string, target **hotkey.Hotkey, onPress func()) error {
	modKeys, key, err := ParseHotKey(combo)
	if err != nil {
		*target = nil
		logHelper.Error("解析%s热键(%s)失败: %v", name, combo, err)
		return err
	}
	hk := hotkey.New(modKeys, key)
	if err = hk.Register(); err != nil {
		*target = nil
		logHelper.Error("注册%s热键(%s)失败: %v", name, combo, err)
		return err
	}
	*target = hk
	go func() {
		defer logHelper.RecoverPanic("hotkey-loop:" + name)
		for range hk.Keydown() {
			if mw.hotkeyEditingCount.Load() > 0 {
				continue
			}
			func() {
				defer logHelper.RecoverPanic("hotkey:" + name)
				onPress()
			}()
		}
	}()
	return nil
}

func unregisterIfSetLocked(hk **hotkey.Hotkey) {
	if *hk == nil {
		return
	}
	if err := (*hk).Unregister(); err != nil {
		logHelper.Error("注销热键失败: %v", err)
	}
	*hk = nil
}

func unregisterHotKeyLocked(closeKey string) {
	switch closeKey {
	case TranslateHotKey:
		unregisterIfSetLocked(&translateHotKey)
	case CaptureHotKey:
		unregisterIfSetLocked(&captureHotKey)
	case CaptureTranslateHotKey:
		unregisterIfSetLocked(&captureTranslateHotKey)
	case ToggleOverlayHotKey:
		unregisterIfSetLocked(&toggleOverlayHotKey)
	case ToggleAutoWatchHotKey:
		unregisterIfSetLocked(&toggleAutoWatchHotKey)
	case CaptureImgToClipboardHotKey:
		unregisterIfSetLocked(&captureImgToClipboard)
	}
}

func UnregisterHotKey(closeKey string) {
	hotkeyMu.Lock()
	defer hotkeyMu.Unlock()
	unregisterHotKeyLocked(closeKey)
}

func UnregisterAllHotKey() {
	hotkeyMu.Lock()
	defer hotkeyMu.Unlock()
	unregisterAllHotKeysLocked()
}

func unregisterAllHotKeysLocked() {
	unregisterHotKeyLocked(TranslateHotKey)
	unregisterHotKeyLocked(CaptureHotKey)
	unregisterHotKeyLocked(CaptureTranslateHotKey)
	unregisterHotKeyLocked(ToggleOverlayHotKey)
	unregisterHotKeyLocked(ToggleAutoWatchHotKey)
	unregisterHotKeyLocked(CaptureImgToClipboardHotKey)
}

func registerAllHotKeysLocked() map[string]error {
	hk := configs.Setting.HotKey
	errs := make(map[string]error)
	entries := []struct {
		id      string
		name    string
		combo   string
		target  **hotkey.Hotkey
		onPress func()
	}{
		{TranslateHotKey, "翻译当前源", hk.Translate, &translateHotKey, func() { mw.TranslateFixedRegion() }},
		{CaptureHotKey, "准星选窗/框选", hk.Capture, &captureHotKey, func() { mw.CaptureAndSaveSelection() }},
		{CaptureTranslateHotKey, "自由捕捉翻译", hk.CaptureTranslate, &captureTranslateHotKey, func() { mw.CaptureAndTranslate() }},
		{ToggleOverlayHotKey, "隐藏/显示覆盖层", hk.ToggleOverlay, &toggleOverlayHotKey, func() { mw.ToggleOverlay() }},
		{ToggleAutoWatchHotKey, "开关自动监测", hk.ToggleAutoWatch, &toggleAutoWatchHotKey, func() { mw.ToggleAutoWatch() }},
		{CaptureImgToClipboardHotKey, "捕捉复制剪贴板", hk.CaptureToClipboard, &captureImgToClipboard, func() { mw.CaptureToClipboard() }},
	}
	for _, e := range entries {
		if err := registerHotKeyLocked(e.name, e.combo, e.target, e.onPress); err != nil {
			errs[e.id] = err
		}
	}
	lastHotKeyErrors = make(map[string]error, len(errs))
	for k, v := range errs {
		lastHotKeyErrors[k] = v
	}
	return errs
}

func RegisterAllHotKey() {
	hotkeyMu.Lock()
	defer hotkeyMu.Unlock()
	registerAllHotKeysLocked()
}

// ReloadAllHotKeys 原子地注销并重新注册全部全局热键，返回注册失败的条目映射（key 为热键 ID）。
func ReloadAllHotKeys() map[string]error {
	hotkeyMu.Lock()
	defer hotkeyMu.Unlock()
	unregisterAllHotKeysLocked()
	return registerAllHotKeysLocked()
}

// GetHotKeyErrors 返回最近一次注册时的失败明细拷贝，用于在设置页直观提示被系统/其他程序占用的热键。
func GetHotKeyErrors() map[string]error {
	hotkeyMu.Lock()
	defer hotkeyMu.Unlock()
	out := make(map[string]error, len(lastHotKeyErrors))
	for k, v := range lastHotKeyErrors {
		out[k] = v
	}
	return out
}
