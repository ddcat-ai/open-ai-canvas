package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func TestEnsureTaskProjectActiveRejectsUnknownProject(t *testing.T) {
	svc, db := newTimelineTaskTestService(t)
	if err := db.Create(&model.Project{ID: "proj-a", UserID: "usr-a", Name: "A 项目", Type: "canvas", Status: model.ProjectStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.EcommerceProject{ID: "ecom-b", UserID: "usr-b", Name: "B 电商", Status: "active", DraftJSON: "{}", PlanJSON: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.EcommerceProject{ID: "ecom-a", UserID: "usr-a", Name: "A 电商", Status: "active", DraftJSON: "{}", PlanJSON: "{}"}).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.ensureTaskProjectActive("usr-a", "proj-a"); err != nil {
		t.Fatalf("owner project should be accepted: %v", err)
	}
	if err := svc.ensureTaskProjectActive("usr-b", "ecom-b"); err != nil {
		t.Fatalf("owner ecommerce project should be accepted: %v", err)
	}

	for _, projectID := range []string{"proj-a", "ecom-a", "no-such-project"} {
		err := svc.ensureTaskProjectActive("usr-b", projectID)
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 404 {
			t.Fatalf("ensureTaskProjectActive(usr-b, %q) = %v, want 404", projectID, err)
		}
	}
}
