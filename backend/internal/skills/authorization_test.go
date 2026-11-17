package skills

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func createSkillTestUser(t *testing.T, db *gorm.DB, id string, role model.UserRole, status model.UserStatus) *model.User {
	t.Helper()
	user := &model.User{ID: id, Username: id, Role: role, Status: status}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	return user
}

func newSkillAuthorizationTest(t *testing.T) (*Service, *gorm.DB, *model.User, *model.User, *SkillItem) {
	t.Helper()
	svc, db, admin := newCurationTest(t)
	if err := db.AutoMigrate(&model.SkillVersion{}, &model.SkillFile{}, &model.BuiltinSkillTombstone{}); err != nil {
		t.Fatal(err)
	}
	member := createSkillTestUser(t, db, "legacy-owner", model.UserRoleUser, model.UserStatusActive)
	created := createEditableSkill(t, svc, admin.ID, false)
	private := createEditableSkill(t, svc, admin.ID, true)
	// 历史普通用户上传的技能：仍然由本人所有，但不再有编辑/管理写权限。
	legacy := &model.Skill{ID: "legacy-skill", OwnerID: member.ID, Name: "Legacy skill", Description: "Old member upload", Instruction: "# Secret legacy content", Tag: "drama", Source: skillSourceUser, SourceType: "markdown", Status: skillStatusEnabled, IsPrivate: true}
	if err := db.Create(legacy).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Skill{}).Where("id = ?", private.SkillID).Update("owner_id", member.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.UserSkillState{ID: "legacy-added", UserID: member.ID, SkillID: created.SkillID, Added: true}).Error; err != nil {
		t.Fatal(err)
	}
	return svc, db, admin, member, created
}

func TestSkillReaderAndAdministratorBoundariesUsePersistedAccount(t *testing.T) {
	svc, db, admin, member, _ := newSkillAuthorizationTest(t)
	createSkillTestUser(t, db, "disabled-admin", model.UserRoleAdmin, model.UserStatusDisabled)
	for _, test := range []struct {
		id      string
		admin   bool
		read    int
		adminOp int
	}{
		{"", false, http.StatusUnauthorized, http.StatusUnauthorized},
		{" \t", false, http.StatusUnauthorized, http.StatusUnauthorized},
		{"missing-user", false, http.StatusUnauthorized, http.StatusUnauthorized},
		{member.ID, false, 0, http.StatusForbidden},
		{"disabled-admin", false, http.StatusForbidden, http.StatusForbidden},
		{admin.ID, true, 0, 0},
	} {
		t.Run(test.id, func(t *testing.T) {
			isAdmin, err := svc.IsAdministrator(test.id)
			if isAdmin != test.admin || appErrorStatus(err) != test.read || (test.read == 0 && err != nil) {
				t.Fatalf("IsAdministrator = %v, %v; want %v / %d", isAdmin, err, test.admin, test.read)
			}
			if got := appErrorStatus(svc.RequireReader(test.id)); got != test.read {
				t.Fatalf("RequireReader = %v; want %d", got, test.read)
			}
			if got := appErrorStatus(svc.RequireAdministrator(test.id)); got != test.adminOp {
				t.Fatalf("RequireAdministrator = %v; want %d", got, test.adminOp)
			}
		})
	}
	injected := errors.New("user repository unavailable")
	if err := db.Callback().Query().Before("gorm:query").Register("skill-user-failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "users" {
			tx.AddError(injected)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Callback().Query().Remove("skill-user-failure") })
	if _, err := svc.IsAdministrator(admin.ID); !errors.Is(err, injected) {
		t.Fatalf("lost repository error: %v", err)
	}
	if err := svc.RequireReader(admin.ID); !errors.Is(err, injected) {
		t.Fatalf("reader swallowed repository error: %v", err)
	}
	if err := svc.RequireAdministrator(admin.ID); !errors.Is(err, injected) {
		t.Fatalf("lost repository error: %v", err)
	}
	if _, err := svc.SkillDetail(admin.ID, "anything"); !errors.Is(err, injected) {
		t.Fatalf("detail swallowed repository error: %v", err)
	}
}

func TestOrdinaryUserCanReadAndUseSkills(t *testing.T) {
	svc, _, _, member, created := newSkillAuthorizationTest(t)
	// 公开技能：任意登录用户可浏览详情、读取文件与正文。
	detail, err := svc.SkillDetail(member.ID, created.SkillID)
	if err != nil || detail.SkillID != created.SkillID {
		t.Fatalf("public detail: %v %v", detail, err)
	}
	if _, err := svc.SkillPackageFiles(member.ID, created.SkillID); err != nil {
		t.Fatalf("public file list: %v", err)
	}
	file, err := svc.SkillPackageFile(member.ID, created.SkillID, "SKILL.md")
	if err != nil || !strings.Contains(file.Content, "把剧本拆成镜头") {
		t.Fatalf("public file: %v %v", file, err)
	}
	if _, _, _, err := svc.SkillPackageRawFile(member.ID, created.SkillID, "SKILL.md"); err != nil {
		t.Fatalf("public raw file: %v", err)
	}
	if _, err := svc.SkillPackageBundle(member.ID, created.SkillID); err != nil {
		t.Fatalf("public bundle: %v", err)
	}
	if _, err := svc.SearchSkillPackage(member.ID, created.SkillID, "分镜"); err != nil {
		t.Fatalf("public search: %v", err)
	}
	// 列表、已加入、分类、推荐、策展目录都对普通登录用户开放。
	if list, err := svc.Skills(member.ID, SkillListRequest{}); err != nil || list == nil {
		t.Fatalf("list: %v %v", list, err)
	}
	added, err := svc.AddedSkills(member.ID)
	if err != nil {
		t.Fatalf("added: %v", err)
	}
	seen := map[string]bool{}
	for _, item := range added {
		seen[item.SkillID] = true
	}
	if !seen[created.SkillID] || !seen["legacy-skill"] {
		t.Fatalf("added skills missing own/installed entries: %#v", added)
	}
	if _, err := svc.SkillLibraryCategories(member.ID, "mine"); err != nil {
		t.Fatalf("library categories: %v", err)
	}
	if _, err := svc.SkillRecommendations(member.ID); err != nil {
		t.Fatalf("recommendations: %v", err)
	}
	if _, err := svc.SkillCuration(&model.User{ID: member.ID, Role: model.UserRoleUser}, false); err != nil {
		t.Fatalf("public curation: %v", err)
	}
	// Agent 技能目录、检索、使用记录：只覆盖本人已加入/自建技能。
	catalog, err := svc.AgentSkillCatalog(member.ID)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	catalogIDs := map[string]bool{}
	for _, entry := range catalog {
		catalogIDs[entry.SkillID] = true
	}
	if !catalogIDs[created.SkillID] {
		t.Fatalf("catalog missing installed skill: %#v", catalog)
	}
	if entries, err := svc.AgentSkillCatalogByIDs(member.ID, []string{created.SkillID}); err != nil || len(entries) != 1 {
		t.Fatalf("catalog by ids: %#v %v", entries, err)
	}
	if _, err := svc.MarketSkillCatalog(member.ID); err != nil {
		t.Fatalf("market catalog: %v", err)
	}
	if err := svc.RecordSkillAgentUse(member.ID, []string{created.SkillID}); err != nil {
		t.Fatalf("agent use: %v", err)
	}
	// 本人已加入技能的偏好（收藏、Agent 使用方式）仍属于「使用」而不是管理。
	if _, err := svc.SetSkillLiked(member.ID, created.SkillID, true); err != nil {
		t.Fatalf("like: %v", err)
	}
	if _, err := svc.SetSkillAgentMode(member.ID, created.SkillID, "manual"); err != nil {
		t.Fatalf("agent mode: %v", err)
	}
	// 本人历史私有技能仍可读取；管理写操作仍然拒绝。
	if detail, err := svc.SkillDetail(member.ID, "legacy-skill"); err != nil || !strings.Contains(detail.Instruction, "Secret legacy content") {
		t.Fatalf("own private detail: %v %v", detail, err)
	}
}

func TestOrdinaryUserCannotManageSkills(t *testing.T) {
	svc, _, _, member, created := newSkillAuthorizationTest(t)
	// 管理写路径必须在读取/解析任何内容前拒绝，且不得触发技能数据读取或外部网络。
	originalTransport := http.DefaultTransport
	var requests int
	http.DefaultTransport = githubRoundTripFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, errors.New("unauthorized network access")
	})
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	forged := &model.User{ID: member.ID, Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	operations := []struct {
		name string
		run  func() error
	}{
		{"create", func() error { _, e := svc.CreateSkill(member.ID, SkillMutationRequest{}); return e }},
		{"update", func() error { _, e := svc.UpdateSkill(member.ID, "legacy-skill", SkillMutationRequest{}); return e }},
		{"delete", func() error { return svc.DeleteSkill(member.ID, "legacy-skill") }},
		{"add", func() error { _, e := svc.SetSkillAdded(member.ID, created.SkillID, true); return e }},
		{"remove", func() error { _, e := svc.SetSkillAdded(member.ID, created.SkillID, false); return e }},
		{"file-edit", func() error {
			_, e := svc.EditSkillPackageFiles(member.ID, "legacy-skill", SkillPackageEditRequest{})
			return e
		}},
		// Header 无法打开/解析：403 证明门禁先于文件读取与网络访问。
		{"upload-before-open", func() error {
			_, e := svc.InstallSkillUpload(member.ID, "zip", &multipart.FileHeader{Filename: "skill.zip", Size: 12}, SkillInstallRequest{})
			return e
		}},
		{"upload-before-parse", func() error {
			_, e := svc.InstallSkillUpload(member.ID, "invalid", nil, SkillInstallRequest{})
			return e
		}},
		{"github-install", func() error {
			_, e := svc.InstallGitHubSkill(member.ID, SkillGitHubInstallRequest{URL: "https://github.com/owner/repo"})
			return e
		}},
		{"github-discover", func() error {
			_, e := svc.DiscoverGitHubSkills(context.Background(), member.ID, SkillGitHubDiscoverRequest{URL: "https://github.com/owner/repo"})
			return e
		}},
		{"github-invalid-url", func() error {
			_, e := svc.InstallGitHubSkill(member.ID, SkillGitHubInstallRequest{URL: "invalid"})
			return e
		}},
		{"github-sync", func() error { _, e := svc.SyncGitHubSkill(member.ID, "legacy-skill"); return e }},
		{"recommendation-install", func() error {
			_, e := svc.InstallSkillRecommendations(member.ID, "drama", SkillRecommendationInstallRequest{})
			return e
		}},
		{"category-create-forged-admin", func() error {
			_, e := svc.CreateSkillLibraryCategory(forged, SkillLibraryCategoryMutationRequest{Name: "Personal"})
			return e
		}},
		{"category-create", func() error {
			_, e := svc.CreateSkillLibraryCategory(&model.User{ID: member.ID, Role: model.UserRoleUser}, SkillLibraryCategoryMutationRequest{Name: "Personal"})
			return e
		}},
		{"category-delete", func() error { return svc.DeleteSkillLibraryCategory(forged, "old-category") }},
		{"category-assign", func() error { _, e := svc.SetSkillLibraryCategory(member.ID, created.SkillID, ""); return e }},
		{"curation-admin-read", func() error { _, e := svc.SkillCuration(forged, true); return e }},
		{"curation-write", func() error { _, e := svc.UpdateSkillCuration(forged, SkillCurationUpdate{}, ""); return e }},
		{"builtin-delete", func() error { return svc.DeleteBuiltinSkill(forged, "legacy-skill") }},
		{"admin-list", func() error { _, e := svc.AdminSkills(forged, AdminSkillListRequest{}); return e }},
		{"admin-detail", func() error { _, e := svc.AdminSkillDetail(forged, "legacy-skill"); return e }},
		{"admin-update", func() error {
			_, e := svc.AdminUpdateSkillInfo(forged, "legacy-skill", AdminSkillInfoRequest{})
			return e
		}},
		{"admin-enable", func() error { _, e := svc.AdminSetSkillEnabled(forged, "legacy-skill", true); return e }},
		{"admin-delete", func() error { _, e := svc.AdminDeleteSkill(forged, "legacy-skill"); return e }},
		{"admin-files", func() error { _, e := svc.AdminSkillPackageFiles(forged, "legacy-skill"); return e }},
		{"admin-file", func() error { _, e := svc.AdminSkillPackageFile(forged, "legacy-skill", "SKILL.md"); return e }},
		{"admin-raw", func() error { _, _, _, e := svc.AdminSkillPackageRawFile(forged, "legacy-skill", "SKILL.md"); return e }},
		{"admin-edit", func() error {
			_, e := svc.AdminEditSkillPackageFiles(forged, "legacy-skill", SkillPackageEditRequest{})
			return e
		}},
	}
	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) { requireAppError(t, operation.run(), http.StatusForbidden, kernel.ReasonForbidden) })
	}
	if requests != 0 {
		t.Fatalf("unauthorized side effects: HTTP=%d", requests)
	}
}

func TestPrivateSkillOwnershipBoundary(t *testing.T) {
	svc, db, admin, member, _ := newSkillAuthorizationTest(t)
	// 管理员的私有技能：普通用户 403；管理员本人可见；管理员控制台可读任意状态。
	private := createEditableSkill(t, svc, admin.ID, true)
	if _, err := svc.SkillDetail(member.ID, private.SkillID); appErrorStatus(err) != http.StatusForbidden {
		t.Fatalf("member read other private skill: %v", err)
	}
	if _, err := svc.SkillPackageFile(member.ID, private.SkillID, "SKILL.md"); appErrorStatus(err) != http.StatusForbidden {
		t.Fatalf("member read other private file: %v", err)
	}
	if _, err := svc.SkillDetail(admin.ID, private.SkillID); err != nil {
		t.Fatalf("owner admin detail: %v", err)
	}
	// 提升为管理员也不会解锁他人私有正文：正文归属只按作者判断。
	if err := db.Model(&model.User{}).Where("id = ?", member.ID).Update("role", model.UserRoleAdmin).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SkillDetail(member.ID, private.SkillID); appErrorStatus(err) != http.StatusForbidden {
		t.Fatalf("promoted admin read other private skill: %v", err)
	}
	if _, err := svc.AdminSkillDetail(&model.User{ID: member.ID}, private.SkillID); err != nil {
		t.Fatalf("persisted admin console read: %v", err)
	}
}

func TestActiveAdministratorSkillLifecycleAndIsolation(t *testing.T) {
	svc, db, admin, _, created := newSkillAuthorizationTest(t)
	other := createSkillTestUser(t, db, "other-admin", model.UserRoleAdmin, model.UserStatusActive)
	private := createEditableSkill(t, svc, admin.ID, true)
	_, err := svc.SkillDetail(other.ID, private.SkillID)
	requireAppError(t, err, http.StatusForbidden, kernel.ReasonForbidden)
	_, err = svc.UpdateSkill(other.ID, created.SkillID, SkillMutationRequest{})
	requireAppError(t, err, http.StatusForbidden, kernel.ReasonForbidden)
	if _, err := svc.SetSkillAdded(other.ID, created.SkillID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetSkillAgentMode(other.ID, created.SkillID, "manual"); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordSkillAgentUse(other.ID, []string{created.SkillID}); err != nil {
		t.Fatal(err)
	}
	if rows, err := svc.AddedSkills(other.ID); err != nil || len(rows) != 1 {
		t.Fatalf("added=%v,err=%v", rows, err)
	}
	if rows, err := svc.AgentSkillCatalog(other.ID); err != nil || len(rows) != 1 {
		t.Fatalf("catalog=%v,err=%v", rows, err)
	}
	if _, err := svc.AdminSkillDetail(&model.User{ID: other.ID, Role: model.UserRoleUser}, private.SkillID); err != nil {
		t.Fatalf("persisted admin must win over caller role: %v", err)
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("# Uploaded\n\nAdmin uploads a skill.\n"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/skills", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { request.MultipartForm.RemoveAll() })
	installed, err := svc.InstallSkillUpload(admin.ID, "markdown", request.MultipartForm.File["file"][0], SkillInstallRequest{Tag: "drama"})
	if err != nil {
		t.Fatal(err)
	}
	file, err := svc.SkillPackageFile(admin.ID, installed.SkillID, "SKILL.md")
	if err != nil || !strings.Contains(file.Content, "Admin uploads") {
		t.Fatalf("file=%v,err=%v", file, err)
	}
	if err := svc.DeleteSkill(admin.ID, installed.SkillID); err != nil {
		t.Fatal(err)
	}

	recommendations, err := loadSkillRecommendations()
	if err != nil {
		t.Fatal(err)
	}
	industry := recommendations.Industries[0]
	seed := industry.Skills[0]
	if err := db.Create(&model.Skill{ID: seed.SkillID, OwnerID: "system", Name: "Recommendation", Description: "Builtin", Instruction: "# Builtin", Status: skillStatusEnabled, Source: 3, SourceType: "builtin", CurrentVersionID: "recommendation-version"}).Error; err != nil {
		t.Fatal(err)
	}
	if result, err := svc.SkillRecommendations(admin.ID); err != nil || len(result.Industries) == 0 {
		t.Fatalf("recommendations=%v err=%v", result, err)
	}
	result, err := svc.InstallSkillRecommendations(admin.ID, industry.IndustryID, SkillRecommendationInstallRequest{SkillIDs: []string{seed.SkillID}})
	if err != nil || len(result.Installed) != 1 {
		t.Fatalf("install recommendation=%v err=%v", result, err)
	}
}

func TestGitHubSyncSkipsOwnersWithoutCurrentActiveAdminAccess(t *testing.T) {
	svc, db, admin, member, _ := newSkillAuthorizationTest(t)
	createSkillTestUser(t, db, "disabled-owner", model.UserRoleAdmin, model.UserStatusDisabled)
	originalTransport := http.DefaultTransport
	requests := 0
	http.DefaultTransport = githubRoundTripFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, errors.New("sync network must not be reached")
	})
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	for _, owner := range []string{member.ID, "disabled-owner", "missing-owner", admin.ID} {
		skill := &model.Skill{ID: "github-" + owner, OwnerID: owner, Name: "Github", Description: "Existing package", SourceType: "github", SourceURL: "https://github.com/owner/repo", Status: skillStatusEnabled, AutoUpdate: true, SyncStatus: "synced", SourceCommit: "old-commit"}
		if err := db.Create(skill).Error; err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(svc.dataDir, "skill-packages", skill.ID, "old.zip")
		if err := os.MkdirAll(filepath.Dir(file), 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("keep original package"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.User{}).Where("id = ?", admin.ID).Update("role", model.UserRoleUser).Error; err != nil {
		t.Fatal(err)
	}
	// Exercise the exact rows and shared sync function used by StartSyncWorker.
	rows, err := svc.repo.AutoUpdatingGitHubSkills()
	if err != nil || len(rows) != 4 {
		t.Fatalf("auto-updating rows=%d err=%v", len(rows), err)
	}
	for index := range rows {
		err := svc.syncGitHubSkillWithContext(context.Background(), &rows[index])
		status := http.StatusForbidden
		if rows[index].OwnerID == "missing-owner" {
			status = http.StatusUnauthorized
		}
		requireAppError(t, err, status, "")
		saved, err := svc.repo.Skill(rows[index].ID)
		if err != nil || saved.SourceCommit != "old-commit" || saved.SyncStatus != "synced" || saved.LastCheckedAt != nil {
			t.Fatalf("sync changed denied owner data: %#v %v", saved, err)
		}
		data, err := os.ReadFile(filepath.Join(svc.dataDir, "skill-packages", rows[index].ID, "old.zip"))
		if err != nil || string(data) != "keep original package" {
			t.Fatalf("old package changed: %q %v", data, err)
		}
	}
	if requests != 0 {
		t.Fatalf("unauthorized sync HTTP requests=%d", requests)
	}
}
