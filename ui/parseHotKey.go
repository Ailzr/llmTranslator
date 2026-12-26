package ui

import (
	"fmt"
	"strings"

	"golang.design/x/hotkey"
)

type keySpec struct {
	key        hotkey.Key
	canonical  string
	standalone bool
}

var keyMap = map[string]keySpec{
	"0":      {hotkey.Key0, "0", false},
	"1":      {hotkey.Key1, "1", false},
	"2":      {hotkey.Key2, "2", false},
	"3":      {hotkey.Key3, "3", false},
	"4":      {hotkey.Key4, "4", false},
	"5":      {hotkey.Key5, "5", false},
	"6":      {hotkey.Key6, "6", false},
	"7":      {hotkey.Key7, "7", false},
	"8":      {hotkey.Key8, "8", false},
	"9":      {hotkey.Key9, "9", false},
	"A":      {hotkey.KeyA, "A", false},
	"B":      {hotkey.KeyB, "B", false},
	"C":      {hotkey.KeyC, "C", false},
	"D":      {hotkey.KeyD, "D", false},
	"E":      {hotkey.KeyE, "E", false},
	"F":      {hotkey.KeyF, "F", false},
	"G":      {hotkey.KeyG, "G", false},
	"H":      {hotkey.KeyH, "H", false},
	"I":      {hotkey.KeyI, "I", false},
	"J":      {hotkey.KeyJ, "J", false},
	"K":      {hotkey.KeyK, "K", false},
	"L":      {hotkey.KeyL, "L", false},
	"M":      {hotkey.KeyM, "M", false},
	"N":      {hotkey.KeyN, "N", false},
	"O":      {hotkey.KeyO, "O", false},
	"P":      {hotkey.KeyP, "P", false},
	"Q":      {hotkey.KeyQ, "Q", false},
	"R":      {hotkey.KeyR, "R", false},
	"S":      {hotkey.KeyS, "S", false},
	"T":      {hotkey.KeyT, "T", false},
	"U":      {hotkey.KeyU, "U", false},
	"V":      {hotkey.KeyV, "V", false},
	"W":      {hotkey.KeyW, "W", false},
	"X":      {hotkey.KeyX, "X", false},
	"Y":      {hotkey.KeyY, "Y", false},
	"Z":      {hotkey.KeyZ, "Z", false},
	"SPACE":  {hotkey.KeySpace, "Space", false},
	"TAB":    {hotkey.KeyTab, "Tab", false},
	"RETURN": {hotkey.KeyReturn, "Enter", false},
	"ENTER":  {hotkey.KeyReturn, "Enter", false},
	"ESCAPE": {hotkey.KeyEscape, "Escape", false},
	"ESC":    {hotkey.KeyEscape, "Escape", false},
	"DELETE": {hotkey.KeyDelete, "Delete", false},
	"DEL":    {hotkey.KeyDelete, "Delete", false},
	"UP":     {hotkey.KeyUp, "Up", false},
	"DOWN":   {hotkey.KeyDown, "Down", false},
	"LEFT":   {hotkey.KeyLeft, "Left", false},
	"RIGHT":  {hotkey.KeyRight, "Right", false},
	"F1":     {hotkey.KeyF1, "F1", true},
	"F2":     {hotkey.KeyF2, "F2", true},
	"F3":     {hotkey.KeyF3, "F3", true},
	"F4":     {hotkey.KeyF4, "F4", true},
	"F5":     {hotkey.KeyF5, "F5", true},
	"F6":     {hotkey.KeyF6, "F6", true},
	"F7":     {hotkey.KeyF7, "F7", true},
	"F8":     {hotkey.KeyF8, "F8", true},
	"F9":     {hotkey.KeyF9, "F9", true},
	"F10":    {hotkey.KeyF10, "F10", true},
	"F11":    {hotkey.KeyF11, "F11", true},
	"F12":    {hotkey.KeyF12, "F12", true},
	"F13":    {hotkey.KeyF13, "F13", true},
	"F14":    {hotkey.KeyF14, "F14", true},
	"F15":    {hotkey.KeyF15, "F15", true},
	"F16":    {hotkey.KeyF16, "F16", true},
	"F17":    {hotkey.KeyF17, "F17", true},
	"F18":    {hotkey.KeyF18, "F18", true},
	"F19":    {hotkey.KeyF19, "F19", true},
	"F20":    {hotkey.KeyF20, "F20", true},
}

func parseHotKeyDetailed(combo string) (mods []hotkey.Modifier, key hotkey.Key, canonical string, err error) {
	trimmed := strings.TrimSpace(combo)
	if trimmed == "" {
		return nil, 0, "", fmt.Errorf("快捷键不能为空")
	}
	parts := strings.Split(trimmed, "+")
	rawMods := parts[:len(parts)-1]
	rawKey := strings.TrimSpace(parts[len(parts)-1])

	spec, ok := keyMap[strings.ToUpper(rawKey)]
	if !ok {
		return nil, 0, "", fmt.Errorf("不支持的主键：%s", rawKey)
	}
	if len(rawMods) == 0 && !spec.standalone {
		return nil, 0, "", fmt.Errorf("必须至少包含一个修饰键和一个主键，用 + 分隔（或单独使用 F1-F20）")
	}

	var hasCtrl, hasShift, hasAlt, hasWin bool
	for _, m := range rawMods {
		name := strings.TrimSpace(m)
		switch strings.ToLower(name) {
		case "ctrl", "control":
			if hasCtrl {
				return nil, 0, "", fmt.Errorf("重复的修饰键：%s", name)
			}
			hasCtrl = true
			mods = append(mods, hotkey.ModCtrl)
		case "shift":
			if hasShift {
				return nil, 0, "", fmt.Errorf("重复的修饰键：%s", name)
			}
			hasShift = true
			mods = append(mods, hotkey.ModShift)
		case "alt", "option":
			if hasAlt {
				return nil, 0, "", fmt.Errorf("重复的修饰键：%s", name)
			}
			hasAlt = true
			mods = append(mods, altModifier)
		case "win", "super", "meta", "cmd":
			if hasWin {
				return nil, 0, "", fmt.Errorf("重复的修饰键：%s", name)
			}
			hasWin = true
			mods = append(mods, winModifier)
		default:
			return nil, 0, "", fmt.Errorf("不支持的修饰键：%s", name)
		}
	}

	canonParts := make([]string, 0, len(mods)+1)
	if hasCtrl {
		canonParts = append(canonParts, "Ctrl")
	}
	if hasShift {
		canonParts = append(canonParts, "Shift")
	}
	if hasAlt {
		canonParts = append(canonParts, "Alt")
	}
	if hasWin {
		canonParts = append(canonParts, "Win")
	}
	canonParts = append(canonParts, spec.canonical)
	return mods, spec.key, strings.Join(canonParts, "+"), nil
}

// ParseHotKey 把 "Ctrl+Shift+T" 之类的字符串拆成 修饰键切片 + 主键
func ParseHotKey(combo string) (mods []hotkey.Modifier, key hotkey.Key, err error) {
	mods, key, _, err = parseHotKeyDetailed(combo)
	return mods, key, err
}

// FormatHotKey 校验并返回规范化后的快捷键字符串（如 "ctrl + shift + r" -> "Ctrl+Shift+R"）。
func FormatHotKey(combo string) (string, error) {
	_, _, canonical, err := parseHotKeyDetailed(combo)
	return canonical, err
}

func hotkeyFingerprint(mods []hotkey.Modifier, key hotkey.Key) string {
	var modMask int
	for _, m := range mods {
		modMask |= int(m)
	}
	return fmt.Sprintf("%d:%d", modMask, int(key))
}
