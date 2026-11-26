package app

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaZenModelWritingGuide(t *testing.T) {
	for _, target := range []struct{ protocol, model, guide string }{
		{"bobby-async-video", "seedance2.5-db", zenSeedance25},
		{"custom-video", "models/Seedance-2-5-future", zenSeedance25},
		{"manchuang-seedance", "doubao-seedance-2-0-mini-260615", zenSeedance20},
		{"volcengine-ark-seedance-25", "ep-opaque", zenSeedance25},
		{"manchuang-seedance", "operator-defined-model", ""},
		{"bobby-async-video", "notseedance2.5", ""},
		{"custom-video", "seedance-2.50-flash", ""},
		{"manchuang-seedance", "seedance-3.0", ""},
	} {
		profile := &dramaVideoProfile{video: &VideoCapabilityConfig{providerID: target.protocol, providerModel: target.model}}
		if got := zenModelWritingGuide(profile); got != target.guide {
			t.Errorf("%s %s resolved %q, want %q", target.protocol, target.model, got, target.guide)
		}
	}
}

func TestDramaWritingMethodBudgetPreservesCompanionGuides(t *testing.T) {
	paths := []string{"entry.md", "references/performance.md", "references/camera.md"}
	texts := []string{strings.Repeat("镜", production.MaxWritingSkillRunes+1), strings.Repeat("光", production.MaxWritingSkillRunes), "表演收势"}
	content := composeDramaWritingMethod(paths, texts)
	if utf8.RuneCountInString(content) != production.MaxWritingSkillRunes || !strings.HasSuffix(content, texts[2]) || strings.Count(content, "光") < 5000 || strings.Count(content, "镜") <= strings.Count(content, "光") {
		t.Fatalf("budget %d, selected %d, companion %d", utf8.RuneCountInString(content), strings.Count(content, "镜"), strings.Count(content, "光"))
	}
}

func TestDramaExplicitWritingMethodsReachTask(t *testing.T) {
	service, upstream := newDramaTestService(t)
	service.dataDir = t.TempDir()
	member := model.User{ID: "method-member", Username: "method-member", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := upstream.db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	const zenID, cameraID, adaptationID = "zen-drama-video-prompts", "laoli-camera-decisions", "laoli-script-adaptation"
	if _, err := service.InstallSkillRecommendations(member.ID, "drama", SkillRecommendationInstallRequest{SkillIDs: []string{zenID, cameraID, adaptationID}}); err != nil {
		t.Fatal(err)
	}
	const cameraPath = "references/context-mapping.md"
	settings := DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaManual, ScriptSkill: &DramaSkillRef{SkillID: cameraID, Path: cameraPath}, PromptSkill: &DramaSkillRef{SkillID: zenID, Path: zenSeedance25}}
	settings.PlanSkill = &DramaSkillRef{SkillID: adaptationID, Path: "SKILL.md"}
	summary, err := service.CreateDrama(member.ID, CreateDramaRequest{
		Name: "议事厅", SourceFormat: production.SourceNovel, Start: true, Settings: settings,
		Chapters: []DramaChapterInput{{Title: "议事", Text: "李浩看见局长站了起来。"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, summary.Project.ID, 16)
	verified := map[string]bool{}
	for _, task := range upstream.requests {
		config, _ := task.Input["config"].(map[string]any)
		system := config["systemPrompt"]
		var skillID string
		var files []string
		switch system {
		case production.PlanSystemPrompt():
			if !strings.Contains(task.Prompt, "references/episode-planning.md") || !strings.Contains(task.Prompt, "references/six-stage-pipeline.md") {
				t.Fatal("planning companions did not reach the real planning task")
			}
			verified[adaptationID] = true
			continue
		case production.ScriptSystemPrompt(production.SourceNovel, production.NovelDialogueVerbatim):
			skillID, files = cameraID, []string{cameraPath, "references/emotion-anchor-table.md", "references/forbidden-zone-whitelist.md"}
		case production.SegmentWriterSystemPrompt():
			skillID, files = zenID, []string{zenSeedance25, zenPerformance, zenCamera}
		default:
			continue
		}
		if verified[skillID] {
			continue
		}
		verified[skillID] = true
		for _, path := range files {
			file, err := service.SkillPackageFile(member.ID, skillID, path)
			if err != nil || strings.Count(task.Prompt, strings.TrimSpace(file.Content)) != 1 {
				t.Fatalf("%s must reach %s exactly once: %v", path, skillID, err)
			}
		}
	}
	if len(verified) != 3 {
		t.Fatalf("missing script or segment text task: %v, tasks %v", verified, upstream.byKind)
	}
	for _, target := range []struct{ path, step string }{{zenSeedance20, DramaStepScript}, {"references/format-spec.md", DramaStepPrompt}} {
		method, err := service.dramaWritingSkillForStep(member.ID, &DramaSkillRef{SkillID: zenID, Path: target.path}, target.step, "写作", nil)
		if err != nil || strings.Contains(method.Content, "【同包方法文件") {
			t.Fatalf("unexpected companions for %s in %s: %v", target.path, target.step, err)
		}
	}
	if method, err := service.dramaWritingSkill(member.ID, settings.PromptSkill, "视频提示词", "references/missing.md"); method != nil || err == nil || !strings.Contains(err.Error(), "references/missing.md") {
		t.Fatalf("missing companion must identify its path and reject partial content: %v", err)
	}
}

func TestDramaCuratedH3ReferenceReachesSegmentWriter(t *testing.T) {
	const skillID = "laoli-h3-director"
	const referencePath = "references/h3-format.md"
	service, upstream := newDramaTestService(t)
	service.dataDir = t.TempDir()
	member := model.User{ID: "h3-member", Username: "h3-member", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := upstream.db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	installed, err := service.InstallSkillRecommendations(member.ID, "drama", SkillRecommendationInstallRequest{SkillIDs: []string{skillID}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(installed.Installed, []string{skillID}) {
		t.Fatalf("H3 recommendation was not installed: %+v", installed)
	}

	const dialogue = "灯亮了，轮到你了。"
	settings := DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaManual, PromptSkill: &DramaSkillRef{SkillID: skillID, Path: referencePath}}
	settings.AspectRatio, settings.StyleName = "16:9", "冷色胶片"
	summary, err := service.CreateDrama(member.ID, CreateDramaRequest{
		Name: "放映室", SourceFormat: production.SourceStoryboard, Start: true, Settings: settings,
		Chapters: []DramaChapterInput{{Title: "开场", Text: "场景\t角色\t动作\t对白\n放映室\t萧炎\t抬头\t萧炎：" + dialogue}},
	})
	if err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, service, summary.Project.ID, 12)
	for _, task := range upstream.requests {
		config, _ := task.Input["config"].(map[string]any)
		if task.Type != "canvas_text" || config["systemPrompt"] != production.SegmentWriterSystemPrompt() {
			continue
		}
		for _, required := range []string{referencePath, "subject_definitions\nsummary\nretention_analysis", "逐镜保留素材稿的时间码", "16:9｜冷色胶片", dialogue} {
			if !strings.Contains(task.Prompt, required) {
				t.Errorf("segment writer prompt is missing %q", required)
			}
		}
		return
	}
	t.Fatalf("no segment writer request submitted for project %s; task counts: %v", summary.Project.ID, upstream.byKind)
}
