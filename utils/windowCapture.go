package utils

import (
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"time"
)

// WindowInfo 描述一个可捕捉的顶层窗口（物理像素坐标）。
type WindowInfo struct {
	Handle       uintptr
	Title        string
	Class        string
	Process      string
	PID          uint32
	Bounds       image.Rectangle // 含边框窗口矩形
	ClientBounds image.Rectangle // 客户区屏幕物理矩形
}

// DisplayLabel 生成适合在下拉框与选窗提示条中展示的简洁窗口标签。
func (w WindowInfo) DisplayLabel() string {
	title := strings.TrimSpace(w.Title)
	if r := []rune(title); len(r) > 48 {
		title = string(r[:45]) + "..."
	}
	if w.Process != "" {
		return fmt.Sprintf("[%s] %s", w.Process, title)
	}
	return title
}

// HitRect 返回优先用于命中检测与高亮的窗口矩形。
func (w WindowInfo) HitRect() image.Rectangle {
	if !w.ClientBounds.Empty() {
		return w.ClientBounds
	}
	return w.Bounds
}

// FilterCapturableWindows 过滤掉无标题、过小或属于当前进程的窗口。
func FilterCapturableWindows(windows []WindowInfo, selfPID uint32) []WindowInfo {
	out := make([]WindowInfo, 0, len(windows))
	for _, w := range windows {
		if selfPID != 0 && w.PID == selfPID {
			continue
		}
		if strings.TrimSpace(w.Title) == "" {
			continue
		}
		hr := w.HitRect()
		if hr.Dx() < 40 || hr.Dy() < 40 {
			continue
		}
		out = append(out, w)
	}
	return out
}

// MatchWindow 严格按“进程+类名+完整标题 > 进程+完整标题 > 进程+类名+标题匹配”匹配已保存窗口。
// 严禁仅凭类名（如 Chrome_WidgetWin_1）兜底，以免原窗口关闭后误绑 VS Code / Edge / 其他标签页并误烧云端 API。
func MatchWindow(candidates []WindowInfo, className, titleHint, processHint string) (WindowInfo, bool) {
	className = strings.TrimSpace(className)
	titleHint = strings.TrimSpace(titleHint)
	processHint = strings.TrimSpace(processHint)
	if titleHint == "" {
		return WindowInfo{}, false
	}

	procMatches := func(w WindowInfo) bool {
		if processHint == "" {
			return true
		}
		return strings.EqualFold(w.Process, processHint)
	}

	if className != "" {
		for _, w := range candidates {
			if procMatches(w) && w.Class == className && w.Title == titleHint {
				return w, true
			}
		}
	}
	for _, w := range candidates {
		if procMatches(w) && w.Title == titleHint {
			return w, true
		}
	}
	if len([]rune(titleHint)) >= 2 {
		lowerTitle := strings.ToLower(titleHint)
		if className != "" {
			for _, w := range candidates {
				if procMatches(w) && w.Class == className && strings.Contains(strings.ToLower(w.Title), lowerTitle) {
					return w, true
				}
			}
		}
		for _, w := range candidates {
			if procMatches(w) && strings.Contains(strings.ToLower(w.Title), lowerTitle) {
				return w, true
			}
		}
	}
	return WindowInfo{}, false
}

// ResolveSubRect 将相对窗口客户区 [0,1] 的子区域映射为当前真实物理屏幕矩形。
func ResolveSubRect(clientBounds image.Rectangle, hasSub bool, rx, ry, rw, rh float64) image.Rectangle {
	if clientBounds.Empty() || !hasSub {
		return clientBounds
	}
	clamp01 := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	x1 := clamp01(rx)
	y1 := clamp01(ry)
	x2 := clamp01(rx + rw)
	y2 := clamp01(ry + rh)
	if x2 <= x1 || y2 <= y1 {
		return clientBounds
	}
	w := float64(clientBounds.Dx())
	h := float64(clientBounds.Dy())
	sub := image.Rect(
		clientBounds.Min.X+int(math.Round(x1*w)),
		clientBounds.Min.Y+int(math.Round(y1*h)),
		clientBounds.Min.X+int(math.Round(x2*w)),
		clientBounds.Min.Y+int(math.Round(y2*h)),
	).Intersect(clientBounds)
	if sub.Empty() {
		return clientBounds
	}
	return sub
}

// ComputeRelativeSubRect 将屏幕绝对选区换算为相对于客户区的归一化比例。
func ComputeRelativeSubRect(clientBounds, screenSel image.Rectangle) (rx, ry, rw, rh float64, ok bool) {
	inter := screenSel.Intersect(clientBounds)
	if clientBounds.Empty() || inter.Empty() {
		return 0, 0, 0, 0, false
	}
	w := float64(clientBounds.Dx())
	h := float64(clientBounds.Dy())
	rx = float64(inter.Min.X-clientBounds.Min.X) / w
	ry = float64(inter.Min.Y-clientBounds.Min.Y) / h
	rw = float64(inter.Dx()) / w
	rh = float64(inter.Dy()) / h
	return rx, ry, rw, rh, true
}

// IsImageAllBlack 采样检查图像是否完全黑屏（用于判定 PrintWindow 对硬件独占窗口失效）。
func IsImageAllBlack(img *image.RGBA) bool {
	if img == nil || img.Bounds().Empty() {
		return true
	}
	b := img.Bounds()
	stepX := max(1, b.Dx()/24)
	stepY := max(1, b.Dy()/24)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		row := (y - img.Rect.Min.Y) * img.Stride
		for x := b.Min.X; x < b.Max.X; x += stepX {
			i := row + (x-img.Rect.Min.X)*4
			if img.Pix[i] > 2 || img.Pix[i+1] > 2 || img.Pix[i+2] > 2 {
				return false
			}
		}
	}
	return true
}

// IsRectCoveringMonitor 判断窗口矩形是否在容差（2px）内完整覆盖所在显示器（无边框全屏/独占全屏）。
func IsRectCoveringMonitor(winBounds, monBounds image.Rectangle) bool {
	if winBounds.Empty() || monBounds.Empty() {
		return false
	}
	const tol = 2
	return winBounds.Min.X <= monBounds.Min.X+tol &&
		winBounds.Min.Y <= monBounds.Min.Y+tol &&
		winBounds.Max.X >= monBounds.Max.X-tol &&
		winBounds.Max.Y >= monBounds.Max.Y-tol
}

type pwFallbackEntry struct {
	bounds     image.Rectangle
	retryAfter time.Time
}

type printWindowFallbackTracker struct {
	mu      sync.Mutex
	entries map[uintptr]pwFallbackEntry
}

const (
	pwFallbackCooldown   = 30 * time.Second
	pwFallbackMaxEntries = 64
)

func (t *printWindowFallbackTracker) ShouldSkipPrintWindow(hwnd uintptr, bounds image.Rectangle, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.entries) == 0 {
		return false
	}
	e, ok := t.entries[hwnd]
	if !ok {
		return false
	}
	if e.bounds != bounds || !now.Before(e.retryAfter) {
		delete(t.entries, hwnd)
		return false
	}
	return true
}

func (t *printWindowFallbackTracker) RecordFailure(hwnd uintptr, bounds image.Rectangle, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entries == nil {
		t.entries = make(map[uintptr]pwFallbackEntry)
	}
	if len(t.entries) >= pwFallbackMaxEntries {
		for k, v := range t.entries {
			if !now.Before(v.retryAfter) {
				delete(t.entries, k)
			}
		}
		if len(t.entries) >= pwFallbackMaxEntries {
			for k := range t.entries {
				delete(t.entries, k)
				break
			}
		}
	}
	t.entries[hwnd] = pwFallbackEntry{
		bounds:     bounds,
		retryAfter: now.Add(pwFallbackCooldown),
	}
}

func (t *printWindowFallbackTracker) RecordSuccess(hwnd uintptr) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, hwnd)
}
