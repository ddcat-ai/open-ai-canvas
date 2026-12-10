package app

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/viraldirector"
)

func viralDesignScript() ViralScript {
	return ViralScript{
		Title: "三秒速溶",
		Director: &ViralDirectorPlan{
			Tone: "明快", Pacing: "前快后稳", HookFirstFrame: "手把@图片1怼到镜头前", HookBy3s: "粉末入水瞬间化开", HookProductLink: "@图片1 包装与冲泡", HookPayoff: "第三镜给出完成态", PropPolicy: "只用水杯",
			OpeningStyle: "结果先行+强动作入画", EditStyle: "卡点快切，动作匹配与声音先行",
		},
		TextDesign: &ViralTextDesign{Font: "sans-black", Primary: "#ffffff", Accent: "#e60012", Layout: "顶部标题，右上标签"},
		Shots: []ViralScriptShot{
			{Start: 0, End: 3, Visual: "@图片1 入画", Evidence: "@图片1", Performance: "抬眉→笑", Transition: "手掠过镜头", Overlay: "  3秒就化开？\n", OverlayPosition: "bogus"},
			{Start: 3, End: 6, Visual: "冲泡", Performance: "专注", Transition: "倒液声先行", Overlay: "【@音频1】不结块 @图片1", OverlayPosition: "upper-right"},
			{Start: 6, End: 9, Visual: "端杯", Performance: "满意点头", Overlay: "一杯一条，随身带走吧朋友们一起来", OverlayPosition: "top"},
		},
	}
}

func TestViralOverlayNormalizationAndCues(t *testing.T) {
	script, err := normalizeViralScript(viralDesignScript(), 9, false)
	if err != nil {
		t.Fatal(err)
	}
	if script.Shots[0].Overlay != "3秒就化开？" || script.Shots[0].OverlayPosition != "center" {
		t.Fatalf("hook overlay = %q/%q", script.Shots[0].Overlay, script.Shots[0].OverlayPosition)
	}
	if script.Shots[1].Overlay != "不结块" || script.Shots[1].OverlayPosition != "upper-right" {
		t.Fatalf("material mentions must not reach overlay text: %q", script.Shots[1].Overlay)
	}
	if got := []rune(script.Shots[2].Overlay); len(got) != viralOverlayMaxRunes {
		t.Fatalf("overlay must be clipped to %d runes: %q", viralOverlayMaxRunes, script.Shots[2].Overlay)
	}
	if script.TextDesign == nil || script.TextDesign.Primary != "#FFFFFF" || script.TextDesign.Accent != "#E60012" {
		t.Fatalf("text design = %+v", script.TextDesign)
	}
	if bad := normalizeViralTextDesign(&ViralTextDesign{Font: "../etc", Primary: "red"}); bad.Font != "sans-bold" || bad.Primary != "#FFFFFF" || bad.Accent != "#FFD400" {
		t.Fatalf("invalid design must fall back to safe values: %+v", bad)
	}

	plan := buildViralCaptionPlan(script, &ViralScriptInputs{TextOverlays: true, GenerateAudio: true})
	if plan == nil || len(plan.Cues) != 0 || len(plan.Overlays) != 3 || plan.Design == nil {
		t.Fatalf("overlay-only plan = %+v", plan)
	}
	if plan.Overlays[0].Kind != "hook" || plan.Overlays[0].StartMs != 0 || plan.Overlays[1].Kind != "point" || plan.Overlays[2].Kind != "cta" {
		t.Fatalf("overlay kinds = %+v", plan.Overlays)
	}
	if buildViralCaptionPlan(script, &ViralScriptInputs{GenerateAudio: true}) != nil {
		t.Fatal("overlays disabled and no subtitles must not compose")
	}
	if !viralTextNeedsCompose(script, &ViralScriptInputs{TextOverlays: true}) {
		t.Fatal("overlays must force FFmpeg composition")
	}
}

func TestViralDirectorDesignRequiredForNewVersion(t *testing.T) {
	script, _ := normalizeViralScript(viralDesignScript(), 9, true)
	current := &ViralScriptInputs{DirectorVersion: viraldirector.Version}
	if err := validateViralDirection(script, current); err != nil {
		t.Fatalf("complete script rejected: %v", err)
	}
	missing := script
	director := *script.Director
	director.OpeningStyle = ""
	missing.Director = &director
	if err := validateViralDirection(missing, current); err == nil || !strings.Contains(err.Error(), "开场出现方式") {
		t.Fatalf("missing opening style must be rejected: %v", err)
	}
	noDesign := script
	noDesign.TextDesign = nil
	if err := validateViralDirection(noDesign, current); err == nil {
		t.Fatal("missing text design must be rejected for the current director version")
	}
	if err := validateViralDirection(missing, &ViralScriptInputs{DirectorVersion: "2026-11-10.1"}); err != nil {
		t.Fatalf("scripts planned by the previous director version stay editable: %v", err)
	}
}

func TestViralReadableColorsAndAlignment(t *testing.T) {
	if viralReadableOn("#FFFFFF", "#FFD400") != "#111111" {
		t.Fatal("white on yellow must switch to dark text")
	}
	if viralReadableOn("#FFFFFF", "#E60012") != "#FFFFFF" {
		t.Fatal("white on red is readable and must be kept")
	}
	if assColor("#E60012", 0) != "&H001200E6" {
		t.Fatalf("ASS color must be BGR: %s", assColor("#E60012", 0))
	}
	for position, want := range map[string]int{"top": 8, "center": 5, "upper-left": 7, "upper-right": 9, "": 8} {
		if got := viralOverlayAlignment(position); got != want {
			t.Fatalf("alignment %q = %d", position, got)
		}
	}
	event := viralOverlayEvent(ViralOverlayCue{StartMs: 0, EndMs: 2900, Text: "3秒{化开}", Kind: "hook", Position: "center"})
	if !strings.Contains(event, ",Hook,") || !strings.Contains(event, `{\an5\fad(`) || !strings.Contains(event, `3秒\{化开\}`) {
		t.Fatalf("hook event = %s", event)
	}
}

func TestViralReferenceOpeningAndTechKnowledge(t *testing.T) {
	opening := viralReferenceOpening([]VideoReplicationSourceShot{{StartMs: 0, EndMs: 1200}, {StartMs: 1200, EndMs: 3400}, {StartMs: 3400, EndMs: 6000}})
	if len(opening) != 2 {
		t.Fatalf("opening shots = %+v", opening)
	}
	tech := viraldirector.Select("机械键盘", "电脑外设-键盘", "电商带货")
	joined := strings.Join(tech.SkillIDs, ",")
	if !strings.Contains(joined, "tech") || !strings.Contains(joined, "text-packaging") || !strings.Contains(tech.Instructions, "禁止普通开场") || !strings.Contains(tech.Instructions, "sans-black") {
		t.Fatalf("tech selection = %+v", tech.SkillIDs)
	}
}

// 入口到任务：只开花字不开字幕时，合成接口要接受原生直出的视频，并把花字和字体方案带进 FFmpeg 任务。
func TestViralOverlayOnlyComposeCarriesTextPlan(t *testing.T) {
	s, db := newTimelineTaskTestService(t)
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true,"ecommerceEnabled":true,"ecommerceVideoEnabled":true}`}); err != nil {
		t.Fatal(err)
	}
	seedResource(t, db, "overlay-video", "overlay-user", "video/mp4")
	script, _ := normalizeViralScript(viralDesignScript(), 9, false)
	captions := buildViralCaptionPlan(script, &ViralScriptInputs{TextOverlays: true, GenerateAudio: true})
	board, _ := json.Marshal(VideoReplicationStoryboard{Shots: []VideoReplicationShot{{ID: "seg-1", DurationSec: 9, Prompt: "冲泡"}}, ViralCaptions: captions})
	params, _ := json.Marshal(VideoReplicationParameters{GenerateAudio: true, ViralSource: "draft"})
	now := time.Now()
	project := &model.VideoReplicationProject{ID: newID(), UserID: "overlay-user", Status: model.VideoReplicationStatusFailed, Paused: true, StoryboardJSON: string(board), ParametersJSON: string(params), StoryboardRevision: 1, PlanConfirmedAt: &now}
	plan := VideoReplicationPlan{Strategy: VideoReplicationStrategyNative, AudioMode: videoReplicationAudioNative, TargetSeconds: 9, StoryboardRevision: 1, Digest: videoReplicationDigest(project)}
	planJSON, _ := json.Marshal(plan)
	project.PlanJSON = string(planJSON)
	if err := s.repo.CreateVideoReplicationProject(project); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.VideoReplicationShotRun{ID: newID(), ProjectID: project.ID, UserID: project.UserID, ShotID: videoReplicationNativeShotID, Kind: "video", Status: model.VideoReplicationRunSucceeded, Selected: true, OutputResourceID: "overlay-video"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.ComposeVideoReplication(project.UserID, project.ID, VideoReplicationComposeInput{IdempotencyKey: "overlay-only-compose"}); err != nil {
		t.Fatalf("overlay-only composition rejected: %v", err)
	}
	var tasks []model.Task
	if err := db.Find(&tasks).Error; err != nil || len(tasks) != 1 {
		t.Fatalf("tasks=%+v err=%v", tasks, err)
	}
	var input timelineRenderInput
	if err := json.Unmarshal([]byte(tasks[0].InputJSON), &input); err != nil {
		t.Fatal(err)
	}
	text := input.Timeline.BurnText
	if input.Timeline.BurnSubtitleStyle != "" || text == nil || len(text.Overlays) != 3 || text.Design == nil || text.Design.Font != "sans-black" {
		t.Fatalf("render task must carry overlays without subtitles: style=%q text=%+v", input.Timeline.BurnSubtitleStyle, text)
	}
}

func TestViralOverlayRealASSRender(t *testing.T) {
	ffmpegBin := requireVideoReplicationFFmpeg(t)
	if err := requireCaptionRenderer(context.Background(), "auto", "auto"); err != nil {
		t.Skipf("ASS renderer or CJK font unavailable: %v", err)
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.mp4")
	makeReplicationClip(t, ffmpegBin, source, 1, 2, true)
	script, _ := normalizeViralScript(viralDesignScript(), 9, false)
	plan := buildViralCaptionPlan(script, &ViralScriptInputs{TextOverlays: true, Subtitles: true, GenerateAudio: true})
	plan.Overlays = []ViralOverlayCue{{StartMs: 0, EndMs: 2000, Text: "3秒就化开", Kind: "hook", Position: "top"}}
	ass, err := viralCaptionASS(plan, 360, 640)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ass, "Style: Hook,") || !strings.Contains(ass, "Style: Point,") || !strings.Contains(ass, "3秒就化开") {
		t.Fatalf("ASS missing overlay styles/events:\n%s", ass)
	}
	if err := os.WriteFile(filepath.Join(dir, "overlay.ass"), []byte(ass), 0600); err != nil {
		t.Fatal(err)
	}
	render := buildRenderPlan(renderTestProject("resource:source"))
	render.Width, render.Height, render.SubtitleASSPath = 360, 640, "overlay.ass"
	render.Segments[0].Source = &renderSource{ResourceID: "source", Clip: render.Segments[0].Clip, Path: source, Ext: ".mp4", HasAudio: true, Width: 360, Height: 640}
	output := filepath.Join(dir, "overlay.mp4")
	cmd := exec.Command(ffmpegBin, buildRenderFFmpegArgs(render, output)...)
	cmd.Dir = dir
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("overlay render failed: %v\n%s", err, raw)
	}
	if probe, err := probeVideoReplicationFile(context.Background(), output); err != nil || !probe.HasAudio || probe.Width != 360 {
		t.Fatalf("overlay render changed video contract: %+v err=%v", probe, err)
	}
}
