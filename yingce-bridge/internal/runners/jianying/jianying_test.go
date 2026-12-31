package jianying

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildDraftWritesValidJianyingBundle(t *testing.T) {
	dir := t.TempDir()
	srcClip := filepath.Join(t.TempDir(), "shot01.mp4")
	if err := os.WriteFile(srcClip, []byte("fake-mp4-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	zipOut := filepath.Join(t.TempDir(), "ep01.zip")
	res, err := BuildDraft(dir, DraftArgs{
		DraftName: "第01集测试",
		Videos:    []Clip{{ID: "c1", Filename: "shot01.mp4", DurationSec: 4.5}},
		Subtitles: []Subtitle{{Text: "霸总推门而入", StartSec: 0, EndSec: 2.5}},
	}, map[string]string{"shot01.mp4": srcClip}, zipOut)
	if err != nil {
		t.Fatal(err)
	}
	if res.VideoCount != 1 || res.SubtitleCount != 1 || res.Width != 1080 || res.Height != 1920 {
		t.Fatalf("unexpected draft result: %#v", res)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "第01集测试", "draft_content.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid draft_content.json: %v", err)
	}
	if _, err := os.Stat(zipOut); err != nil {
		t.Fatalf("expected zip bundle at %s: %v", zipOut, err)
	}
}
