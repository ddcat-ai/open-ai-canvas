package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestVideoComparisonOwnershipAndCleanup(t *testing.T) {
	s, db := newVideoReplicationTestService(t)
	if err := db.AutoMigrate(&model.Resource{}, &model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true}`}).Error; err != nil {
		t.Fatal(err)
	}
	s.dataDir = t.TempDir()
	project := model.VideoReplicationProject{ID: "comparison-project", UserID: "owner", Title: "Test", ParametersJSON: "{}"}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"reference", "generated"} {
		if err := db.Create(&model.Resource{ID: id, UserID: "owner", Provider: "local", ObjectKey: id + ".mp4", MimeType: "video/mp4", Status: model.ResourceStatusReady}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.VideoReplicationAsset{ID: "reference-asset", ProjectID: project.ID, UserID: "owner", Category: model.VideoReplicationAssetReferenceVideo, ResourceID: "reference"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.VideoReplicationOutput{ID: "comparison-output", ProjectID: project.ID, UserID: "owner", Status: "succeeded", ResourceID: "generated"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ user, output string }{{"", "comparison-output"}, {"intruder", "comparison-output"}, {"owner", "other-project-output"}} {
		if _, err := s.PrepareVideoReplicationComparison(context.Background(), tc.user, project.ID, tc.output); err == nil {
			t.Fatalf("invalid ownership accepted: %+v", tc)
		}
	}
	// Even a project-owned output cannot reference another user's resource.
	if err := db.Model(&model.Resource{}).Where("id = ?", "generated").Update("user_id", "intruder").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.PrepareVideoReplicationComparison(context.Background(), "owner", project.ID, "comparison-output"); err == nil {
		t.Fatal("foreign resource accepted")
	}
	if err := db.Model(&model.Resource{}).Where("id = ?", "generated").Update("user_id", "owner").Error; err != nil {
		t.Fatal(err)
	}
	bin := requireVideoReplicationFFmpeg(t)
	if err := os.MkdirAll(filepath.Join(s.dataDir, "resources"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"reference", "generated"} {
		makeReplicationClip(t, bin, filepath.Join(s.dataDir, "resources", id+".mp4"), 1, 1, true)
	}
	download, err := s.PrepareVideoReplicationComparison(context.Background(), "owner", project.ID, "comparison-output")
	if err != nil {
		t.Fatal(err)
	}
	if probe, err := probeVideoReplicationFile(context.Background(), download.Path); err != nil || !probe.HasAudio || probe.Width != 808 {
		t.Fatalf("comparison: %+v %v", probe, err)
	}
	download.Close()
	if _, err := os.Stat(download.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary export not removed: %v", err)
	}
	ctx := context.Background()
	change := func(status, id string) {
		t.Helper()
		if err := db.Model(&model.VideoReplicationOutput{}).Where("id=?", "comparison-output").Updates(map[string]any{"status": status, "resource_id": id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	forbidden := func(name string) io.Writer { t.Fatalf("started invalid stream %q", name); return nil }
	for _, tc := range []struct{ status, id, user string }{{"checking", "generated", "owner"}, {"failed", "generated", "owner"}, {"quality_failed", "", "owner"}, {"quality_failed", "generated", "intruder"}} {
		change(tc.status, tc.id)
		if err := s.StreamVideoReplicationComparison(ctx, tc.user, project.ID, "comparison-output", forbidden); err == nil {
			t.Fatalf("invalid comparison accepted: %+v", tc)
		}
	}
	change("quality_failed", "generated")
	start := time.Now()
	var stream bytes.Buffer
	var calls int
	err = s.StreamVideoReplicationComparison(ctx, "owner", project.ID, "comparison-output", func(name string) io.Writer {
		calls++
		t.Logf("materialized both sources, probed and received first media bytes at %s", time.Since(start))
		if name != "Test-对比.mp4" {
			t.Fatalf("bad name %q", name)
		}
		if err := s.StreamVideoReplicationComparison(ctx, "owner", project.ID, "comparison-output", forbidden); err == nil {
			t.Fatal("concurrent comparison admitted")
		}
		return &stream
	})
	if err != nil || calls != 1 || !bytes.Contains(stream.Bytes(), []byte("moof")) {
		t.Fatalf("stream=%d calls=%d err=%v", stream.Len(), calls, err)
	}
	var result model.VideoReplicationOutput
	if err := db.First(&result, "id = ?", "comparison-output").Error; err != nil || result.Status != "quality_failed" {
		t.Fatalf("altered review status %+v %v", result, err)
	}
	change("succeeded", "generated")
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	err = s.StreamVideoReplicationComparison(cancelled, "owner", project.ID, "comparison-output", func(name string) io.Writer { cancel(); return io.Discard })
	if !errors.Is(err, context.Canceled) || len(videoComparisonSlot) != 0 {
		t.Fatalf("cancel: %v, active slots %d", err, len(videoComparisonSlot))
	}
	if err := os.WriteFile(filepath.Join(s.dataDir, "resources", "generated.mp4"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.StreamVideoReplicationComparison(ctx, "owner", project.ID, "comparison-output", forbidden); err == nil || len(videoComparisonSlot) != 0 {
		t.Fatal("invalid source was streamed or retained lock")
	}
	var count int64
	if err := db.Model(&model.VideoReplicationOutput{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("export mutated output versions: %d %v", count, err)
	}
}
