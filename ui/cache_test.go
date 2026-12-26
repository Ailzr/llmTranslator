package ui

import (
	"llmTranslator/configs"
	"llmTranslator/pkg/llm"
	"llmTranslator/utils"
	"testing"
)

func makeTestSig(fill uint8) [utils.FrameSigEdge * utils.FrameSigEdge]uint8 {
	var sig [utils.FrameSigEdge * utils.FrameSigEdge]uint8
	for i := range sig {
		sig[i] = fill
	}
	return sig
}

func TestFrameTranslationCacheHitMissAndLRU(t *testing.T) {
	c := newFrameTranslationCache(2)
	key := frameCacheKey{
		DisplayMode: configs.DisplayModeOverlayReplace,
		SourceLang:  "ja",
		TargetLang:  "zh-CN",
		ProfileID:   "strata-local",
		Model:       "qwen4",
		UseDetector: true,
	}

	// 1. Exact manga page back-flip hits cache.
	sigA := makeTestSig(200)
	blocksA := []llm.RegionBlock{{Box: [4]int{100, 100, 400, 400}, Text: "第一页"}}
	c.Put(key, sigA, 1920, 1080, frameCacheEntry{Blocks: blocksA})
	hit, ok := c.Lookup(key, sigA, 1920, 1080)
	if !ok || len(hit.Blocks) != 1 || hit.Blocks[0].Text != "第一页" {
		t.Fatalf("expected exact hit for page A, got ok=%v hit=%+v", ok, hit)
	}

	// 2. Game menu with tiny corner clock change OUTSIDE translated text boxes still hits cache.
	sigClock := sigA
	sigClock[0*utils.FrameSigEdge+62] = 50
	sigClock[0*utils.FrameSigEdge+63] = 40
	sigClock[1*utils.FrameSigEdge+62] = 60
	if _, ok := c.Lookup(key, sigClock, 1920, 1080); !ok {
		t.Fatalf("expected corner clock tick outside text boxes to still hit cache")
	}

	// 3. Galgame dialogue change INSIDE a cached text box must MISS even if global MAD is tiny.
	sigDialogue := sigA
	sigDialogue[12*utils.FrameSigEdge+12] = 20 // inside box [100..400, 100..400] -> cells [6..25, 6..25]
	if _, ok := c.Lookup(key, sigDialogue, 1920, 1080); ok {
		t.Fatalf("expected text change inside cached box to MISS cache")
	}

	// 4. Key mismatch (model/lang/detector) or aspect mismatch must MISS.
	otherKey := key
	otherKey.Model = "qwen3-vl-plus"
	if _, ok := c.Lookup(otherKey, sigA, 1920, 1080); ok {
		t.Fatalf("expected different model key to MISS")
	}
	if _, ok := c.Lookup(key, sigA, 1000, 1000); ok {
		t.Fatalf("expected different aspect ratio to MISS")
	}

	// 5. Subtitle mode uses strict matching (rejects even a single strong cell change).
	subKey := key
	subKey.DisplayMode = configs.DisplayModeOverlaySubtitle
	sigSub := makeTestSig(120)
	c.Put(subKey, sigSub, 1920, 1080, frameCacheEntry{IsSubtitle: true, Subtitle: "你好"})
	if _, ok := c.Lookup(subKey, sigSub, 1920, 1080); !ok {
		t.Fatalf("expected exact subtitle hit")
	}
	sigSubChanged := sigSub
	sigSubChanged[50*utils.FrameSigEdge+30] = 20
	if _, ok := c.Lookup(subKey, sigSubChanged, 1920, 1080); ok {
		t.Fatalf("expected subtitle change to MISS under strict mode")
	}

	// 6. LRU eviction: maxEntries=2, currently holds [A, sub]. Adding C evicts A (oldest).
	sigC := makeTestSig(30)
	c.Put(key, sigC, 1920, 1080, frameCacheEntry{IsEmpty: true})
	if c.Len() != 2 {
		t.Fatalf("expected cache len=2, got %d", c.Len())
	}
	if _, ok := c.Lookup(key, sigA, 1920, 1080); ok {
		t.Fatalf("expected oldest entry A to be evicted")
	}
	if _, ok := c.Lookup(subKey, sigSub, 1920, 1080); !ok {
		t.Fatalf("expected newer entry sub to stay cached")
	}
	c.Clear()
	if c.Len() != 0 {
		t.Fatalf("expected empty cache after Clear")
	}
}
