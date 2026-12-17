package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

// The source is red (with a green leader for trim tests), the replacement blue.
// The target moves across the frame and disappears during the third second.
func TestVideoTargetComposite(t *testing.T) {
	bin := requireVideoReplicationFFmpeg(t)
	for _, tc := range []struct {
		name, mode                            string
		sourceMs, startMs, endMs, generatedMs int64
		reject                                bool
	}{
		{"whole", "precise-product", 5000, 0, 0, 5000, false},
		{"fractional", "precise-product", 5800, 0, 0, 5000, false},
		{"trimmed", "precise-person", 8000, 1000, 6800, 5000, false},
		{"wrong-duration", "precise-person", 5800, 0, 0, 4400, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := VideoReplicationParameters{Auto: true, TargetSeconds: 5, ReplaceMode: tc.mode, ReferenceMode: "reference", MaxReferenceVideos: 1, TargetTrackingID: newID(), TrimStartMs: tc.startMs, TrimEndMs: tc.endMs, AudioMode: "mute"}
			_, project, db := videoReplicationAcceptanceProject(t, params, 1)
			svc, _, _, _ := creationTestServiceOnDatabase(t, db)
			owner := project.UserID
			if err := db.Create(&model.User{ID: owner, Username: "composite", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.VideoReplicationAsset{}).Where("project_id = ? AND resource_id = ?", project.ID, "res-video").Update("duration_ms", tc.sourceMs).Error; err != nil {
				t.Fatal(err)
			}
			track := VideoTargetTracking{ID: params.TargetTrackingID, Status: "succeeded", MaskResourceID: "mask", SourceDurationMs: tc.sourceMs, FPS: 10,
				VideoTargetTrackingInput: VideoTargetTrackingInput{ResourceID: "res-video", Kind: "product", StartMs: tc.startMs, EndMs: tc.endMs}}
			if track.EndMs == 0 {
				track.EndMs = tc.sourceMs
			}
			if tc.mode == "precise-person" {
				track.Kind = "person"
				if err := svc.repo.UpdateVideoReplicationProject(owner, project.ID, map[string]any{"video_type": VideoReplicationTypeModel}); err != nil {
					t.Fatal(err)
				}
			}
			if err := svc.saveTargetTracking(owner, &track); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(svc.dataDir, "resources")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			write := func(id, color string, duration int64, filters string) {
				t.Helper()
				path := filepath.Join(dir, id+".mp4")
				input := fmt.Sprintf("color=c=%s:s=160x96:r=10:d=%.3f%s", color, float64(duration)/1000, filters)
				if out, err := exec.Command(bin, "-v", "error", "-f", "lavfi", "-i", input, "-c:v", "libx264", "-threads", "1", "-crf", "0", "-pix_fmt", "yuv420p", path).CombinedOutput(); err != nil {
					t.Fatalf("write %s: %v %s", id, err, out)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if err = db.Create(&model.Resource{ID: id, UserID: owner, Status: model.ResourceStatusReady, Kind: "video", MimeType: "video/mp4", Provider: "local", ObjectKey: filepath.Base(path), Size: info.Size(), DurationMs: duration}).Error; err != nil {
					t.Fatal(err)
				}
			}
			leader := ""
			if tc.startMs > 0 {
				leader = ",drawbox=c=lime:t=fill:enable='lt(t,1)'"
			}
			write("res-video", "red", tc.sourceMs, leader)
			write("edit", "blue", tc.generatedMs, "")
			write("mask", "black", track.EndMs-track.StartMs, ",drawbox=x=16:y=16:w=48:h=64:c=white:t=fill:enable='lt(t,2)',drawbox=x=96:y=16:w=48:h=64:c=white:t=fill:enable='gte(t,3)'")
			ctx := context.Background()
			id, err := svc.compositeVideoTarget(ctx, owner, model.VideoReplicationOutput{ID: newID(), ProjectID: project.ID, UserID: owner, ResourceID: "edit"})
			if tc.reject {
				if err == nil || !strings.Contains(err.Error(), "时长不一致") {
					t.Fatalf("incorrect generation duration accepted: %q, %v", id, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			err = svc.withVideoReplicationResourceFileContext(ctx, owner, id, videoReplicationMaxVideoBytes, func(r *model.Resource, path string) error {
				probe, err := probeVideoReplicationFile(ctx, path)
				if err != nil {
					return err
				}
				if r.DurationMs != 5000 || probe.DurationMs != 5000 {
					t.Errorf("duration metadata=%d file=%d, want 5000", r.DurationMs, probe.DurationMs)
				}
				raw, err := exec.Command(bin, "-v", "error", "-i", path, "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1").Output()
				if err != nil {
					return err
				}
				const stride = 160 * 96 * 3
				if len(raw) != 50*stride {
					return fmt.Errorf("got %d frames, want 50", len(raw)/stride)
				}
				for i := 0; i < 50; i++ {
					for _, x := range []int{40, 80, 120} {
						blue := (i < 20 && x == 40) || (i >= 30 && x == 120)
						offset := i*stride + (48*160+x)*3
						rgb := raw[offset : offset+3]
						if blue && (rgb[2] < 235 || rgb[0] > 20 || rgb[1] > 20) || !blue && (rgb[0] < 235 || rgb[2] > 20 || rgb[1] > 20) {
							return fmt.Errorf("frame %d x=%d RGB=%v: expected blue=%t, unselected pixels must stay red", i, x, rgb, blue)
						}
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
