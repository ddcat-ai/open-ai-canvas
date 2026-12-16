package app

import (
	"os/exec"
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestVideoReplicationProjectorCoordinates(t *testing.T) {
	if len(replicationNormalizedBox([]any{float64(0), float64(780), float64(630), float64(1000)})) != 4 {
		t.Fatal("valid coordinate rejected")
	}
	for _, raw := range []any{nil, "0,780,630,947", []any{nil, 780, 630, 947}, []any{"1", 780, 630, 947}, []any{1.5, 780, 630, 947}, []any{-1, 780, 630, 947}, []any{1, 780, 630, 1001}, []any{1, 780, 630, 779}, []any{1, 780, 1, 900}, []any{1, 780, 2, 900, 0}} {
		if replicationNormalizedBox(raw) != nil {
			t.Fatalf("accepted invalid coordinates %v", raw)
		}
	}
}

func TestVideoReplicationDisplayAspectFFmpeg(t *testing.T) {
	bin := requireVideoReplicationFFmpeg(t)
	for _, tc := range []struct{ size, sar, filter, want string }{
		{"640x720", "2/1", videoReplicationEditClipFilter(24), "1280x720"},
		{"720x1280", "1/1", videoReplicationEditClipFilter(0), "720x1280"},
		{"800x800", "1/1", videoReplicationEditClipFilter(0), "800x800"},
		{"1080x1920", "1/1", videoReplicationEditClipFilter(0), "720x1280"},
		{"640x720", "2/1", replicationFrameScale(512), "512x288"},
		{"720x640", "1/2", replicationFrameScale(512), "288x512"},
		{"640x720", "2/1", projectorGuideFilter([]int{375, 650, 625, 900}, 0, 500, 0) + "," + videoReplicationEditClipFilter(0), "1280x720"},
	} {
		out, err := exec.Command(bin, "-hide_banner", "-filter_threads", "1", "-f", "lavfi", "-i", "color=white:s="+tc.size+":d=0.12", "-vf", "setsar="+tc.sar+","+tc.filter+",showinfo", "-frames:v", "1", "-f", "null", "-").CombinedOutput()
		if err != nil || !strings.Contains(string(out), "sar:1/1 s:"+tc.want+" ") {
			t.Fatalf("%+v: %v %s", tc, err, out)
		}
	}
	pixels, err := exec.Command(bin, "-v", "error", "-filter_threads", "1", "-f", "lavfi", "-i", "color=white:s=640x720:d=0.2", "-vf", "setsar=2/1,"+replicationPaddedFrame(320, 320), "-frames:v", "1", "-pix_fmt", "gray", "-f", "rawvideo", "-").Output()
	if err != nil || len(pixels) != 320*320 {
		t.Fatal(err, len(pixels))
	}
	for y := 0; y < 320; y++ {
		if (pixels[y*320+160] > 127) != (y >= 70 && y < 250) {
			t.Fatalf("16:9 content on square canvas has unexpected row %d", y)
		}
	}
}

func TestVideoReplicationAutoPreservesFrame(t *testing.T) {
	p := VideoReplicationParameters{Auto: true, ReplaceMode: "product"}
	makePlan := func(p VideoReplicationParameters) renderPlan {
		proj, _, _ := buildVideoReplicationTimeline(VideoReplicationStoryboard{Shots: []VideoReplicationShot{{ID: "a", DurationSec: 4}}}, p, &VideoReplicationPlan{Strategy: VideoReplicationStrategyNative, TargetSeconds: 4}, []model.VideoReplicationShotRun{{ID: "full", ShotID: videoReplicationNativeShotID, Kind: "video", Version: 1, Status: model.VideoReplicationRunSucceeded, OutputResourceID: "v-full"}}, func(string) int64 { return 4000 })
		return buildRenderPlan(proj)
	}
	plan := makePlan(p)
	if !plan.PreserveDisplayAspect || plan.Fit != renderFitPad || len(plan.Segments) != 1 {
		t.Fatal(plan)
	}
	plan.Segments[0].Source = &renderSource{Width: 640, Height: 720}
	args := strings.Join(buildRenderFFmpegArgs(plan, "out.mp4"), " ")
	if !strings.Contains(args, "dar,iw/ih") || !strings.Contains(args, "pad=") || strings.Contains(args, "crop=") {
		t.Fatal(args)
	}
	p.Dance = true
	if plan := makePlan(p); plan.PreserveDisplayAspect || plan.Fit != renderFitCrop {
		t.Fatal(plan)
	}
}
