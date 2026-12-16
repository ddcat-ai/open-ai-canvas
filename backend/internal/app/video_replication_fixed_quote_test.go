package app

import (
	"encoding/json"
	"testing"
)

func TestVideoReplicationFixedSoundQuote(t *testing.T) {
	var c ModelCapabilityConfig
	if err := json.Unmarshal([]byte(`{"video": {"ratios": ["16:9", "9:16", "1:1", "4:3", "3:4"], "duration": {"max": 30, "min": 5, "step": 1, "default": 6, "selection": "range"}, "watermark": {"default": false, "supported": false}, "operations": ["text_to_video", "image_to_video", "reference_to_video", "extend", "audio_to_video"], "references": {"maxAudios": 10, "maxImages": 30, "maxVideos": 10, "minImages": 0, "maxAudioBytes": 104857600, "maxImageBytes": 31457280, "maxVideoBytes": 104857600, "promptMaxChars": 8000, "maxAudioDurationSeconds": 15, "maxVideoDurationSeconds": 15}, "resolutions": ["720p"], "defaultRatio": "16:9", "generateAudio": {"default": true, "supported": false}, "defaultOperation": "text_to_video", "defaultResolution": "720p"}, "version": 1}`), &c); err != nil {
		t.Fatal(err)
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(&c, "video")
	if err != nil {
		t.Fatal(err)
	}
	p := VideoReplicationParameters{ReferenceMode: "reference", ReplaceMode: "product", AudioMode: "keep", MaxReferenceVideos: 10, Ratio: "9:16", Resolution: "720p"}
	applyVideoReplicationProfile(&p, c.Video, "newapi-channel-2", "seedance2.5-yx-ml")
	for _, fixed := range []bool{false, true} {
		p.fixedAudio = fixed
		opts, err := workbenchProviderOptions(WorkbenchKindVideo, videoReplicationTaskOptions(p, 19, videoReplicationAudioOriginal))
		if err != nil {
			t.Fatal(err)
		}
		intent := ModelRequestIntent{Capability: "video", Inputs: map[string]int{"text": 1, "image": 4, "audio": 0, "video": 1}, Options: opts, ReferenceVideoDurationsMs: []int64{15000}}
		m := MatchCapability(spec, ModelRequestIntentFromTaskInput(quoteInput(intent, "seedance2.5-yx-ml"), "canvas_video", ""))
		t.Log(fixed, opts, m.Issues)
		if m.Matched != fixed {
			t.Fatal(m)
		}
	}
}
