package app

import (
	"fmt"
	"slices"
	"testing"
	"yingce/backend/internal/model"
)

func TestVideoReplicationWholeSecondsAndTaskBudget(t *testing.T) {
	for _, mode := range []string{"replace", "keep", "mute"} {
		for _, tc := range []struct {
			ms            int64
			max, combined int
			want          []int
		}{
			{15933, 30, 30, []int{15}}, {30000, 30, 0, []int{30}}, {30020, 30, 0, []int{30}}, {30999, 15, 0, []int{15, 15}}, {30020, 15, 30, []int{15, 15}}, {40870, 30, 0, []int{30, 10}}, {40870, 15, 0, []int{15, 15, 10}}, {40870, 30, 30, []int{20, 20}}, {31000, 30, 0, []int{27, 4}}, {30020, 30, 30, nil}, {29999, 30, 30, nil}} {
			p := VideoReplicationParameters{Auto: true, ReplaceMode: "product", ReferenceMode: "reference", MaxReferenceVideos: 1, MaxReferenceVideoSeconds: 15, MaxReferenceOutputSeconds: tc.combined, MaxReferenceAudios: 1, GenerateAudio: true, AudioMode: mode, OriginalSpeed: true}
			for i := 4; i <= tc.max; i++ {
				p.ShotSeconds = append(p.ShotSeconds, i)
			}
			assets := []model.VideoReplicationAsset{{Category: model.VideoReplicationAssetReferenceVideo, IsPrimary: true, DurationMs: tc.ms}}
			voices := 0
			if mode == "replace" {
				voices = 1
				assets = append(assets, model.VideoReplicationAsset{Category: model.VideoReplicationAssetVoiceAudio, ResourceID: "audio"})
			}
			p.TargetSeconds = replicationSourceSeconds(p, assets)
			if got := wholeReplicationPlan(p, p.TargetSeconds); !slices.Equal(got, tc.want) {
				t.Fatal(tc, mode, got)
			}
			if tc.want == nil {
				if checkWholeReplication(p, assets, nil) == nil {
					t.Fatal("incompatible accepted")
				}
				continue
			}
			board := &VideoReplicationStoryboard{}
			var runs []model.VideoReplicationShotRun
			for i, s := range videoReplicationSourceSegments(VideoReplicationVideoAnalysis{DurationMs: tc.ms}, p) {
				id := fmt.Sprint(i)
				board.Shots = append(board.Shots, VideoReplicationShot{ID: id, DurationSec: s.Seconds, SourceStartMs: s.StartMs, SourceEndMs: s.EndMs})
				runs = append(runs, model.VideoReplicationShotRun{ID: id, ShotID: id, Status: model.VideoReplicationRunSucceeded, OutputResourceID: "v" + id})
				clip := videoReplicationClipSeconds(p, s.Seconds, voices)
				if !replicationSpanFits(p, s.EndMs-s.StartMs, clip) || clip > 15 || tc.combined > 0 && clip+s.Seconds > tc.combined {
					t.Fatalf("reference %d, output %d", clip, s.Seconds)
				}
			}
			if err := checkWholeReplication(p, assets, board); err != nil {
				t.Fatal(tc, mode, err)
			}
			tl, _, _ := buildVideoReplicationTimeline(*board, p, &VideoReplicationPlan{Strategy: VideoReplicationStrategySegmented}, runs, func(string) int64 { return 30077 })
			if tl.DurationMs != tc.ms/1000*1000 {
				t.Fatal(mode, tl.DurationMs)
			}
			board.Shots[0].DialogueExtended = true
			if checkWholeReplication(p, assets, board) == nil {
				t.Fatal("dialogue extended")
			}
		}
	}
}
func TestVideoReplicationWholeDiscrete(t *testing.T) {
	p := VideoReplicationParameters{Auto: true, ReplaceMode: "model", ReferenceMode: "reference", MaxReferenceVideos: 1, ShotSeconds: []int{5, 10, 15}}
	if !slices.Equal(wholeReplicationPlan(p, 20), []int{15, 5}) || wholeReplicationPlan(p, 19) != nil {
		t.Fatal("discrete")
	}
	p.MaxReferenceVideos = 0
	if wholeReplicationPlan(p, 15) != nil {
		t.Fatal("without video")
	}
}
