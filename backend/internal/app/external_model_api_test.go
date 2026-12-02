package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestExternalModelCallProjectsAudioResults(t *testing.T) {
	for _, tc := range []struct {
		name, result string
		count        int
	}{
		{"single audio", `{"audio":{"resourceId":"audio-1","mimeType":"audio/mpeg","url":"https://provider.invalid/private"}}`, 1},
		{"multiple audios", `{"audio":{"resourceId":"audio-1"},"audios":[{"resourceId":"audio-1","mimeType":"audio/mpeg"},{"resourceId":"audio-2"}]}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := externalModelCall(model.Task{ID: "call", Type: "canvas_audio", Status: model.TaskStatusSucceeded, ResultJSON: tc.result})
			if call.Result == nil || len(call.Result.Audios) != tc.count {
				t.Fatalf("audio outputs: %+v", call.Result)
			}
			first := call.Result.Audios[0]
			if first.ID != "audio-1" || first.MIMEType != "audio/mpeg" || first.URL != "/api/model-calls/call/media/audio-1" {
				t.Fatalf("audio reference: %+v", first)
			}
		})
	}
}
