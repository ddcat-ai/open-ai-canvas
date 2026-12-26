package repository

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestCreateRegisteredUserWithRoleOnlyFirstUserBecomesAdmin(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	first := &model.User{ID: "first", Username: "first", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := repo.CreateRegisteredUserWithRole(first, true); err != nil {
		t.Fatal(err)
	}
	second := &model.User{ID: "second", Username: "second", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := repo.CreateRegisteredUserWithRole(second, true); err != nil {
		t.Fatal(err)
	}
	if first.Role != model.UserRoleAdmin || second.Role != model.UserRoleUser {
		t.Fatalf("roles = (%s, %s), want (admin, user)", first.Role, second.Role)
	}
}
