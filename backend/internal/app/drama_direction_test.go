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

func TestDramaSegmentWriterUsesPreviousCompositionOnlyWithinScene(t *testing.T) {
	const board = `[{"scene":"站台","shotSize":"中景","camera":"推","imagePrompt":"阿岚面向窗边","action":"阿岚递车票","videoPrompt":"推到她指尖的缺口停住","speaker":"阿岚","dialogue":"你看。","durationSeconds":5},
		{"scene":"站台","imagePrompt":"小董低头看着车票","action":"小董捏住缺口","durationSeconds":5},
		{"scene":"船舱","imagePrompt":"两把空椅面对舷窗","action":"光线扫过空椅","durationSeconds":5}]`
	for _, continuity := range []string{DramaContinuityScene, DramaContinuityParallel, DramaContinuityTailFrame} {
		t.Run(continuity, func(t *testing.T) {
			service, upstream := newDramaTestService(t)
			settings := DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaManual, ReviewMode: DramaReviewAuto, VideoContinuity: continuity}
			settings.Storyboard.SegmentMode, settings.Storyboard.SegmentSeconds = production.SegmentFixed, 5
			work, err := service.CreateDrama("usr-drama", CreateDramaRequest{Name: "缺口", SourceFormat: production.SourceStoryboard, Settings: settings, Start: true, Chapters: []DramaChapterInput{{Title: "起航", Text: board}}})
			if err != nil {
				t.Fatal(err)
			}
			runDramaTicks(t, service, work.Project.ID, 18)
			var sawSameScene, sawCut bool
			for _, task := range upstream.requests {
				rules, draft, ok := strings.Cut(task.Prompt, "【本段素材稿】\n")
				if task.Type != "canvas_text" || !ok {
					continue
				}
				switch {
				case strings.Contains(draft, "小董低头看着车票"):
					sawSameScene = true
					_, handoff, ok := strings.Cut(rules, "【上一段末镜的文字记录】\n")
					if !ok {
						t.Fatal("same scene lost its previous shot")
					}
					for _, fact := range []string{"景别：中景", "运镜：推", "阿岚面向窗边", "阿岚递车票", "推到她指尖的缺口停住", "阿岚：“你看。”"} {
						if !strings.Contains(handoff, fact) {
							t.Errorf("same-scene handoff lost %q in %s", fact, handoff)
						}
					}
				case strings.Contains(draft, "两把空椅面对舷窗"):
					sawCut = true
					if strings.Contains(rules, "【上一段末镜的文字记录】") || !strings.Contains(draft, "换场") || strings.Contains(draft, "小董捏住缺口") {
						t.Fatal("new location must start from its own shot")
					}
					if strings.Contains(draft, "第2段尾帧作首帧") != (continuity == DramaContinuityTailFrame) {
						t.Fatalf("actual first-frame handoff disagrees with %s", continuity)
					}
				}
			}
			if !sawSameScene || !sawCut {
				t.Fatalf("missing segment writer calls: same scene=%t, scene change=%t", sawSameScene, sawCut)
			}
		})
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
