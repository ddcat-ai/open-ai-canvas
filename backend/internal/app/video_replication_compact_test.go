package app

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVideoReplicationCompactProduct(t *testing.T) {
	p := VideoReplicationParameters{ReferenceMode: "reference", ReplaceMode: "product", AudioMode: "keep", GenerateAudio: true, MaxReferenceVideos: 10, MaxReferenceVideoSeconds: 15, MaxReferenceAudios: 10}
	for i := 5; i <= 30; i++ {
		p.ShotSeconds = append(p.ShotSeconds, i)
	}
	s := videoReplicationSourceSegments(VideoReplicationVideoAnalysis{DurationMs: 18533}, p)
	if len(s) != 1 || s[0].Seconds != 19 || s[0].EndMs != 18533 || !replicationSpanFits(p, 18533, 10) || replicationSpanFits(p, 20001, 10) {
		t.Fatal(s)
	}
	p.AudioMode = "replace"
	for _, ms := range []int64{20001, 30000, 40001} {
		if got := len(videoReplicationSourceSegments(VideoReplicationVideoAnalysis{DurationMs: ms}, p)); got != int((ms+19999)/20000) {
			t.Fatal(got)
		}
	}
	p.fixedAudio = true
	if videoReplicationTaskOptions(p, 19, videoReplicationAudioOriginal)["generateAudio"] != true {
		t.Fatal("fixed sound")
	}
	p.fixedAudio = false
	if videoReplicationTaskOptions(p, 19, videoReplicationAudioOriginal)["generateAudio"] != false {
		t.Fatal("switchable sound")
	}
}
func TestVideoReplicationCompressedTail(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg")
	}
	dir := t.TempDir()
	input, output := filepath.Join(dir, "in.mp4"), filepath.Join(dir, "out.mp4")
	data, err := exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "color=red:size=256x256:r=30:duration=18.533,drawbox=color=blue:t=fill:enable='gte(t,17)'", "-f", "lavfi", "-i", "sine=duration=18.533", "-c:v", "libx264", "-c:a", "aac", input).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(data))
	}
	if err = cutVideoReplicationEditClip(context.Background(), ff, input, 0, 10000, 0, "20", output, true, 18533); err != nil {
		t.Fatal(err)
	}
	for i, at := range []string{"0.1", "9.8"} {
		pixel, err := exec.Command(ff, "-loglevel", "error", "-ss", at, "-i", output, "-vf", "scale=1:1", "-frames:v", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
		if err != nil || len(pixel) != 3 || pixel[2*i] < 200 {
			t.Fatal(at, pixel, err)
		}
	}
}
