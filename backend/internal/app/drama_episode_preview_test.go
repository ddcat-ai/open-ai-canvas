package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestDramaEpisodeDetailBatchesSegmentModelsAndResources(t *testing.T) {
	const userID = "usr-drama"
	service, fixture := newDramaTestService(t)
	video := dramaVideoFixture()
	video.References.MaxAudios = 2
	setDramaVideoCapability(t, service, fixture, video)
	projectID := createTestDrama(t, service, DramaReviewSample).Project.ID

	video.Duration.Values = []int{5, 10, 15}
	alternateCapability, err := json.Marshal(ModelCapabilityConfig{Version: 1, Video: &video})
	if err != nil {
		t.Fatal(err)
	}
	channelModels := []model.ChannelModel{
		{ID: "alternate-video", ChannelID: "alternate", ModelKey: "video", Capability: "video", Protocol: model.ChannelInterfaceVolcengineArkVideo, Enabled: true, CapabilityConfigJSON: string(alternateCapability)},
		{ID: "disabled-video", ChannelID: "disabled", ModelKey: "video", Capability: "video", Protocol: model.ChannelInterfaceVolcengineArkVideo, CapabilityConfigJSON: string(alternateCapability)},
	}

	actorImage := fixture.resource(userID, "image", "image/png")
	customImage := fixture.resource(userID, "image", "image/png")
	tailFrame := fixture.resource(userID, "image", "image/png")
	voice := fixture.resource(userID, "audio", "audio/wav")
	foreignVoice := fixture.resource("other-user", "audio", "audio/wav")
	foreignImage := fixture.resource("other-user", "image", "image/png")
	videoID := fixture.resource(userID, "video", "video/mp4")
	foreignVideo := fixture.resource("other-user", "video", "video/mp4")
	if err := fixture.db.Model(&model.Resource{}).Where("id IN ?", []string{videoID, foreignVideo}).Update("duration_ms", 4800).Error; err != nil {
		t.Fatal(err)
	}
	casts := []model.DramaCast{
		{ID: "hero", ProjectID: projectID, Kind: "character", Name: "主角", ImageResourceID: actorImage, ImageStatus: model.DramaMediaReady, VoiceSampleResourceID: voice},
		{ID: "other", ProjectID: projectID, Kind: "character", Name: "配角", VoiceSampleResourceID: foreignVoice},
	}
	episode := model.DramaEpisode{ID: "episode-preview", ProjectID: projectID, Number: 1, Stage: model.DramaEpisodeVideo, FinalResourceID: videoID}
	segments := make([]model.DramaSegment, 4)
	shots := make([]model.DramaShot, len(segments))
	for index := range shots {
		shots[index] = model.DramaShot{ID: fmt.Sprintf("shot-%d", index), ProjectID: projectID, EpisodeID: episode.ID, Position: index, SegmentIndex: index, DurationMs: 5000, CastIDsJSON: `["hero"]`}
		segments[index] = model.DramaSegment{ID: fmt.Sprintf("segment-%d", index), ProjectID: projectID, EpisodeID: episode.ID, SegmentIndex: index,
			ReferenceImagesJSON: fmt.Sprintf(`[{"resourceId":%q,"name":"场景参考图"}]`, customImage)}
	}
	segments[0].VideoStatus, segments[0].VideoResourceID, segments[0].TailFrameResourceID = model.DramaMediaReady, videoID, tailFrame
	segments[0].AudioCastIDsJSON = `["hero","other"]`
	segments[1].VideoModelJSON = `{"channelId":"alternate","modelKey":"video"}`
	segments[1].VideoResourceID = foreignVideo
	segments[2].VideoModelJSON = `{"channelId":"disabled","modelKey":"video"}`
	segments[3].ReferenceImagesJSON = fmt.Sprintf(`[{"resourceId":%q,"name":"缺失参考图"}]`, foreignImage)
	for _, row := range []any{&channelModels, &casts, &episode, &shots, &segments} {
		if err := fixture.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	reads := map[string]int{}
	if err := fixture.db.Callback().Query().After("gorm:query").Register("test:drama_episode_preview_reads", func(query *gorm.DB) {
		reads[query.Statement.Table]++
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixture.db.Callback().Query().Remove("test:drama_episode_preview_reads") })

	detail, err := service.DramaEpisodeDetail(userID, projectID, episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reads["resources"] != 1 || reads["channel_models"] != 1 || reads["channel_model_price_tiers"] != 0 {
		t.Fatalf("segment data must be loaded in two batches, got %v", reads)
	}
	if len(detail.Segments) != len(segments) || detail.FinalDurationMs != 4800 || detail.Segments[0].VideoDurationMs != 4800 || detail.Segments[1].VideoDurationMs != 0 {
		t.Fatalf("unexpected segment list or scoped durations: %+v", detail)
	}
	opening := detail.Segments[0].Request
	if opening.MaxVideoSeconds != 10 || len(opening.References) != 2 || !opening.References[0].Sent || !opening.References[1].Sent || opening.References[1].ResourceID != customImage {
		t.Fatalf("default model, cast image and custom image must remain available: %+v", opening)
	}
	if len(opening.AudioReferences) != 2 || !opening.AudioReferences[0].Sent || opening.AudioReferences[0].ResourceID != voice || opening.AudioReferences[1].Sent {
		t.Fatalf("only the owner's voice sample can be sent: %+v", opening.AudioReferences)
	}
	continuation := detail.Segments[1].Request
	if continuation.MaxVideoSeconds != 15 || continuation.FirstFrameResourceID != tailFrame || continuation.FirstFramePending {
		t.Fatalf("alternate model and continuation frame must be resolved: %+v", continuation)
	}
	disabled := detail.Segments[2].Request
	if !strings.Contains(disabled.Warning, "已下线或停用") || len(disabled.References) != 2 || disabled.References[0].Sent || disabled.References[1].Sent {
		t.Fatalf("disabled model must explain the warning and keep available reference choices: %+v", disabled)
	}
	invalid := detail.Segments[3].Request
	if invalid.Warning == "" || len(invalid.References) != 2 || invalid.References[1].Sent {
		t.Fatalf("out-of-scope custom image must be marked unavailable: %+v", invalid)
	}
}
