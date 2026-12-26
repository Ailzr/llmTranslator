//go:build darwin

package ui

import "golang.design/x/hotkey"

var (
	altModifier = hotkey.ModOption
	winModifier = hotkey.ModCmd
)
