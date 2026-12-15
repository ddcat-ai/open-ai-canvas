package app

import (
	"errors"
	"net/http"
	"testing"

	"yingce/backend/internal/model"
)

func TestEcommerceVideoWriteGatesAndHistory(t *testing.T) {
	s, db, _, _ := ecommerceCreationTestService(t)
	project, err := s.CreateVideoReplicationProject("user", VideoReplicationProjectInput{})
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.repo.CreditAccount("user")
	if err != nil {
		t.Fatal(err)
	}
	workbenchInput := WorkbenchTaskInput{Kind: WorkbenchKindVideo, VideoReplicationProjectID: project.ID, Prompt: "fixture"}
	for _, off := range []string{FeatureEcommerce, FeatureEcommerceVideo, FeatureVideoWorkbench} {
		t.Run(off, func(t *testing.T) {
			features := defaultFeatureAvailability()
			features.EcommerceEnabled = off != FeatureEcommerce
			features.EcommerceVideoEnabled = off != FeatureEcommerceVideo
			features.VideoWorkbenchEnabled = off != FeatureVideoWorkbench
			saveAdmissionFeatures(t, s, features)
			writes := map[string]func() error{
				"create": func() error {
					_, err := s.CreateVideoReplicationProject("user", VideoReplicationProjectInput{})
					return err
				},
				"start": func() error {
					_, err := s.StartVideoReplication("user", project.ID, VideoReplicationStartInput{})
					return err
				},
				"analyze": func() error { _, err := s.StartVideoReplicationAnalysis("user", project.ID, 0); return err },
				"generate": func() error {
					_, err := s.GenerateVideoReplication("user", project.ID, VideoReplicationGenerateInput{}, "")
					return err
				},
				"viral":     func() error { _, err := s.GenerateViralVideo("user", project.ID, ViralGenerateInput{}, ""); return err },
				"workbench": func() error { _, err := s.CreateWorkbenchTask("user", workbenchInput, "", ""); return err },
			}
			for name, write := range writes {
				var appErr *AppError
				if err := write(); !errors.As(err, &appErr) || appErr.Status != http.StatusForbidden {
					t.Fatalf("%s admission: got %v, want forbidden", name, err)
				}
			}
			if off != FeatureVideoWorkbench {
				if _, err := s.VideoReplicationProject("user", project.ID); err != nil {
					t.Fatalf("existing project hidden: %v", err)
				}
				if rows, err := s.VideoReplicationProjects("user", 10, false); err != nil || len(rows) != 1 {
					t.Fatalf("existing list: %v %v", rows, err)
				}
				if err := s.requireTaskGenerationFeatures("user", "", "canvas_video", "", WorkbenchKindVideo, nil); err != nil {
					t.Fatalf("ordinary video tied to commerce: %v", err)
				}
			}
			for _, check := range []struct {
				row  any
				want int64
			}{{&model.VideoReplicationProject{}, 1}, {&model.Task{}, 0}, {&model.BillingOrder{}, 0}, {&model.CreditLedgerEntry{}, 0}} {
				var count int64
				if err := db.Model(check.row).Count(&count).Error; err != nil || count != check.want {
					t.Fatalf("%T after denial: %d want %d, err=%v", check.row, count, check.want, err)
				}
			}
			after, err := s.repo.CreditAccount("user")
			if err != nil || after.AvailableMicrocredits != before.AvailableMicrocredits || after.ReservedMicrocredits != before.ReservedMicrocredits {
				t.Fatalf("balance changed: %+v %v", after, err)
			}
		})
	}
	features := defaultFeatureAvailability()
	features.EcommerceEnabled, features.EcommerceVideoEnabled, features.VideoWorkbenchEnabled = true, true, true
	saveAdmissionFeatures(t, s, features)
	var appErr *AppError
	if _, err := s.CreateWorkbenchTask("other", workbenchInput, "", ""); !errors.As(err, &appErr) || appErr.Status != http.StatusNotFound {
		t.Fatalf("foreign replication project accepted: %v", err)
	}
}
