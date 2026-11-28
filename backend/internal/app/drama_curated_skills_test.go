package app

import (
	"archive/zip"
	"bytes"
	"slices"
	"strings"
	"testing"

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
		{"custom-video", "model/Wan3.0-video-prime", zenWan30},
		{"dashscope-wan3-video", "operator-alias", zenWan30},
		{"coolhs-wan3-relay", "operator-alias", zenWan30},
		{"rolldek-wan-video", "operator-alias", zenWan30},
		{"custom-video", "MiniMax/MiniMax-H3-Max", zenMiniMaxH3},
		{"metaso-h3", "operator-alias", zenMiniMaxH3},
		{"dashscope-minimax-video", "operator-alias", zenMiniMaxH3},
		{"wenew-h3-video", "h3_video", zenMiniMaxH3},
		{"dashscope-wan3-video", "wan3.1-video", ""},
		{"metaso-h3", "MiniMax-H30", ""},
		{"minimax-hailuo-video-v2", "operator-alias", ""},
	} {
		profile := &dramaVideoProfile{video: &VideoCapabilityConfig{providerID: target.protocol, providerModel: target.model}}
		if got := zenModelWritingGuide(profile); got != target.guide {
			t.Errorf("%s %s resolved %q, want %q", target.protocol, target.model, got, target.guide)
		}
	}
}

func TestDramaWritingSkillReadsVersionedLinkedFilesInFull(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	skillAdministratorFixture(t, db, "author")
	const mainPath = "references/camera.md"
	const nestedPath = "references/blocking.txt"
	const optionalPath = "examples/extra.md"
	const brokenPath = "references/broken.md"
	const script = "scripts/tests/internal.md"
	const entry = "---\nname: 对白驱动\ndescription: 分镜方法\n---\n[定机位](references/camera.md)\n"
	long := strings.Repeat("完整原文", 44000) + "\n[走位](blocking.txt#转身)\n重要规则写在文件末尾。\n"
	files := map[string]string{
		"SKILL.md": entry, mainPath: long, nestedPath: "`references/camera.md` 与 [入口](../SKILL.md)",
		optionalPath: "可按需读取未引用的方法", brokenPath: "[缺失](missing.md)", script: "内部测试数据",
		"empty.md": "  \n", "binary.md": "开场\x00", "invalid.txt": "\xff",
	}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for filePath, text := range files {
		entry, err := writer.Create(filePath)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	skill, err := service.InstallSkillUpload("author", "zip", multipartFileHeader(t, "director.zip", "application/zip", archive.Bytes()), SkillInstallRequest{Tag: "drama"})
	if err != nil {
		t.Fatal(err)
	}
	method, err := service.dramaWritingSkillForStep("user", &DramaSkillRef{SkillID: skill.SkillID}, DramaStepScript, "分镜", nil)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := service.skillDomain().OpenWritingSkill("user", skill.SkillID, method.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if method.VersionID != skill.VersionID || !slices.Contains(reader.Paths, optionalPath) || slices.Contains(reader.Paths, script) || len(method.Files) != 3 {
		t.Fatalf("unexpected manifest %s %v, used %d files", method.VersionID, reader.Paths, len(method.Files))
	}
	for index, want := range []string{"SKILL.md", mainPath, nestedPath} {
		if method.Files[index].Path != want || method.Files[index].Content != files[want] || strings.Count(method.Content, files[want]) != 1 {
			t.Fatalf("lost or repeated original file %s", want)
		}
	}
	if strings.Contains(method.Content, files[optionalPath]) {
		t.Fatal("unreferenced guide included without being requested")
	}
	for _, filePath := range []string{script, "empty.md", "binary.md", "invalid.txt"} {
		err := service.validateDramaWritingSkill("user", &DramaSkillRef{SkillID: skill.SkillID, Path: filePath}, "分镜")
		assertSkillRuntimeStatus(t, err, 400)
	}
	broken := &DramaSkillRef{SkillID: skill.SkillID, Path: brokenPath}
	if err := service.validateDramaWritingSkill("user", broken, "分镜"); err != nil {
		t.Fatalf("settings validation should only read the selected file: %v", err)
	}
	if _, err := service.dramaWritingSkillForStep("user", broken, DramaStepScript, "分镜", nil); err == nil || !strings.Contains(err.Error(), "references/missing.md") {
		t.Fatalf("broken dependency must identify its path and reject partial content: %v", err)
	}
	updated := "新版方法"
	if _, err := service.EditSkillPackageFiles("author", skill.SkillID, SkillPackageEditRequest{BaseVersionID: method.VersionID, Operations: []SkillPackageFileOperation{{Op: "write", Path: optionalPath, Content: &updated}}}); err != nil {
		t.Fatal(err)
	}
	frozen, err := service.skillDomain().OpenWritingSkill("user", skill.SkillID, method.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if old, err := frozen.ReadText(optionalPath); err != nil || old != files[optionalPath] {
		t.Fatalf("running task must keep its immutable version: %q, %v", old, err)
	}
	latest, err := service.dramaWritingSkillForStep("user", &DramaSkillRef{SkillID: skill.SkillID, Path: optionalPath}, DramaStepScript, "分镜", nil)
	if err != nil || latest.VersionID == frozen.VersionID || latest.Content != updated {
		t.Fatalf("new task must use the current version: %+v, %v", latest, err)
	}
	other, err := service.CreateSkill("author", SkillMutationRequest{SkillName: "另一套分镜", Description: "其他方法", Instruction: "# 空间", Tag: "drama"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.skillDomain().OpenWritingSkill("user", other.SkillID, method.VersionID)
	assertSkillRuntimeStatus(t, err, 409)
	if err := service.repo.UpdateSkillStatus(skill.SkillID, model.SkillStatusDisabled); err != nil {
		t.Fatal(err)
	}
	_, err = service.skillDomain().OpenWritingSkill("user", skill.SkillID, method.VersionID)
	assertSkillRuntimeStatus(t, err, 400)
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
	const zenID, cameraID, adaptationID, assetsID = "zen-drama-video-prompts", "laoli-camera-decisions", "laoli-script-adaptation", "zen-drama-assets"
	if _, err := service.InstallSkillRecommendations(member.ID, "drama", SkillRecommendationInstallRequest{SkillIDs: []string{zenID, cameraID, adaptationID, assetsID}}); err != nil {
		t.Fatal(err)
	}
	const cameraPath = "references/context-mapping.md"
	settings := DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaManual, ScriptSkill: &DramaSkillRef{SkillID: cameraID, Path: cameraPath}, PromptSkill: &DramaSkillRef{SkillID: zenID, Path: zenSeedance25}}
	settings.PlanSkill = &DramaSkillRef{SkillID: adaptationID, Path: "SKILL.md"}
	settings.BibleSkill = &DramaSkillRef{SkillID: assetsID, Path: "SKILL.md"}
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
		case production.BibleSystemPrompt():
			skillID, files = assetsID, []string{"SKILL.md", "references/asset-design-guide.md"}
		case production.PlanSystemPrompt():
			skillID, files = adaptationID, []string{"SKILL.md", "references/episode-planning.md"}
			if strings.Contains(task.Prompt, "【同包方法文件 references/six-stage-pipeline.md】") {
				t.Fatal("planning task loaded the full interactive pipeline")
			}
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
			if err != nil || strings.Count(task.Prompt, production.WritingSkillReferenceText(strings.TrimSpace(file.Content))) != 1 {
				t.Fatalf("%s must reach %s exactly once: %v", path, skillID, err)
			}
		}
	}
	if len(verified) != 4 {
		t.Fatalf("missing script or segment text task: %v, tasks %v", verified, upstream.byKind)
	}
	for _, target := range []struct{ path, step string }{{zenSeedance20, DramaStepScript}, {"references/format-spec.md", DramaStepPrompt}} {
		method, err := service.dramaWritingSkillForStep(member.ID, &DramaSkillRef{SkillID: zenID, Path: target.path}, target.step, "写作", nil)
		if err != nil || strings.Contains(method.Content, "【同包方法文件") {
			t.Fatalf("unexpected companions for %s in %s: %v", target.path, target.step, err)
		}
	}
}

func TestDramaBuiltinStoryboardReading(t *testing.T) {
	service, upstream := newDramaTestService(t)
	service.dataDir = t.TempDir()
	member := model.User{ID: "director-member", Username: "director-member", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := upstream.db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	const zenID, adaptationID = "zen-drama-storyboard", "laoli-script-adaptation"
	if _, err := service.InstallSkillRecommendations(member.ID, "drama", SkillRecommendationInstallRequest{SkillIDs: []string{zenID, adaptationID}}); err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		id, path, step string
		full           []string
	}{
		{zenID, "SKILL.md", DramaStepScript, []string{"SKILL.md", "references/shot-craft.md", "references/blocking-playbooks.md"}},
		{zenID, "references/shot-craft.md", DramaStepScript, []string{"references/shot-craft.md", "references/blocking-playbooks.md"}},
		{zenID, "references/format-spec.md", DramaStepScript, []string{"references/format-spec.md"}},
		{zenID, "SKILL.md", DramaStepPlan, []string{"SKILL.md"}},
		{adaptationID, "references/dialogue-naturalization.md", DramaStepScript, []string{"references/dialogue-naturalization.md"}},
		{adaptationID, "references/six-stage-pipeline.md", DramaStepPlan, []string{"references/six-stage-pipeline.md"}},
	} {
		method, err := service.dramaWritingSkillForStep(member.ID, &DramaSkillRef{SkillID: target.id, Path: target.path}, target.step, "分镜", nil)
		if err != nil {
			t.Fatal(err)
		}
		if method.Path != target.path || strings.Count(method.Content, "【同包方法文件 ") != len(target.full)-1 {
			t.Fatalf("unexpected selection in %s for %s %s", target.step, target.id, target.path)
		}
		for _, path := range target.full {
			file, err := service.SkillPackageFile(member.ID, target.id, path)
			if err != nil || strings.Count(method.Content, strings.TrimSpace(file.Content)) != 1 {
				t.Fatalf("%s %s must include %s exactly once: %v", target.id, target.path, path, err)
			}
		}
	}
	method, err := service.dramaWritingSkillForStep(member.ID, &DramaSkillRef{SkillID: adaptationID}, DramaStepScript, "分镜", nil)
	if err != nil {
		t.Fatal(err)
	}
	file, err := service.SkillPackageFile(member.ID, adaptationID, "references/dialogue-naturalization.md")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(file.Content, "## 九、 短剧对白密度")
	end := strings.Index(file.Content, "## 版本与来源")
	if start < 0 || end <= start || strings.Count(method.Content, file.Content[start:end]) != 1 || !strings.Contains(method.Content, file.Content) {
		t.Fatal("storyboard method must preserve the full adaptation guide including its final dialogue density chapter")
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
	for _, path := range []string{"SKILL.md", h3Movement} {
		method, err := service.dramaWritingSkillForStep(member.ID, &DramaSkillRef{SkillID: skillID, Path: path}, DramaStepPrompt, "视频提示词", nil)
		if err != nil {
			t.Fatal(err)
		}
		if method.Path != path || method.Files[0].Path != path {
			t.Fatalf("unexpected entry for %s", path)
		}
		for _, heading := range []string{"## 一、两个 checkpoint", "## 五、写法纪律", "## 一、八档镜头档位", "## 十四、文戏运镜收敛铁律"} {
			if strings.Count(method.Content, heading) != 1 {
				t.Errorf("%s must contain %s once", path, heading)
			}
		}
	}
	for _, selection := range []struct{ path, step string }{{"references/spatial-anchor-and-hold.md", DramaStepPrompt}, {referencePath, DramaStepScript}} {
		method, err := service.dramaWritingSkillForStep(member.ID, &DramaSkillRef{SkillID: skillID, Path: selection.path}, selection.step, "写作", nil)
		if err != nil || strings.Contains(method.Content, "【同包方法文件 ") {
			t.Fatalf("unexpected H3 companions for %s in %s: %v", selection.path, selection.step, err)
		}
	}

	const dialogue = "灯亮了，轮到你了。"
	settings := DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaManual, PromptSkill: &DramaSkillRef{SkillID: skillID, Path: referencePath}}
	settings.AspectRatio, settings.StyleName = "16:9", "冷色胶片"
	summary, err := service.CreateDrama(member.ID, CreateDramaRequest{
		Name: "放映室", SourceFormat: production.SourceStoryboard, Start: true, Settings: settings,
		Chapters: []DramaChapterInput{{Title: "开场", Text: "场景\t角色\t动作\t时长\t对白\n放映室\t萧炎\t抬头\t10\t萧炎：" + dialogue}},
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
		selected, err := service.SkillPackageFile(member.ID, skillID, referencePath)
		if err != nil {
			t.Fatal(err)
		}
		for _, required := range []string{referencePath, production.WritingSkillReferenceText(strings.TrimSpace(selected.Content)), "## 五、写法纪律", "## 一、八档镜头档位", "## 十四、文戏运镜收敛铁律", "【00.00—10.00秒｜镜头一", "16:9｜冷色胶片", dialogue} {
			if !strings.Contains(task.Prompt, required) {
				t.Errorf("segment writer prompt is missing %q", required)
			}
		}
		return
	}
	t.Fatalf("no segment writer request submitted for project %s; task counts: %v", summary.Project.ID, upstream.byKind)
}
