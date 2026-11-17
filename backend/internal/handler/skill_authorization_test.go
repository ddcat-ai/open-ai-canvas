package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type skillAuthorizationFixtureData struct {
	router   *gin.Engine
	db       *gorm.DB
	public   *service.SkillItem
	private  *service.SkillItem
	adminID  string
	memberID string
}

func newSkillAuthorizationFixture(t *testing.T) skillAuthorizationFixtureData {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "authorization.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&model.User{}, &model.UserIdentity{}, &model.AuthSession{},
		&model.Skill{}, &model.SkillVersion{}, &model.SkillFile{}, &model.UserSkillState{}, &model.BuiltinSkillTombstone{},
		&model.CloudAgentExecution{}, &model.CloudAgentEventRecord{},
		&model.SkillLibraryCategory{},
		&model.SkillCurationSetting{}, &model.SkillCurationRoot{}, &model.SkillCurationRootAssignment{}, &model.SkillCurationCategory{}, &model.SkillCurationAssignment{},
	); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SkillCurationSetting{ID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	for _, actor := range []model.User{
		{ID: "skill-admin", Username: "skill-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive},
		{ID: "skill-member", Username: "skill-member", Role: model.UserRoleUser, Status: model.UserStatusActive},
	} {
		if err := db.Create(&actor).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.AuthSession{ID: actor.ID, UserID: actor.ID, TokenHash: auth.HashToken("skill-access-token"), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(repository.New(db), dir)
	t.Cleanup(func() { _ = svc.Close() })
	public, err := svc.CreateSkill("skill-admin", service.SkillMutationRequest{SkillName: "公开技能", Description: "公开的创作方法", Instruction: "# 公开技能\n\n分镜正文", Tag: "creative"})
	if err != nil {
		t.Fatal(err)
	}
	private, err := svc.CreateSkill("skill-admin", service.SkillMutationRequest{SkillName: "私有技能", Description: "私有", Instruction: "# 私有技能\n\n保密正文", Tag: "creative", IsPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.UserSkillState{ID: "member-added", UserID: "skill-member", SkillID: public.SkillID, Added: true}).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	api := router.Group("/api")
	RegisterSkillRoutes(api, svc)
	RegisterAdminSkillRoutes(api, svc)
	RegisterAgentRoutes(api, svc)
	RegisterEcommerceRoutes(api, svc)
	return skillAuthorizationFixtureData{router: router, db: db, public: public, private: private, adminID: "skill-admin", memberID: "skill-member"}
}

// skillAuthorizationFixture keeps the two-value shape used by other handler tests.
func skillAuthorizationFixture(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	fixture := newSkillAuthorizationFixture(t)
	return fixture.router, fixture.db
}

type skillBodyReadProbe struct{ read bool }

func (b *skillBodyReadProbe) Read(_ []byte) (int, error) {
	b.read = true
	return 0, io.EOF
}

func skillAuthorizationRequest(router *gin.Engine, method, target, actor string, body io.Reader) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, body)
	req.Header.Set("Content-Type", "application/json")
	if actor != "" {
		req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: actor + ".skill-access-token"})
	}
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	return out
}

func TestSkillReadRoutesAllowAnyLoggedInUser(t *testing.T) {
	fixture := newSkillAuthorizationFixture(t)
	id := fixture.public.SkillID
	reads := []struct {
		method string
		target string
	}{
		{http.MethodGet, "/api/skills"},
		{http.MethodGet, "/api/skills/added"},
		{http.MethodGet, "/api/skills/library-categories"},
		{http.MethodGet, "/api/skills/recommendations"},
		{http.MethodGet, "/api/skills/curation"},
		{http.MethodGet, "/api/skills/" + id},
		{http.MethodGet, "/api/skills/" + id + "/files"},
		{http.MethodGet, "/api/skills/" + id + "/file?path=SKILL.md"},
		{http.MethodGet, "/api/skills/" + id + "/file/raw?path=SKILL.md"},
		{http.MethodGet, "/api/skills/" + id + "/bundle"},
		{http.MethodGet, "/api/skills/" + id + "/search?q=分镜"},
		{http.MethodPost, "/api/skills/" + id + "/like"},
		{http.MethodDelete, "/api/skills/" + id + "/like"},
		{http.MethodGet, "/api/agent/skills/usage"},
		{http.MethodPost, "/api/ecommerce/skills/prompt"},
	}
	for _, route := range reads {
		key := route.method + " " + route.target
		t.Run(key+"/anonymous", func(t *testing.T) {
			probe := &skillBodyReadProbe{}
			out := skillAuthorizationRequest(fixture.router, route.method, route.target, "", probe)
			if out.Code != http.StatusUnauthorized {
				t.Fatalf("status=%d, want 401; body=%s", out.Code, out.Body.String())
			}
			var envelope struct {
				Code int `json:"code"`
			}
			if err := json.Unmarshal(out.Body.Bytes(), &envelope); err != nil || envelope.Code == 0 {
				t.Fatalf("permission denial must be a failed API envelope: %s", out.Body.String())
			}
		})
		t.Run(key+"/member", func(t *testing.T) {
			out := skillAuthorizationRequest(fixture.router, route.method, route.target, fixture.memberID, strings.NewReader(`{"skillIds":[]}`))
			if out.Code != http.StatusOK {
				t.Fatalf("ordinary user read status=%d, want 200; body=%s", out.Code, out.Body.String())
			}
		})
	}
	// 平台预设目录本身不含用户数据，保持匿名只读（与改动前一致）。
	for _, actor := range []string{"", fixture.memberID, fixture.adminID} {
		if out := skillAuthorizationRequest(fixture.router, http.MethodGet, "/api/skills/presets", actor, nil); out.Code != http.StatusOK || !strings.Contains(out.Body.String(), `"presets"`) {
			t.Fatalf("presets actor=%q: %d %s", actor, out.Code, out.Body.String())
		}
	}
	// Agent 使用统计只返回调用者自己的记录。
	out := skillAuthorizationRequest(fixture.router, http.MethodGet, "/api/agent/skills/usage", fixture.memberID, nil)
	if out.Code != http.StatusOK {
		t.Fatalf("member skill usage: %d %s", out.Code, out.Body.String())
	}
}

func TestSkillPrivateOwnershipAndAgentModeBoundaries(t *testing.T) {
	fixture := newSkillAuthorizationFixture(t)
	privateID := fixture.private.SkillID
	// 他人私有技能不因登录而可见：详情、文件清单、文件正文、原始文件、bundle 全部 403。
	for _, target := range []string{
		"/api/skills/" + privateID,
		"/api/skills/" + privateID + "/files",
		"/api/skills/" + privateID + "/file?path=SKILL.md",
		"/api/skills/" + privateID + "/file/raw?path=SKILL.md",
		"/api/skills/" + privateID + "/bundle",
	} {
		if out := skillAuthorizationRequest(fixture.router, http.MethodGet, target, fixture.memberID, nil); out.Code != http.StatusForbidden {
			t.Fatalf("other user's private skill leaked at %s: %d %s", target, out.Code, out.Body.String())
		}
	}
	// 作者本人仍可读取自己的私有技能；管理员控制台也不是普通读接口。
	if out := skillAuthorizationRequest(fixture.router, http.MethodGet, "/api/skills/"+privateID, fixture.adminID, nil); out.Code != http.StatusOK {
		t.Fatalf("owner admin private detail: %d %s", out.Code, out.Body.String())
	}
	// 他人私有技能在任何写偏好的路径上仍先被可见性边界拒绝。
	if out := skillAuthorizationRequest(fixture.router, http.MethodPatch, "/api/skills/"+privateID+"/agent-mode", fixture.memberID, strings.NewReader(`{"mode":"manual"}`)); out.Code != http.StatusForbidden {
		t.Fatalf("agent mode on other user's private skill: %d %s", out.Code, out.Body.String())
	}
	if out := skillAuthorizationRequest(fixture.router, http.MethodPatch, "/api/skills/"+fixture.public.SkillID+"/agent-mode", fixture.memberID, strings.NewReader(`{"mode":"manual"}`)); out.Code != http.StatusOK {
		t.Fatalf("agent mode on added skill: %d %s", out.Code, out.Body.String())
	}
}

func TestSkillWriteRoutesRejectNonAdminsBeforeReadingInput(t *testing.T) {
	fixture := newSkillAuthorizationFixture(t)
	critical := map[string]bool{
		"POST /api/skills/install":                             false,
		"POST /api/skills/install/github":                      false,
		"POST /api/skills":                                     false,
		"PUT /api/skills/:id":                                  false,
		"DELETE /api/skills/:id":                               false,
		"PUT /api/skills/:id/files":                            false,
		"POST /api/skills/:id/sync":                            false,
		"POST /api/skills/:id/add":                             false,
		"DELETE /api/skills/:id/add":                           false,
		"POST /api/skills/library-categories":                  false,
		"DELETE /api/skills/library-categories/:id":            false,
		"POST /api/skills/recommendations/:industryId/install": false,
		"PATCH /api/skills/:id/library-category":               false,
		"GET /api/admin/skills":                                false,
		"GET /api/admin/skills/:id":                            false,
		"PUT /api/admin/skills/:id":                            false,
		"PATCH /api/admin/skills/:id/status":                   false,
		"DELETE /api/admin/skills/:id":                         false,
		"GET /api/admin/skills/:id/files":                      false,
		"PUT /api/admin/skills/:id/files":                      false,
		"GET /api/admin/skills/:id/file":                       false,
		"GET /api/admin/skills/:id/file/raw":                   false,
		"GET /api/admin/skill-curation":                        false,
		"PUT /api/admin/skill-curation":                        false,
		"GET /api/admin/ecommerce/skills":                      false,
		"POST /api/admin/ecommerce/skills/install":             false,
		"POST /api/admin/ecommerce/skills/install/github":      false,
		"PATCH /api/admin/ecommerce/skills/:id/name":           false,
		"PATCH /api/admin/ecommerce/skills/:id":                false,
	}
	registered := map[string]bool{}
	for _, route := range fixture.router.Routes() {
		key := route.Method + " " + route.Path
		registered[key] = true
		covered, required := critical[key]
		if !required {
			continue
		}
		if covered {
			t.Fatalf("duplicate route registration: %s", key)
		}
		critical[key] = true
		target := strings.NewReplacer(":industryId", "drama", ":id", "legacy-owned-skill").Replace(route.Path)
		for _, actor := range []struct {
			id     string
			status int
		}{{"", http.StatusUnauthorized}, {fixture.memberID, http.StatusForbidden}} {
			t.Run(key+"/"+actor.id, func(t *testing.T) {
				probe := &skillBodyReadProbe{}
				out := skillAuthorizationRequest(fixture.router, route.Method, target, actor.id, probe)
				if out.Code != actor.status {
					t.Fatalf("status=%d, want %d; body=%s", out.Code, actor.status, out.Body.String())
				}
				if probe.read {
					t.Fatal("unauthorized skill request consumed its body")
				}
				var envelope struct {
					Code int `json:"code"`
				}
				if err := json.Unmarshal(out.Body.Bytes(), &envelope); err != nil || envelope.Code == 0 {
					t.Fatalf("permission denial must be a failed API envelope: %s", out.Body.String())
				}
			})
		}
	}
	for route, covered := range critical {
		if !covered {
			if !registered[route] {
				t.Errorf("required permission route is not registered: %s", route)
			} else {
				t.Errorf("missing required permission case: %s", route)
			}
		}
	}
}

func TestSkillRoutesAllowAdministratorWritesAndRejectAfterDemotion(t *testing.T) {
	fixture := newSkillAuthorizationFixture(t)
	body := `{"skillName":"管理员新建","description":"管理端","instruction":"# 管理员新建\n\n正文","tag":"creative"}`
	if out := skillAuthorizationRequest(fixture.router, http.MethodPost, "/api/skills", fixture.adminID, strings.NewReader(body)); out.Code != http.StatusOK {
		t.Fatalf("admin create: %d %s", out.Code, out.Body.String())
	}
	if err := fixture.db.Model(&model.User{}).Where("id = ?", fixture.adminID).Update("role", model.UserRoleUser).Error; err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		method string
		target string
		body   string
		status int
	}{
		{http.MethodPost, "/api/skills", body, http.StatusForbidden},
		{http.MethodPost, "/api/skills/" + fixture.public.SkillID + "/add", "{}", http.StatusForbidden},
		{http.MethodPut, "/api/skills/" + fixture.public.SkillID, body, http.StatusForbidden},
		{http.MethodDelete, "/api/skills/" + fixture.public.SkillID, "", http.StatusForbidden},
		{http.MethodGet, "/api/admin/skills", "", http.StatusForbidden},
		{http.MethodGet, "/api/skills/" + fixture.public.SkillID, "", http.StatusOK},
		{http.MethodGet, "/api/skills", "", http.StatusOK},
	} {
		out := skillAuthorizationRequest(fixture.router, test.method, test.target, fixture.adminID, strings.NewReader(test.body))
		if out.Code != test.status {
			t.Fatalf("%s %s after demotion: %d want %d; body=%s", test.method, test.target, out.Code, test.status, out.Body.String())
		}
	}
}

func TestAgentCapabilitiesAdvertiseSkillsToEveryLoggedInUser(t *testing.T) {
	fixture := newSkillAuthorizationFixture(t)
	for _, actor := range []string{fixture.adminID, fixture.memberID} {
		out := skillAuthorizationRequest(fixture.router, http.MethodGet, "/api/agent/capabilities", actor, nil)
		if out.Code != http.StatusOK {
			t.Fatalf("capabilities: %d %s", out.Code, out.Body.String())
		}
		var result struct {
			Data struct {
				Skills bool     `json:"skills"`
				Tools  []string `json:"tools"`
			} `json:"data"`
		}
		if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		foundSkill := false
		for _, name := range result.Data.Tools {
			if strings.HasPrefix(name, "skill_") || name == "skills_load" {
				foundSkill = true
			}
		}
		if !result.Data.Skills || !foundSkill {
			t.Fatalf("logged-in user must see skill capabilities: %#v", result.Data)
		}
	}
	if out := skillAuthorizationRequest(fixture.router, http.MethodGet, "/api/agent/capabilities", "", nil); out.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous capabilities: %d %s", out.Code, out.Body.String())
	}
}
