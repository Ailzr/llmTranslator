package ui

import (
	"image"
	"llmTranslator/configs"
	"llmTranslator/pkg/detector"
	"llmTranslator/pkg/llm"
	"llmTranslator/pkg/overlay"
	"llmTranslator/utils"
	"testing"

	"fyne.io/fyne/v2"
	"golang.design/x/hotkey"
)

func TestParseHotKey(t *testing.T) {
	mods, key, err := ParseHotKey("Ctrl+Shift+F12")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mods) != 2 || mods[0] != hotkey.ModCtrl || mods[1] != hotkey.ModShift || key != hotkey.KeyF12 {
		t.Fatalf("unexpected parse result: mods=%v key=%v", mods, key)
	}

	if _, _, err := ParseHotKey("Ctrl+Ctrl+A"); err == nil {
		t.Fatalf("expected error for duplicate modifiers")
	}
	if _, _, err := ParseHotKey("T"); err == nil {
		t.Fatalf("expected error when modifier is missing")
	}
}

func TestScaleLogicalToImageRect(t *testing.T) {
	// 150% DPI scaling: 1920x1080 logical overlay -> 2880x1620 physical image
	got := scaleLogicalToImageRect(
		image.Rect(100, 200, 500, 400),
		fyne.NewSize(1920, 1080),
		image.Rect(0, 0, 2880, 1620),
	)
	want := image.Rect(150, 300, 750, 600)
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}

	// Clamps out-of-range coordinates to image bounds with non-zero origin
	clamped := scaleLogicalToImageRect(
		image.Rect(-10, 0, 1100, 600),
		fyne.NewSize(1000, 500),
		image.Rect(100, 50, 1100, 550),
	)
	wantClamped := image.Rect(100, 50, 1100, 550)
	if clamped != wantClamped {
		t.Fatalf("got %v, want %v", clamped, wantClamped)
	}
}

func TestMapSelectionToScreen(t *testing.T) {
	// 左侧负坐标副屏（1920x1080，100% DPI）
	local, screen := mapSelectionToScreen(
		image.Rect(100, 200, 500, 600),
		fyne.NewSize(1920, 1080),
		image.Rect(-1920, 0, 0, 1080),
	)
	if local != image.Rect(100, 200, 500, 600) {
		t.Fatalf("unexpected left localSel: %v", local)
	}
	if screen != image.Rect(-1820, 200, -1420, 600) {
		t.Fatalf("unexpected left screenSel: %v", screen)
	}

	// 右侧 4K 150% DPI 副屏（物理 3840x2160，逻辑 2560x1440）
	local, screen = mapSelectionToScreen(
		image.Rect(100, 200, 500, 400),
		fyne.NewSize(2560, 1440),
		image.Rect(1920, 0, 5760, 2160),
	)
	if local != image.Rect(150, 300, 750, 600) {
		t.Fatalf("unexpected right localSel: %v", local)
	}
	if screen != image.Rect(2070, 300, 2670, 600) {
		t.Fatalf("unexpected right screenSel: %v", screen)
	}
}

func TestNormalizeSelectionRect(t *testing.T) {
	got := normalizeSelectionRect(500, 400, -20, 1200, 400, 800)
	want := image.Rect(0, 400, 400, 800)
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestLivePickerHelpers(t *testing.T) {
	wins := []utils.WindowInfo{
		{Handle: 1, Title: "Top", ClientBounds: image.Rect(100, 100, 400, 300)},
		{Handle: 2, Title: "Bottom", ClientBounds: image.Rect(0, 0, 800, 600)},
	}
	if got := findWindowAtPoint(wins, image.Pt(200, 200)); got == nil || got.Handle != 1 {
		t.Fatalf("expected top window 1, got %+v", got)
	}
	if got := findWindowAtPoint(wins, image.Pt(600, 500)); got == nil || got.Handle != 2 {
		t.Fatalf("expected bottom window 2, got %+v", got)
	}
	if got := findWindowAtPoint(wins, image.Pt(900, 900)); got != nil {
		t.Fatalf("expected nil outside windows, got %+v", got)
	}

	buf := make([]byte, 10*10*4)
	fillPremultipliedBGRA(buf, 0, 0, 0, 2)
	if buf[0] != 0 || buf[3] != 2 {
		t.Fatalf("unexpected fill pixel: %v", buf[:4])
	}
	drawBorderBGRA(buf, 10, 10, image.Rect(2, 2, 8, 8), 0, 255, 0, 255, 1)
	topIdx := (2*10 + 4) * 4
	if buf[topIdx+1] != 255 || buf[topIdx+3] != 255 {
		t.Fatalf("expected green border pixel, got %v", buf[topIdx:topIdx+4])
	}
	centerIdx := (5*10 + 5) * 4
	if buf[centerIdx+3] != 2 {
		t.Fatalf("expected untouched transparent center pixel, got %v", buf[centerIdx:centerIdx+4])
	}

	pill := make([]byte, 2*1*4)
	// White text pixel at (1,0)
	pill[4], pill[5], pill[6], pill[7] = 255, 255, 255, 0
	compositeTextPillBGRA(buf, 10, 10, pill, 2, 2, 1, 1, 1, 200)
	bgIdx := (1*10 + 1) * 4
	fgIdx := (1*10 + 2) * 4
	if buf[bgIdx+3] != 200 || buf[fgIdx+3] != 200 || buf[fgIdx] != 200 || buf[fgIdx+1] != 200 || buf[fgIdx+2] != 200 {
		t.Fatalf("unexpected composited pill pixels: bg=%v fg=%v", buf[bgIdx:bgIdx+4], buf[fgIdx:fgIdx+4])
	}
}

func TestInferProtocolAndModel(t *testing.T) {
	proto, model := inferProtocolAndModel("https://api.deepseek.com", configs.ProtocolOpenAI, "strata")
	if proto != configs.ProtocolOpenAI || model != "deepseek-flash" {
		t.Fatalf("deepseek openai: got (%q, %q)", proto, model)
	}
	proto, model = inferProtocolAndModel("https://api.deepseek.com/anthropic", configs.ProtocolOpenAI, "strata")
	if proto != configs.ProtocolAnthropic || model != "deepseek-flash" {
		t.Fatalf("deepseek anthropic: got (%q, %q)", proto, model)
	}
	proto, model = inferProtocolAndModel("https://dashscope.aliyuncs.com/compatible-mode/v1", configs.ProtocolOpenAI, "deepseek-flash")
	if proto != configs.ProtocolOpenAI || model != "qwen3-vl-plus" {
		t.Fatalf("bailian openai: got (%q, %q)", proto, model)
	}
	// Custom model name set in Advanced Settings must be preserved.
	proto, model = inferProtocolAndModel("http://127.0.0.1:8080/v1", configs.ProtocolOpenAI, "Qwen4-35B-A3B")
	if proto != configs.ProtocolOpenAI || model != "Qwen4-35B-A3B" {
		t.Fatalf("custom model overwritten: got (%q, %q)", proto, model)
	}
}

func TestFrameStabilityThresholds(t *testing.T) {
	if !isFrameStable(utils.FrameDiffMetrics{MAD: 0.1, ChangedRatio: 0.0005}) {
		t.Fatalf("expected nearly identical frame to be stable")
	}
	// Smooth page turn tail with low global MAD but many shifting cells
	if isFrameStable(utils.FrameDiffMetrics{MAD: 0.4, ChangedRatio: 0.01}) {
		t.Fatalf("expected shifting slide tail NOT to be stable")
	}
	// Single galgame character appearing
	if isFrameStable(utils.FrameDiffMetrics{MAD: 0.8, ChangedRatio: 0.004}) {
		t.Fatalf("expected typewriter character step NOT to be stable")
	}
	if !isSameFrame(utils.FrameDiffMetrics{MAD: 0.6, ChangedRatio: 0.003}) {
		t.Fatalf("expected tiny noise jitter to count as same frame")
	}
}

func TestHistorySanitizationAndBackoff(t *testing.T) {
	if got := sanitizeHistoryText(`{"blocks":[{"box":[1,2,3,4],"text":"loop...`, 220); got != "" {
		t.Fatalf("expected broken JSON blob to be rejected, got %q", got)
	}
	long := make([]rune, 500)
	for i := range long {
		long[i] = '汉'
	}
	if got := len([]rune(sanitizeHistoryText(string(long), 220))); got != 220 {
		t.Fatalf("expected capped rune length 220, got %d", got)
	}

	if shouldCancelInFlight(utils.FrameDiffMetrics{MAD: 0.8, ChangedRatio: 0.015}) {
		t.Fatalf("small sparkline jitter must NOT cancel an in-flight request")
	}
	if !shouldCancelInFlight(utils.FrameDiffMetrics{MAD: 5.0, ChangedRatio: 0.08}) {
		t.Fatalf("real scene/page change must cancel an in-flight request")
	}

	if autoWatchBackoff(0) != 0 || autoWatchBackoff(1).Seconds() != 2 || autoWatchBackoff(2).Seconds() != 4 || autoWatchBackoff(5).Seconds() != 15 {
		t.Fatalf("unexpected backoff schedule")
	}
}

func TestRemapRegionBoxes(t *testing.T) {
	full := image.Rect(0, 0, 1000, 1000)
	content := image.Rect(0, 0, 500, 1000)
	in := []llm.RegionBlock{{Box: [4]int{200, 100, 600, 500}, Text: "hi"}}
	out := remapRegionBoxes(in, content, full)
	if out[0].Box != [4]int{100, 100, 300, 500} {
		t.Fatalf("unexpected remapped box: %v", out[0].Box)
	}
}

func TestSetOfMarkMapping(t *testing.T) {
	full := image.Rect(0, 0, 1000, 1000)
	content := image.Rect(200, 100, 700, 900)
	detected := []detector.Box{
		{ID: 1, Class: detector.ClassTextBubble, Rect: image.Rect(100, 100, 250, 300)},
		{ID: 2, Class: detector.ClassTextFree, Rect: image.Rect(300, 200, 400, 500)},
	}
	idMap := buildIDToRegionMeta(detected, content, full)
	if idMap[1].Box != [4]int{300, 200, 450, 400} || idMap[1].IsFreeText {
		t.Fatalf("unexpected id=1 meta: %+v", idMap[1])
	}
	if idMap[2].Box != [4]int{500, 300, 600, 600} || !idMap[2].IsFreeText {
		t.Fatalf("unexpected id=2 meta: %+v", idMap[2])
	}

	mapped := mapIDBlocksToRegions([]llm.IDBlock{
		{ID: 1, Text: "第一版"},
		{ID: 99, Text: "未知编号应忽略"},
		{ID: 2, Text: "   "},
		{ID: 1, Text: "更新后"},
		{ID: 2, Text: "气泡外旁白"},
	}, idMap)
	if len(mapped) != 2 {
		t.Fatalf("expected 2 mapped blocks, got %+v", mapped)
	}
	if mapped[0].Box != [4]int{300, 200, 450, 400} || mapped[0].Text != "更新后" || mapped[0].IsFreeText {
		t.Fatalf("unexpected mapped[0]: %+v", mapped[0])
	}
	if mapped[1].Box != [4]int{500, 300, 600, 600} || mapped[1].Text != "气泡外旁白" || !mapped[1].IsFreeText {
		t.Fatalf("unexpected mapped[1]: %+v", mapped[1])
	}
}

type mockOverlay struct {
	visible   bool
	hides     int
	shows     int
	lastRect  image.Rectangle
	lastImage *image.RGBA
}

func (m *mockOverlay) Show(r image.Rectangle, img *image.RGBA) error {
	m.visible = true
	m.shows++
	m.lastRect = r
	m.lastImage = img
	return nil
}
func (m *mockOverlay) Hide()                       { m.visible = false; m.hides++ }
func (m *mockOverlay) SetAnchorWindow(uintptr)     {}
func (m *mockOverlay) IsVisible() bool             { return m.visible }
func (m *mockOverlay) IsExcludedFromCapture() bool { return true }
func (m *mockOverlay) Close()                      {}

func TestStopAutoWatchHidesOverlayAndCancels(t *testing.T) {
	ov := &mockOverlay{visible: true}
	canceled := false
	w := &MainWindow{
		Overlay:         ov,
		cancelTranslate: func() { canceled = true },
	}
	w.autoWatchActive.Store(true)
	w.stopAutoWatch()
	if w.autoWatchActive.Load() {
		t.Fatalf("expected autoWatchActive=false")
	}
	if !canceled {
		t.Fatalf("expected in-flight translation to be canceled when stopping auto-watch")
	}
	if ov.visible || ov.hides != 1 {
		t.Fatalf("expected overlay hidden immediately on stopAutoWatch, got visible=%v hides=%d", ov.visible, ov.hides)
	}
}

func TestStatusPillDeduplication(t *testing.T) {
	ov := &mockOverlay{}
	w := &MainWindow{
		Overlay:  ov,
		Renderer: overlay.NewRenderer(),
	}
	rect := image.Rect(0, 0, 1920, 1080)
	w.showStatusOnTargetColored(rect, true, "等待画面稳定...", statusDotAmber)
	if ov.shows != 1 || ov.lastRect.Dx() >= rect.Dx()/4 {
		t.Fatalf("expected 1 compact status pill show, got shows=%d rect=%v", ov.shows, ov.lastRect)
	}
	// Identical repeated call while visible must be skipped.
	w.showStatusOnTargetColored(rect, true, "等待画面稳定...", statusDotAmber)
	if ov.shows != 1 {
		t.Fatalf("expected identical status pill to be deduplicated, got shows=%d", ov.shows)
	}
	// Different label updates immediately.
	w.showStatusOnTargetColored(rect, true, "翻译中... 0s", statusDotBlue)
	if ov.shows != 2 {
		t.Fatalf("expected changed label to redraw, got shows=%d", ov.shows)
	}
	// After hide, the same label redraws again.
	w.hideOverlay()
	w.showStatusOnTargetColored(rect, true, "翻译中... 0s", statusDotBlue)
	if ov.shows != 3 {
		t.Fatalf("expected redraw after hideOverlay, got shows=%d", ov.shows)
	}
}

func TestSceneStabilityAndSummary(t *testing.T) {
	manga := configs.SceneState{ConfiguredMode: configs.SceneModeManga, EffectiveScene: configs.SceneModeManga}
	gameFocus := configs.SceneState{
		ConfiguredMode: configs.SceneModeAuto,
		DetectedScene:  configs.SceneModeGame,
		EffectiveScene: configs.SceneModeGame,
		HasFocusRect:   true,
		FocusRelX:      0.06, FocusRelY: 0.65, FocusRelW: 0.88, FocusRelH: 0.25,
	}
	gameNoFocus := configs.SceneState{ConfiguredMode: configs.SceneModeGame, EffectiveScene: configs.SceneModeGame}

	// Sakura petals drifting across sky: big global change, quiet focus box.
	sakuraDiff := utils.FrameDiffMetrics{
		MAD: 2.8, ChangedRatio: 0.05,
		HasFocus: true, FocusMAD: 0.2, FocusChangedRatio: 0.002,
	}
	if isFrameStableForScene(sakuraDiff, manga) {
		t.Fatalf("expected manga mode to stay strict on global motion")
	}
	if !isFrameStableForScene(sakuraDiff, gameFocus) {
		t.Fatalf("expected game mode with quiet focus ROI to be stable despite sky sakura")
	}
	if shouldCancelInFlightForScene(sakuraDiff, gameFocus) {
		t.Fatalf("expected sky sakura outside focus ROI NOT to cancel in-flight game translation")
	}

	// Small stray particle scatter with no focus box.
	scatter := utils.FrameDiffMetrics{MAD: 0.7, ChangedRatio: 0.009}
	if isFrameStableForScene(scatter, manga) {
		t.Fatalf("expected manga mode to reject scattered changes")
	}
	if !isFrameStableForScene(scatter, gameNoFocus) {
		t.Fatalf("expected game mode without focus ROI to tolerate scattered background particles")
	}

	if got := sceneModeSummary(gameFocus, false); got != "自动 · 游戏（权重区 6%..94%, 65%..90%）" {
		t.Fatalf("unexpected scene summary: %q", got)
	}
	if got := sceneModeSummary(gameFocus, true); got != "识别中..." {
		t.Fatalf("unexpected detecting summary: %q", got)
	}

	// Manga mode with focus ROI ignores browser tab bar flicker while staying strict inside the comic viewport.
	mangaFocus := configs.SceneState{
		ConfiguredMode: configs.SceneModeAuto,
		DetectedScene:  configs.SceneModeManga,
		EffectiveScene: configs.SceneModeManga,
		HasFocusRect:   true,
		FocusRelX:      0.10, FocusRelY: 0.12, FocusRelW: 0.80, FocusRelH: 0.86,
	}
	tabBarDiff := utils.FrameDiffMetrics{
		MAD: 2.8, ChangedRatio: 0.05,
		HasFocus: true, FocusMAD: 0.05, FocusChangedRatio: 0.0005,
	}
	if !isFrameStableForScene(tabBarDiff, mangaFocus) {
		t.Fatalf("expected manga focus ROI to ignore tab bar motion outside comic viewport")
	}
	if isFrameStableForScene(utils.FrameDiffMetrics{HasFocus: true, FocusMAD: 0.3, FocusChangedRatio: 0.005}, mangaFocus) {
		t.Fatalf("expected manga focus ROI to stay strict on slide tail inside comic viewport")
	}
	if got := sceneModeSummary(mangaFocus, false); got != "自动 · 漫画（权重区 10%..90%, 12%..98%）" {
		t.Fatalf("unexpected manga focus summary: %q", got)
	}

	// computeTranslationContentRect crops browser chrome only in manga mode, keeps full image in game mode.
	canvas := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
	for i := 0; i < len(canvas.Pix); i += 4 {
		canvas.Pix[i], canvas.Pix[i+1], canvas.Pix[i+2], canvas.Pix[i+3] = 20, 40, 60, 255
	}
	mangaCrop := computeTranslationContentRect(canvas, mangaFocus)
	if mangaCrop != image.Rect(100, 120, 900, 980) {
		t.Fatalf("expected manga focus crop (100,120)-(900,980), got %v", mangaCrop)
	}
	gameCrop := computeTranslationContentRect(canvas, gameFocus)
	if gameCrop != canvas.Bounds() {
		t.Fatalf("expected game mode to keep full bounds for off-box choices, got %v", gameCrop)
	}
}
