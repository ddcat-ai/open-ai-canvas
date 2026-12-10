package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func viralTestRun(id, shot string, version int, status, tail string, selected bool) model.VideoReplicationShotRun {
	params, _ := json.Marshal(videoReplicationRunParameters{TailRun: tail})
	run := model.VideoReplicationShotRun{ID: id, ShotID: shot, Kind: "video", Version: version, Status: status, Selected: selected, ParametersJSON: string(params)}
	if status == model.VideoReplicationRunSucceeded {
		run.OutputResourceID = "video-" + id
	}
	if status == model.VideoReplicationRunFailed {
		run.Error = "上游失败"
	}
	return run
}

func TestViralChainNextWalksSegmentsInOrder(t *testing.T) {
	storyboard := VideoReplicationStoryboard{Shots: []VideoReplicationShot{{ID: "seg-1"}, {ID: "seg-2"}, {ID: "seg-3"}}}
	ok, failed := model.VideoReplicationRunSucceeded, model.VideoReplicationRunFailed
	cases := []struct {
		name    string
		runs    []model.VideoReplicationShotRun
		index   int
		prev    string
		tried   bool
		failure bool
		done    bool
	}{
		{name: "nothing yet", index: 0},
		{name: "first done", runs: []model.VideoReplicationShotRun{viralTestRun("a1", "seg-1", 1, ok, "", true)}, index: 1, prev: "a1"},
		{name: "second failed", runs: []model.VideoReplicationShotRun{viralTestRun("a1", "seg-1", 1, ok, "", true), viralTestRun("b1", "seg-2", 1, failed, "a1", false)}, index: 1, prev: "a1", tried: true, failure: true},
		{name: "second running", runs: []model.VideoReplicationShotRun{viralTestRun("a1", "seg-1", 1, ok, "", true), viralTestRun("b1", "seg-2", 1, model.VideoReplicationRunRunning, "a1", false)}, index: 1, prev: "a1", tried: true},
		{name: "complete", runs: []model.VideoReplicationShotRun{viralTestRun("a1", "seg-1", 1, ok, "", true), viralTestRun("b1", "seg-2", 1, ok, "a1", true), viralTestRun("c1", "seg-3", 1, ok, "b1", true)}, done: true},
		// 整体重新生成：第 1 段新版本成功后，第 2 段旧版本衔接的是旧的第 1 段，要按新尾帧重做。
		{name: "restart continues", runs: []model.VideoReplicationShotRun{viralTestRun("a1", "seg-1", 1, ok, "", false), viralTestRun("a2", "seg-1", 2, ok, "", false), viralTestRun("b1", "seg-2", 1, ok, "a1", false), viralTestRun("c1", "seg-3", 1, ok, "b1", false)}, index: 1, prev: "a2"},
		// 整体重新生成第 1 段失败：不能被旧的成功版本掩盖。
		{name: "restart failed", runs: []model.VideoReplicationShotRun{viralTestRun("a1", "seg-1", 1, ok, "", false), viralTestRun("a2", "seg-1", 2, failed, "", false), viralTestRun("b1", "seg-2", 1, ok, "a1", false), viralTestRun("c1", "seg-3", 1, ok, "b1", false)}, index: 0, tried: true, failure: true},
	}
	for _, tc := range cases {
		step := viralChainNext(storyboard, tc.runs)
		prev := ""
		if step.prev != nil {
			prev = step.prev.ID
		}
		if step.complete != tc.done || (!tc.done && (step.index != tc.index || prev != tc.prev || step.tried != tc.tried || (step.failure != "") != tc.failure)) {
			t.Fatalf("%s: step=%+v prev=%s", tc.name, step, prev)
		}
	}
}

func TestViralVideoSecondsFollowsModelProfile(t *testing.T) {
	seedance25 := &VideoCapabilityConfig{Duration: VideoDurationConfig{Selection: "range", Min: 4, Max: 30, Step: 1}}
	if got := viralVideoSeconds(seedance25); len(got) != 27 || got[0] != 4 || got[26] != 30 || viralSecondsLabel(got) != "4–30" {
		t.Fatalf("range = %v %s", got, viralSecondsLabel(got))
	}
	fixed := &VideoCapabilityConfig{Duration: VideoDurationConfig{Selection: "enum", Values: []int{30}}}
	if got := viralVideoSeconds(fixed); len(got) != 1 || got[0] != 30 || viralSecondsLabel(got) != "30" {
		t.Fatalf("enum = %v", got)
	}
	if viralVideoSeconds(nil) != nil {
		t.Fatal("unknown profile must not restrict")
	}
	// 完整提示词把衔接说明和反提示词都算进去，提交前按模型上限校验。
	params := VideoReplicationParameters{Model: "doubao-seedance-2-0"}
	plain, chained := viralFinalPrompt("画面", false, 3, params), viralFinalPrompt("画面", true, 3, params)
	if !strings.Contains(chained, "@图片3 是上一段视频的最后一帧") || len(chained) <= len(plain) {
		t.Fatalf("chained prompt = %s", chained)
	}
}

func TestViralTailRuleNamesTheTailImage(t *testing.T) {
	rule := viralTailRule(4)
	if !strings.Contains(rule, "@图片4 是上一段视频的最后一帧") {
		t.Fatal(rule)
	}
	kling := viralModelPrompt(rule, VideoReplicationParameters{Model: "kling-v2-1"})
	if strings.Contains(kling, "@图片") && videoReplicationModelFamily(VideoReplicationParameters{Model: "kling-v2-1"}) == VideoReplicationKnowledgeKling {
		t.Fatalf("kling prompt keeps @ mentions: %s", kling)
	}
}
