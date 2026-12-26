package llm

import (
	"fmt"
	"llmTranslator/langMap"
	"strings"
)

// BuildMessages 根据翻译模式、语言、自定义风格提示词和上下文历史构建系统与用户提示词。
func BuildMessages(req Request) (systemPrompt, userPrompt string) {
	targetName := langMap.DisplayName(req.TargetLang)
	if targetName == "" {
		targetName = "简体中文"
	}
	srcHint := ""
	if req.SourceLang != "" && req.SourceLang != "auto" {
		srcHint = fmt.Sprintf("（源语言通常为%s）", langMap.DisplayName(req.SourceLang))
	}

	var sys strings.Builder
	switch req.Mode {
	case ModeImageReplaceSoM:
		sys.WriteString(fmt.Sprintf(
			"你是专业的漫画与游戏本地化翻译器。截图中已用彩色边框和数字角标（1、2、3…）标出了所有待翻译区域%s。"+
				"请按编号顺序逐个读取各框内的文字并翻译为自然流畅的%s，将同一框内的多行合并为一条译文。"+
				"严格只输出合法 JSON 对象，不要包含 Markdown 代码块或任何解释文字，格式如下：\n"+
				`{"blocks":[{"id":1,"text":"译文"}]}`+"\n"+
				"要求：\n"+
				"1. id 为图中对应的整数编号，绝不要输出坐标 box。\n"+
				"2. 保持人名、术语和语气前后一致，保留数字，译文尽量凝练以贴合原气泡大小。\n"+
				"3. 若某个编号框内是纯装饰噪点、空白、水印、页面角标或无可读文字，请直接跳过该 id 或返回空字符串。\n"+
				"4. 若所有框都无需翻译，返回 {\"blocks\":[]}。",
			srcHint, targetName,
		))
	case ModeImageReplace:
		sys.WriteString(fmt.Sprintf(
			"你是专业的漫画与游戏本地化翻译器。请识别截图中的所有需要阅读的文字区域（漫画对话气泡、旁白框、游戏对话框、字幕或关键界面文字）%s，"+
				"将同一气泡/对话框内的多行文字合并为一条自然流畅的%s译文。"+
				"严格只输出合法 JSON 对象，不要包含 Markdown 代码块或任何解释文字，格式如下：\n"+
				`{"blocks":[{"box":[x1,y1,x2,y2],"text":"译文"}]}`+"\n"+
				"要求：\n"+
				"1. box 为整数数组 [left, top, right, bottom]，严格使用 0 到 1000 的归一化坐标（x 为横向位置×1000，y 为纵向位置×1000，切勿颠倒）。\n"+
				"2. 紧贴原气泡内侧或文字自身边界，绝不要向外扩大到画面、人物或相邻气泡。\n"+
				"3. 保持人名、术语和语气前后一致，保留数字，译文尽量凝练以贴合原气泡大小。\n"+
				"4. 按自然阅读顺序（漫画优先从右到左、从上到下）逐个输出气泡，忽略无意义的纯装饰噪点、水印或极小按钮图标；若画面中没有任何可读文字，返回 {\"blocks\":[]}。",
			srcHint, targetName,
		))
	case ModeImageSubtitle:
		if req.ShowRawText {
			sys.WriteString(fmt.Sprintf(
				"你是专业的游戏与漫画翻译助手。请读取截图中的文字%s，先输出识别到的原文，换行后输出“--------------分割线----------------”，再换行输出自然流畅的%s译文。"+
					"保持专业术语、人名和语气准确，不要回复其他无关解释。若图中无可读文字，仅返回空字符串。",
				srcHint, targetName,
			))
		} else {
			sys.WriteString(fmt.Sprintf(
				"你是专业的游戏与漫画翻译助手。请读取截图中的全部对话/字幕/文字%s，直接输出自然流畅的%s译文。"+
					"保持人名、术语和语气准确，保留数字与专有名词，不要输出原文或任何多余解释。若图中无可读文字，仅返回空字符串。",
				srcHint, targetName,
			))
		}
	case ModeSceneClassify:
		sys.WriteString(
			"你是窗口场景分类器。请结合窗口进程名、标题和截图，判断当前画面属于“漫画（manga）”还是“游戏（game）”，并提取正文重点权重区域 focus_box。\n" +
				"严格只输出合法 JSON 对象，不要包含 Markdown 代码块或任何多余说明，格式如下：\n" +
				`{"scene":"manga","focus_box":[x1,y1,x2,y2],"reason":"简短说明"}` + "\n" +
				"规则：\n" +
				"1. scene 只能是 \"manga\"（漫画/条漫阅读器/静态分格气泡）或 \"game\"（Galgame/视觉小说/RPG/二游/动态粒子背景）。\n" +
				"2. 若 scene 为 \"manga\" 且窗口内存在非漫画界面（如浏览器标签栏、地址栏、书签栏、侧边栏、网页导航头、下载栏等），请返回排除这些 UI、完整覆盖漫画正文区域的 focus_box=[left,top,right,bottom]（0~1000 归一化整数坐标，四边略留余量）；若已是无多余 UI 的纯全屏漫画则设 null。\n" +
				"3. 若 scene 为 \"game\" 且文字主要出现在固定区域（如底部对话框、字幕带、对白区域），请给出略微留边的 focus_box=[left,top,right,bottom]（0~1000），用于忽略背景飘樱花/下雪/云朵/Live2D 等干扰；若文字分散全屏则设 null。",
		)
	default:
		sys.WriteString(fmt.Sprintf(
			"你是一个翻译助手。请将用户提供的文本%s准确自然地翻译成%s，保持专业术语准确，保留数字和专有名词，不要回复其他内容，仅回复翻译出来的文本。",
			srcHint, targetName,
		))
	}

	if extra := strings.TrimSpace(req.SystemPrompt); extra != "" && req.Mode != ModeSceneClassify {
		sys.WriteString("\n\n补充翻译要求：\n")
		sys.WriteString(extra)
	}

	var usr strings.Builder
	if len(req.History) > 0 && req.Mode != ModeSceneClassify {
		const maxHistoryRunes = 600
		used := 0
		var histBuf strings.Builder
		for _, h := range req.History {
			o := strings.TrimSpace(h.Original)
			t := strings.TrimSpace(h.Translation)
			if t == "" || strings.HasPrefix(t, "{") || strings.Contains(t, "\"blocks\"") {
				continue
			}
			line := ""
			if o != "" {
				line = fmt.Sprintf("- %s => %s\n", o, t)
			} else {
				line = fmt.Sprintf("- %s\n", t)
			}
			lr := len([]rune(line))
			if used+lr > maxHistoryRunes {
				break
			}
			histBuf.WriteString(line)
			used += lr
		}
		if histBuf.Len() > 0 {
			usr.WriteString("近期上下文（仅供参考人名/代词/语气，不要重复翻译）：\n")
			usr.WriteString(histBuf.String())
			usr.WriteString("\n")
		}
	}

	switch req.Mode {
	case ModeImageReplaceSoM:
		if req.RegionCount > 0 {
			usr.WriteString(fmt.Sprintf("请按图中编号（1 至 %d）逐个翻译各框内文字，仅输出 JSON 对象。", req.RegionCount))
		} else {
			usr.WriteString("请按图中编号逐个翻译各框内文字，仅输出 JSON 对象。")
		}
	case ModeImageReplace:
		usr.WriteString("请定位图中所有对话/文本区域并按 JSON 格式输出中文或目标语言替换结果。")
	case ModeImageSubtitle:
		usr.WriteString("请翻译这张截图中的文字。")
	case ModeSceneClassify:
		usr.WriteString(req.Text)
	default:
		usr.WriteString(req.Text)
	}

	return sys.String(), usr.String()
}

const (
	thinkOpenTag  = "<think>"
	thinkCloseTag = "</think>"
)

// ThinkFilter 是支持跨 SSE 分片的有状态 <think>...</think> 过滤器。
type ThinkFilter struct {
	inThink bool
	buf     strings.Builder
}

// Push 输入一个文本分片，返回确定不属于推理标签的可展示文本。
func (f *ThinkFilter) Push(chunk string) string {
	if chunk == "" {
		return ""
	}
	f.buf.WriteString(chunk)
	var out strings.Builder

	for {
		s := f.buf.String()
		if !f.inThink {
			idx := strings.Index(s, thinkOpenTag)
			if idx >= 0 {
				out.WriteString(s[:idx])
				f.inThink = true
				f.buf.Reset()
				f.buf.WriteString(s[idx+len(thinkOpenTag):])
				continue
			}
			keep := partialSuffixLen(s, thinkOpenTag)
			if keep > 0 {
				out.WriteString(s[:len(s)-keep])
				f.buf.Reset()
				f.buf.WriteString(s[len(s)-keep:])
			} else {
				out.WriteString(s)
				f.buf.Reset()
			}
			break
		}

		idx := strings.Index(s, thinkCloseTag)
		if idx >= 0 {
			f.inThink = false
			f.buf.Reset()
			f.buf.WriteString(s[idx+len(thinkCloseTag):])
			continue
		}
		keep := partialSuffixLen(s, thinkCloseTag)
		f.buf.Reset()
		if keep > 0 {
			f.buf.WriteString(s[len(s)-keep:])
		}
		break
	}

	return out.String()
}

// Flush 在流结束时释放残留的非思考缓冲内容。
func (f *ThinkFilter) Flush() string {
	if f.inThink {
		f.buf.Reset()
		return ""
	}
	rest := f.buf.String()
	f.buf.Reset()
	return rest
}

func partialSuffixLen(s, tag string) int {
	maxLen := len(tag) - 1
	if len(s) < maxLen {
		maxLen = len(s)
	}
	for l := maxLen; l > 0; l-- {
		if strings.HasSuffix(s, tag[:l]) {
			return l
		}
	}
	return 0
}

// StripThinkTags 移除完整的 <think>...</think> 推理片段。
func StripThinkTags(s string) string {
	for {
		start := strings.Index(s, thinkOpenTag)
		if start == -1 {
			break
		}
		end := strings.Index(s[start:], thinkCloseTag)
		if end == -1 {
			break
		}
		s = s[:start] + s[start+end+len(thinkCloseTag):]
	}
	return strings.TrimSpace(s)
}
