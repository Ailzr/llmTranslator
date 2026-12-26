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
		boxVals, hasBox := extractBox(item)
		text := extractFirstString(item, "text", "translation", "translated", "zh", "content")
		text = strings.TrimSpace(text)
		if !hasBox || text == "" {
			continue
		}
		box, valid := normalizeBox(boxVals, imgW, imgH)
		if !valid {
			continue
		}
		orig := strings.TrimSpace(extractFirstString(item, "original", "source", "raw"))
		out = append(out, RegionBlock{
			Box:      box,
			Text:     text,
			Original: orig,
		})
	}
	return out, true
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
