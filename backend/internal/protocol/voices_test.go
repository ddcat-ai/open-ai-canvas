package protocol

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestMiniMaxVoiceContract(t *testing.T) {
	meta := officialPackageAdapter(t, "minimax-speech.yingce-plugin", "minimax-speech").Metadata()
	v := meta.Voices
	if v == nil || v.ActivationHours != 168 {
		t.Fatal("voice contract missing")
	}
	req := VoiceRequest{Model: "speech-2.8-hd", AllocatedVoiceID: "voice12345", PreviewText: "测试", Sample: MediaReference{Kind: "audio", Name: "ref.wav", DataURL: "data:audio/wav;base64,YWJj"}}
	spec, err := req.Build(v.Clone.Upload.ManifestOperation, meta.Auth)
	if err != nil || len(spec.Files) != 1 || spec.Path != "/v1/files/upload" {
		t.Fatalf("upload: %#v %v", spec, err)
	}
	req.UploadID, err = v.ParseUpload([]byte(`{"file":{"file_id":9007199254740993},"base_resp":{"status_code":0}}`))
	if err != nil {
		t.Fatal(err)
	}
	spec, err = req.Build(v.Clone.Create, meta.Auth)
	body, _ := json.Marshal(spec.Body)
	if err != nil || !strings.Contains(string(body), `"file_id":9007199254740993`) || spec.Path != "/v1/voice_clone" {
		t.Fatalf("clone %s %v", body, err)
	}
	id, p, err := v.ParseCreated(v.Clone, req, []byte(`{"base_resp":{"status_code":0},"demo_audio":"https://example.com/demo"}`))
	if err != nil || id != req.AllocatedVoiceID || p != "https://example.com/demo" {
		t.Fatal(id, p, err)
	}
	id, p, err = v.ParseCreated(v.Design, req, []byte(`{"base_resp":{"status_code":0},"trial_audio":"4142","voice_id":"designed"}`))
	if err != nil || id != "designed" || p != "4142" {
		t.Fatal(id, p, err)
	}
	if _, _, err = v.ParseCreated(v.Clone, req, []byte(`{"base_resp":{"status_code":1001}}`)); !errors.Is(err, ErrVoiceRejected) {
		t.Fatal(err)
	}
	if _, _, err = v.ParseCreated(v.Design, req, []byte(`{"base_resp":{"status_code":0}}`)); err == nil {
		t.Fatal("missing design ID")
	}
	ids, next, err := v.ParseList(v.List.Collections["clone"], []byte(`{"base_resp":{"status_code":0},"has_more":true,"next_cursor":"abc","voice_cloning":[{"voice_id":"x"}]}`))
	if err != nil || len(ids) != 1 || ids[0] != "x" || next != "abc" {
		t.Fatal(ids, next, err)
	}
}
