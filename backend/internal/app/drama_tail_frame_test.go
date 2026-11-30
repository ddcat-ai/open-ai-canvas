package app

import (
	"bytes"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaContinuationFrameUsesLastVisibleFrame(t *testing.T) {
	requireFFmpegTools(t)
	service := newResourceTestService(t)
	video := filepath.Join(t.TempDir(), "cut.mp4")
	makeClip := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=red:s=32x32:r=4:d=1", "-f", "lavfi", "-i", "color=blue:s=32x32:r=4:d=1", "-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0", "-c:v", "libx264", "-pix_fmt", "yuv420p", video)
	if output, err := makeClip.CombinedOutput(); err != nil {
		t.Fatalf("create video: %v %s", err, output)
	}
	data, err := os.ReadFile(video)
	if err != nil {
		t.Fatal(err)
	}
	const owner = "frame-owner"
	resource, err := service.UploadResourceFile(owner, "cut.mp4", int64(len(data)), "video", 32, 32, 0, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		end  int64
		red  bool
	}{
		{"full source", 0, false},
		{"cut at colour change", 1000, true},
		{"cut inside blue frame", 1001, false},
		{"source ends before planned cut", 2750, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			frame, err := service.extractDramaTailFrame(owner, resource.ID, test.end)
			if err != nil {
				t.Fatal(err)
			}
			facts, err := service.inspectDramaVideo(owner, resource, test.end)
			if err != nil || facts.TailResourceID != frame || facts.DurationMs != 2000 {
				t.Fatalf("adopted source facts = %+v, generated frame = %s: %v", facts, frame, err)
			}
			_, body, err := service.OpenResource(owner, frame)
			if err != nil {
				t.Fatal(err)
			}
			defer body.Close()
			image, err := png.Decode(body)
			if err != nil {
				t.Fatal(err)
			}
			red, _, blue, _ := image.At(16, 16).RGBA()
			if test.red && red <= blue || !test.red && blue <= red {
				t.Fatalf("out point = %dms: red=%d blue=%d", test.end, red, blue)
			}
		})
	}
}

func TestDramaTailBackfillRequiresCurrentEditPoint(t *testing.T) {
	service, upstream := newDramaTestService(t)
	source := model.DramaSegment{ID: "segment", Revision: 1, VideoResourceID: "video", VideoContentDurationMs: 3000}
	if err := upstream.db.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	older := source
	older.VideoContentDurationMs = 0
	fields := map[string]any{"tail_frame_resource_id": "frame"}
	if applied, err := service.repo.UpdateDramaSegmentTail(older, fields); err != nil || applied {
		t.Fatalf("older out point: applied=%v, err=%v", applied, err)
	}
	if applied, err := service.repo.UpdateDramaSegmentTail(source, fields); err != nil || !applied {
		t.Fatalf("current out point: applied=%v, err=%v", applied, err)
	}
}
