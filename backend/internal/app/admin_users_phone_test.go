package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

func TestMaskAdminUserPhone(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: ""},
		{name: "normalized", input: "+8613800138000", want: "138****8000"},
		{name: "plain mainland", input: "13800138000", want: "138****8000"},
		{name: "spaces and separators", input: "  +86 138 0013 8000 ", want: "138****8000"},
		{name: "international", input: "+14155552671", want: "141****2671"},
		{name: "short", input: "12345", want: "****2345"},
		{name: "too short", input: "123", want: "****"},
		{name: "not a number", input: "unknown", want: "****"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := maskAdminUserPhone(tc.input); got != tc.want {
				t.Fatalf("maskAdminUserPhone(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestAdminUsersSearchByPhone(t *testing.T) {
	db := newAdminUserTestDB(t)
	actor := model.User{ID: "admin-1", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	member := model.User{ID: "user-1", Username: "member", Phone: "+86" + "1990000" + "1234", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&[]model.User{actor, member}).Error; err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.New(db)}
	for _, keyword := range []string{member.Phone, strings.TrimPrefix(member.Phone, "+86"), "1234"} {
		page, err := svc.AdminUsers(&actor, AdminListQuery{Keyword: keyword})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 1 || len(page.Users) != 1 || page.Users[0].ID != member.ID {
			t.Fatalf("unexpected phone search result: %+v", page)
		}
		encoded, err := json.Marshal(page.Users[0])
		if err != nil || !strings.Contains(string(encoded), `"phone":"`+member.Phone+`"`) {
			t.Fatalf("missing full phone in JSON: %s, err = %v", encoded, err)
		}
	}
	for _, unauthorized := range []*model.User{nil, &member} {
		if page, err := svc.AdminUsers(unauthorized, AdminListQuery{Keyword: member.Phone}); err == nil || page != nil {
			t.Fatal("phone search must require an administrator")
		}
		if detail, err := svc.AdminUserDetail(unauthorized, member.ID); err == nil || detail != nil {
			t.Fatal("user detail must require an administrator")
		}
	}
}

func TestAdminUserDetailReturnsFullPhone(t *testing.T) {
	svc, db, _, _ := creationTestService(t)
	phone := "+86" + "1990000" + "1234"
	if err := db.Model(&model.User{}).Where("id = ?", "user").Update("phone", phone).Error; err != nil {
		t.Fatal(err)
	}
	detail, err := svc.AdminUserDetail(&model.User{Role: model.UserRoleAdmin}, "user")
	if err != nil {
		t.Fatal(err)
	}
	if detail.User.Phone != phone {
		t.Fatalf("detail phone = %q, want full phone", detail.User.Phone)
	}
}

// TestAdminUserMutationsMaskPhone 验证管理端更新和批量停用响应的手机号脱敏。
func TestAdminUserMutationsMaskPhone(t *testing.T) {
	db := newAdminUserTestDB(t)
	actor := model.User{ID: "admin-1", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	member := model.User{ID: "user-1", Username: "member", Phone: "+8613800138000", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&[]model.User{actor, member}).Error; err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.New(db)}

	updated, err := svc.UpdateUser(&actor, member.ID, UpdateUserRequest{DisplayName: "Renamed"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Phone != "138****8000" {
		t.Fatalf("update response phone = %q, want masked phone", updated.Phone)
	}
	var stored model.User
	if err := db.First(&stored, "id = ?", member.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Phone != "+8613800138000" {
		t.Fatalf("update wrote masked phone back to database: %q", stored.Phone)
	}

	disabled, err := svc.BulkDisableUsers(&actor, BulkDisableUsersRequest{UserIDs: []string{member.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(disabled.Users) != 1 || disabled.Users[0].Phone != "138****8000" {
		t.Fatalf("bulk disable response = %+v, want masked phone", disabled.Users)
	}
}

func newAdminUserTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(&model.User{}, &model.CreditAccount{}, &model.PaymentOrder{}, &model.BillingOrder{}, &model.AuthSession{}, &model.AdminAuditEvent{}, &model.TaskTextDelta{}); err != nil {
		t.Fatal(err)
	}
	return db
}
