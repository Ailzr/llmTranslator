package ui

import (
	"errors"
	"llmTranslator/configs"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"golang.design/x/hotkey"
)

func TestExpandedHotKeyParsingAndFormatting(t *testing.T) {
	cases := []struct {
		in   string
		want string
		key  hotkey.Key
	}{
		{"ctrl + shift + r", "Ctrl+Shift+R", hotkey.KeyR},
		{"alt+1", "Alt+1", hotkey.Key1},
		{"win+shift+space", "Shift+Win+Space", hotkey.KeySpace},
		{"ctrl+return", "Ctrl+Enter", hotkey.KeyReturn},
		{"alt+del", "Alt+Delete", hotkey.KeyDelete},
		{"f9", "F9", hotkey.KeyF9},
		{"ctrl+f13", "Ctrl+F13", hotkey.KeyF13},
		{"shift+up", "Shift+Up", hotkey.KeyUp},
	}
	for _, tc := range cases {
		mods, key, canon, err := parseHotKeyDetailed(tc.in)
		if err != nil {
			t.Fatalf("parseHotKeyDetailed(%q) unexpected error: %v", tc.in, err)
		}
		if canon != tc.want {
			t.Fatalf("parseHotKeyDetailed(%q) canon = %q, want %q", tc.in, canon, tc.want)
		}
		if key != tc.key {
			t.Fatalf("parseHotKeyDetailed(%q) key = %v, want %v", tc.in, key, tc.key)
		}
		if tc.in == "f9" && len(mods) != 0 {
			t.Fatalf("expected standalone F9 to have 0 mods, got %v", mods)
		}
	}

	if _, err := FormatHotKey(""); err == nil {
		t.Fatalf("expected empty hotkey error")
	}
	if _, err := FormatHotKey("Space"); err == nil {
		t.Fatalf("expected standalone Space to require modifier")
	}
	if _, err := FormatHotKey("Win+Super+A"); err == nil {
		t.Fatalf("expected duplicate win/super modifier error")
	}
}

func TestValidateHotKeyChangeAndStatus(t *testing.T) {
	hk := configs.DefaultConfig().HotKey
	// Default Translate is Ctrl+Shift+T, Capture is Ctrl+Shift+O.
	if _, err := validateHotKeyChange(TranslateHotKey, "Ctrl+Shift+O", hk); err == nil {
		t.Fatalf("expected conflict error against Capture hotkey")
	}
	canon, err := validateHotKeyChange(TranslateHotKey, "ctrl + shift + t", hk)
	if err != nil || canon != "Ctrl+Shift+T" {
		t.Fatalf("expected self canonicalization without conflict, got canon=%q err=%v", canon, err)
	}
	canon, err = validateHotKeyChange(TranslateHotKey, "f8", hk)
	if err != nil || canon != "F8" {
		t.Fatalf("expected F8 allowed, got canon=%q err=%v", canon, err)
	}

	if got := formatHotKeyStatusSummary("翻译当前源热键 已改为 F8", nil); !strings.Contains(got, "已生效") {
		t.Fatalf("unexpected success status: %q", got)
	}
	errMsg := formatHotKeyStatusSummary("", map[string]error{
		TranslateHotKey: errors.New("hotkey already registered"),
	})
	if !strings.Contains(errMsg, "翻译当前源热键") || !strings.Contains(errMsg, "占用") {
		t.Fatalf("unexpected error status: %q", errMsg)
	}
}

func TestBlurEntryProtectsFocusedEditsAndAutoSaves(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	var blurred []string
	e := newBlurEntry(func(s string) {
		blurred = append(blurred, s)
	})
	e.SetText("initial")

	// Unfocused sync updates normally.
	e.setTextIfUnfocused("synced")
	if e.Text != "synced" {
		t.Fatalf("expected unfocused sync update, got %q", e.Text)
	}

	// Focused entry ignores external sync so typing is never clobbered.
	e.FocusGained()
	e.SetText("typing-now")
	e.setTextIfUnfocused("clobber-attempt")
	if e.Text != "typing-now" {
		t.Fatalf("expected focused entry NOT to be clobbered, got %q", e.Text)
	}

	// Blur triggers auto-save callback with current text and allows syncing afterward.
	e.FocusLost()
	if len(blurred) != 1 || blurred[0] != "typing-now" {
		t.Fatalf("expected blur callback with typing-now, got %v", blurred)
	}
	e.setTextIfUnfocused("canonical")
	if e.Text != "canonical" {
		t.Fatalf("expected unfocused sync after blur, got %q", e.Text)
	}
}

func TestMainWindowConfigVsStateListeners(t *testing.T) {
	origMW := mw
	defer func() { mw = origMW }()
	mw = &MainWindow{}

	// Verify state listener and config listener lists stay cleanly decoupled.
	stateCalls := 0
	cfgCalls := 0
	mw.addStateListener(func() { stateCalls++ })
	mw.addConfigListener(func() { cfgCalls++ })

	if len(mw.stateListeners) != 1 || len(mw.configListeners) != 1 {
		t.Fatalf("expected 1 state listener and 1 config listener")
	}
	// Run under test app so fyne.Do executes cleanly.
	a := test.NewApp()
	defer a.Quit()
	mw.App = a

	mw.notifyStateChanged()
	if cfgCalls != 0 {
		t.Fatalf("expected notifyStateChanged NOT to fire configListeners, got %d", cfgCalls)
	}
	mw.notifyConfigChanged()
	// Wait briefly only if fyne.Do ran synchronously in test driver; verify no race or panic.
	_ = stateCalls
}
