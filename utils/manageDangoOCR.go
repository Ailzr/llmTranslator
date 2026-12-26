package utils

import (
	"errors"
	"fmt"
	"llmTranslator/configs"
	"net"
	"net/url"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

var (
	dangoMu   sync.Mutex
	dangoCmd  *exec.Cmd
	dangoDone chan error
)

func dangoPort() int {
	rawURL := configs.Setting.OCR.BaseUrl["dango"]
	if rawURL != "" {
		if u, err := url.Parse(rawURL); err == nil {
			if p, err := strconv.Atoi(u.Port()); err == nil && p > 0 {
				return p
			}
		}
	}
	return 6666
}

func StartupDangoOCR() error {
	dangoMu.Lock()
	defer dangoMu.Unlock()

	port := dangoPort()
	if isPortOpen(port) {
		return fmt.Errorf("%d端口已被使用", port)
	}

	cmd, err := newDangoCommand()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	done := make(chan error, 1)
	dangoCmd = cmd
	dangoDone = done
	go func() {
		err := cmd.Wait()
		dangoMu.Lock()
		if dangoCmd == cmd {
			dangoCmd = nil
			dangoDone = nil
		}
		dangoMu.Unlock()
		done <- err
		close(done)
	}()

	return nil
}

// WaitForDangoOCR waits until DangoOCR starts listening on its configured port, exits early, or times out.
func WaitForDangoOCR(timeout time.Duration) error {
	dangoMu.Lock()
	done := dangoDone
	dangoMu.Unlock()

	port := dangoPort()
	deadline := time.Now().Add(timeout)
	for {
		if isPortOpen(port) {
			return nil
		}
		if done != nil {
			select {
			case err := <-done:
				if err != nil {
					return fmt.Errorf("DangoOCR进程提前退出: %w", err)
				}
				return errors.New("DangoOCR进程提前退出")
			default:
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待DangoOCR端口 %d 就绪超时", port)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func StopDangoOCR() error {
	dangoMu.Lock()
	cmd := dangoCmd
	done := dangoDone
	dangoMu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return errors.New("ocr进程未启动")
	}
	err := cmd.Process.Kill()
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	return err
}

func isPortOpen(port int) bool {
	timeout := 500 * time.Millisecond
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
