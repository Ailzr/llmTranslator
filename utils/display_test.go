package utils

import (
	"image"
	"testing"
	"time"
)

func TestSelectDisplayBounds(t *testing.T) {
	displays := []image.Rectangle{
		image.Rect(0, 0, 1920, 1080),
		image.Rect(1920, 0, 5760, 2160), // 右侧 4K 副屏
		image.Rect(-1920, 0, 0, 1080),   // 左侧负坐标副屏
	}

	if got := SelectDisplayBounds(displays, image.Pt(500, 300)); got != displays[0] {
		t.Fatalf("expected primary monitor, got %v", got)
	}
	if got := SelectDisplayBounds(displays, image.Pt(3000, 1000)); got != displays[1] {
		t.Fatalf("expected right 4K monitor, got %v", got)
	}
	if got := SelectDisplayBounds(displays, image.Pt(-100, 500)); got != displays[2] {
		t.Fatalf("expected left negative-X monitor, got %v", got)
	}
	if got := SelectDisplayBounds(displays, image.Pt(9999, 9999)); got != displays[0] {
		t.Fatalf("expected fallback to primary monitor, got %v", got)
	}
	if got := SelectDisplayBounds(nil, image.Pt(10, 10)); !got.Empty() {
		t.Fatalf("expected empty rect for no displays, got %v", got)
	}
}

func TestBGRAToOpaqueRGBA(t *testing.T) {
	src := []byte{10, 20, 30, 0, 255, 128, 64, 123, 99} // trailing incomplete byte must be ignored
	dst := make([]byte, 8)
	bgraToOpaqueRGBA(src, dst)
	want := []byte{30, 20, 10, 255, 64, 128, 255, 255}
	for i := range want {
		if dst[i] != want[i] {
			t.Fatalf("byte %d: got %d, want %d", i, dst[i], want[i])
		}
	}
}

func TestWindowCaptureHelpers(t *testing.T) {
	raw := []WindowInfo{
		{Handle: 1, Title: "Self", Class: "App", PID: 100, ClientBounds: image.Rect(0, 0, 800, 600)},
		{Handle: 2, Title: "", Class: "Empty", PID: 200, ClientBounds: image.Rect(0, 0, 800, 600)},
		{Handle: 3, Title: "Tiny", Class: "T", PID: 200, ClientBounds: image.Rect(0, 0, 20, 20)},
		{Handle: 4, Title: "となりのヤングジャンプ - Chrome", Class: "Chrome_WidgetWin_1", Process: "chrome.exe", PID: 300, ClientBounds: image.Rect(100, 50, 1100, 850)},
		{Handle: 5, Title: "MyGame", Class: "UnityWndClass", Process: "game.exe", PID: 400, ClientBounds: image.Rect(0, 0, 1920, 1080)},
		{Handle: 6, Title: "project - Visual Studio Code", Class: "Chrome_WidgetWin_1", Process: "Code.exe", PID: 500, ClientBounds: image.Rect(0, 0, 1920, 1080)},
	}
	filtered := FilterCapturableWindows(raw, 100)
	if len(filtered) != 3 {
		t.Fatalf("expected 3 capturable windows, got %d", len(filtered))
	}
	matched, ok := MatchWindow(filtered, "Chrome_WidgetWin_1", "ヤングジャンプ", "chrome.exe")
	if !ok || matched.Handle != 4 {
		t.Fatalf("expected chrome match, got ok=%v win=%+v", ok, matched)
	}
	// Closing Chrome must NEVER hijack VS Code just because both share Chrome_WidgetWin_1.
	onlyVSCode := []WindowInfo{raw[5]}
	if hijacked, found := MatchWindow(onlyVSCode, "Chrome_WidgetWin_1", "となりのヤングジャンプ", "chrome.exe"); found {
		t.Fatalf("must not hijack unrelated Chrome_WidgetWin_1 window: %+v", hijacked)
	}
	// Same process with completely different title must also fail closed.
	otherChrome := []WindowInfo{{Handle: 7, Title: "Gmail - Chrome", Class: "Chrome_WidgetWin_1", Process: "chrome.exe", PID: 600, ClientBounds: image.Rect(0, 0, 1200, 800)}}
	if wrong, found := MatchWindow(otherChrome, "Chrome_WidgetWin_1", "となりのヤングジャンプ", "chrome.exe"); found {
		t.Fatalf("must not hijack unrelated tab in same process: %+v", wrong)
	}
	if label := matched.DisplayLabel(); label != "[chrome.exe] となりのヤングジャンプ - Chrome" {
		t.Fatalf("unexpected display label: %q", label)
	}

	client := image.Rect(200, 100, 1200, 600)
	screenSel := image.Rect(300, 400, 1100, 550)
	rx, ry, rw, rh, ok := ComputeRelativeSubRect(client, screenSel)
	if !ok {
		t.Fatalf("expected valid relative sub rect")
	}
	movedClient := image.Rect(500, 200, 1500, 700)
	resolved := ResolveSubRect(movedClient, true, rx, ry, rw, rh)
	want := image.Rect(600, 500, 1400, 650)
	if resolved != want {
		t.Fatalf("resolved %v, want %v", resolved, want)
	}

	black := image.NewRGBA(image.Rect(0, 0, 64, 64))
	if !IsImageAllBlack(black) {
		t.Fatalf("expected blank RGBA image to be detected as black")
	}
	black.SetRGBA(32, 32, image.NewRGBA(image.Rect(0, 0, 1, 1)).RGBAAt(0, 0))
	black.Pix[(32*64+32)*4] = 128
	black.Pix[(32*64+32)*4+3] = 255
	if IsImageAllBlack(black) {
		t.Fatalf("expected non-black pixel to clear black check")
	}
}

func TestToRGBANormalizesSubImageOrigin(t *testing.T) {
	parent := image.NewRGBA(image.Rect(0, 0, 1000, 800))
	parent.Pix[(200*1000+650)*4] = 200
	parent.Pix[(200*1000+650)*4+1] = 100
	parent.Pix[(200*1000+650)*4+2] = 50
	parent.Pix[(200*1000+650)*4+3] = 255

	sub := parent.SubImage(image.Rect(600, 150, 900, 500))
	norm := ToRGBA(sub)
	if norm.Bounds() != image.Rect(0, 0, 300, 350) {
		t.Fatalf("expected normalized bounds (0,0)-(300,350), got %v", norm.Bounds())
	}
	c := norm.RGBAAt(50, 50)
	if c.R != 200 || c.G != 100 || c.B != 50 || c.A != 255 {
		t.Fatalf("unexpected pixel at (50,50): %+v", c)
	}
}

func TestIsRectCoveringMonitorAndPWFallback(t *testing.T) {
	mon := image.Rect(0, 0, 2560, 1440)
	if !IsRectCoveringMonitor(mon, mon) {
		t.Fatalf("expected exact monitor rect to count as fullscreen")
	}
	if !IsRectCoveringMonitor(image.Rect(-1, 0, 2559, 1440), mon) {
		t.Fatalf("expected 1px tolerance rect to count as fullscreen")
	}
	if IsRectCoveringMonitor(image.Rect(0, 0, 2560, 1400), mon) {
		t.Fatalf("expected maximized window with taskbar gap NOT to count as fullscreen")
	}

	var tr printWindowFallbackTracker
	now := time.Now()
	hwnd := uintptr(0x1234)
	if tr.ShouldSkipPrintWindow(hwnd, mon, now) {
		t.Fatalf("unexpected skip before any failure")
	}
	tr.RecordFailure(hwnd, mon, now)
	if !tr.ShouldSkipPrintWindow(hwnd, mon, now.Add(5*time.Second)) {
		t.Fatalf("expected cooldown skip within 30s for same bounds")
	}
	if tr.ShouldSkipPrintWindow(hwnd, image.Rect(0, 0, 1280, 720), now.Add(5*time.Second)) {
		t.Fatalf("expected bounds change to re-probe PrintWindow")
	}
	tr.RecordFailure(hwnd, mon, now)
	if tr.ShouldSkipPrintWindow(hwnd, mon, now.Add(pwFallbackCooldown+time.Second)) {
		t.Fatalf("expected cooldown expiry after 30s")
	}
	tr.RecordFailure(hwnd, mon, now)
	tr.RecordSuccess(hwnd)
	if tr.ShouldSkipPrintWindow(hwnd, mon, now.Add(time.Second)) {
		t.Fatalf("expected RecordSuccess to clear fallback entry")
	}
}

func TestBrowserInternalTabDetection(t *testing.T) {
	if !IsBrowserProcess("chrome.exe") || !IsBrowserProcess("msedge.exe") || !IsBrowserProcess("firefox.exe") {
		t.Fatalf("expected common browsers to be recognized")
	}
	if IsBrowserProcess("eldenring.exe") || IsBrowserProcess("notepad.exe") {
		t.Fatalf("expected non-browser processes NOT to be recognized")
	}

	internalTitles := []string{
		"下载内容 - Google Chrome",
		"Downloads - Google Chrome",
		"ダウンロード - Google Chrome",
		"新标签页 - Google Chrome",
		"New Tab - Microsoft\u200b Edge",
		"历史记录 - Microsoft Edge",
		"设置 - Google Chrome",
		"扩展程序 - Google Chrome",
		"chrome://downloads - Google Chrome",
		"about:blank - Mozilla Firefox",
	}
	for _, title := range internalTitles {
		if !IsBrowserInternalTabTitle(title) {
			t.Fatalf("expected internal browser tab title %q to be detected", title)
		}
	}

	normalTitles := []string{
		"[第2話] ワンパンマン - ＯＮＥ/村田雄介 | となりのヤングジャンプ - Google Chrome",
		"葬送のフリーレン - 少年サンデー - Microsoft Edge",
		"Manga Reader — Mozilla Firefox",
	}
	for _, title := range normalTitles {
		if IsBrowserInternalTabTitle(title) {
			t.Fatalf("expected normal comic tab title %q NOT to be treated as internal page", title)
		}
	}
}
