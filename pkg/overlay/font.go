package overlay

import (
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"os"
	"runtime"
	"strings"
	"sync"
)

// FontCache 负责自动查找系统 CJK 字体并按字号缓存 font.Face。
// 注意：opentype.Face 不是并发安全的，调用方应通过 Renderer 互斥访问。
type FontCache struct {
	mu       sync.Mutex
	fontPath string
	parsed   *opentype.Font
	loaded   bool
	faces    map[int]font.Face
}

func NewFontCache() *FontCache {
	return &FontCache{
		faces: make(map[int]font.Face),
	}
}

func candidateSystemFonts() []string {
	switch runtime.GOOS {
	case "windows":
		windir := os.Getenv("WINDIR")
		if windir == "" {
			windir = `C:\Windows`
		}
		dir := windir + `\Fonts\`
		return []string{
			dir + "msyh.ttc",
			dir + "msyhbd.ttc",
			dir + "msyh.ttf",
			dir + "Deng.ttf",
			dir + "simhei.ttf",
			dir + "simsun.ttc",
			dir + "YuGothM.ttc",
			dir + "meiryo.ttc",
		}
	case "darwin":
		return []string{
			"/System/Library/Fonts/PingFang.ttc",
			"/System/Library/Fonts/STHeiti Medium.ttc",
			"/System/Library/Fonts/Hiragino Sans GB.ttc",
		}
	default:
		return []string{
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		}
	}
}

func loadOpenTypeFont(path string) (*opentype.Font, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	col, err := opentype.ParseCollection(data)
	if err != nil {
		return nil, err
	}
	return col.Font(0)
}

func (fc *FontCache) ensureLoadedLocked(customPath string) {
	customPath = strings.TrimSpace(customPath)
	if fc.loaded && fc.fontPath == customPath {
		return
	}
	fc.faces = make(map[int]font.Face)
	fc.parsed = nil
	fc.fontPath = customPath
	fc.loaded = true

	var candidates []string
	if customPath != "" {
		candidates = append(candidates, customPath)
	}
	candidates = append(candidates, candidateSystemFonts()...)

	for _, path := range candidates {
		f, err := loadOpenTypeFont(path)
		if err == nil && f != nil {
			fc.parsed = f
			return
		}
	}
}

// FaceForSize 返回指定像素字号（DPI=72）的 font.Face；找不到 TTF/TTC 时回退 basicfont。
func (fc *FontCache) FaceForSize(sizePx int, customPath string) font.Face {
	if sizePx < 10 {
		sizePx = 10
	}
	if sizePx > 72 {
		sizePx = 72
	}

	fc.mu.Lock()
	defer fc.mu.Unlock()

	fc.ensureLoadedLocked(customPath)
	if fc.parsed == nil {
		return basicfont.Face7x13
	}
	if face, ok := fc.faces[sizePx]; ok {
		return face
	}
	face, err := opentype.NewFace(fc.parsed, &opentype.FaceOptions{
		Size:    float64(sizePx),
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return basicfont.Face7x13
	}
	fc.faces[sizePx] = face
	return face
}

// FontLoaded 表示是否成功加载了矢量字体（而非 ASCII basicfont 回退）。
func (fc *FontCache) FontLoaded(customPath string) bool {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	fc.ensureLoadedLocked(customPath)
	return fc.parsed != nil
}
