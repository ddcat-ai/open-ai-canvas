package app

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// Only skill-positive fixtures opt in; creationTestService remains an ordinary user.
func skillAdministratorFixture(t *testing.T, db *gorm.DB, ids ...string) {
	t.Helper()
	for _, id := range ids {
		result := db.Model(&model.User{}).Where("id = ?", id).Updates(map[string]any{"role": model.UserRoleAdmin, "status": model.UserStatusActive})
		if result.Error != nil {
			t.Fatal(result.Error)
		}
		if result.RowsAffected == 0 {
			if err := db.Create(&model.User{ID: id, Username: "skill-admin-" + id, Role: model.UserRoleAdmin, Status: model.UserStatusActive}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
}

func assertSkillRuntimeStatus(t *testing.T, err error, status int) {
	t.Helper()
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != status {
		t.Fatalf("error = %v, want HTTP %d", err, status)
	}
}

func skillAuthorizationRequest() CloudAgentRequest {
	req := agentTestRequest()
	req.CanvasID, req.ContextScope = "", nil
	return req
}

func addPublicSkillForUser(t *testing.T, s *Service, userID, skillID, versionID string) {
	t.Helper()
	if err := s.repo.SetUserSkillAdded(&model.UserSkillState{ID: kernel.NewID(), UserID: userID, SkillID: skillID, Added: true, InstalledVersionID: versionID}); err != nil {
		t.Fatal(err)
	}
}

// TestCloudAgentOrdinaryUserCanUseInstalledSkill 验证普通登录用户可以固定并使用本人已加入的公开技能。
func TestCloudAgentOrdinaryUserCanUseInstalledSkill(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	s.legacyCloudAgentRootTask = false
	skillAdministratorFixture(t, db, "author")
	public, err := s.CreateSkill("author", SkillMutationRequest{SkillName: "公开技能", Description: "公开的创作方法", Instruction: "# 公开技能\n\n公开正文", Tag: "creative", IsPrivate: false})
	if err != nil {
		t.Fatal(err)
	}
	addPublicSkillForUser(t, s, "user", public.SkillID, public.VersionID)
	req := skillAuthorizationRequest()
	req.PinnedSkillIDs, req.Prompt = []string{public.SkillID}, "按公开技能创作"
	run, err := s.CreateCloudAgentRun("user", req, "")
	if err != nil {
		t.Fatalf("ordinary user cannot use an installed skill: %v", err)
	}
	execution, err := s.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(execution)
	if err != nil {
		t.Fatal(err)
	}
	if state.SkillVersions[public.SkillID] != public.VersionID || len(state.Skills) != 1 || !state.Request.SkillsEnabled {
		t.Fatalf("ordinary run did not freeze the installed skill: %#v %#v", state.SkillVersions, state.Skills)
	}
	if !strings.Contains(state.Canonical.SystemPrompt, cloudAgentSkillCatalogHeader) {
		t.Fatal("ordinary run with installed skills must expose the skill catalog")
	}
	// Agent 读工具对普通用户开放，但只能读本轮冻结的本人技能。
	read := cloudAgentCall{ID: "read-1"}
	read.Function.Name, read.Function.Arguments = "skill_read_file", `{"skillId":"`+public.SkillID+`"}`
	result, err := cloudAgentReadToolCached(s.repo, "user", &state, read, s)
	if err != nil {
		t.Fatalf("ordinary skill read failed: %v", err)
	}
	if page, ok := result.(map[string]any); !ok || page["skillId"] != public.SkillID {
		t.Fatalf("unexpected skill page: %#v", result)
	}
}

// TestCloudAgentOrdinaryUserPinnedSkillsStayInsideOwnLibrary 验证 pinnedSkillIds / 正文点名的越权边界。
func TestCloudAgentOrdinaryUserPinnedSkillsStayInsideOwnLibrary(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	s.legacyCloudAgentRootTask = false
	skillAdministratorFixture(t, db, "author")
	skillAdministratorFixture(t, db, "private-author")
	public, err := s.CreateSkill("author", SkillMutationRequest{SkillName: "未加入的公开技能", Description: "公开但未加入", Instruction: "# 未加入\n\n正文", Tag: "creative", IsPrivate: false})
	if err != nil {
		t.Fatal(err)
	}
	private, err := s.CreateSkill("private-author", SkillMutationRequest{SkillName: "他人私有技能", Description: "私有", Instruction: "# 私有\n\n保密正文", Tag: "creative", IsPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		ids  []string
	}{
		{"public-not-added", []string{public.SkillID}},
		{"other-private", []string{private.SkillID}},
		{"unknown", []string{"not-a-skill"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := skillAuthorizationRequest()
			req.PinnedSkillIDs = test.ids
			_, err := s.CreateCloudAgentRun("user", req, "")
			assertSkillRuntimeStatus(t, err, 400)
			_, err = s.cloudAgentBuildSkillPool("user", "hello", test.ids, defaultCloudAgentContextBudget())
			assertSkillRuntimeStatus(t, err, 400)
		})
	}
	// 正文里点名无权技能不会把它加入本轮，也不会泄露名称或正文。
	req := skillAuthorizationRequest()
	req.Prompt = "使用 @[skill:" + private.SkillID + "] 帮我创作"
	run, err := s.CreateCloudAgentRun("user", req, "")
	if err != nil {
		t.Fatalf("mention-only request should admit: %v", err)
	}
	execution, err := s.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(execution)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.SkillVersions) != 0 || len(state.Skills) != 0 {
		t.Fatalf("unauthorized mention leaked into the run: %#v %#v", state.SkillVersions, state.Skills)
	}
	if strings.Contains(state.Canonical.SystemPrompt+state.SkillHints, "他人私有技能") || strings.Contains(state.Canonical.SystemPrompt+state.SkillHints, "保密正文") {
		t.Fatal("unauthorized mentioned skill metadata leaked into the prompt")
	}
}

// TestCloudAgentOrdinarySkillContinuationAndUsage 验证普通用户的技能会话可以续轮，使用统计可读。
func TestCloudAgentOrdinarySkillContinuationAndUsage(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	s.legacyCloudAgentRootTask = false
	skillAdministratorFixture(t, db, "author")
	public, err := s.CreateSkill("author", SkillMutationRequest{SkillName: "续轮技能", Description: "续轮", Instruction: "# 续轮\n\n正文", Tag: "creative", IsPrivate: false})
	if err != nil {
		t.Fatal(err)
	}
	addPublicSkillForUser(t, s, "author", public.SkillID, public.VersionID)
	req := skillAuthorizationRequest()
	req.PinnedSkillIDs = []string{public.SkillID}
	run, err := s.CreateCloudAgentRun("author", req, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Task{}).Where("id = ?", run.ID).Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": `{"text":"done"}`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CloudAgentExecution{}).Where("id = ?", run.ID).Update("status", "completed").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.User{}).Where("id = ?", "author").Update("role", model.UserRoleUser).Error; err != nil {
		t.Fatal(err)
	}
	next := req
	next.IdempotencyKey = "ordinary-skill-continuation"
	if _, err := s.CreateCloudAgentRun("author", next, run.ID); err != nil {
		t.Fatalf("ordinary skill conversation cannot continue after demotion: %v", err)
	}
	if _, err := s.CloudAgentSkillUsage("author"); err != nil {
		t.Fatalf("ordinary usage read failed: %v", err)
	}
}

// TestOrdinaryDramaAndEcommerceSkillReadsKeepOwnershipChecks 验证正文注入仍保持归属/启用校验。
func TestOrdinaryDramaAndEcommerceSkillReadsKeepOwnershipChecks(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	skillAdministratorFixture(t, db, "author")
	skillAdministratorFixture(t, db, "other-author")
	public, err := s.CreateSkill("author", SkillMutationRequest{SkillName: "公开写作技能", Description: "写作", Instruction: "# 公开写作技能\n\n写作方法", Tag: "creative", IsPrivate: false})
	if err != nil {
		t.Fatal(err)
	}
	private, err := s.CreateSkill("other-author", SkillMutationRequest{SkillName: "他人私有写作", Description: "私有", Instruction: "# 私有\n\n保密方法", Tag: "creative", IsPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	ref := &DramaSkillRef{SkillID: public.SkillID, SkillName: "公开写作技能", Path: "SKILL.md"}
	writing, err := s.dramaWritingSkill("user", ref, "分镜")
	if err != nil || writing == nil || !strings.Contains(writing.Content, "写作方法") {
		t.Fatalf("ordinary drama skill read: %#v %v", writing, err)
	}
	_, err = s.dramaWritingSkill("user", &DramaSkillRef{SkillID: private.SkillID, SkillName: "他人私有写作", Path: "SKILL.md"}, "分镜")
	assertSkillRuntimeStatus(t, err, 403)
	if empty, err := s.dramaWritingSkill("user", nil, "分镜"); err != nil || empty != nil {
		t.Fatalf("empty selection is not a skill operation: %#v %v", empty, err)
	}

	addPublicSkillForUser(t, s, "user", public.SkillID, public.VersionID)
	prompt, err := s.EcommerceSkillPrompt("user", []string{public.SkillID})
	if err != nil || !strings.Contains(prompt, "写作方法") {
		t.Fatalf("ordinary ecommerce skill prompt: %q %v", prompt, err)
	}
	if _, err := s.EcommerceSkillPrompt("user", []string{private.SkillID}); err == nil {
		t.Fatal("other user's private skill entered the commerce planner")
	}
	// 未加入的公开技能仍不能进入策划正文。
	if _, err := s.EcommerceSkillPrompt("reader", []string{public.SkillID}); err == nil {
		t.Fatal("public skill was usable before installation")
	}
}

// TestOrdinaryUserSkillCapabilitiesDoNotGrantAdministration 验证只读能力不影响后台边界。
func TestOrdinaryUserSkillCapabilitiesDoNotGrantAdministration(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	skillAdministratorFixture(t, db, "author")
	public, err := s.CreateSkill("author", SkillMutationRequest{SkillName: "可见技能", Description: "可见", Instruction: "# 可见", Tag: "others", IsPrivate: false})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SkillDetail("user", public.SkillID); err != nil {
		t.Fatalf("ordinary detail: %v", err)
	}
	if _, err := s.CreateSkill("user", SkillMutationRequest{}); err == nil {
		t.Fatal("ordinary user created a skill")
	}
	if _, err := s.SetSkillAdded("user", public.SkillID, true); err == nil {
		t.Fatal("ordinary user installed a skill")
	}
	if _, err := s.CloudAgentSkillUsage(""); err == nil {
		t.Fatal("anonymous usage read was accepted")
	}
}
