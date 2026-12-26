package ui

import (
	"golang.design/x/hotkey"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"sync/atomic"
)

const (
	TranslateHotKey             = "translate"
	CaptureHotKey               = "capture"
	CaptureTranslateHotKey      = "translate_capture"
	CaptureImgToClipboardHotKey = "capture_clipboard"
)

var (
	translateHotKey        *hotkey.Hotkey
	captureHotKey          *hotkey.Hotkey
	captureTranslateHotKey *hotkey.Hotkey
	captureImgToClipboard  *hotkey.Hotkey
	translateBusy          atomic.Bool
)

func AddTranslateHotKey() {
	tHotKey := configs.Setting.HotKey.Translate
	modKeys, key, err := ParseHotKey(tHotKey)
	if err != nil {
		translateHotKey = nil
		logHelper.Error("解析热键失败: %v", err)
		return
	}
	hk := hotkey.New(modKeys, key)
	if err = hk.Register(); err != nil {
		translateHotKey = nil
		logHelper.Error("注册热键失败: %v", err)
		return
	}
	translateHotKey = hk
	go func() {
		for range hk.Keydown() {
			if !translateBusy.CompareAndSwap(false, true) {
				continue
			}
			ok := hideWindowCapture()
			if ok {
				mw.translateSync()
			}
			translateBusy.Store(false)
		}
	}()
}

func AddCaptureRectangleHotKey() {
	cHotKey := configs.Setting.HotKey.Capture
	modKeys, key, err := ParseHotKey(cHotKey)
	if err != nil {
		captureHotKey = nil
		logHelper.Error("解析热键失败: %v", err)
		return
	}
	hk := hotkey.New(modKeys, key)
	if err = hk.Register(); err != nil {
		captureHotKey = nil
		logHelper.Error("注册热键失败: %v", err)
		return
	}
	captureHotKey = hk
	go func() {
		for range hk.Keydown() {
			mw.CaptureAndSaveSelection()
		}
	}()
}

func AddCaptureTranslateHotKey() {
	ctHotKey := configs.Setting.HotKey.CaptureTranslate
	modKeys, key, err := ParseHotKey(ctHotKey)
	if err != nil {
		captureTranslateHotKey = nil
		logHelper.Error("解析热键失败: %v", err)
		return
	}
	hk := hotkey.New(modKeys, key)
	if err = hk.Register(); err != nil {
		captureTranslateHotKey = nil
		logHelper.Error("注册热键失败: %v", err)
		return
	}
	captureTranslateHotKey = hk
	go func() {
		for range hk.Keydown() {
			mw.CaptureAndTranslate()
		}
	}()
}

func AddCaptureImgToClipboardHotKey() {
	citcHotKey := configs.Setting.HotKey.CaptureToClipboard
	modKeys, key, err := ParseHotKey(citcHotKey)
	if err != nil {
		captureImgToClipboard = nil
		logHelper.Error("解析热键失败: %v", err)
		return
	}
	hk := hotkey.New(modKeys, key)
	if err = hk.Register(); err != nil {
		captureImgToClipboard = nil
		logHelper.Error("注册热键失败: %v", err)
		return
	}
	captureImgToClipboard = hk
	go func() {
		for range hk.Keydown() {
			mw.CaptureToClipboard()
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
	case CaptureImgToClipboardHotKey:
		unregisterIfSet(&captureImgToClipboard)
	}
}

func UnregisterAllHotKey() {
	UnregisterHotKey(TranslateHotKey)
	UnregisterHotKey(CaptureHotKey)
	UnregisterHotKey(CaptureTranslateHotKey)
	UnregisterHotKey(CaptureImgToClipboardHotKey)
}

func RegisterAllHotKey() {
	AddTranslateHotKey()
	AddCaptureRectangleHotKey()
	AddCaptureTranslateHotKey()
	AddCaptureImgToClipboardHotKey()
}
