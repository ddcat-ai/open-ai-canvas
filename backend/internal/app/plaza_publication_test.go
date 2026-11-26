package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestPlazaCandidatePublicationLifecycle(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: "file:plaza-publication?mode=memory&cache=shared&_foreign_keys=on"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err = db.AutoMigrate(&model.Resource{}, &model.PlazaCandidate{}, &model.PlazaWork{}, &model.PlazaWorkResource{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.New(db)}
	admin := &model.User{ID: "editor", Role: model.UserRoleAdmin}
	visitor := &model.User{ID: "visitor"}
	sourceID := "89be18f0758140a7b59e29f7c8f688e1"
	candidate := PlazaCandidateInput{SourceID: sourceID, Title: "测试成片", Author: "联合作者", SourceURL: "https://www.liblib.tv/detail/" + sourceID, MediaURL: "https://libtv-res.liblib.art/sample.mp4", CoverURL: "https://libtv-res.liblib.art/sample.jpg"}
	if _, _, err := svc.ImportPlazaCandidates(visitor, []PlazaCandidateInput{candidate}); err == nil {
		t.Fatal("unauthorized import")
	}
	candidateInvalid := candidate
	candidateInvalid.SourceURL = "https://www.liblib.tv/detail/invalid"
	if _, _, err := svc.ImportPlazaCandidates(admin, []PlazaCandidateInput{candidate, candidateInvalid}); err == nil {
		t.Fatal("invalid candidate accepted")
	}
	count, err := svc.repo.CountPlazaCandidates()
	if err != nil || count != 0 {
		t.Fatalf("partial import: %v %v", count, err)
	}
	for i, want := range []int64{1, 0} {
		created, total, err := svc.ImportPlazaCandidates(admin, []PlazaCandidateInput{candidate, candidate})
		if err != nil || created != want || total != 1 {
			t.Fatalf("import %d: %d/%d %v", i, created, total, err)
		}
	}
	candidates, err := svc.PlazaCandidates(admin)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("%v %v", candidates, err)
	}
	work, err := svc.PlazaCandidateDraft(admin, candidates[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := svc.PlazaCandidateDraft(admin, candidates[0].ID)
	if err != nil || again.ID != work.ID {
		t.Fatalf("duplicate or error on retry: %v", err)
	}
	input := PlazaSubmission{Title: work.Title, SourceURL: work.SourceURL, Author: work.Author, SourcePlatform: "LibTV", Category: "短片", MediaType: "video", DisplayConsent: true, RightsNote: "测试展示授权编号"}
	if _, err := svc.SubmitPlazaWork(visitor, work.ID, input); err == nil {
		t.Fatal("non-owner changed draft")
	}
	if _, err := svc.SubmitPlazaWork(admin, work.ID, input); err != nil {
		t.Fatal(err)
	}
	if items, err := svc.PublicPlazaWorks(); err != nil || len(items) != 0 {
		t.Fatalf("pending leak: %v %v", items, err)
	}
	if _, err := svc.PublicPlazaDetail(work.ID); err == nil {
		t.Fatal("pending detail leak")
	}
	if _, err := svc.ReviewPlazaWork(visitor, work.ID, PlazaReview{Action: "approve"}); err == nil {
		t.Fatal("non-admin published")
	}
	if _, err := svc.ReviewPlazaWork(admin, work.ID, PlazaReview{Action: "return", Note: "请补正署名"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SubmitPlazaWork(admin, work.ID, input); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReviewPlazaWork(admin, work.ID, PlazaReview{Action: "approve", AllowRemix: true}); err == nil {
		t.Fatal("unauthorized remix")
	}
	if _, err := svc.ReviewPlazaWork(admin, work.ID, PlazaReview{Action: "approve"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReviewPlazaWork(admin, work.ID, PlazaReview{Action: "feature"}); err != nil {
		t.Fatal(err)
	}
	items, err := svc.PublicPlazaWorks()
	if err != nil || len(items) != 1 || !items[0].Featured || items[0].RemixEnabled {
		t.Fatalf("public result: %v %v", items, err)
	}
	raw, _ := json.Marshal(items)
	for _, secret := range []string{"rightsNote", "snapshot", "submitterId", "candidateId", input.RightsNote} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("private field: %s", secret)
		}
	}
	if _, err := svc.ReviewPlazaWork(admin, work.ID, PlazaReview{Action: "unpublish"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublicPlazaDetail(work.ID); err == nil {
		t.Fatal("unpublished detail leak")
	}
	audit, number, err := svc.repo.AdminAuditEvents("plaza_work", work.ID, 10, 0)
	if err != nil || number != 4 || len(audit) != 4 {
		t.Fatal(fmt.Sprintf("audit count %v %v %v", len(audit), number, err))
	}
}
