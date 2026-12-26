package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"llmTranslator/configs"
	"llmTranslator/pkg/llm"
	"llmTranslator/utils"
	"math"
	"strings"
	"sync"
)

const (
	defaultFrameCacheMaxEntries = 64
	strongCellDeltaThresh       = 20
)

type frameCacheKey struct {
	DisplayMode string
	SourceLang  string
	TargetLang  string
	ProfileID   string
	Model       string
	PromptHash  string
	UseDetector bool
}

func currentFrameCacheKey() frameCacheKey {
	profile, _ := configs.ActiveProfile()
	sum := sha256.Sum256([]byte(strings.TrimSpace(configs.Setting.LLM.SystemPrompt)))
	return frameCacheKey{
		DisplayMode: configs.Setting.AppSetting.DisplayMode,
		SourceLang:  configs.Setting.AppSetting.SourceLang,
		TargetLang:  configs.Setting.AppSetting.TargetLang,
		ProfileID:   profile.ID,
		Model:       profile.Model,
		PromptHash:  hex.EncodeToString(sum[:8]),
		UseDetector: configs.Setting.AppSetting.UseBubbleDetector,
	}
}

type frameCacheEntry struct {
	Key        frameCacheKey
	Sig        [utils.FrameSigEdge * utils.FrameSigEdge]uint8
	Width      int
	Height     int
	IsSubtitle bool
	IsEmpty    bool
	Blocks     []llm.RegionBlock
	Subtitle   string
	Original   string
}

type frameTranslationCache struct {
	mu         sync.Mutex
	maxEntries int
	entries    []frameCacheEntry // LRU -> MRU
}

func newFrameTranslationCache(maxEntries int) *frameTranslationCache {
	if maxEntries <= 0 {
		maxEntries = defaultFrameCacheMaxEntries
	}
	return &frameTranslationCache{
		maxEntries: maxEntries,
		entries:    make([]frameCacheEntry, 0, min(maxEntries, 16)),
	}
}

func (c *frameTranslationCache) Lookup(key frameCacheKey, sig [utils.FrameSigEdge * utils.FrameSigEdge]uint8, w, h int) (frameCacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for i := len(c.entries) - 1; i >= 0; i-- {
		e := c.entries[i]
		if e.Key != key {
			continue
		}
		if !aspectRatioClose(w, h, e.Width, e.Height, 0.05) {
			continue
		}
		strictAll := e.IsSubtitle || e.IsEmpty || len(e.Blocks) == 0
		if !matchFrameSignature(sig, e.Sig, e.Blocks, strictAll) {
			continue
		}
		// Move hit entry to MRU tail.
		hit := cloneCacheEntry(e)
		if i < len(c.entries)-1 {
			copy(c.entries[i:], c.entries[i+1:])
			c.entries[len(c.entries)-1] = e
		}
		return hit, true
	}
	return frameCacheEntry{}, false
}

func (c *frameTranslationCache) Put(key frameCacheKey, sig [utils.FrameSigEdge * utils.FrameSigEdge]uint8, w, h int, entry frameCacheEntry) {
	entry.Key = key
	entry.Sig = sig
	entry.Width = w
	entry.Height = h
	stored := cloneCacheEntry(entry)

	c.mu.Lock()
	defer c.mu.Unlock()

	strictAll := stored.IsSubtitle || stored.IsEmpty || len(stored.Blocks) == 0
	for i := len(c.entries) - 1; i >= 0; i-- {
		e := c.entries[i]
		if e.Key == key && aspectRatioClose(w, h, e.Width, e.Height, 0.05) &&
			matchFrameSignature(sig, e.Sig, e.Blocks, strictAll) {
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			break
		}
	}
	c.entries = append(c.entries, stored)
	if len(c.entries) > c.maxEntries {
		drop := len(c.entries) - c.maxEntries
		copy(c.entries, c.entries[drop:])
		c.entries = c.entries[:c.maxEntries]
	}
}

func (c *frameTranslationCache) Clear() {
	c.mu.Lock()
	c.entries = c.entries[:0]
	c.mu.Unlock()
}

func (c *frameTranslationCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

func cloneCacheEntry(e frameCacheEntry) frameCacheEntry {
	out := e
	if len(e.Blocks) > 0 {
		out.Blocks = make([]llm.RegionBlock, len(e.Blocks))
		copy(out.Blocks, e.Blocks)
	}
	return out
}

func aspectRatioClose(w1, h1, w2, h2 int, maxRelDiff float64) bool {
	if w1 <= 0 || h1 <= 0 || w2 <= 0 || h2 <= 0 {
		return false
	}
	r1 := float64(w1) / float64(h1)
	r2 := float64(w2) / float64(h2)
	diff := math.Abs(r1-r2) / math.Max(r1, r2)
	return diff <= maxRelDiff
}

func matchFrameSignature(cand, cached [utils.FrameSigEdge * utils.FrameSigEdge]uint8, blocks []llm.RegionBlock, strictAll bool) bool {
	diff := utils.ComputeFrameDiff(cand, cached)
	strongChanged := 0
	for i := range cand {
		d := int(cand[i]) - int(cached[i])
		if d < 0 {
			d = -d
		}
		if d > strongCellDeltaThresh {
			strongChanged++
		}
	}

	if strictAll {
		// 字幕/纯空页模式：严格匹配，防止 Galgame 仅换几个短字（如“はい”→“いいえ”）误命中缓存。
		return diff.MAD < 0.4 && diff.ChangedRatio < 0.0015 && strongChanged == 0
	}

	// 原位替换模式（漫画回翻、二游主菜单往返）：允许画面微弱压缩噪点或角落时钟微动，
	// 但严格校验每个已翻译文本框区域内部零突变，杜绝同一背景换台词时误复用旧译文。
	if diff.MAD >= 1.2 || diff.ChangedRatio >= 0.006 || strongChanged > 16 {
		return false
	}
	for _, blk := range blocks {
		x1 := max(0, min(utils.FrameSigEdge-1, (blk.Box[0]*utils.FrameSigEdge)/1000))
		y1 := max(0, min(utils.FrameSigEdge-1, (blk.Box[1]*utils.FrameSigEdge)/1000))
		x2 := max(x1, min(utils.FrameSigEdge-1, (blk.Box[2]*utils.FrameSigEdge)/1000))
		y2 := max(y1, min(utils.FrameSigEdge-1, (blk.Box[3]*utils.FrameSigEdge)/1000))

		sum := 0
		count := 0
		for gy := y1; gy <= y2; gy++ {
			row := gy * utils.FrameSigEdge
			for gx := x1; gx <= x2; gx++ {
				d := int(cand[row+gx]) - int(cached[row+gx])
				if d < 0 {
					d = -d
				}
				if d > strongCellDeltaThresh {
					return false
				}
				sum += d
				count++
			}
		}
		if count > 0 && float64(sum)/float64(count) >= 1.5 {
			return false
		}
	}
	return true
}
