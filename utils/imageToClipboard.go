package utils

import (
	"bytes"
	"errors"
	"golang.design/x/clipboard"
	"image"
	"image/png"
	"sync"
)

var (
	clipboardOnce    sync.Once
	clipboardInitErr error
)

func ImageToClipboard(img image.Image) error {
	if img == nil {
		return errors.New("无法复制空图像到剪贴板")
	}
	clipboardOnce.Do(func() {
		clipboardInitErr = clipboard.Init()
	})
	if clipboardInitErr != nil {
		return clipboardInitErr
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return err
	}
	data := buf.Bytes()

	// 二进制数据写入剪贴板
	// 注意：不同平台剪贴板格式可能需要额外指定 MIME 类型
	clipboard.Write(clipboard.FmtImage, data)
	return nil
}
