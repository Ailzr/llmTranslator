package ui

import (
	"llmTranslator/configs"
	"llmTranslator/logHelper"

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
	translateHotKey        *hotkey.Hotkey
	captureHotKey          *hotkey.Hotkey
	captureTranslateHotKey *hotkey.Hotkey
	toggleOverlayHotKey    *hotkey.Hotkey
	toggleAutoWatchHotKey  *hotkey.Hotkey
	captureImgToClipboard  *hotkey.Hotkey
)

func registerHotKey(name, combo string, target **hotkey.Hotkey, onPress func()) {
	modKeys, key, err := ParseHotKey(combo)
	if err != nil {
		*target = nil
		logHelper.Error("解析%s热键(%s)失败: %v", name, combo, err)
		return
	}
	hk := hotkey.New(modKeys, key)
	if err = hk.Register(); err != nil {
		*target = nil
		logHelper.Error("注册%s热键(%s)失败: %v", name, combo, err)
		return
	}
	*target = hk
	go func() {
		defer logHelper.RecoverPanic("hotkey-loop:" + name)
		for range hk.Keydown() {
			func() {
				defer logHelper.RecoverPanic("hotkey:" + name)
				onPress()
			}()
		}
	}()
}

func unregisterIfSet(hk **hotkey.Hotkey) {
	if *hk == nil {
		return
	}
	if err := (*hk).Unregister(); err != nil {
		logHelper.Error("注销热键失败: %v", err)
	}
	*hk = nil
}

func UnregisterHotKey(closeKey string) {
	switch closeKey {
	case TranslateHotKey:
		unregisterIfSet(&translateHotKey)
	case CaptureHotKey:
		unregisterIfSet(&captureHotKey)
	case CaptureTranslateHotKey:
		unregisterIfSet(&captureTranslateHotKey)
	case ToggleOverlayHotKey:
		unregisterIfSet(&toggleOverlayHotKey)
	case ToggleAutoWatchHotKey:
		unregisterIfSet(&toggleAutoWatchHotKey)
	case CaptureImgToClipboardHotKey:
		unregisterIfSet(&captureImgToClipboard)
	}
}

func UnregisterAllHotKey() {
	UnregisterHotKey(TranslateHotKey)
	UnregisterHotKey(CaptureHotKey)
	UnregisterHotKey(CaptureTranslateHotKey)
	UnregisterHotKey(ToggleOverlayHotKey)
	UnregisterHotKey(ToggleAutoWatchHotKey)
	UnregisterHotKey(CaptureImgToClipboardHotKey)
}

func RegisterAllHotKey() {
	hk := configs.Setting.HotKey
	registerHotKey("固定选区翻译", hk.Translate, &translateHotKey, func() {
		mw.TranslateFixedRegion()
	})
	registerHotKey("选区设置", hk.Capture, &captureHotKey, func() {
		mw.CaptureAndSaveSelection()
	})
	registerHotKey("自由截图翻译", hk.CaptureTranslate, &captureTranslateHotKey, func() {
		mw.CaptureAndTranslate()
	})
	registerHotKey("显示/隐藏覆盖层", hk.ToggleOverlay, &toggleOverlayHotKey, func() {
		mw.ToggleOverlay()
	})
	registerHotKey("开关自动监测", hk.ToggleAutoWatch, &toggleAutoWatchHotKey, func() {
		mw.ToggleAutoWatch()
	})
	registerHotKey("截图复制到剪贴板", hk.CaptureToClipboard, &captureImgToClipboard, func() {
		mw.CaptureToClipboard()
	})
}
