package detector

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// EnsureAssetsDownloaded 下载缺失的 detector_int8.onnx（校验 SHA-256）与 onnxruntime.dll 到 models/ 目录。
func EnsureAssetsDownloaded(ctx context.Context, onProgress func(string)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	dir, mp, dp, hasModel, hasDLL := ResolveModelFiles()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建模型目录失败: %w", err)
	}

	if !hasModel {
		if onProgress != nil {
			onProgress("正在下载检测模型 detector_int8.onnx (43.8 MB)...")
		}
		if err := downloadFileWithSHA256(ctx, ModelURL, mp, ModelSHA256); err != nil {
			return err
		}
	}

	if !hasDLL {
		if onProgress != nil {
			onProgress("正在下载 ONNX Runtime 并提取 onnxruntime.dll...")
		}
		if err := downloadAndExtractORTDLL(ctx, ORTZipURL, dp); err != nil {
			return err
		}
	}

	Reset()
	if onProgress != nil {
		onProgress("检测模型与运行库已就绪")
	}
	return nil
}

func downloadFileWithSHA256(ctx context.Context, url, dstPath, wantSHA256 string) error {
	client := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("下载返回异常状态码: %d", resp.StatusCode)
	}

	tmpPath := dstPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("写入模型文件失败: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if wantSHA256 != "" {
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, wantSHA256) {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("模型校验失败: got=%s want=%s", got, wantSHA256)
		}
	}
	return os.Rename(tmpPath, dstPath)
}

func downloadAndExtractORTDLL(ctx context.Context, zipURL, dstDLLPath string) error {
	tmpZip := filepath.Join(filepath.Dir(dstDLLPath), "ort_download.zip.tmp")
	defer os.Remove(tmpZip)

	if err := downloadFileWithSHA256(ctx, zipURL, tmpZip, ""); err != nil {
		return err
	}
	zr, err := zip.OpenReader(tmpZip)
	if err != nil {
		return fmt.Errorf("打开 ONNX Runtime 压缩包失败: %w", err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		if strings.HasSuffix(strings.ToLower(f.Name), "/lib/onnxruntime.dll") || strings.EqualFold(filepath.Base(f.Name), ORTDLLFileName) {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			tmpDLL := dstDLLPath + ".tmp"
			out, err := os.Create(tmpDLL)
			if err != nil {
				rc.Close()
				return err
			}
			_, copyErr := io.Copy(out, rc)
			closeErr := out.Close()
			rc.Close()
			if copyErr != nil {
				_ = os.Remove(tmpDLL)
				return copyErr
			}
			if closeErr != nil {
				_ = os.Remove(tmpDLL)
				return closeErr
			}
			return os.Rename(tmpDLL, dstDLLPath)
		}
	}
	return errors.New("压缩包内未找到 onnxruntime.dll")
}
