package ui

import (
	"fmt"
	"golang.design/x/hotkey"
	"strings"
)

var keyMap = map[string]hotkey.Key{
	"A":   hotkey.KeyA,
	"B":   hotkey.KeyB,
	"C":   hotkey.KeyC,
	"D":   hotkey.KeyD,
	"E":   hotkey.KeyE,
	"F":   hotkey.KeyF,
	"G":   hotkey.KeyG,
	"H":   hotkey.KeyH,
	"I":   hotkey.KeyI,
	"J":   hotkey.KeyJ,
	"K":   hotkey.KeyK,
	"L":   hotkey.KeyL,
	"M":   hotkey.KeyM,
	"N":   hotkey.KeyN,
	"O":   hotkey.KeyO,
	"P":   hotkey.KeyP,
	"Q":   hotkey.KeyQ,
	"R":   hotkey.KeyR,
	"S":   hotkey.KeyS,
	"T":   hotkey.KeyT,
	"U":   hotkey.KeyU,
	"V":   hotkey.KeyV,
	"W":   hotkey.KeyW,
	"X":   hotkey.KeyX,
	"Y":   hotkey.KeyY,
	"Z":   hotkey.KeyZ,
	"F1":  hotkey.KeyF1,
	"F2":  hotkey.KeyF2,
	"F3":  hotkey.KeyF3,
	"F4":  hotkey.KeyF4,
	"F5":  hotkey.KeyF5,
	"F6":  hotkey.KeyF6,
	"F7":  hotkey.KeyF7,
	"F8":  hotkey.KeyF8,
	"F9":  hotkey.KeyF9,
	"F10": hotkey.KeyF10,
	"F11": hotkey.KeyF11,
	"F12": hotkey.KeyF12,
}

// ParseHotKey 把 "Ctrl+Shift+T" 之类的字符串拆成 修饰键切片 + 主键
func ParseHotKey(combo string) (mods []hotkey.Modifier, key hotkey.Key, err error) {
	parts := strings.Split(combo, "+")
	if len(parts) < 2 {
		return nil, 0, fmt.Errorf("必须至少包含一个修饰键和一个主键，用 + 分隔")
	}
	// 最后一个当主键，其余都是修饰键
	rawMods := parts[:len(parts)-1]
	rawKey := strings.TrimSpace(parts[len(parts)-1])

	seen := make(map[hotkey.Modifier]bool, len(rawMods))
	for _, m := range rawMods {
		var mod hotkey.Modifier
		switch strings.ToLower(strings.TrimSpace(m)) {
		case "ctrl":
			mod = hotkey.ModCtrl
		case "shift":
			mod = hotkey.ModShift
		case "alt":
			mod = altModifier
		default:
			return nil, 0, fmt.Errorf("不支持的修饰键：%s", strings.TrimSpace(m))
		}
		if seen[mod] {
			return nil, 0, fmt.Errorf("重复的修饰键：%s", strings.TrimSpace(m))
		}
		seen[mod] = true
		mods = append(mods, mod)
	}

	k, ok := keyMap[strings.ToUpper(rawKey)]
	if !ok {
		return nil, 0, fmt.Errorf("不支持的主键：%s", rawKey)
	}
	return mods, k, nil
}
