package app

import (
	"math"
	"testing"

	"yingce/backend/internal/model"
)

func TestTargetTrackingRejectsInvalidSelections(t *testing.T) {
	valid := VideoTargetTrackingInput{ResourceID: "source", Kind: "product", StartMs: 0, EndMs: 4000, Prompts: []VideoTargetPrompt{{FrameMs: 0, Box: &VideoReplicationRegion{X: .2, Y: .2, W: .3, H: .4}}}}
	if err := validateTargetTracking(valid); err != nil {
		t.Fatal(err)
	}
	for _, modify := range []func(*VideoTargetTrackingInput){
		func(v *VideoTargetTrackingInput) { v.EndMs = 120001 },
		func(v *VideoTargetTrackingInput) { v.Kind = "background" },
		func(v *VideoTargetTrackingInput) {
			v.Prompts = []VideoTargetPrompt{{FrameMs: 4000, Box: valid.Prompts[0].Box}}
		},
		func(v *VideoTargetTrackingInput) {
			v.Prompts = []VideoTargetPrompt{{FrameMs: 0, Box: &VideoReplicationRegion{X: math.NaN(), W: .3, H: .4}}}
		},
		func(v *VideoTargetTrackingInput) {
			v.Prompts = []VideoTargetPrompt{{FrameMs: 0, Box: &VideoReplicationRegion{X: .9, Y: .2, W: .3, H: .4}}}
		},
	} {
		copy := valid
		modify(&copy)
		if validateTargetTracking(copy) == nil {
			t.Fatalf("accepted invalid selection: %+v", copy)
		}
	}
}

func TestTargetTrackingRequiresCompleteActualFrames(t *testing.T) {
	box := &VideoReplicationRegion{X: .1, Y: .1, W: .4, H: .4}
	shape := [][][]float64{{{.1, .1}, {.5, .1}, {.5, .5}, {.1, .5}}}
	frames := []VideoTargetFrame{{FrameMs: 0, Polygons: shape, Box: box}, {FrameMs: 500, Polygons: [][][]float64{}}, {FrameMs: 1000, Polygons: shape, Box: box}, {FrameMs: 1500, Polygons: shape, Box: box}}
	if err := validateTargetFrames(frames, 2, 0, 2000); err != nil {
		t.Fatal(err)
	}
	if validateTargetFrames(frames[:1], 2, 0, 2000) == nil {
		t.Fatal("partial tracking accepted as full video")
	}
	if validateTargetFrames(frames, math.NaN(), 0, 2000) == nil {
		t.Fatal("invalid fps accepted")
	}
	if validateTargetFrames([]VideoTargetFrame{frames[1], frames[1]}, 2, 0, 2000) == nil {
		t.Fatal("duplicate timestamps accepted")
	}
}

func TestPreciseAudioKeepDoesNotRewriteVoice(t *testing.T) {
	for _, kind := range []string{"precise-product", "precise-person"} {
		params := VideoReplicationParameters{ReplaceMode: kind, AudioMode: "keep", KeepOriginalAudio: true, GenerateAudio: true, RewriteVoice: true}
		if videoReplicationAdaptVoice("product", params, "更换商品") {
			t.Fatalf("%s rewrites keep audio", kind)
		}
		params.AudioMode = "replace"
		params.KeepOriginalAudio = false
		if !videoReplicationAdaptVoice("product", params, "更换商品") {
			t.Fatalf("%s does not adapt replacement audio", kind)
		}
	}
}

func TestPreciseModesFollowAdminAvailability(t *testing.T) {
	svc, _ := newVideoLinkTestService(t, nil)
	for _, kind := range []string{"precise-person", "precise-product"} {
		params := VideoReplicationParameters{ReplaceMode: kind}
		if err := svc.videoReplicationKindDisabled(params); err != nil {
			t.Fatal(err)
		}
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	if _, err := svc.UpdateVideoReplicationSetting(admin, VideoReplicationSetting{DisabledKinds: []string{"precise-person"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.videoReplicationKindDisabled(VideoReplicationParameters{ReplaceMode: "precise-person"}); err == nil {
		t.Fatal("disabled precise person allowed")
	}
	if err := svc.videoReplicationKindDisabled(VideoReplicationParameters{ReplaceMode: "precise-product"}); err != nil {
		t.Fatal(err)
	}
}
