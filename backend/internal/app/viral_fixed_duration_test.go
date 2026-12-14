package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestStudioFixedDuration(t *testing.T) {
	s := ViralScript{ExtendedSeconds: 33, SegmentSeconds: []int{27, 6}, Shots: []ViralScriptShot{{Start: 0, End: 4.5, Visual: "a"}, {Start: 4.5, End: 8.5, Visual: "b"}, {Start: 8.5, End: 12.5, Visual: "c"}, {Start: 12.5, End: 19.5, Visual: "d"}, {Start: 19.5, End: 27, Visual: "e"}, {Start: 27, End: 33, Visual: "f"}}}
	s.Shots[2].Voiceover = "出门之前，先看看这件小玩具。"
	batch := ViralScriptBatch{Seconds: 30, Inputs: &ViralScriptInputs{Mode: "studio", SegmentSeconds: []int{30}}, Scripts: []ViralScript{s}}
	a := VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Batches: []ViralScriptBatch{batch}}}
	restoreStudioTimelines(&a)
	got := batch.Scripts[0]
	if got.ExtendedSeconds != 0 || !viralTimelineMatches(got.Shots, 30) {
		t.Fatal("30s restoration failed")
	}
	for i, shot := range got.Shots {
		if !viralDialogueFits(shot.Voiceover, shot.End-shot.Start) || shot.Voiceover != s.Shots[i].Voiceover {
			t.Fatal(i)
		}
	}
	fitted, segs, err := viralAutoFitScript(got, batch.Inputs, []int{5, 6, 10, 15, 27, 30}, 30)
	if err != nil || fitted.ExtendedSeconds != 30 || len(segs) != 1 || segs[0].End != 30 {
		t.Fatal(err)
	}
	got.Shots[0].Voiceover = strings.Repeat("过长", 100)
	if fitStudioTimeline(&got, 30, []int{30}) == nil {
		t.Fatal("overflow accepted")
	}
}
func TestStudioReferenceBoundary(t *testing.T) {
	ctx := context.Background()
	bin := requireVideoReplicationFFmpeg(t)
	svc, _, _, _ := creationTestService(t)
	path := filepath.Join(t.TempDir(), "video.mp4")
	cmd := exec.CommandContext(ctx, bin, "-loglevel", "error", "-f", "lavfi", "-i", "color=s=320x180:r=60:d=15.0166", "-f", "lavfi", "-i", "sine=duration=15.017", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	before, err := probeVideoReplicationFile(ctx, path)
	if err != nil || before.DurationMs != 15017 {
		t.Fatal(err, before.DurationMs)
	}
	data, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	info, _ := data.Stat()
	res, _, err := svc.storeResource("user", "video", "demo.mp4", "video/mp4", info.Size(), 320, 180, 15017, data, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	a := VideoReplicationAnalysis{Summary: VideoReplicationSummary{CreativeBrief: creativeFixture()}, Videos: []VideoReplicationVideoAnalysis{{DurationMs: 15017}}}
	p := &model.VideoReplicationProject{UserID: "user", ParametersJSON: "{\"viral\":{\"mode\":\"studio\"}}"}
	assets := []model.VideoReplicationAsset{{Category: model.VideoReplicationAssetReferenceVideo, ResourceID: res.ID, DurationMs: 15017}}
	cap := &VideoCapabilityConfig{Operations: []string{"reference_to_video"}, References: VideoReferenceConfig{MaxVideos: 1, MaxVideoDuration: 15}}
	for _, preview := range []bool{true, false} {
		_, vid, _, err := svc.viralGenerationReferenceMedia(ctx, p, a, assets, cap, 1, preview)
		if err != nil || len(vid) != 1 || vid[0].DurationMs > 15000 || vid[0].DurationMs < 14800 || (vid[0].ResourceID == res.ID) != preview {
			t.Fatal(err, vid)
		}
		if !preview {
			t.Logf("reference clip %d ms -> %d ms", before.DurationMs, vid[0].DurationMs)
			err = svc.withVideoReplicationResourceFile("user", vid[0].ResourceID, videoReplicationMaxVideoBytes, func(_ *model.Resource, path string) error {
				probe, e := probeVideoReplicationFile(ctx, path)
				if e == nil && probe.DurationMs != vid[0].DurationMs {
					t.Fatal(probe.DurationMs)
				}
				return e
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	assets[0].DurationMs = 16000
	if _, _, _, err := svc.viralGenerationReferenceMedia(ctx, p, a, assets, cap, 1, true); err == nil {
		t.Fatal("long video accepted")
	}
}
