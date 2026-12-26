package langMap

import "strings"

var SourceLangOrder = []string{
	"自动检测",
	"日语",
	"英语",
	"韩语",
	"简体中文",
	"繁体中文",
}

var TargetLangOrder = []string{
	"简体中文",
	"繁体中文",
	"英语",
	"日语",
	"韩语",
}

var LangMap = map[string]string{
	"auto":  "自动检测",
	"zh-CN": "简体中文",
	"zh-TW": "繁体中文",
	"en":    "英语",
	"ja":    "日语",
	"ko":    "韩语",
	"japan": "日语", // 兼容旧版配置
}

var LangUnMap = map[string]string{
	"自动检测": "auto",
	"简体中文": "zh-CN",
	"繁体中文": "zh-TW",
	"英语":   "en",
	"日语":   "ja",
	"韩语":   "ko",
}

// NormalizeCode 将旧版或空白语言代码统一为当前标准代码。
func NormalizeCode(code, fallback string) string {
	trimmed := strings.TrimSpace(code)
	switch trimmed {
	case "":
		return fallback
	case "japan":
		return "ja"
	case "kr":
		return "ko"
	default:
		if _, ok := LangMap[trimmed]; ok {
			return trimmed
		}
		return fallback
	}
}

// DisplayName 返回语言代码对应的中文名称。
func DisplayName(code string) string {
	trimmed := strings.TrimSpace(code)
	if name, ok := LangMap[trimmed]; ok {
		return name
	}
	return trimmed
}
