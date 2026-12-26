package ui

import (
	"context"
	"fmt"
	"llmTranslator/configs"
	"llmTranslator/logHelper"
	"llmTranslator/pkg/llm"
	"llmTranslator/utils"
	"time"

	"fyne.io/fyne/v2"
)

func (mw *MainWindow) nextSceneDetectSeq() uint64 {
	mw.captureMu.Lock()
	mw.sceneDetectSeq++
	seq := mw.sceneDetectSeq
	mw.captureMu.Unlock()
	return seq
}

func (mw *MainWindow) isCurrentSceneDetectSeq(seq uint64) bool {
	mw.captureMu.Lock()
	defer mw.captureMu.Unlock()
	return mw.sceneDetectSeq == seq
}

func (mw *MainWindow) triggerSceneDetectForBound(win utils.WindowInfo, force bool) {
	if !force && configs.GetSceneState().ConfiguredMode != configs.SceneModeAuto {
		return
	}
	seq := mw.nextSceneDetectSeq()
	mw.sceneDetectActive.Store(true)
	mw.notifyStateChanged()

	go func() {
		defer logHelper.RecoverPanic("scene-detect")
		defer func() {
			if mw.isCurrentSceneDetectSeq(seq) {
				mw.sceneDetectActive.Store(false)
				mw.notifyStateChanged()
			}
		}()

		hwnd, cb, targetRect, isWindow, err := mw.resolveFixedTarget(false)
		if err != nil {
			if win.Handle != 0 {
				hwnd = win.Handle
				cb = win.HitRect()
				targetRect = cb
				isWindow = true
			} else {
				logHelper.Warn("场景自动识别跳过（无有效捕捉源）: %v", err)
				return
			}
		}
		if !mw.isCurrentSceneDetectSeq(seq) {
			return
		}
		if isWindow && win.Handle != 0 && mw.boundHWND.Load() != win.Handle {
			return
		}

		img, err := mw.captureFixedImage(hwnd, cb, targetRect, isWindow, false)
		if err != nil || img == nil {
			logHelper.Warn("场景自动识别截图失败: %v", err)
			return
		}
		if !mw.isCurrentSceneDetectSeq(seq) {
			return
		}

		// 低分辨率缩略图即可准确判断漫画/游戏与重点权重区，大幅降低首次绑定 Token 开销。
		imgBytes, mime, w, h, err := utils.PrepareImageForLLM(img, 768)
		if err != nil {
			logHelper.Warn("场景自动识别编码失败: %v", err)
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		procName := win.Process
		winTitle := win.Title
		if procName == "" {
			procName = configs.Setting.Capture.WindowProcess
		}
		if winTitle == "" {
			winTitle = configs.Setting.Capture.WindowTitle
		}

		res, err := llm.ClassifyScene(ctx, imgBytes, mime, w, h, procName, winTitle)
		if err != nil {
			logHelper.Warn("场景自动识别失败（回退默认判稳）: %v", err)
			return
		}
		if !mw.isCurrentSceneDetectSeq(seq) {
			return
		}
		if isWindow && win.Handle != 0 && mw.boundHWND.Load() != win.Handle {
			return
		}

		var rx, ry, rw, rh float64
		if res.HasFocus {
			rx = float64(res.FocusBox[0]) / 1000.0
			ry = float64(res.FocusBox[1]) / 1000.0
			rw = float64(res.FocusBox[2]-res.FocusBox[0]) / 1000.0
			rh = float64(res.FocusBox[3]-res.FocusBox[1]) / 1000.0
		}
		configs.SetDetectedScene(res.Scene, res.HasFocus, rx, ry, rw, rh)
		if res.Scene == configs.SceneModeGame {
			mw.getGameLayouts().SeedInitial(res.HasFocus, rx, ry, rw, rh)
		} else {
			mw.getGameLayouts().Reset()
		}
		configs.WriteSettingToFile()

		msg := formatSceneDetectedMessage(res)
		logHelper.WriteInfo("场景识别完成: proc=%q title=%q -> %s reason=%q", procName, winTitle, msg, res.Reason)
		fyne.Do(func() {
			if mw.App != nil {
				mw.App.SendNotification(fyne.NewNotification("场景已识别", msg))
			}
		})
	}()
}

// RedetectBoundScene 手动重新对当前绑定的窗口或固定区域执行一次场景与重点权重区识别。
func (mw *MainWindow) RedetectBoundScene() {
	c := configs.Setting.Capture
	win := utils.WindowInfo{
		Handle:  mw.boundHWND.Load(),
		Title:   c.WindowTitle,
		Class:   c.WindowClass,
		Process: c.WindowProcess,
	}
	mw.triggerSceneDetectForBound(win, true)
}

func formatSceneDetectedMessage(res llm.SceneResult) string {
	if res.Scene == configs.SceneModeGame {
		if res.HasFocus {
			return fmt.Sprintf("游戏模式（已启用重点权重区 %d%%..%d%%, %d%%..%d%%）",
				res.FocusBox[0]/10, res.FocusBox[2]/10, res.FocusBox[1]/10, res.FocusBox[3]/10)
		}
		return "游戏模式（已放宽背景粒子抖动容差）"
	}
	if res.HasFocus {
		return fmt.Sprintf("漫画模式（已排除界面边缘，正文权重区 %d%%..%d%%, %d%%..%d%%）",
			res.FocusBox[0]/10, res.FocusBox[2]/10, res.FocusBox[1]/10, res.FocusBox[3]/10)
	}
	return "漫画模式（严格整页翻页停稳检测）"
}

func sceneModeSummary(state configs.SceneState, detecting bool) string {
	return sceneModeSummaryWithLayout(state, detecting, gameLayoutState{})
}

func sceneModeSummaryWithLayout(state configs.SceneState, detecting bool, layout gameLayoutState) string {
	if detecting {
		return "识别中..."
	}
	describe := func(scene string) string {
		switch scene {
		case configs.SceneModeGame:
			if layout.Probing {
				return "游戏（全屏自适应中）"
			}
			effHasFocus := state.HasFocusRect
			rx, ry, rw, rh := state.FocusRelX, state.FocusRelY, state.FocusRelW, state.FocusRelH
			if layout.Active && layout.ActiveRect.valid() {
				effHasFocus = true
				rx, ry, rw, rh = layout.ActiveRect.X, layout.ActiveRect.Y, layout.ActiveRect.W, layout.ActiveRect.H
			}
			if effHasFocus {
				x1 := int(rx * 100)
				y1 := int(ry * 100)
				x2 := int((rx + rw) * 100)
				y2 := int((ry + rh) * 100)
				if layout.Source == "learned" {
					if layout.SlotCount > 1 {
						return fmt.Sprintf("游戏（权重区 %d%%..%d%%, %d%%..%d%% · 自适应 %d 套布局）", x1, x2, y1, y2, layout.SlotCount)
					}
					return fmt.Sprintf("游戏（权重区 %d%%..%d%%, %d%%..%d%% · 自适应）", x1, x2, y1, y2)
				}
				return fmt.Sprintf("游戏（权重区 %d%%..%d%%, %d%%..%d%%）", x1, x2, y1, y2)
			}
			return "游戏（抗背景粒子干扰）"
		case configs.SceneModeManga:
			if state.HasFocusRect {
				x1 := int(state.FocusRelX * 100)
				y1 := int(state.FocusRelY * 100)
				x2 := int((state.FocusRelX + state.FocusRelW) * 100)
				y2 := int((state.FocusRelY + state.FocusRelH) * 100)
				return fmt.Sprintf("漫画（权重区 %d%%..%d%%, %d%%..%d%%）", x1, x2, y1, y2)
			}
			return "漫画（严格整页停稳）"
		default:
			return "未识别（默认均衡）"
		}
	}
	switch state.ConfiguredMode {
	case configs.SceneModeGame:
		return "手动 · " + describe(configs.SceneModeGame)
	case configs.SceneModeManga:
		return "手动 · " + describe(configs.SceneModeManga)
	default:
		return "自动 · " + describe(state.DetectedScene)
	}
}
