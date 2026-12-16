package videocompare

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestComparisonFitsBothInputsByDisplayAspect(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		pad           string
	}{
		{720, 1280, "pad=404:720:"},
		{1920, 1080, "pad=960:540:"},
		{160, 240, "pad=480:720:"},
		{512, 512, "pad=720:720:"},
	} {
		o := Options{Reference: Media{DurationMs: 1000}, Generated: Media{Width: tc.width, Height: tc.height, DurationMs: 1000}}
		for _, stream := range []bool{false, true} {
			args, err := renderArgs("left", "right", "out", o, stream)
			line := strings.Join(args, " ")
			if err != nil || strings.Count(line, "setsar=1,"+tc.pad) != 2 || strings.Count(line, "if(gt(sar,0),dar,iw/ih)") != 4 || strings.Contains(line, "reset_sar") {
				t.Fatalf("stream=%v: %v %s", stream, err, line)
			}
		}
	}
}

func TestComparisonAnamorphicVideo(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	left, right, out := filepath.Join(dir, "left.mp4"), filepath.Join(dir, "right.mp4"), filepath.Join(dir, "comparison.mp4")
	for path, sar := range map[string]string{left: "2/1", right: "1/2"} {
		ffmpeg(t, "-f", "lavfi", "-i", "color=c=white:s=120x120:r=30:d=0.4,setsar="+sar, "-an", "-c:v", "libx264", "-pix_fmt", "yuv420p", path)
	}
	media := Media{Width: 120, Height: 120, DurationMs: 400}
	if err := Render(context.Background(), "ffmpeg", left, right, out, Options{Reference: media, Generated: media}); err != nil {
		t.Fatal(err)
	}
	// Both coded frames are square. The wide left image must have horizontal
	// bars, while the tall right image needs vertical bars, with no cropping.
	data := ffmpeg(t, "-i", out, "-frames:v", "1", "-pix_fmt", "gray", "-f", "rawvideo", "pipe:1")
	if len(data) != 1440*720 {
		t.Fatalf("unexpected output size %d", len(data))
	}
	for _, tc := range []struct {
		x, y  int
		white bool
	}{
		{30, 360, true}, {690, 360, true}, {360, 178, false}, {360, 182, true}, {360, 537, true}, {360, 542, false},
		{1080, 30, true}, {1080, 690, true}, {898, 360, false}, {902, 360, true}, {1257, 360, true}, {1262, 360, false},
	} {
		if v := data[tc.y*1440+tc.x]; (v > 128) != tc.white {
			t.Fatalf("luma at (%d,%d)=%d, expected white=%t", tc.x, tc.y, v, tc.white)
		}
	}
	if _, err := exec.LookPath("ffprobe"); err == nil {
		sar, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=sample_aspect_ratio", "-of", "default=nw=1:nk=1", out).Output()
		if err != nil || strings.TrimSpace(string(sar)) != "1:1" {
			t.Fatalf("output SAR %q, %v", sar, err)
		}
	}
}
