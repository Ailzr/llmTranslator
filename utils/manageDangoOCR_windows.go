//go:build windows

package utils

import (
	"golang.org/x/sys/windows"
	"os/exec"
	"syscall"
)

func newDangoCommand() (*exec.Cmd, error) {
	cmd := exec.Command("ocr/startOCR.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	return cmd, nil
}
