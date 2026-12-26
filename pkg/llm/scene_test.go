package llm

import "testing"

func TestParseSceneResult(t *testing.T) {
	gameRaw := "<think>looks like visual novel</think>\n```json\n{\"scene\":\"game\",\"focus_box\":[60,640,940,920],\"reason\":\"galgame bottom text\"}\n```"
	res, ok := ParseSceneResult(gameRaw, 1920, 1080)
	if !ok || res.Scene != "game" || !res.HasFocus || res.FocusBox != [4]int{60, 640, 940, 920} {
		t.Fatalf("unexpected game scene result: ok=%v res=%+v", ok, res)
	}

	mangaRaw := `{"scene":"manga","focus_box":[100,90,900,990],"reason":"chrome comic reader"}`
	mres, ok := ParseSceneResult(mangaRaw, 1200, 1600)
	if !ok || mres.Scene != "manga" || !mres.HasFocus || mres.FocusBox != [4]int{100, 90, 900, 990} {
		t.Fatalf("expected manga scene with focus box excluding browser chrome, got ok=%v res=%+v", ok, mres)
	}

	// Almost full-screen box (>=96%) should be discarded as non-informative.
	fullBoxRaw := `{"scene":"game","focus_box":[0,0,1000,980]}`
	fres, ok := ParseSceneResult(fullBoxRaw, 1280, 720)
	if !ok || fres.Scene != "game" || fres.HasFocus {
		t.Fatalf("expected full-screen focus box to be dropped, got ok=%v res=%+v", ok, fres)
	}

	if _, ok := ParseSceneResult(`{"scene":"unknown"}`, 100, 100); ok {
		t.Fatalf("expected unknown scene to fail parsing")
	}

	sys, usr := BuildMessages(Request{Mode: ModeSceneClassify, Text: "进程名: game.exe", SystemPrompt: "custom ignore"})
	if sys == "" || usr != "进程名: game.exe" {
		t.Fatalf("unexpected scene classify prompt: sysLen=%d usr=%q", len(sys), usr)
	}
}
