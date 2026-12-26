package app

import (
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestCanvasTransferInternalPrepareCountsPendingUploads(t *testing.T) {
	svc, _ := canvasTransferTestService(t)
	exported, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "internal"})
	if err != nil {
		t.Fatal(err)
	}
	limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
	day := time.Now().UTC().Format("2006-01-02")
	if err := svc.repo.Create(&model.UploadReservation{ID: "pending", UserID: "bob", Size: limit, Day: day, Kind: model.UploadReservationKindUpload, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: "pending-prepare", Manifest: exported.Manifest}); err == nil || !strings.Contains(err.Error(), "账号文件容量不足") {
		t.Fatalf("PrepareCanvasTransferImport() error = %v, want pending capacity rejection", err)
	}
}

func TestCanvasTransferInternalCommitCountsPendingUploadsAndRollsBack(t *testing.T) {
	for _, test := range []struct {
		name    string
		pending func(limit, fileBytes int64) int64
	}{
		{name: "pending exceeds capacity", pending: func(limit, _ int64) int64 { return limit }},
		{name: "pending fills exact capacity", pending: func(limit, fileBytes int64) int64 { return limit - fileBytes }},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, _ := canvasTransferTestService(t)
			exported, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "internal"})
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := svc.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: "pending-commit", Manifest: exported.Manifest})
			if err != nil {
				t.Fatal(err)
			}
			source, err := svc.repo.ResourceForUser("alice", "transfer-file")
			if err != nil {
				t.Fatal(err)
			}
			limit := gigabytes(defaultRuntimePolicy().Resource.StoredFileGB)
			pendingSize := test.pending(limit, source.Size)
			day := time.Now().UTC().Format("2006-01-02")
			if err := svc.repo.Create(&model.UploadReservation{ID: "competing", UserID: "bob", Size: pendingSize, Day: day, Kind: model.UploadReservationKindUpload, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.CommitCanvasTransferImport("bob", prepared.ID); err == nil || !strings.Contains(err.Error(), "账号文件容量不足") {
				t.Fatalf("CommitCanvasTransferImport() error = %v, want pending capacity rejection", err)
			}
			resources, err := svc.repo.Resources("bob", 10)
			if err != nil || len(resources) != 0 {
				t.Fatalf("cloned resources survived rejection: %+v err=%v", resources, err)
			}
			_, pending, err := svc.repo.UploadStorageSnapshot("bob")
			if err != nil || pending != pendingSize {
				t.Fatalf("pending after rejection=%d want=%d err=%v", pending, pendingSize, err)
			}
		})
	}
}
