package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVideoReplicationSourceBudgetIncludesEveryMillisecond(t *testing.T) {
	p := VideoReplicationParameters{ReferenceMode: "reference", ReplaceMode: "model", AudioMode: "replace", GenerateAudio: true, MaxReferenceVideos: 5, MaxReferenceVideoSeconds: 15, MaxReferenceAudios: 1, ShotSeconds: []int{5, 10, 15, 20}}
	for _, ms := range []int64{19574, 10001, 20450, 30000, 40200, 59990} {
		seg := videoReplicationSourceSegments(VideoReplicationVideoAnalysis{DurationMs: ms, Shots: []VideoReplicationSourceShot{{EndMs: 7555}, {StartMs: 7555, EndMs: ms}}}, p)
		var cursor int64
		if len(seg) != int((ms+9999)/10000) {
			t.Fatalf("%d: %+v", ms, seg)
		}
		for _, s := range seg {
			limit := videoReplicationClipSeconds(p, s.Seconds, 1)
			if s.StartMs != cursor || s.EndMs-s.StartMs > int64(limit)*1000 || videoReplicationVoiceBudgetMs(p, limit) < 4700 {
				t.Fatalf("incomplete segment: %+v", s)
			}
			cursor = s.EndMs
		}
		if cursor != ms {
			t.Fatal(cursor, ms)
		}
	}
}

func TestVideoReplicationMissingSpeechDoesNotAuthorizeSilentGeneration(t *testing.T) {
	p := VideoReplicationParameters{ReplaceMode: "model", AudioMode: "replace"}
	for _, kind := range []string{"on_camera", "narration", "dialogue", "unknown", "music", "silent"} {
		a := &VideoReplicationAnalysis{Voice: &VideoReplicationVoice{Type: kind, HasAudio: true, ASRError: "unsupported"}}
		blocked := validateReplicationSpeech(p, a, false) != nil
		if blocked != (kind != "music" && kind != "silent") || validateReplicationSpeech(p, a, true) != nil {
			t.Fatal(kind)
		}
	}
	p.ReplaceMode = "precise-product"
	p.AudioMode = "keep"
	p.GenerateAudio = true
	if !videoReplicationAdaptVoice("product", p, "") {
		t.Fatal("old product speech retained")
	}
}

func TestVideoReplicationOmniDictationUsesTrimmedVideo(t *testing.T) {
	svc, _ := mockEcommerceAgentService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	if _, ok := svc.protocolRegistry().Resolve("chat-completion"); !ok {
		t.Skip("requires chat-completion plugin")
	}
	video := "data:video/mp4;base64,dmlkZW8="
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if json.NewDecoder(r.Body).Decode(&req) != nil || !strings.Contains(fmt.Sprint(req["messages"]), video) || !strings.Contains(fmt.Sprint(req["messages"]), "听写") {
			t.Error("missing video or dictation")
		}
		result := "{\"segments\":[{\"start\":0.5,\"end\":2.3,\"text\":\"这件是蓝色\"}]}"
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": result}}}}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	profile := DefaultModelCapabilityConfigForModel("chat-completion", "qwen3.8-omni-flash")
	profile.Text.References.MaxVideos = 1
	cfg := ecommerceProviderConfig{TextProvider: &providerConfig{CapabilityConfig: profile, InterfaceType: "chat-completion", Model: "qwen3.8-omni-flash", BaseURL: server.URL, APIKey: "fixture-key"}}
	fn, why := svc.replicationDictation(cfg, "zh", "fixture", video, 19574)
	if fn == nil {
		t.Fatal(why)
	}
	v := videoReplicationTranscribedVoice(context.Background(), fn, "")
	if !v.ASRAvailable || len(v.Segments) != 1 || v.SpeechMs != 1800 || v.Segments[0].Text != "这件是蓝色" {
		t.Fatalf("%+v", v)
	}
}

func TestVideoReplicationLowVoiceLevel(t *testing.T) {
	bin := requireVideoReplicationFFmpeg(t)
	for _, source := range []string{"anullsrc", "sine=frequency=650"} {
		f := filepath.Join(t.TempDir(), "audio.wav")
		if err := exec.Command(bin, "-f", "lavfi", "-i", source, "-t", "1", "-y", f).Run(); err != nil {
			t.Fatal(err)
		}
		low, err := replicationLowLevel(context.Background(), f)
		if err != nil || low != (source == "anullsrc") {
			t.Fatal(source, low, err)
		}
	}
}
