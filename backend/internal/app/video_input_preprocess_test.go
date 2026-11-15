package app

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/protocol"
)

func TestVideoInputContractPreprocessPreservesVideoAndAudio(t *testing.T) {
	bin := requireVideoReplicationFFmpeg(t)
	dir := t.TempDir()
	source := filepath.Join(dir, "source.mp4")
	makeReplicationClip(t, bin, source, 2, 2, true)
	probe, err := probeVideoReplicationFile(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	cap := protocol.MediaInputCapability{Transports: []string{"data-uri"}, MIMETypes: []string{"video/mp4"}, IncludesAudio: true, MaxEncodedBytes: 300_000, MaxDurationSeconds: 5}
	svc, cfg := videoInputTestService(t, "video-preprocess-fixture", cap)
	video, err := svc.prepareVideoReplicationVisionInput(context.Background(), ecommerceProviderConfig{TextProvider: &cfg}, "owner", "project", "fixture", bin, source, probe, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(video) > int(cap.MaxEncodedBytes) || !strings.HasPrefix(video, videoDataURIPrefix) {
		t.Fatalf("encoded budget exceeded: %d", len(video))
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(video, videoDataURIPrefix))
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "prepared.mp4")
	if err := os.WriteFile(output, raw, 0600); err != nil {
		t.Fatal(err)
	}
	normalized, err := probeVideoReplicationFile(context.Background(), output)
	if err != nil || !normalized.HasAudio || normalized.DurationMs < probe.DurationMs-150 || normalized.DurationMs > probe.DurationMs+150 {
		t.Fatalf("timeline or audio lost: %+v %v", normalized, err)
	}
	probe.DurationMs = 6000
	if _, err := svc.prepareVideoReplicationVisionInput(context.Background(), ecommerceProviderConfig{TextProvider: &cfg}, "owner", "project", "fixture", bin, source, probe, 1); err == nil {
		t.Fatal("protocol duration ignored")
	}
}
