package ocr

import (
	"encoding/json"
	"llmTranslator/configs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDangoOCRGetOCR(t *testing.T) {
	origOCR := configs.Setting.OCR
	defer func() { configs.Setting.OCR = origOCR }()

	var gotReq dangoRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ocr/api" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		_, _ = w.Write([]byte(`{"Code":0,"Data":[{"Words":"line1"},{"Words":""},{"Words":"line2"}]}`))
	}))
	defer srv.Close()

	configs.Setting.OCR.Provider = "dango"
	configs.Setting.OCR.BaseUrl = map[string]string{"dango": srv.URL + "/"}
	configs.Setting.OCR.Lang = "en"

	d := &DangoOCR{}
	got, err := d.GetOCR("relative/sample.png")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !filepath.IsAbs(gotReq.ImagePath) {
		t.Fatalf("expected absolute ImagePath, got %q", gotReq.ImagePath)
	}
	if gotReq.Language != "ENG" {
		t.Fatalf("expected ENG, got %q", gotReq.Language)
	}
	if got != "line1\nline2" {
		t.Fatalf("got %q, want %q", got, "line1\nline2")
	}
}

func TestPaddleOCRGetOCRAndOCRTestPath(t *testing.T) {
	origOCR := configs.Setting.OCR
	origDir := testFileDir
	defer func() {
		configs.Setting.OCR = origOCR
		testFileDir = origDir
	}()

	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "test_en.png")
	if err := os.WriteFile(imgPath, []byte("fake-png"), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	var gotLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ocr" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotLang = r.FormValue("lang")
		_, _ = w.Write([]byte(`{"text":"hello world"}`))
	}))
	defer srv.Close()

	testFileDir = tmpDir
	configs.Setting.OCR.Provider = "paddle"
	configs.Setting.OCR.BaseUrl = map[string]string{"paddle": srv.URL + "/"}
	configs.Setting.OCR.Lang = "en"

	if !OCRTest() {
		t.Fatalf("expected OCRTest to locate test_en.png and succeed")
	}
	if gotLang != "en" {
		t.Fatalf("got lang %q, want %q", gotLang, "en")
	}
}

func TestBaiduOCRJoinsLinesAndChecksErrors(t *testing.T) {
	origOCR := configs.Setting.OCR
	defer func() { configs.Setting.OCR = origOCR }()

	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "img.png")
	if err := os.WriteFile(imgPath, []byte("fake-png"), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	returnErr := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if returnErr {
			_, _ = w.Write([]byte(`{"error_code":17,"error_msg":"Open api daily request limit reached"}`))
			return
		}
		_, _ = w.Write([]byte(`{"words_result":[{"words":"first"},{"words":"second"}]}`))
	}))
	defer srv.Close()

	configs.Setting.OCR.Provider = "baidu"
	configs.Setting.OCR.BaseUrl = map[string]string{"baidu": srv.URL}
	configs.Setting.OCR.Lang = "en"
	configs.Setting.OCR.Baidu.AccessToken = "valid-token"
	configs.Setting.OCR.Baidu.GenerateTime = time.Now()

	b := &BaiduOCR{}
	got, err := b.GetOCR(imgPath)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "first\nsecond" {
		t.Fatalf("got %q, want %q", got, "first\nsecond")
	}

	returnErr = true
	_, err = b.GetOCR(imgPath)
	if err == nil || !strings.Contains(err.Error(), "17") {
		t.Fatalf("expected Baidu error code 17, got %v", err)
	}
}
