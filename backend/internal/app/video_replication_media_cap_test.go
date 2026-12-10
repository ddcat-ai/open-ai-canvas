package app

import "testing"

// 复现 2026-11-10 项目 ae3499ed：约起（lec）渠道 seedance2.5-yx-ml、后台没配参考时长、单段 30 秒 + 上传音色，
// 上游报「参考音视频单个须为 2～30 秒，全部音视频合计不得超过 30 秒」。
func TestLecSeedanceReferenceDurationsFillMissingLimits(t *testing.T) {
	base := &VideoCapabilityConfig{References: VideoReferenceConfig{MaxVideos: 10, MaxAudios: 10}}
	got := applyModelSpecificVideoCapability(base, "lec-video", "seedance2.5-yx-ml")
	if got.References.MaxVideoDuration != 30 || got.References.MaxAudioDuration != 30 {
		t.Fatalf("seedance 2.5 limits = %d/%d", got.References.MaxVideoDuration, got.References.MaxAudioDuration)
	}
	if base.References.MaxVideoDuration != 0 {
		t.Fatal("input profile must not be mutated")
	}
	if got := applyModelSpecificVideoCapability(base, "lec-video", "Seedance-2.0-fast"); got.References.MaxVideoDuration != 15 || got.References.MaxAudioDuration != 15 {
		t.Fatalf("seedance 2.0 limits = %d/%d", got.References.MaxVideoDuration, got.References.MaxAudioDuration)
	}
	// 后台配了以后台为准。
	configured := &VideoCapabilityConfig{References: VideoReferenceConfig{MaxVideos: 10, MaxAudios: 10, MaxVideoDuration: 20, MaxAudioDuration: 12}}
	if got := applyModelSpecificVideoCapability(configured, "lec-video", "seedance2.5-yx-ml"); got.References.MaxVideoDuration != 20 || got.References.MaxAudioDuration != 12 {
		t.Fatalf("admin limits overridden: %d/%d", got.References.MaxVideoDuration, got.References.MaxAudioDuration)
	}
	if got := applyModelSpecificVideoCapability(base, "lec-video", "kling-v3"); got.References.MaxVideoDuration != 0 {
		t.Fatal("non-seedance model must not get limits")
	}
}

func TestVideoReplicationVoiceCapacityDoesNotIncreaseTaskCount(t *testing.T) {
	params := VideoReplicationParameters{SegmentSeconds: 30, MaxReferenceVideoSeconds: 30, MaxReferenceVideos: 10, ReferenceMode: "reference", MaxReferenceAudios: 10, GenerateAudio: true, AudioMode: "replace"}
	for _, tc := range []struct {
		ms     int64
		voices int
	}{{27000, 1}, {27000, 2}, {28524, 1}, {30000, 1}, {30000, 0}} {
		segments := videoReplicationAutoSegments(VideoReplicationVideoAnalysis{DurationMs: tc.ms}, params.SegmentSeconds, nil)
		if len(segments) != 1 {
			t.Fatalf("%d ms split into %d tasks", tc.ms, len(segments))
		}
		// 音色不再挤占分段：发过去的原片片段让出音色时长，音色总放得下。
		clip := videoReplicationClipSeconds(params, segments[0].Seconds, tc.voices)
		if budget := videoReplicationVoiceBudgetMs(params, clip); videoReplicationVoiceDoesNotFit(budget, tc.voices) {
			t.Fatalf("%d ms with %d voices: clip %d budget %d", tc.ms, tc.voices, clip, budget)
		}
	}
	if got := videoReplicationVoiceBudgetMs(VideoReplicationParameters{}, 25); got != -1 {
		t.Fatalf("unknown limit should not cap voice: %d", got)
	}
}

func TestVideoReplicationFitVoicesWhenNoRoom(t *testing.T) {
	s := &Service{}
	if voices, reason, err := s.videoReplicationFitVoices("u", []string{"voice"}, 700, false); err != nil || voices != nil || reason == "" {
		t.Fatalf("uploaded voice without room must stop with a reason: %v %q %v", voices, reason, err)
	}
	if voices, reason, err := s.videoReplicationFitVoices("u", []string{"voice"}, 700, true); err != nil || voices != nil || reason != "" {
		t.Fatalf("source voice without room should be dropped silently: %v %q %v", voices, reason, err)
	}
	if voices, _, _ := s.videoReplicationFitVoices("u", []string{"voice"}, -1, false); len(voices) != 1 || voices[0] != "voice" {
		t.Fatalf("no limit should keep voice: %v", voices)
	}
}

// 用户规则：分段只看模型单次最长生成时长；≤ 上限（或只多出不到 1 秒，裁尾）一段直出，参考视频时长和音色不让它多切段。
// 复现 2026-11-11 项目 5bb1db6e：Lec wan3.0（可出 2–30 秒、参考视频 ≤15 秒）+ 上传音色，22 秒被切成 3 段。
func TestVideoReplicationSegmentsFollowModelMaxDuration(t *testing.T) {
	wan := []int{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30}
	params := VideoReplicationParameters{ShotSeconds: wan, SegmentSeconds: 10, MaxReferenceVideoSeconds: 15, MaxReferenceVideos: 5, ReferenceMode: "reference", AudioMode: "replace"}
	maxSeconds := videoReplicationAutoSegmentSeconds(videoReplicationModelMaxSeconds(params.ShotSeconds, params.SegmentSeconds), params.ShotSeconds)
	if maxSeconds != 30 {
		t.Fatalf("segment limit must be the model max output, got %d", maxSeconds)
	}
	for _, tc := range []struct {
		ms, limit int64
		want      int
	}{{22000, 30, 1}, {30000, 30, 1}, {30880, 30, 1}, {31000, 30, 2}, {15000, 15, 1}, {15880, 15, 1}, {16000, 15, 2}} {
		segments := videoReplicationAutoSegments(VideoReplicationVideoAnalysis{DurationMs: tc.ms}, int(tc.limit), wan)
		if len(segments) != tc.want {
			t.Fatalf("%d ms on a %ds model: want %d segments, got %+v", tc.ms, tc.limit, tc.want, segments)
		}
		if tc.want == 1 && tc.ms > tc.limit*1000 && segments[0].EndMs != tc.limit*1000 {
			t.Fatalf("%d ms should be trimmed to %ds: %+v", tc.ms, tc.limit, segments)
		}
	}
	// 22 秒一段：原片片段受参考视频 15 秒上限、再给 1 段音色让 5 秒，发 10 秒原片；音色放得下。
	clip := videoReplicationClipSeconds(params, 22, 1)
	if clip != 10 || videoReplicationVoiceDoesNotFit(videoReplicationVoiceBudgetMs(params, clip), 1) {
		t.Fatalf("clip %d budget %d", clip, videoReplicationVoiceBudgetMs(params, clip))
	}
	if got := videoReplicationClipSeconds(params, 22, 0); got != 15 {
		t.Fatalf("without voice the clip uses the full reference limit: %d", got)
	}
	if got := videoReplicationClipSeconds(VideoReplicationParameters{}, 22, 1); got != 22 {
		t.Fatalf("no reference limit keeps the whole segment: %d", got)
	}
}

// 用户规则：超过上限才拆，拆出来的每段都不短于后台给模型配的最短时长（31 秒不能拆成 30+1）。
func TestVideoReplicationSegmentsRespectModelMinDuration(t *testing.T) {
	wan := []int{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30}
	min6 := []int{6, 8, 10, 12, 15, 20, 25, 30}
	seconds := func(segments []videoReplicationAutoSegment) []int {
		out := []int{}
		for _, segment := range segments {
			out = append(out, segment.Seconds)
		}
		return out
	}
	for _, tc := range []struct {
		name    string
		video   VideoReplicationVideoAnalysis
		max     int
		allowed []int
		want    []int
	}{
		{"31s no cut, min 4", VideoReplicationVideoAnalysis{DurationMs: 31000}, 30, wan, []int{27, 4}},
		{"31s no cut, admin min 6", VideoReplicationVideoAnalysis{DurationMs: 31000}, 30, min6, []int{25, 6}},
		{"31s cut at 25s", VideoReplicationVideoAnalysis{DurationMs: 31000, Shots: []VideoReplicationSourceShot{{StartMs: 0, EndMs: 25000}, {StartMs: 25000, EndMs: 31000}}}, 30, wan, []int{25, 6}},
		{"16s on 15s model", VideoReplicationVideoAnalysis{DurationMs: 16000}, 15, wan, []int{12, 4}},
	} {
		got := seconds(videoReplicationAutoSegments(tc.video, tc.max, tc.allowed))
		if len(got) != len(tc.want) {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
		for index := range got {
			if got[index] != tc.want[index] {
				t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
			}
		}
	}
	if got := videoReplicationModelMinSeconds(wan); got != 4 {
		t.Fatalf("min below 4 is raised to 4: %d", got)
	}
	if got := videoReplicationModelMinSeconds(min6); got != 6 {
		t.Fatalf("admin min 6: %d", got)
	}
}

// 复现 2026-11-11 项目 a2e09758：Lec wan3.0 上游要求「参考视频总时长与输出时长合计不能超过 30 秒」，
// 23 秒一段 + 10 秒原片被拒。后台配了合计上限后，原片编辑单段不超过一半（15 秒），每段带完整原片。
func TestVideoReplicationReferenceOutputTotalSplitsSegments(t *testing.T) {
	wan := []int{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30}
	params := VideoReplicationParameters{ShotSeconds: wan, MaxReferenceVideoSeconds: 15, MaxReferenceVideos: 5, ReferenceMode: "reference", AudioMode: "replace", MaxReferenceOutputSeconds: 30}
	seg := videoReplicationSegmentMaxSeconds(params, 10)
	if seg != 15 {
		t.Fatalf("segment limit with 30s reference+output total = %d, want 15", seg)
	}
	segments := videoReplicationAutoSegments(VideoReplicationVideoAnalysis{DurationMs: 22915}, seg, wan)
	if len(segments) != 2 {
		t.Fatalf("22.9s should become two segments: %+v", segments)
	}
	for _, segment := range segments {
		clip := videoReplicationClipSeconds(params, segment.Seconds, 1)
		if segment.Seconds < 4 || clip+segment.Seconds > 30 {
			t.Fatalf("segment %+v clip %d breaks the 30s total", segment, clip)
		}
	}
	params.MaxReferenceOutputSeconds = 0
	if got := videoReplicationSegmentMaxSeconds(params, 10); got != 30 {
		t.Fatalf("without the total limit the model max applies: %d", got)
	}
	params.MaxReferenceOutputSeconds, params.MaxReferenceVideos = 30, 0
	if got := videoReplicationSegmentMaxSeconds(params, 10); got != 30 {
		t.Fatalf("without sending the original clip the total limit does not split: %d", got)
	}
}
