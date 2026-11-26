package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaCastSummaryUsesCharacterVoiceAndChapterLook(t *testing.T) {
	run := dramaRun{casts: []model.DramaCast{
		{ID: "actor", Kind: "character", Name: "阿岚", Role: "抄表员", Appearance: "额前碎发", VoiceInstructions: "开口前先换气"},
		{ID: "coat", ParentID: "actor", Kind: "character", Name: "阿岚", LookName: "雨衣", LookFromChapter: 3, LookToChapter: 4},
		{ID: "other", Kind: "character", Name: "小董", VoiceInstructions: "尾音上扬"},
	}}
	cast := run.castSummary("character", 2, []int{3})
	for _, want := range []string{"额前碎发", "开口前先换气", "雨衣（本集默认）", "小董", "尾音上扬"} {
		if !strings.Contains(cast, want) {
			t.Fatalf("missing %q in %s", want, cast)
		}
	}
	if strings.Count(cast, "- 阿岚") != 1 || strings.Contains(run.castSummary("character", 2, []int{1}), "雨衣（本集默认）") {
		t.Fatal(cast)
	}
}

func TestDramaSceneDirectionReachesOverriddenVideoRequest(t *testing.T) {
	service, upstream := newDramaTestService(t)
	const authorWorld = "浮岛使用木舟，只有观测站内允许使用投影。"
	settings := DramaSettings{Settings: production.Settings{AspectRatio: "9:16"}, Models: fakeDramaModels, VideoContinuity: DramaContinuityScene, SoundMode: production.SoundOnSet, WorldNotes: authorWorld}
	meta := parseDramaBibleMeta(`{"eraAnchor":"旧档案","forbiddenElements":["投影"]}`)
	shots := []model.DramaShot{
		{SegmentIndex: 0, Scene: "渡口", DurationMs: 10000},
		{SegmentIndex: 1, Scene: "观测站", Speaker: "阿岚", Dialogue: "再看一眼。", DurationMs: 10000},
		{SegmentIndex: 2, Scene: "观测站", DurationMs: 10000},
	}
	rows := []model.DramaSegment{{SegmentIndex: 0}, {SegmentIndex: 1, VideoPrompt: "旧稿", VideoPromptOverride: "阿岚在窗边停下。再看一眼。"}, {SegmentIndex: 2}}
	drafts := buildDramaSegmentDrafts(settings, meta, shots, nil, rows)
	if !drafts[0].input.EndAtCut || !drafts[1].input.NewScene || drafts[1].input.EndAtCut || drafts[2].input.NewScene {
		t.Fatalf("wrong boundary flags: %+v", drafts)
	}
	preview, _, _, err := service.prepareDramaSegment(settings, drafts[1], rows[1], &rows[0], nil)
	if err != nil || preview.FirstFramePending || preview.Operation != "reference_to_video" || !preview.GenerateAudio || !strings.Contains(preview.Header, authorWorld) || strings.Contains(preview.Header, "旧档案") || !strings.Contains(preview.Header, "无背景音乐") {
		t.Fatalf("preview=%+v, err=%v", preview, err)
	}
	if header := preview.bindVideoReferences(map[string]any{}); !strings.Contains(header, authorWorld) || !strings.Contains(header, "无背景音乐") {
		t.Fatalf("missing direction at submission: %s", header)
	}
	if prompt := buildDramaCastImagePrompt(settings, meta, model.DramaCast{Kind: "scene", Name: "观测站", ImagePrompt: "深夜窗台"}); !strings.Contains(prompt, authorWorld) || strings.Contains(prompt, "旧档案") {
		t.Fatal(prompt)
	}
	previous := rows[1]
	previous.VideoStatus, previous.TailFrameResourceID = model.DramaMediaReady, upstream.resource("usr-drama", "image", "image/png")
	settings.SoundMode = production.SoundSilent
	preview, _, _, err = service.prepareDramaSegment(settings, drafts[2], rows[2], &previous, nil)
	if err != nil || preview.FirstFrameResourceID != previous.TailFrameResourceID || preview.GenerateAudio || !strings.Contains(preview.Header, "静音出片") {
		t.Fatalf("same-scene silent preview=%+v, err=%v", preview, err)
	}
	rows[1].VideoPromptOverride = ""
	if _, _, _, err := service.prepareDramaSegment(settings, drafts[1], rows[1], &rows[0], nil); err == nil || !strings.Contains(err.Error(), "第 1 镜") {
		t.Fatalf("accepted generated draft with missing approved dialogue: %v", err)
	}
}

func TestDramaWorldAndSoundTravelThroughProductionTasks(t *testing.T) {
	service, upstream := newDramaTestService(t)
	const direction = "小镇广播站，只有播音室有录音机。"
	settings := DramaSettings{MediaMode: DramaMediaAuto, ReviewMode: DramaReviewAuto, Models: fakeDramaModels, WorldNotes: direction}
	settings.Storyboard.SegmentMode, settings.Storyboard.SegmentSeconds = production.SegmentFixed, 5
	summary, err := service.CreateDrama("usr-drama", CreateDramaRequest{Name: "录音", Start: true, Settings: settings, Chapters: []DramaChapterInput{{Title: "第一章", Text: "录音机还在播。"}, {Title: "第二章", Text: "她推门进来。"}, {Title: "第三章", Text: "天亮了。"}}})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Production.Settings.SoundMode != production.SoundOnSet || summary.Production.Settings.VideoContinuity != DramaContinuityScene {
		t.Fatalf("unexpected new work defaults: %+v", summary.Production.Settings)
	}
	runDramaTicks(t, service, summary.Project.ID, 28)
	for _, kind := range []string{"bible", "plan", "script", "image", "segment_prompt", "video"} {
		if upstream.byKind[kind] == 0 {
			t.Fatalf("missing %s submission: %v", kind, upstream.byKind)
		}
	}
	for _, task := range upstream.requests {
		if !strings.Contains(task.Prompt, direction) {
			t.Errorf("lost author world on %s/%s", task.Type, task.Operation)
		}
		if task.Type == "canvas_video" && (!strings.Contains(task.Prompt, "无背景音乐") || task.Input["config"].(map[string]any)["videoGenerateAudio"] != "true" || task.Operation != "reference_to_video") {
			t.Errorf("wrong video request at a new location: %s: %s", task.Operation, task.Prompt)
		}
	}
	old := parseDramaSettings(`{}`)
	if old.SoundMode != production.SoundAsWritten || old.VideoContinuity != DramaContinuityTailFrame {
		t.Fatalf("legacy explicit workflow should remain recoverable: %+v", old)
	}
}
