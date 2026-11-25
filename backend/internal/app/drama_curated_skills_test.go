package app

import (
	"slices"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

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
