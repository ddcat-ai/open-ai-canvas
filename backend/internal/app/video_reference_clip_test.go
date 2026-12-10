package app

import (
	"context"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestReferencePreviewSaveAndClip(t *testing.T) {
	requireFFmpegTools(t)
	svc, _ := newVideoLinkTestService(t, videoLinkTestMedia(t))
	ctx := context.Background()
	preview, err := svc.ImportVideoReplicationLinkWithProgress(ctx, "owner", "", VideoReplicationLinkInput{URL: "https://v.kuaishou.com/2Bd8Xx"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Project != nil || preview.AssetID != "" || preview.Source.SizeBytes <= 0 {
		t.Fatalf("unexpected preview %+v", preview)
	}
	id, err := svc.SaveReplicationReference("owner", preview.ResourceID, preview.Source)
	if err != nil {
		t.Fatal(err)
	}
	again, err := svc.SaveReplicationReference("owner", preview.ResourceID, preview.Source)
	if err != nil || again != id {
		t.Fatalf("repeat save %q %v", again, err)
	}
	input := ReferenceClipInput{ResourceID: preview.ResourceID, StartMs: 720, EndMs: 4720}
	if _, err := svc.ClipReplicationReference(ctx, "other", input, nil); err == nil {
		t.Fatal("accepted another user's video")
	}
	last := -1.
	clip, err := svc.ClipReplicationReference(ctx, "owner", input, func(e VideoLinkEvent) {
		if e.Progress < last {
			t.Fatalf("progress decreased %v", e)
		}
		last = e.Progress
	})
	if err != nil {
		t.Fatal(err)
	}
	if last <= 0 || clip.ResourceID == preview.ResourceID || clip.Source.DurationMs < 3950 || clip.Source.DurationMs > 4050 || !clip.Source.HasAudio || clip.Source.Width != 320 || clip.Source.Height != 240 || clip.Source.SizeBytes <= 0 {
		t.Fatalf("invalid excerpt %+v progress %f", clip, last)
	}
	t.Logf("5 s -> %d ms, %dx%d, audio=%v, bytes=%d, encoding progress %.0f%%", clip.Source.DurationMs, clip.Source.Width, clip.Source.Height, clip.Source.HasAudio, clip.Source.SizeBytes, 100*last)
}

func TestReferenceVideoSizeSetting(t *testing.T) {
	svc, _ := newVideoLinkTestService(t, nil)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	checkLimit := func(mb int) {
		t.Helper()
		cfg, err := svc.VideoReplicationConfig()
		if err != nil || cfg.MaxVideoMB != mb {
			t.Fatalf("public config %v: %v", cfg, err)
		}
		expiry := time.Now().Add(time.Minute)
		id := newID()
		if err := svc.ReserveChunkUploadSessionForPurpose("owner", id, int64(mb)<<20, expiry, 2, UploadPurposeReplicationVideo); err != nil {
			t.Fatal(err)
		}
		if err := svc.ReleaseChunkUploadSession("owner", id); err != nil {
			t.Fatal(err)
		}
		if err := svc.ReserveChunkUploadSessionForPurpose("owner", newID(), (int64(mb)<<20)+1, expiry, 2, UploadPurposeReplicationVideo); err == nil {
			t.Fatal("accepted oversized reference video")
		}
	}
	checkLimit(200)
	if _, err := svc.UpdateVideoReplicationSetting(admin, VideoReplicationSetting{MaxVideoMB: 8}); err != nil {
		t.Fatal(err)
	}
	checkLimit(8)
	if _, err := svc.UpdateVideoReplicationSetting(admin, VideoReplicationSetting{MaxReferenceSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	checkLimit(8)
}
