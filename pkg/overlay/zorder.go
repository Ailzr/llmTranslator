package overlay

const (
	zorderTop     = uintptr(0)
	zorderTopmost = ^uintptr(0) // (HWND)-1
)

// computeZOrderInsertAfter 计算覆盖层相对锚定窗口的目标 Z 序插入位置（SetWindowPos 的 hWndInsertAfter）。
//   - anchorHWND == 0 时（纯区域捕捉模式），保持置顶 (HWND_TOPMOST)。
//   - anchorHWND != 0 时，将覆盖层严格插在锚定窗口正上方、其他上层窗口正下方：
//   - 同屏被其他窗口（如编辑器/对话框）遮挡时，由 Windows DWM 自动遮住覆盖层；
//   - 多显示器下聚焦到另一块屏幕时，只要没有覆盖锚定窗口，覆盖层依然完全可见。
func computeZOrderInsertAfter(
	overlayHWND, anchorHWND uintptr,
	getPrev func(hwnd uintptr) uintptr,
	isTopmost func(hwnd uintptr) bool,
) (insertAfter uintptr, needDemote bool, needMove bool) {
	ovTop := isTopmost(overlayHWND)
	if anchorHWND == 0 {
		if ovTop && getPrev(overlayHWND) == 0 {
			return 0, false, false
		}
		return zorderTopmost, false, true
	}

	anchorTop := isTopmost(anchorHWND)
	prevOfAnchor := getPrev(anchorHWND)
	if prevOfAnchor == overlayHWND && ovTop == anchorTop {
		return 0, false, false
	}

	const maxWalk = 512
	if anchorTop {
		cand := prevOfAnchor
		for i := 0; i < maxWalk && cand != 0; i++ {
			if cand != overlayHWND && cand != anchorHWND {
				if !isTopmost(cand) {
					return zorderTopmost, false, true
				}
				return cand, false, true
			}
			cand = getPrev(cand)
		}
		return zorderTopmost, false, true
	}

	// 普通非置顶锚定窗口：若覆盖层此前处于置顶态，需先降级回非置顶层。
	needDemote = ovTop
	cand := prevOfAnchor
	for i := 0; i < maxWalk && cand != 0; i++ {
		if cand != overlayHWND && cand != anchorHWND {
			if isTopmost(cand) {
				// 锚定窗口之上只有系统置顶窗口，将覆盖层放到非置顶层最顶部即可（不抢置顶）。
				return zorderTop, needDemote, true
			}
			return cand, needDemote, true
		}
		cand = getPrev(cand)
	}
	return zorderTop, needDemote, true
}
