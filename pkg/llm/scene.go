package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"llmTranslator/logHelper"
	"strings"
)

// ParseSceneResult 解析 VLM 返回的场景识别 JSON（manga / game 与可选 focus_box）。
func ParseSceneResult(raw string, imgW, imgH int) (SceneResult, bool) {
	cleaned := stripCodeFence(StripThinkTags(raw))
	if cleaned == "" {
		return SceneResult{}, false
	}
	payload := extractJSONPayload(cleaned)
	if payload == "" {
		return SceneResult{}, false
	}

	var m map[string]any
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		return SceneResult{}, false
	}

	rawScene := strings.ToLower(strings.TrimSpace(extractFirstString(m, "scene", "type", "mode", "kind")))
	var scene string
	switch {
	case rawScene == "manga" || rawScene == "comic" || strings.Contains(rawScene, "manga") || strings.Contains(rawScene, "comic") || strings.Contains(rawScene, "漫画"):
		scene = "manga"
	case rawScene == "game" || rawScene == "galgame" || rawScene == "vn" || strings.Contains(rawScene, "game") || strings.Contains(rawScene, "visual novel") || strings.Contains(rawScene, "游戏"):
		scene = "game"
	default:
		return SceneResult{}, false
	}

	res := SceneResult{
		Scene:  scene,
		Reason: strings.TrimSpace(extractFirstString(m, "reason", "note")),
	}

	if boxVals, ok := extractFocusBox(m); ok {
		if box, valid := normalizeBox(boxVals, imgW, imgH); valid {
			bw := box[2] - box[0]
			bh := box[3] - box[1]
			// 忽略过小噪声框或几乎覆盖整屏（>=96%）的无效权重框；保留去掉 5%~10% 浏览器标签栏后的漫画区域。
			if bw >= 120 && bh >= 60 && float64(bw*bh) < float64(1000*1000)*0.96 {
				res.HasFocus = true
				res.FocusBox = box
			}
		}
	}
	return res, true
}

func extractFocusBox(m map[string]any) ([4]float64, bool) {
	for _, key := range []string{"focus_box", "focus_rect", "roi", "weight_box", "box"} {
		v, ok := m[key]
		if !ok || v == nil {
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

// ClassifyScene 发送一张低分辨率截图与进程名/标题给 VLM，判定是漫画还是游戏并提取重点权重区域（游戏对话框区或排除浏览器标签栏的漫画正文区）。
func ClassifyScene(ctx context.Context, imgData []byte, mime string, imgW, imgH int, processName, windowTitle string) (SceneResult, error) {
	if len(imgData) == 0 {
		return SceneResult{}, fmt.Errorf("场景识别截图为空")
	}
	client, err := activeClient()
	if err != nil {
		return SceneResult{}, err
	}
	req := baseRequest(ModeSceneClassify)
	req.ImageData = imgData
	req.ImageMIME = mime
	req.Temperature = 0
	if req.MaxTokens > 512 || req.MaxTokens <= 0 {
		req.MaxTokens = 512
	}
	if req.ThinkingMode != ThinkingDefault && req.ThinkingMode != "" {
		req.ThinkingMode = ThinkingOff
	}
	req.Stream = false

	var meta strings.Builder
	meta.WriteString("请判断该窗口是漫画（manga）还是游戏（game），并提取正文重点权重框 focus_box（漫画排除浏览器标签/地址栏/侧边栏，游戏锁定主对话/字幕区）。\n")
	if p := strings.TrimSpace(processName); p != "" {
		meta.WriteString("进程名: " + p + "\n")
	}
	if t := strings.TrimSpace(windowTitle); t != "" {
		meta.WriteString("窗口标题: " + t + "\n")
	}
	req.Text = meta.String()

	cctx, cancel := ensureContextTimeout(ctx)
	defer cancel()

	raw, err := client.Chat(cctx, req)
	if err != nil {
		logHelper.Warn("场景自动识别请求失败: %v", err)
		return SceneResult{}, err
	}
	res, ok := ParseSceneResult(raw, imgW, imgH)
	if !ok {
		return SceneResult{}, fmt.Errorf("无法解析场景识别结果: %s", strings.TrimSpace(raw))
	}
	return res, nil
}
