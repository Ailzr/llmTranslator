//go:build !windows

package utils

import (
	"errors"
	"os/exec"
)

func newDangoCommand() (*exec.Cmd, error) {
	return nil, errors.New("内置DangoOCR启动仅支持Windows（请手动启动本地DangoOCR服务）")
}
