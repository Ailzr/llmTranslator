package ui

import (
	"llmTranslator/configs"
	"llmTranslator/pkg/llm"
	"llmTranslator/utils"
	"math"
	"strings"
	"sync"
	"testing"
)

func approxEq(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestGameLayoutTrackerTitleToDialogueAndMerge(t *testing.T) {
	gameBase := configs.SceneState{
		ConfiguredMode: configs.SceneModeAuto,
		DetectedScene:  configs.SceneModeGame,
		EffectiveScene: configs.SceneModeGame,
		HasFocusRect:   true,
		FocusRelX:      0.08, FocusRelY: 0.25, FocusRelW: 0.30, FocusRelH: 0.55,
	}

	tracker := newGameLayoutTracker()
	tracker.SeedInitial(true, 0.08, 0.25, 0.30, 0.55)

	// 初始标题界面：权重区已锁定在左侧菜单。
	snap := tracker.Snapshot()
	if !snap.Active || snap.Probing || snap.SlotCount != 1 || snap.Source != "initial" {
		t.Fatalf("unexpected initial snapshot: %+v", snap)
	}
	if got := sceneModeSummaryWithLayout(gameBase, false, snap); got != "自动 · 游戏（权重区 8%..38%, 25%..80%）" {
		t.Fatalf("unexpected initial summary: %q", got)
	}

	// 背景飘樱花 / Live2D 微动：不解锁。
	sakura := utils.FrameDiffMetrics{
		MAD: 1.8, ChangedRatio: 0.05,
		HasFocus: true, FocusMAD: 0.2, FocusChangedRatio: 0.002,
	}
	if tracker.ObserveFrameDiff(sakura, true, sakura, gameBase) {
		t.Fatalf("expected sakura flicker outside focus ROI NOT to unlock")
	}

	// 单帧闪光（第 1 帧大跳、第 2 帧恢复）：不应误解锁。
	flash := utils.FrameDiffMetrics{
		MAD: 12.0, ChangedRatio: 0.22,
		HasFocus: true, FocusMAD: 0.1, FocusChangedRatio: 0.002,
	}
	quiet := utils.FrameDiffMetrics{
		MAD: 0.2, ChangedRatio: 0.002,
		HasFocus: true, FocusMAD: 0.1, FocusChangedRatio: 0.001,
	}
	if tracker.ObserveFrameDiff(flash, true, flash, gameBase) {
		t.Fatalf("expected single-frame outside jump NOT to unlock immediately")
	}
	if tracker.ObserveFrameDiff(quiet, true, quiet, gameBase) {
		t.Fatalf("expected flash recovery NOT to unlock")
	}

	// 点击 Start 后黑屏淡入切到正篇：立即解锁为全屏自适应探测。
	sceneCut := utils.FrameDiffMetrics{
		MAD: 25.0, ChangedRatio: 0.70,
		HasFocus: true, FocusMAD: 18.0, FocusChangedRatio: 0.55,
	}
	if !tracker.ObserveFrameDiff(sceneCut, true, sceneCut, gameBase) {
		t.Fatalf("expected major scene cut to unlock into probing mode")
	}
	probingScene := tracker.ApplyToSceneState(gameBase)
	if probingScene.HasFocusRect {
		t.Fatalf("expected probing mode to clear HasFocusRect for full-frame monitoring, got %+v", probingScene)
	}
	if got := sceneModeSummaryWithLayout(gameBase, false, tracker.Snapshot()); got != "自动 · 游戏（全屏自适应中）" {
		t.Fatalf("unexpected probing summary: %q", got)
	}

	// 正篇第 1 句台词（含名牌与远离对话框的右上角 SKIP 按钮）：应忽略 SKIP，独立学习为底部对话框布局（不与左侧标题菜单误合并）。
	dialogue1 := []llm.RegionBlock{
		{Box: [4]int{100, 680, 220, 725}, Text: "アリス"},
		{Box: [4]int{120, 735, 860, 815}, Text: "今日はいい天気だね！"},
		{Box: [4]int{890, 20, 960, 55}, Text: "SKIP"},
	}
	if !tracker.LearnFromBlocks(dialogue1, gameBase) {
		t.Fatalf("expected learning dialogue layout to report state change")
	}
	snap = tracker.Snapshot()
	if !snap.Active || snap.Probing || snap.SlotCount != 2 || snap.Source != "learned" {
		t.Fatalf("expected 2 distinct layout slots (title + dialogue), got %+v", snap)
	}
	if snap.ActiveRect.Y < 0.55 {
		t.Fatalf("expected distant SKIP chip to be ignored so dialogue ROI stays in lower band, got %+v", snap.ActiveRect)
	}
	if !approxEq(snap.ActiveRect.X, 0.06, 0.01) || !approxEq(snap.ActiveRect.Y, 0.63, 0.01) {
		t.Fatalf("unexpected dialogue focus rect: %+v", snap.ActiveRect)
	}

	// 正篇第 2 句（双行更长台词）：应合并到已有底部对话框槽，不新增槽位。
	dialogue2 := []llm.RegionBlock{
		{Box: [4]int{120, 715, 880, 845}, Text: "放課後に屋上で話したいことがあるんだけど、時間ある？"},
	}
	tracker.LearnFromBlocks(dialogue2, gameBase)
	snap = tracker.Snapshot()
	if snap.SlotCount != 2 {
		t.Fatalf("expected 2-line dialogue to merge into existing bottom slot, got %d slots (%+v)", snap.SlotCount, snap)
	}
	if snap.ActiveRect.Y+snap.ActiveRect.H < 0.88 {
		t.Fatalf("expected merged dialogue slot to expand to cover 2nd line, got %+v", snap.ActiveRect)
	}

	// 短省略号对话（落在现有对话框内）：不应缩小对话框或新建槽位。
	ellipsis := []llm.RegionBlock{
		{Box: [4]int{120, 740, 240, 810}, Text: "……"},
	}
	tracker.LearnFromBlocks(ellipsis, gameBase)
	snap = tracker.Snapshot()
	if snap.SlotCount != 2 || snap.ActiveRect.W < 0.80 {
		t.Fatalf("expected ellipsis inside dialogue box to keep full bottom slot, got %+v", snap)
	}
	if got := sceneModeSummaryWithLayout(gameBase, false, snap); got == "" || !strings.Contains(got, "自适应 2 套布局") {
		t.Fatalf("expected adaptive 2-layout summary, got %q", got)
	}
}

func TestGameLayoutTrackerInstantPopupAndFullScreenMenu(t *testing.T) {
	gameBase := configs.SceneState{
		ConfiguredMode: configs.SceneModeAuto,
		DetectedScene:  configs.SceneModeGame,
		EffectiveScene: configs.SceneModeGame,
	}
	tracker := newGameLayoutTracker()
	dialogue := []llm.RegionBlock{
		{Box: [4]int{100, 720, 880, 840}, Text: "さて、どっちを選ぶべきだろう？"},
	}
	tracker.LearnFromBlocks(dialogue, gameBase)

	// 无淡入淡出的瞬时居中选项弹窗：
	// Tick 1：diffPrev 与 diffRef 均出现对话框外大面积变化；
	// Tick 2：画面已静止（diffPrev 极小），但相对已译画面 diffRef 仍显著不同 -> 必须解锁！
	popupDiff := utils.FrameDiffMetrics{
		MAD: 12.5, ChangedRatio: 0.24,
		HasFocus: true, FocusMAD: 0.1, FocusChangedRatio: 0.002,
	}
	staticPrev := utils.FrameDiffMetrics{
		MAD: 0.0, ChangedRatio: 0.0,
		HasFocus: true, FocusMAD: 0.0, FocusChangedRatio: 0.0,
	}
	if tracker.ObserveFrameDiff(popupDiff, true, popupDiff, gameBase) {
		t.Fatalf("expected popup tick 1 to wait for streak confirmation")
	}
	if !tracker.ObserveFrameDiff(staticPrev, true, popupDiff, gameBase) {
		t.Fatalf("expected instant popup tick 2 (static prev, changed ref) to unlock")
	}

	// 学到居中选项菜单（应新增为独立槽位，不与底部对话合并）。
	choices := []llm.RegionBlock{
		{Box: [4]int{280, 300, 720, 360}, Text: "屋上に行く"},
		{Box: [4]int{280, 410, 720, 470}, Text: "教室に残る"},
	}
	tracker.LearnFromBlocks(choices, gameBase)
	snap := tracker.Snapshot()
	if snap.SlotCount != 2 || snap.Probing || !snap.Active {
		t.Fatalf("expected distinct choice slot (2 total), got %+v", snap)
	}
	if snap.ActiveRect.Y > 0.30 || snap.ActiveRect.Y+snap.ActiveRect.H > 0.56 {
		t.Fatalf("unexpected center choice rect: %+v", snap.ActiveRect)
	}

	// 整屏密集存档/设置界面（覆盖 >= 88% 面积）：回退全屏监测，不锁定局部。
	saveGrid := []llm.RegionBlock{
		{Box: [4]int{30, 40, 480, 260}, Text: "セーブデータ 01 教室"},
		{Box: [4]int{520, 700, 970, 940}, Text: "セーブデータ 08 屋上"},
	}
	if !tracker.LearnFromBlocks(saveGrid, gameBase) {
		t.Fatalf("expected fullscreen save grid to change tracker state")
	}
	snap = tracker.Snapshot()
	if snap.Active || snap.Probing {
		t.Fatalf("expected fullscreen save grid to stay unlocked full-frame, got %+v", snap)
	}

	// 返回正篇（如命中画面缓存重新调用 LearnFromBlocks）：立即切回原底部对话槽，不重复建槽。
	if !tracker.LearnFromBlocks(dialogue, gameBase) {
		t.Fatalf("expected returning to dialogue to re-activate bottom slot")
	}
	snap = tracker.Snapshot()
	if !snap.Active || snap.SlotCount != 2 || snap.ActiveRect.Y < 0.60 {
		t.Fatalf("expected switching back to existing dialogue slot without duplicating, got %+v", snap)
	}
}

func TestGameLayoutTrackerCapTinyMangaAndRestart(t *testing.T) {
	gameBase := configs.SceneState{
		ConfiguredMode: configs.SceneModeAuto,
		DetectedScene:  configs.SceneModeGame,
		EffectiveScene: configs.SceneModeGame,
	}
	tracker := newGameLayoutTracker()

	// 孤立极小按钮不应建立权重区。
	tiny := []llm.RegionBlock{
		{Box: [4]int{900, 20, 950, 45}, Text: "LOG"},
	}
	if tracker.LearnFromBlocks(tiny, gameBase) || tracker.Snapshot().SlotCount != 0 {
		t.Fatalf("expected tiny isolated block to be ignored")
	}

	// 宽扁单行字幕（如 0.60x0.045）仍应被正常采纳。
	thinSub := []llm.RegionBlock{
		{Box: [4]int{200, 820, 800, 865}, Text: "短い一行の字幕テスト"},
	}
	if !tracker.LearnFromBlocks(thinSub, gameBase) || tracker.Snapshot().SlotCount != 1 {
		t.Fatalf("expected wide thin 1-line subtitle to be accepted")
	}
	tracker.Reset()

	// 5 个互不重叠的布局区域：最多保留 4 个，淘汰命中数最低/最旧的槽位。
	boxes := [][4]int{
		{50, 50, 350, 180},
		{600, 50, 900, 180},
		{50, 400, 350, 530},
		{600, 400, 900, 530},
		{200, 750, 800, 880},
	}
	for i, b := range boxes {
		blk := []llm.RegionBlock{{Box: b, Text: "レイアウトテスト文字"}}
		tracker.LearnFromBlocks(blk, gameBase)
		if i == 0 {
			// 多命中一次 0 号槽，确保淘汰 1 号槽而不是 0 号槽。
			tracker.LearnFromBlocks(blk, gameBase)
		}
	}
	snap := tracker.Snapshot()
	if snap.SlotCount != maxGameLayoutSlots {
		t.Fatalf("expected slot count capped at %d, got %d", maxGameLayoutSlots, snap.SlotCount)
	}
	// 再次验证 0 号槽未被淘汰（Hits=2 > 1）。
	firstSlot := layoutRect01{X: 0.01, Y: 0.0, W: 0.38, H: 0.23}
	foundFirst := false
	tracker.mu.Lock()
	for _, s := range tracker.slots {
		if s.Rect.iou(firstSlot) > 0.7 {
			foundFirst = true
		}
	}
	tracker.mu.Unlock()
	if !foundFirst {
		t.Fatalf("expected higher-hit slot 0 to survive eviction")
	}

	// 漫画模式完全不受 gameLayoutTracker 影响。
	manga := configs.SceneState{
		ConfiguredMode: configs.SceneModeAuto,
		DetectedScene:  configs.SceneModeManga,
		EffectiveScene: configs.SceneModeManga,
		HasFocusRect:   true,
		FocusRelX:      0.10, FocusRelY: 0.12, FocusRelW: 0.80, FocusRelH: 0.86,
	}
	if tracker.LearnFromBlocks([]llm.RegionBlock{{Box: [4]int{100, 700, 900, 860}, Text: "漫画台词测试"}}, manga) {
		t.Fatalf("expected manga mode NOT to learn game layouts")
	}
	if got := tracker.ApplyToSceneState(manga); got != manga {
		t.Fatalf("expected manga SceneState untouched, got %+v", got)
	}
	bigCut := utils.FrameDiffMetrics{MAD: 30, ChangedRatio: 0.8, HasFocus: true, FocusMAD: 25, FocusChangedRatio: 0.7}
	if tracker.ObserveFrameDiff(bigCut, true, bigCut, manga) {
		t.Fatalf("expected manga mode NOT to unlock game layout tracker")
	}

	// 重启后仅配置里有持久化 HasFocusRect、tracker 尚未有槽位时，大切换仍须解锁。
	restarted := newGameLayoutTracker()
	persistedGame := configs.SceneState{
		ConfiguredMode: configs.SceneModeAuto,
		DetectedScene:  configs.SceneModeGame,
		EffectiveScene: configs.SceneModeGame,
		HasFocusRect:   true,
		FocusRelX:      0.08, FocusRelY: 0.65, FocusRelW: 0.84, FocusRelH: 0.25,
	}
	if got := restarted.ApplyToSceneState(persistedGame); !got.HasFocusRect {
		t.Fatalf("expected persisted focus rect preserved before unlock")
	}
	if !restarted.ObserveFrameDiff(bigCut, false, utils.FrameDiffMetrics{}, persistedGame) {
		t.Fatalf("expected persisted game focus rect to unlock on scene cut after restart")
	}
	if got := restarted.ApplyToSceneState(persistedGame); got.HasFocusRect {
		t.Fatalf("expected probing mode after restart unlock to clear HasFocusRect")
	}

	// 零值 MainWindow 懒加载并发安全检查（配合 -race）。
	zeroMW := &MainWindow{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			zeroMW.getGameLayouts().Snapshot()
		}()
	}
	wg.Wait()
}
