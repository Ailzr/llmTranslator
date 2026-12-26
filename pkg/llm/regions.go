package llm

import (
	"encoding/json"
	"math"
	"strings"
)

// ParseRegionBlocks 解析 VLM 返回的带坐标译文 JSON。
// 返回 structured=true 表示成功识别为结构化 JSON（即使 blocks 为空表示无文字），
// structured=false 表示模型返回了普通文本，调用方可平滑回退为字幕卡片展示。
func ParseRegionBlocks(raw string, imgW, imgH int) (blocks []RegionBlock, structured bool) {
	cleaned := StripThinkTags(raw)
	cleaned = stripCodeFence(cleaned)
	if cleaned == "" {
		return nil, false
	}

	candidate := extractJSONPayload(cleaned)
	if candidate == "" {
		return nil, false
	}

	rawItems, ok := decodeRawItems(candidate)
	if !ok {
		return nil, false
	}

	out := make([]RegionBlock, 0, len(rawItems))
	for _, item := range rawItems {
		if blk, ok := decodeRegionBlockMap(item, imgW, imgH); ok {
			out = append(out, blk)
		}
	}
	return out, true
}

func decodeRegionBlockMap(item map[string]any, imgW, imgH int) (RegionBlock, bool) {
	boxVals, hasBox := extractBox(item)
	text := strings.TrimSpace(extractFirstString(item, "text", "translation", "translated", "zh", "content"))
	if !hasBox || text == "" {
		return RegionBlock{}, false
	}
	box, valid := normalizeBox(boxVals, imgW, imgH)
	if !valid {
		return RegionBlock{}, false
	}
	orig := strings.TrimSpace(extractFirstString(item, "original", "source", "raw"))
	return RegionBlock{
		Box:      box,
		Text:     text,
		Original: orig,
	}, true
}

type streamingObjectScanner struct {
	buf      string
	scanPos  int
	topDepth int
	inArray  bool
	objStart int
	objDepth int
	inString bool
	escaped  bool
}

func newStreamingObjectScanner() streamingObjectScanner {
	return streamingObjectScanner{objStart: -1}
}

func (s *streamingObjectScanner) pushObjects(chunk string) []map[string]any {
	if chunk == "" {
		return nil
	}
	s.buf += chunk
	var objs []map[string]any

	for i := s.scanPos; i < len(s.buf); i++ {
		b := s.buf[i]
		if s.inString {
			if s.escaped {
				s.escaped = false
			} else if b == '\\' {
				s.escaped = true
			} else if b == '"' {
				s.inString = false
			}
			continue
		}
		if b == '"' {
			s.inString = true
			continue
		}
		if !s.inArray {
			switch b {
			case '{':
				s.topDepth++
			case '}':
				if s.topDepth > 0 {
					s.topDepth--
				}
			case '[':
				if s.topDepth <= 1 {
					s.inArray = true
					s.objStart = -1
					s.objDepth = 0
				}
			}
			continue
		}

		if s.objDepth == 0 {
			switch b {
			case '{':
				s.objStart = i
				s.objDepth = 1
			case ']':
				s.inArray = false
			}
			continue
		}

		switch b {
		case '{':
			s.objDepth++
		case '}':
			s.objDepth--
			if s.objDepth == 0 && s.objStart >= 0 {
				var item map[string]any
				if err := json.Unmarshal([]byte(s.buf[s.objStart:i+1]), &item); err == nil {
					objs = append(objs, item)
				}
				s.objStart = -1
			}
		}
	}
	s.scanPos = len(s.buf)
	return objs
}

// StreamingBlockParser 在单次 SSE 流式响应中增量提取已闭合的 RegionBlock JSON 对象，
// 既保留整图单次请求的效率与全局上下文，又实现漫画气泡逐个实时上屏。
type StreamingBlockParser struct {
	imgW, imgH int
	scanner    streamingObjectScanner
}

// NewStreamingBlockParser 创建一个用于增量解析区域块的流式解析器。
func NewStreamingBlockParser(imgW, imgH int) *StreamingBlockParser {
	return &StreamingBlockParser{
		imgW:    imgW,
		imgH:    imgH,
		scanner: newStreamingObjectScanner(),
	}
}

// Push 输入一个已经过滤过 <think> 的 SSE 文本分片，返回本分片中刚闭合的合法译文块。
func (p *StreamingBlockParser) Push(chunk string) []RegionBlock {
	var emitted []RegionBlock
	for _, item := range p.scanner.pushObjects(chunk) {
		if blk, ok := decodeRegionBlockMap(item, p.imgW, p.imgH); ok {
			emitted = append(emitted, blk)
		}
	}
	return emitted
}

func decodeIDBlockMap(item map[string]any) (IDBlock, bool) {
	var id int
	foundID := false
	for _, k := range []string{"id", "index", "num"} {
		if v, exists := item[k]; exists {
			if f, ok := toFloat(v); ok && f >= 1 {
				id = int(math.Round(f))
				foundID = true
				break
			}
		}
	}
	if !foundID {
		return IDBlock{}, false
	}
	text := strings.TrimSpace(extractFirstString(item, "text", "translation", "translated", "zh", "content"))
	if text == "" {
		return IDBlock{}, false
	}
	orig := strings.TrimSpace(extractFirstString(item, "original", "source", "raw"))
	return IDBlock{ID: id, Text: text, Original: orig}, true
}

// ParseIDBlocks 解析 Set-of-Mark 模式返回的 {"blocks":[{"id":1,"text":"..."}]} JSON。
func ParseIDBlocks(raw string) ([]IDBlock, bool) {
	cleaned := StripThinkTags(raw)
	cleaned = stripCodeFence(cleaned)
	if cleaned == "" {
		return nil, false
	}
	candidate := extractJSONPayload(cleaned)
	if candidate == "" {
		return nil, false
	}
	rawItems, ok := decodeRawItems(candidate)
	if !ok {
		return nil, false
	}
	out := make([]IDBlock, 0, len(rawItems))
	for _, item := range rawItems {
		if blk, ok := decodeIDBlockMap(item); ok {
			out = append(out, blk)
		}
	}
	return out, true
}

// StreamingIDBlockParser 在单次 SSE 流中增量提取 Set-of-Mark 的 {"id":N,"text":"..."} 对象。
type StreamingIDBlockParser struct {
	scanner streamingObjectScanner
}

func NewStreamingIDBlockParser() *StreamingIDBlockParser {
	return &StreamingIDBlockParser{scanner: newStreamingObjectScanner()}
}

func (p *StreamingIDBlockParser) Push(chunk string) []IDBlock {
	var emitted []IDBlock
	for _, item := range p.scanner.pushObjects(chunk) {
		if blk, ok := decodeIDBlockMap(item); ok {
			emitted = append(emitted, blk)
		}
	}
	return emitted
}

func stripCodeFence(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if nl := strings.IndexByte(s, '\n'); nl >= 0 {
		s = s[nl+1:]
	}
	if end := strings.LastIndex(s, "```"); end >= 0 {
		s = s[:end]
	}
	return strings.TrimSpace(s)
}

func extractJSONPayload(s string) string {
	objStart := strings.IndexByte(s, '{')
	arrStart := strings.IndexByte(s, '[')

	if objStart >= 0 && (arrStart == -1 || objStart < arrStart) {
		if objEnd := strings.LastIndexByte(s, '}'); objEnd > objStart {
			return s[objStart : objEnd+1]
		}
	}
	if arrStart >= 0 {
		if arrEnd := strings.LastIndexByte(s, ']'); arrEnd > arrStart {
			return s[arrStart : arrEnd+1]
		}
	}
	return ""
}

func decodeRawItems(payload string) ([]map[string]any, bool) {
	trimmed := strings.TrimSpace(payload)
	if strings.HasPrefix(trimmed, "[") {
		var arr []map[string]any
		if err := json.Unmarshal([]byte(trimmed), &arr); err == nil {
			return arr, true
		}
		return nil, false
	}

	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil, false
	}
	for _, key := range []string{"blocks", "regions", "items"} {
		v, exists := obj[key]
		if !exists {
			continue
		}
		rawSlice, ok := v.([]any)
		if !ok {
			continue
		}
		items := make([]map[string]any, 0, len(rawSlice))
		for _, elem := range rawSlice {
			if m, ok := elem.(map[string]any); ok {
				items = append(items, m)
			}
		}
		return items, true
	}
	return nil, false
}

func extractBox(item map[string]any) ([4]float64, bool) {
	for _, key := range []string{"box", "bbox", "bbox_2d", "rect"} {
		v, exists := item[key]
		if !exists {
			continue
		}
		arr, ok := v.([]any)
		if !ok || len(arr) != 4 {
			continue
		}
		var out [4]float64
		valid := true
		for i := 0; i < 4; i++ {
			num, ok := toFloat(arr[i])
			if !ok {
				valid = false
				break
			}
			out[i] = num
		}
		if valid {
			return out, true
		}
	}
	return [4]float64{}, false
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func extractFirstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}

func normalizeBox(raw [4]float64, imgW, imgH int) ([4]int, bool) {
	minVal, maxVal := raw[0], raw[0]
	for i := 1; i < 4; i++ {
		if raw[i] < minVal {
			minVal = raw[i]
		}
		if raw[i] > maxVal {
			maxVal = raw[i]
		}
	}

	vals := raw
	if minVal >= 0 && maxVal <= 1.0 {
		for i := 0; i < 4; i++ {
			vals[i] *= 1000.0
		}
	} else if maxVal > 1000.0 && imgW > 0 && imgH > 0 {
		vals[0] = vals[0] * 1000.0 / float64(imgW)
		vals[1] = vals[1] * 1000.0 / float64(imgH)
		vals[2] = vals[2] * 1000.0 / float64(imgW)
		vals[3] = vals[3] * 1000.0 / float64(imgH)
	}

	x1 := clampInt(int(math.Round(vals[0])), 0, 1000)
	y1 := clampInt(int(math.Round(vals[1])), 0, 1000)
	x2 := clampInt(int(math.Round(vals[2])), 0, 1000)
	y2 := clampInt(int(math.Round(vals[3])), 0, 1000)

	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	if x2-x1 < 5 || y2-y1 < 5 {
		return [4]int{}, false
	}
	return [4]int{x1, y1, x2, y2}, true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
