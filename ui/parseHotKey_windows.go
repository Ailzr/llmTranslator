//go:build windows

package ui

import "golang.design/x/hotkey"

var (
	altModifier = hotkey.ModAlt
	winModifier = hotkey.ModWin
)
