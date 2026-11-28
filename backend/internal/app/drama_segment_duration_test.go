package app

import (
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestVideoDurationMessagesNameValueAndAllowedRange(t *testing.T) {
	enum := VideoDurationConfig{Selection: "enum", Values: []int{10, 5}, Default: 5}
	rangeStep := VideoDurationConfig{Selection: "range", Min: 5, Max: 30, Step: 1, Default: 5}
	if got := videoDurationAllowedLabel(enum); got != "可选 5、10 秒" {
		t.Fatalf("enum label = %q", got)
	}
	if got := videoDurationAllowedLabel(rangeStep); got != "5–30 秒，步长 1" {
		t.Fatalf("range label = %q", got)
	}
	if got := videoDurationSupportLabel(VideoDurationConfig{Selection: "range", Min: 4, Max: 12, Step: 4}); got != "4–12 秒（步长 4）" {
		t.Fatalf("stepped support label = %q", got)
	}
	// 多档等差枚举按区间描述，不列出几十个档位。
	consecutive := VideoDurationConfig{Selection: "enum", Values: []int{4, 5, 6, 7, 8, 9, 10}}
	if got := videoDurationAllowedLabel(consecutive); got != "可选 4–10 秒" {
		t.Fatalf("consecutive enum label = %q", got)
	}
	if got := videoDurationAllowedLabel(VideoDurationConfig{Selection: "enum", Values: []int{5, 10, 15, 20}}); got != "可选 5–20 秒，步长 5" {
		t.Fatalf("stepped enum label = %q", got)
	}
	if got := videoDurationSupportLabel(VideoDurationConfig{Selection: "enum", Values: []int{4, 6, 10, 12}}); got != "4、6、10、12 秒" {
		t.Fatalf("uneven enum support label = %q", got)
	}

	profile := &VideoCapabilityConfig{Duration: enum, References: VideoReferenceConfig{PromptMaxChars: 100}, Operations: []string{"text_to_video"}, DefaultOperation: "text_to_video"}
	err := validateVideoTask(profile, canvasGenerationInput{Mode: "video", Prompt: "镜头", Config: providerConfig{VideoSeconds: "4"}})
	var argumentErr *modelCapabilityArgumentError
	if !errors.As(err, &argumentErr) || argumentErr.Field != "durationSeconds" || argumentErr.Issue != "unsupported_value" {
		t.Fatalf("field code changed: %#v", err)
	}
	if err.Error() != "视频时长 4 秒不在当前模型支持范围内（可选 5、10 秒）" {
		t.Fatalf("enum duration message = %q", err.Error())
	}
	if err := validateVideoTask(profile, canvasGenerationInput{Mode: "video", Prompt: "镜头", Config: providerConfig{VideoSeconds: "abc"}}); err == nil || err.Error() != "视频时长不在当前模型支持范围内（可选 5、10 秒）" {
		t.Fatalf("unparsable duration message = %v", err)
	}

	if err := dramaSegmentDurationError(2, 5, rangeStep); err != nil {
		t.Fatalf("allowed segment duration rejected: %v", err)
	}
	if err := dramaSegmentDurationError(2, 4, rangeStep); err == nil || err.Error() != "第 3 段需要 4 秒，所选模型只支持 5–30 秒；请调整分镜时长或换用其他视频模型" {
		t.Fatalf("segment duration message = %v", err)
	}
}

// 能力合同切换过选择方式后，另一组字段可能残留旧值；段视频只按生效的那组取整，取到的秒数必须能通过准入。
func TestDramaDurationOptionsFollowDeclaredSelection(t *testing.T) {
	stale := VideoDurationConfig{Selection: "range", Min: 5, Max: 30, Step: 1, Values: []int{4, 8}, Default: 5}
	options := dramaDurationOptions(stale)
	if seconds := production.SnapVideoSeconds(3500, options); seconds != 5 || !videoDurationAllowed(stale, seconds) {
		t.Fatalf("range contract snapped to %d using stale enum values", seconds)
	}
	if low, high := options.Bounds(); low != 5 || high != 30 {
		t.Fatalf("range bounds = %d–%d", low, high)
	}
	enum := VideoDurationConfig{Selection: "enum", Values: []int{6, 12}, Min: 1, Max: 60, Step: 1, Default: 6}
	options = dramaDurationOptions(enum)
	if seconds := production.SnapVideoSeconds(3500, options); seconds != 6 || dramaMaxVideoSeconds(options) != 12 {
		t.Fatalf("enum contract snapped to %d (max %d) using stale range fields", seconds, dramaMaxVideoSeconds(options))
	}
	if limits := (production.StoryboardSettings{SegmentMode: production.SegmentAuto}).SegmentLimits(options); limits.MinMs != 6000 || limits.MaxMs != 12000 {
		t.Fatalf("auto segment limits must follow the model range: %+v", limits)
	}
}

func TestDramaEstimateUsesRecommendedTimingAndSelectedVideoContract(t *testing.T) {
	const userID = "usr-drama"
	service, upstream := newDramaTestService(t)
	if err := upstream.db.Model(&model.User{}).Where("id = ?", userID).Update("status", model.UserStatusActive).Error; err != nil {
		t.Fatal(err)
	}
	preset, err := service.RecommendedDramaSettingsPreset(userID)
	if err != nil {
		t.Fatal(err)
	}
	creation := preset.NewCreationRequest()
	quote := NewDramaEstimateRequest()
	if creation.Settings.Models != (DramaModels{}) || quote.Settings.Models != (DramaModels{}) || quote.Settings.EpisodeSeconds != 85 || quote.EpisodeMode != DramaEpisodeModeChapter || quote.Settings.Storyboard != creation.Settings.Storyboard {
		t.Fatal("the estimate and creation should start with the same model-independent recommended timing")
	}
	continuous := VideoDurationConfig{Selection: "range", Min: 4, Max: 30, Step: 1, Default: 4}
	chapters := []DramaChapterInput{{Title: "归来", Text: "两人在站台重逢。"}, {Title: "送别", Text: "列车开出了站台。"}}
	for _, test := range []struct {
		name               string
		duration           VideoDurationConfig
		fixedSeconds       int
		chaptersPerEpisode int
		videos             int
	}{
		{"连续档", continuous, 0, 1, 6},
		{"短离散档", VideoDurationConfig{Selection: "enum", Values: []int{5, 10}, Default: 5}, 0, 1, 9},
		{"仅长离散档", VideoDurationConfig{Selection: "enum", Values: []int{25, 30}, Default: 25}, 0, 1, 4},
		{"作者指定固定档", continuous, 30, 1, 3},
		{"按章合并两章", continuous, 0, 2, 6},
	} {
		t.Run(test.name, func(t *testing.T) {
			video := dramaVideoFixture()
			video.Duration = test.duration
			setDramaVideoCapability(t, service, upstream, video)
			request, estimateRequest := creation, quote
			request.Settings.Models, estimateRequest.Settings.Models = fakeDramaModels, fakeDramaModels
			if test.fixedSeconds != 0 {
				request.Settings.Storyboard.SegmentMode, request.Settings.Storyboard.SegmentSeconds = production.SegmentFixed, test.fixedSeconds
				estimateRequest.Settings.Storyboard = request.Settings.Storyboard
			}
			request.Name = test.name
			request.Settings.ChaptersPerEpisode, estimateRequest.Settings.ChaptersPerEpisode = test.chaptersPerEpisode, test.chaptersPerEpisode
			request.Chapters = chapters[:test.chaptersPerEpisode]
			work, err := service.CreateDrama(userID, request)
			if err != nil {
				t.Fatal(err)
			}
			estimateRequest.ChapterCount, estimateRequest.WordCount = work.Production.ChapterCount, work.Production.WordCount
			estimate, err := service.EstimateDrama(userID, estimateRequest)
			if err != nil {
				t.Fatal(err)
			}
			if !work.Production.PlanDone || work.Production.Settings.EpisodeSeconds != estimateRequest.Settings.EpisodeSeconds || work.Production.Settings.Storyboard != estimateRequest.Settings.Storyboard || estimate.Episodes != len(work.Episodes) || estimate.Videos != test.videos || estimate.TextCalls != test.videos+2 {
				t.Fatalf("created settings %+v, estimate %+v, want one episode, %d videos and %d text calls", work.Production.Settings.Storyboard, estimate, test.videos, test.videos+2)
			}
		})
	}
}

func TestDramaAuthoredCutsThroughScriptTiming(t *testing.T) {
	profile := dramaVideoProfile{Durations: production.DurationOptions{Values: []int{5, 10}}}
	settings := DramaSettings{Settings: production.Settings{EpisodeSeconds: 30, Storyboard: production.StoryboardSettings{Pacing: production.PacingRapid, SegmentMode: production.SegmentAuto}}}
	shots := []production.ScriptShot{{Scene: "候车厅", DurationSeconds: 2}, {Scene: "候车厅", DurationSeconds: 2}, {Scene: "车厢", DurationSeconds: 9}}
	for _, sample := range []struct {
		source   string
		imported bool
		wantMS   int64
	}{{production.SourceNovel, false, 3000}, {production.SourceScript, false, 3000}, {production.SourceStoryboard, true, 9000}, {production.SourceStoryboard, false, 9000}} {
		durations, segments, err := dramaScriptTiming(settings, shots, sample.source, sample.imported, profile)
		if err != nil || len(durations) != 3 || durations[2] != sample.wantMS || len(segments) != 2 || segments[0].End != 2 || segments[1].Start != 2 {
			t.Fatalf("source %s (direct %t): %v, %+v, %v", sample.source, sample.imported, durations, segments, err)
		}
	}
	shots[2].DurationSeconds = 12
	if _, _, err := dramaScriptTiming(settings, shots, production.SourceStoryboard, false, profile); err == nil || !strings.Contains(err.Error(), "第 3 镜") {
		t.Fatalf("transcription must keep the authored duration error: %v", err)
	}
}
