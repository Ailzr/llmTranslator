package ui

import (
	"fmt"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// blurEntry 在失去焦点（点出输入框）或按回车时自动触发保存，
// 并记录焦点状态，避免后台刷新覆盖用户正在输入的内容。
type blurEntry struct {
	widget.Entry
	focused atomic.Bool
	onFocus func()
	onBlur  func(string)
}

func newBlurEntry(onBlur func(string)) *blurEntry {
	e := &blurEntry{onBlur: onBlur}
	e.ExtendBaseWidget(e)
	e.OnSubmitted = func(text string) {
		if e.onBlur != nil {
			e.onBlur(text)
		}
	}
	return e
}

func newPasswordBlurEntry(onBlur func(string)) *blurEntry {
	e := &blurEntry{onBlur: onBlur}
	e.Password = true
	e.Wrapping = fyne.TextWrapOff
	e.ExtendBaseWidget(e)
	e.OnSubmitted = func(text string) {
		if e.onBlur != nil {
			e.onBlur(text)
		}
	}
	return e
}

func newMultiLineBlurEntry(onBlur func(string)) *blurEntry {
	e := &blurEntry{onBlur: onBlur}
	e.MultiLine = true
	e.Wrapping = fyne.TextWrapWord
	e.ExtendBaseWidget(e)
	return e
}

func (e *blurEntry) FocusGained() {
	e.focused.Store(true)
	e.Entry.FocusGained()
	if e.onFocus != nil {
		e.onFocus()
	}
}

func (e *blurEntry) FocusLost() {
	e.focused.Store(false)
	e.Entry.FocusLost()
	if e.onBlur != nil {
		e.onBlur(e.Text)
	}
}

func (e *blurEntry) setTextIfUnfocused(text string) {
	if e.focused.Load() || e.Text == text {
		return
	}
	e.SetText(text)
}

func newAutoSaveStatusLabel(initial string) *widget.Label {
	lbl := widget.NewLabel(initial)
	lbl.Wrapping = fyne.TextWrapWord
	return lbl
}

func formatAutoSavedText(detail string) string {
	ts := time.Now().Format("15:04:05")
	if detail == "" {
		return fmt.Sprintf("✓ 已自动保存（%s）", ts)
	}
	return fmt.Sprintf("✓ 已自动保存（%s）：%s", ts, detail)
}
