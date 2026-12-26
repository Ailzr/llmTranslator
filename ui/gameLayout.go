package ui

import (
	"llmTranslator/configs"
	"llmTranslator/pkg/llm"
	"llmTranslator/utils"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	maxGameLayoutSlots = 4

	gameLayoutPadX = 0.04
	gameLayoutPadY = 0.05

	gameLayoutMinWidth  = 0.12
	gameLayoutMinHeight = 0.06
	gameLayoutFullArea  = 0.88

	gameLayoutMaxMergeArea  = 0.72
	gameLayoutMaxMergeScale = 1.65

	// 瞬时全局大切换（如黑屏淡入淡出、标题进正篇、切换存档菜单）立即解锁为全屏自适应探测。
	gameLayoutCutMAD          = 18.0
	gameLayoutCutChangedRatio = 0.35

	// 重点权重区外出现持续性大面积变化（如居中选项框、系统弹窗），连续 2 帧确认后解锁，
	// 避免单帧闪光或背景飘花/Live2D 呼吸误触发。
	gameLayoutOutsideMAD          = 10.0
	gameLayoutOutsideChangedRatio = 0.18
	gameLayoutFocusQuietRatio     = 0.015
	gameLayoutOutsideStreakUnlock = 2
)

type layoutRect01 struct {
	X float64
	Y float64
	W float64
	H float64
}

func (r layoutRect01) clamped() layoutRect01 {
	x1 := clampFloat01(r.X)
	y1 := clampFloat01(r.Y)
	x2 := clampFloat01(r.X + r.W)
	y2 := clampFloat01(r.Y + r.H)
	if x2 <= x1 || y2 <= y1 {
		return layoutRect01{}
	}
	return layoutRect01{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}
}

func (r layoutRect01) area() float64 {
	if r.W <= 0 || r.H <= 0 {
		return 0
	}
	return r.W * r.H
}

func (r layoutRect01) valid() bool {
	return r.W >= 0.08 && r.H >= 0.05 && r.area() < gameLayoutFullArea
}

func (r layoutRect01) union(other layoutRect01) layoutRect01 {
	x1 := min(r.X, other.X)
	y1 := min(r.Y, other.Y)
	x2 := max(r.X+r.W, other.X+other.W)
	y2 := max(r.Y+r.H, other.Y+other.H)
	return (layoutRect01{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}).clamped()
}

func (r layoutRect01) iou(other layoutRect01) float64 {
	ix1 := max(r.X, other.X)
	iy1 := max(r.Y, other.Y)
	ix2 := min(r.X+r.W, other.X+other.W)
	iy2 := min(r.Y+r.H, other.Y+other.H)
	if ix2 <= ix1 || iy2 <= iy1 {
		return 0
	}
	inter := (ix2 - ix1) * (iy2 - iy1)
	uni := r.area() + other.area() - inter
	if uni <= 0 {
		return 0
	}
	return inter / uni
}

func (r layoutRect01) verticalIoU(other layoutRect01) float64 {
	iy1 := max(r.Y, other.Y)
	iy2 := min(r.Y+r.H, other.Y+other.H)
	if iy2 <= iy1 {
		return 0
	}
	uy1 := min(r.Y, other.Y)
	uy2 := max(r.Y+r.H, other.Y+other.H)
	u := uy2 - uy1
	if u <= 0 {
		return 0
	}
	return (iy2 - iy1) / u
}

func (r layoutRect01) horizontalOverlap(other layoutRect01) float64 {
	ix1 := max(r.X, other.X)
	ix2 := min(r.X+r.W, other.X+other.W)
	if ix2 <= ix1 {
		return 0
	}
	minW := min(r.W, other.W)
	if minW <= 0 {
		return 0
	}
	return (ix2 - ix1) / minW
}

func (r layoutRect01) verticalGap(other layoutRect01) float64 {
	if r.Y+r.H < other.Y {
		return other.Y - (r.Y + r.H)
	}
	if other.Y+other.H < r.Y {
		return r.Y - (other.Y + other.H)
	}
	return 0
}

func clampFloat01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

type gameLayoutSlot struct {
	Rect     layoutRect01
	Hits     int
	LastUsed uint64
}

type gameLayoutState struct {
	Active     bool
	Probing    bool
	ActiveRect layoutRect01
	SlotCount  int
	Source     string // "" | "initial" | "learned" | "probing"
}

// gameLayoutTracker 维护游戏模式下的多套布局权重区（如标题界面、对话界面、居中选项菜单等）。
// 仅在内存运行态生效，零额外 Token 开销，检测到跨界面切换时自动短暂解锁为全屏监测，
// 待新画面译文返回（或命中缓存）后自动学习或切回对应布局的重点权重区。
type gameLayoutTracker struct {
	mu                sync.Mutex
	probing           bool
	active            bool
	activeRect        layoutRect01
	source            string
	outsideJumpStreak int
	useSeq            uint64
	slots             []gameLayoutSlot
}

func newGameLayoutTracker() *gameLayoutTracker {
	return &gameLayoutTracker{}
}

func (t *gameLayoutTracker) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.probing = false
	t.active = false
	t.activeRect = layoutRect01{}
	t.source = ""
	t.outsideJumpStreak = 0
	t.useSeq = 0
	t.slots = nil
	t.mu.Unlock()
}

// SeedInitial 用首次场景识别给出的游戏 focus_box 初始化 0 号布局槽。
func (t *gameLayoutTracker) SeedInitial(hasFocus bool, x, y, w, h float64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	t.probing = false
	t.active = false
	t.activeRect = layoutRect01{}
	t.source = ""
	t.outsideJumpStreak = 0
	t.useSeq = 0
	t.slots = nil

	if !hasFocus {
		return
	}
	r := (layoutRect01{X: x, Y: y, W: w, H: h}).clamped()
	if !r.valid() {
		return
	}
	t.useSeq = 1
	t.active = true
	t.activeRect = r
	t.source = "initial"
	t.slots = []gameLayoutSlot{{Rect: r, Hits: 1, LastUsed: 1}}
}

func (t *gameLayoutTracker) Snapshot() gameLayoutState {
	if t == nil {
		return gameLayoutState{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return gameLayoutState{
		Active:     t.active,
		Probing:    t.probing,
		ActiveRect: t.activeRect,
		SlotCount:  len(t.slots),
		Source:     t.source,
	}
}

// ApplyToSceneState 在游戏模式下用当前激活的自适应布局权重区（或全屏探测状态）覆盖 SceneState。
// 漫画模式及未识别状态完全原样透传。
func (t *gameLayoutTracker) ApplyToSceneState(scene configs.SceneState) configs.SceneState {
	if t == nil || scene.EffectiveScene != configs.SceneModeGame {
		return scene
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.probing {
		scene.HasFocusRect = false
		scene.FocusRelX, scene.FocusRelY, scene.FocusRelW, scene.FocusRelH = 0, 0, 0, 0
		return scene
	}
	if t.active && t.activeRect.valid() {
		scene.HasFocusRect = true
		scene.FocusRelX = t.activeRect.X
		scene.FocusRelY = t.activeRect.Y
		scene.FocusRelW = t.activeRect.W
		scene.FocusRelH = t.activeRect.H
	}
	return scene
}

// ObserveFrameDiff 根据帧差判断是否发生了跨界面切换并需临时解锁为全屏自适应探测。
// hasRef 为 true 时，diffRef 表示当前帧相对上一张已译画面的差异，用于捕获无淡入淡出的瞬时居中弹窗/选项框。
func (t *gameLayoutTracker) ObserveFrameDiff(diffPrev utils.FrameDiffMetrics, hasRef bool, diffRef utils.FrameDiffMetrics, scene configs.SceneState) bool {
	if t == nil || scene.EffectiveScene != configs.SceneModeGame {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	locked := t.active || (diffPrev.HasFocus && !t.probing)
	if !locked {
		t.outsideJumpStreak = 0
		return false
	}

	if diffPrev.MAD >= gameLayoutCutMAD && diffPrev.ChangedRatio >= gameLayoutCutChangedRatio {
		t.probing = true
		t.active = false
		t.source = "probing"
		t.outsideJumpStreak = 0
		return true
	}

	ref := diffPrev
	if hasRef {
		ref = diffRef
	}
	if ref.HasFocus && ref.MAD >= gameLayoutOutsideMAD && ref.ChangedRatio >= gameLayoutOutsideChangedRatio && ref.FocusChangedRatio < gameLayoutFocusQuietRatio {
		t.outsideJumpStreak++
		if t.outsideJumpStreak >= gameLayoutOutsideStreakUnlock {
			t.probing = true
			t.active = false
			t.source = "probing"
			t.outsideJumpStreak = 0
			return true
		}
		return false
	}

	t.outsideJumpStreak = 0
	return false
}

func computeGameBlocksFocusRect(blocks []llm.RegionBlock) (rect layoutRect01, hasBlocks bool, isFullScreen bool) {
	type blockItem struct {
		rect        layoutRect01
		runes       int
		substantial bool
	}
	items := make([]blockItem, 0, len(blocks))
	var (
		hasSub   bool
		subUnion layoutRect01
	)
	for _, b := range blocks {
		text := strings.TrimSpace(b.Text)
		if text == "" || b.Box[2] <= b.Box[0] || b.Box[3] <= b.Box[1] {
			continue
		}
		r := (layoutRect01{
			X: float64(b.Box[0]) / 1000.0,
			Y: float64(b.Box[1]) / 1000.0,
			W: float64(b.Box[2]-b.Box[0]) / 1000.0,
			H: float64(b.Box[3]-b.Box[1]) / 1000.0,
		}).clamped()
		if r.area() <= 0 {
			continue
		}
		runes := utf8.RuneCountInString(text)
		sub := runes >= 8 || r.area() >= 0.02
		items = append(items, blockItem{rect: r, runes: runes, substantial: sub})
		if sub {
			if !hasSub {
				subUnion = r
				hasSub = true
			} else {
				subUnion = subUnion.union(r)
			}
		}
	}
	if len(items) == 0 {
		return layoutRect01{}, false, false
	}

	var (
		hasKept bool
		union   layoutRect01
	)
	for _, it := range items {
		// 存在正文对话框时，忽略远离对话框的角落短标签（如右上角 SKIP / AUTO），以免权重区拉高到整片天空背景。
		if hasSub && !it.substantial && it.runes <= 6 && it.rect.area() < 0.015 && it.rect.verticalGap(subUnion) > 0.15 {
			continue
		}
		if !hasKept {
			union = it.rect
			hasKept = true
		} else {
			union = union.union(it.rect)
		}
	}
	if !hasKept {
		return layoutRect01{}, false, false
	}

	// 在未外扩前过滤孤立极小按钮（如角落 LOG/AUTO，面积 < 0.8% 屏幕），但允许宽扁的单行字幕（如 0.60x0.045）通过。
	if union.area() < 0.008 || (union.W < 0.10 && union.H < 0.05) {
		return layoutRect01{}, false, false
	}
	padded := (layoutRect01{
		X: union.X - gameLayoutPadX,
		Y: union.Y - gameLayoutPadY,
		W: union.W + gameLayoutPadX*2,
		H: union.H + gameLayoutPadY*2,
	}).clamped()
	if padded.W < gameLayoutMinWidth || padded.H < gameLayoutMinHeight {
		return layoutRect01{}, false, false
	}
	if padded.area() >= gameLayoutFullArea {
		return padded, true, true
	}
	return padded, true, false
}

// LearnFromBlocks 从当前已译文字块位置学习或切换游戏布局槽。
// 若激活状态、权重区或布局数量发生变化则返回 true，便于 UI 及时刷新状态文本。
func (t *gameLayoutTracker) LearnFromBlocks(blocks []llm.RegionBlock, scene configs.SceneState) bool {
	if t == nil || scene.EffectiveScene != configs.SceneModeGame {
		return false
	}
	r, ok, fullScreen := computeGameBlocksFocusRect(blocks)
	if !ok {
		return false
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	prevActive := t.active
	prevProbing := t.probing
	prevRect := t.activeRect
	prevSlots := len(t.slots)
	prevSource := t.source

	t.outsideJumpStreak = 0
	if fullScreen {
		// 整屏密集文本（如存档网格、系统设置页）保持全屏监测，不强行收缩到局部框。
		t.active = false
		t.activeRect = layoutRect01{}
		t.probing = false
		t.source = ""
		return prevActive != t.active || prevProbing != t.probing || prevSource != t.source
	}

	t.useSeq++
	bestIdx := -1
	bestIoU := -1.0
	bestVIoU := -1.0
	for i := range t.slots {
		slotRect := t.slots[i].Rect
		iou := slotRect.iou(r)
		vIoU := slotRect.verticalIoU(r)
		hOv := slotRect.horizontalOverlap(r)
		if iou < 0.45 && !(vIoU >= 0.50 && hOv >= 0.60) {
			continue
		}
		merged := slotRect.union(r)
		maxBase := max(slotRect.area(), r.area())
		if merged.area() >= gameLayoutMaxMergeArea || (maxBase > 0 && merged.area() > maxBase*gameLayoutMaxMergeScale) {
			continue
		}
		if iou > bestIoU || (iou == bestIoU && vIoU > bestVIoU) {
			bestIdx = i
			bestIoU = iou
			bestVIoU = vIoU
		}
	}

	if bestIdx >= 0 {
		t.slots[bestIdx].Rect = t.slots[bestIdx].Rect.union(r)
		t.slots[bestIdx].Hits++
		t.slots[bestIdx].LastUsed = t.useSeq
		t.activeRect = t.slots[bestIdx].Rect
	} else {
		if len(t.slots) >= maxGameLayoutSlots {
			evictIdx := 0
			for i := 1; i < len(t.slots); i++ {
				if t.slots[i].Hits < t.slots[evictIdx].Hits ||
					(t.slots[i].Hits == t.slots[evictIdx].Hits && t.slots[i].LastUsed < t.slots[evictIdx].LastUsed) {
					evictIdx = i
				}
			}
			t.slots[evictIdx] = gameLayoutSlot{Rect: r, Hits: 1, LastUsed: t.useSeq}
		} else {
			t.slots = append(t.slots, gameLayoutSlot{Rect: r, Hits: 1, LastUsed: t.useSeq})
		}
		t.activeRect = r
	}

	t.active = true
	t.probing = false
	t.source = "learned"

	return prevActive != t.active || prevProbing != t.probing || prevRect != t.activeRect || prevSlots != len(t.slots) || prevSource != t.source
}
