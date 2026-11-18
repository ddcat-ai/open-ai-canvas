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

// TestAdminUsersMasksPhone 守住管理列表只下发脱敏手机号，且脱敏不写回数据库。
func TestAdminUsersMasksPhone(t *testing.T) {
	db := newAdminUserTestDB(t)
	actor := model.User{ID: "admin-1", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	member := model.User{ID: "user-1", Username: "member", DisplayName: "Member", Phone: "+8613800138000", Role: model.UserRoleUser, Status: model.UserStatusActive}
	withoutPhone := model.User{ID: "user-2", Username: "no-phone", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&[]model.User{actor, member, withoutPhone}).Error; err != nil {
		t.Fatal(err)
	}

	page, err := (&Service{repo: repository.New(db)}).AdminUsers(&actor, AdminListQuery{Page: 1, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Users) != 3 {
		t.Fatalf("users = %d, want 3", len(page.Users))
	}
	byID := make(map[string]AdminUser, len(page.Users))
	for _, item := range page.Users {
		byID[item.ID] = item
	}
	if got := byID[member.ID].Phone; got != "138****8000" {
		t.Fatalf("masked phone = %q, want %q", got, "138****8000")
	}
	if got := byID[withoutPhone.ID].Phone; got != "" {
		t.Fatalf("empty phone = %q, want empty", got)
	}

	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(encoded); strings.Contains(text, "13800138000") || strings.Contains(text, "8613800138000") {
		t.Fatalf("admin user list leaks full phone: %s", text)
	}
	if text := string(encoded); !strings.Contains(text, `"phone":"138****8000"`) {
		t.Fatalf("admin user list missing masked phone: %s", text)
	}

	var stored model.User
	if err := db.First(&stored, "id = ?", member.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Phone != "+8613800138000" {
		t.Fatalf("stored phone = %q, want original full phone", stored.Phone)
	}

	if _, err := (&Service{repo: repository.New(db)}).AdminUsers(&member, AdminListQuery{Page: 1, Limit: 20}); err == nil {
		t.Fatal("AdminUsers() by non-admin error = nil")
	}
}

// TestAdminUserMutationsMaskPhone 管理端更新/批量停用结果会回填列表，同样只能带脱敏手机号。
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
