package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestVideoReplicationModelFitUsesFreshCapabilities(t *testing.T) {
	params := VideoReplicationParameters{ShotSeconds: []int{30}, Ratio: "4:3", Resolution: "4k", ReferenceMode: "reference", MaxReferenceImages: 30, MaxReferenceVideos: 10, GenerateAudio: true}
	profile := &VideoCapabilityConfig{Duration: VideoDurationConfig{Selection: "enum", Values: []int{5, 10, 15}}, Ratios: []string{"9:16", "16:9"}, DefaultRatio: "9:16", Resolutions: []string{"720p"}, DefaultResolution: "720p", References: VideoReferenceConfig{MaxImages: 9, MaxVideos: 1, MaxAudios: 3, PromptMaxChars: 4000}, Operations: []string{"reference_to_video"}, GenerateAudio: VideoBooleanConfig{Supported: true}}
	applyVideoReplicationProfile(&params, profile, "lec-video", "lec-jw-seedance-2-0-fast")
	if !reflect.DeepEqual(params.ShotSeconds, []int{5, 10, 15}) || params.Ratio != "9:16" || params.Resolution != "720p" || params.MaxReferenceTotal != 9 || params.PromptMaxChars != 4000 {
		t.Fatalf("stale model settings: %+v", params)
	}
	applyVideoReplicationProfile(&params, profile, "lec-video", "seedance2.5-yx-ml")
	if params.MaxReferenceTotal != 0 {
		t.Fatal("JW limit leaked to another model")
	}
}

func TestVideoReplicationModelFitPacksViewsAndPreservesBindings(t *testing.T) {
	params := VideoReplicationParameters{ReferenceMode: "reference", MaxReferenceImages: 9, MaxReferenceTotal: 9, MaxReferenceVideos: 1, MaxReferenceAudios: 3, GenerateAudio: true, AudioMode: "replace"}
	assets := []model.VideoReplicationAsset{}
	mentions := []VideoReplicationMention{}
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("p%d", i)
		assets = append(assets, model.VideoReplicationAsset{ID: id, ResourceID: id, Category: model.VideoReplicationAssetProductImage, IsPrimary: i == 0})
		mentions = append(mentions, VideoReplicationMention{AssetID: id})
	}
	assets = append(assets, model.VideoReplicationAsset{ID: "voice", ResourceID: "voice", Category: model.VideoReplicationAssetVoiceAudio})
	refs := videoReplicationReferences("product", params, assets, nil)
	if len(refs) != 7 || refs[0]["resourceId"] != "p0" || refs[0]["sheetResourceIds"] != "" {
		t.Fatalf("expected seven images and unchanged main view: %+v", refs)
	}
	if err := videoReplicationValidateReferences("product", assets, refs); err != nil {
		t.Fatal(err)
	}
	bindings, err := videoReplicationInputBindings(mentions, assets, refs, []string{"voice"}, true, false)
	if err != nil || len(bindings) < 8 {
		t.Fatalf("lost source bindings: %+v %v", bindings, err)
	}
	if !strings.Contains(videoReplicationReferenceSheetRule(refs), "不生成拼图") {
		t.Fatal("sheet instructions missing")
	}
	// Distinct identities/factual packaging are never silently flattened together.
	for i := range assets {
		if assets[i].Category == model.VideoReplicationAssetProductImage {
			assets[i].Category = model.VideoReplicationAssetModelImage
		}
	}
	refs = videoReplicationReferences("model", params, assets, nil)
	if err := videoReplicationValidateReferences("model", assets, refs); err == nil {
		t.Fatal("unfit identities were silently lost")
	}
}

func supplementaryTestSheet(t *testing.T, a, b string) []map[string]string {
	t.Helper()
	primary := map[string]string{"assetId": "main", "resourceId": "main", "category": model.VideoReplicationAssetProductImage, "primary": "true"}
	packed := videoReplicationPackReferences([]map[string]string{primary, {"assetId": "a", "resourceId": a, "category": model.VideoReplicationAssetProductImage}, {"assetId": "b", "resourceId": b, "category": model.VideoReplicationAssetProductImage}}, 2)
	if len(packed) != 2 || packed[0]["resourceId"] != "main" || packed[0]["sheetResourceIds"] != "" || packed[1]["sheetResourceIds"] == "" {
		t.Fatalf("main view must remain independent from the supplementary sheet: %+v", packed)
	}
	return packed[1:]
}

func TestVideoReplicationModelFitMaterializesOwnedCachedSheet(t *testing.T) {
	svc, db, _ := executionFixture(t)
	for _, id := range []string{"view-a", "view-b"} {
		saveEcommercePackageFixtureImage(t, svc, db, id, "user")
	}
	refs := supplementaryTestSheet(t, "view-a", "view-b")
	got, err := svc.materializeVideoReplicationReferenceSheets("user", refs)
	if err != nil {
		t.Fatal(err)
	}
	if got[0]["resourceId"] == "view-a" {
		t.Fatal("sheet was not created")
	}
	if err := svc.withVideoReplicationResourceFile("user", got[0]["resourceId"], videoReplicationMaxImageBytes, func(_ *model.Resource, path string) error {
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		config, _, e := image.DecodeConfig(f)
		if e != nil {
			return e
		}
		if config.Width != 2048 || config.Height != 1024 {
			return fmt.Errorf("invalid sheet dimensions: %+v", config)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	again, err := svc.materializeVideoReplicationReferenceSheets("user", refs)
	if err != nil || again[0]["resourceId"] != got[0]["resourceId"] {
		t.Fatalf("sheet cache failed: %+v %v", again, err)
	}
	if _, err := svc.materializeVideoReplicationReferenceSheets("other-user", refs); err == nil {
		t.Fatal("foreign resource was accepted")
	}
	if refs[0]["resourceId"] != "view-a" {
		t.Fatal("input/source references mutated")
	}
}

func TestVideoReplicationModelFitExtendsCompleteDialogueAndTimeline(t *testing.T) {
	params := VideoReplicationParameters{ShotSeconds: []int{5, 10, 15}, SegmentSeconds: 15}
	segments := []videoReplicationAutoSegment{{Seconds: 5, MaxChars: 22, Lines: "原商品介绍", StartMs: 0, EndMs: 5000}}
	line := strings.Repeat("新商品资料完整保留。", 4)
	shots := []VideoReplicationShot{{ID: "shot", Voiceover: line, DurationSec: 5, SourceStartMs: 0, SourceEndMs: 5000}}
	videoReplicationExtendDialogue(params, segments, shots)
	if segments[0].Seconds != 10 || !shots[0].DialogueExtended || shots[0].Voiceover != line {
		t.Fatalf("dialogue not preserved: %+v %+v", segments, shots)
	}
	shots[0].DurationSec = segments[0].Seconds
	board := VideoReplicationStoryboard{Shots: shots}
	timeline, _, _ := buildVideoReplicationTimeline(board, params, &VideoReplicationPlan{Strategy: VideoReplicationStrategySegmented, TargetSeconds: 10}, []model.VideoReplicationShotRun{{ID: "run", ShotID: "shot", Status: model.VideoReplicationRunSucceeded, OutputResourceID: "output", Selected: true}}, func(string) int64 { return 10000 })
	if timeline.DurationMs != 10000 {
		t.Fatalf("extended dialogue was trimmed to source: %d", timeline.DurationMs)
	}
	raw, _ := json.Marshal(board)
	if !strings.Contains(string(raw), "dialogueExtended") {
		t.Fatal("extension is not persisted")
	}
}

func TestVideoReplicationModelFitSplitsLongDialogueWithoutLoss(t *testing.T) {
	params := VideoReplicationParameters{ShotSeconds: []int{5, 10, 15}, SegmentSeconds: 15}
	line := strings.Repeat("这款商品的资料必须完整保留，不能省略任何一个事实。", 8)
	shots := []VideoReplicationShot{{Title: "介绍商品", Voiceover: line, Subtitle: line, DurationSec: 15, SourceStartMs: 0, SourceEndMs: 15000, DialogueExtended: true}}
	got, err := videoReplicationSplitDialogueShots(params, shots)
	if err != nil || len(got) < 2 {
		t.Fatalf("no adaptive segments: %+v %v", got, err)
	}
	joined := ""
	for _, shot := range got {
		joined += shot.Voiceover
		if float64(len([]rune(shot.Voiceover))) > float64(shot.DurationSec)*videoReplicationDefaultCharsPerSecond || shot.DurationSec > 15 || shot.Subtitle != shot.Voiceover {
			t.Fatalf("unexecutable segment: %+v", shot)
		}
	}
	if joined != line {
		t.Fatal("split changed or removed original dialogue")
	}
}

func TestVideoReplicationModelFitPreservesPackagingAndPanelAliases(t *testing.T) {
	assets := []model.VideoReplicationAsset{{ID: "main", ResourceID: "main", Category: model.VideoReplicationAssetProductImage, IsPrimary: true}, {ID: "a", ResourceID: "a", Category: model.VideoReplicationAssetProductImage}, {ID: "b", ResourceID: "b", Category: model.VideoReplicationAssetProductImage}, {ID: "pack", ResourceID: "pack", Category: model.VideoReplicationAssetPackagingImage}, {ID: "facts", ResourceID: "facts", Category: model.VideoReplicationAssetProductDetailImage}}
	refs := videoReplicationReferences("product", VideoReplicationParameters{ReferenceMode: "reference", MaxReferenceImages: 4}, assets, nil)
	if err := videoReplicationValidateReferences("product", assets, refs); err != nil {
		t.Fatal(err)
	}
	bindings, err := videoReplicationInputBindings([]VideoReplicationMention{{AssetID: "a"}, {AssetID: "b"}, {AssetID: "pack"}, {AssetID: "facts"}}, assets, refs, nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if bindings["a"] == bindings["b"] || !strings.Contains(bindings["a"], "编号 1") || !strings.Contains(bindings["b"], "编号 2") {
		t.Fatalf("panel aliases incorrect: %+v", bindings)
	}
	for _, ref := range refs {
		if ref["category"] == model.VideoReplicationAssetPackagingImage || ref["category"] == model.VideoReplicationAssetProductDetailImage {
			if ref["sheetResourceIds"] != "" {
				t.Fatal("packaging/facts were merged")
			}
		}
	}
}

func TestVideoReplicationModelFitJPEGAndWebP(t *testing.T) {
	svc, db, _ := executionFixture(t)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(svc.dataDir, "resources")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		id, mime string
		data     []byte
	}{{"jpeg-view", "image/jpeg", jpg.Bytes()}, {"webp-view", "image/webp", webp}} {
		if err := os.WriteFile(filepath.Join(dir, fixture.id), fixture.data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.Resource{ID: fixture.id, UserID: "user", Kind: "image", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: fixture.id, MimeType: fixture.mime, Size: int64(len(fixture.data))}).Error; err != nil {
			t.Fatal(err)
		}
	}
	refs := supplementaryTestSheet(t, "jpeg-view", "webp-view")
	if _, err := svc.materializeVideoReplicationReferenceSheets("user", refs); err != nil {
		t.Fatal(err)
	}
}

func TestVideoReplicationModelFitKeeps48MPUploadAndUsesSmallDerivative(t *testing.T) {
	if _, err := renderFfmpegBinary(); err != nil {
		t.Skip("ffmpeg required for large image derivative")
	}
	svc, db, _ := executionFixture(t)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 8000, 6000)), nil); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(svc.dataDir, "resources")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "large-original.jpg")
	if err := os.WriteFile(path, jpg.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Resource{ID: "large", UserID: "user", Kind: "image", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "large-original.jpg", MimeType: "image/jpeg", Size: int64(jpg.Len())}).Error; err != nil {
		t.Fatal(err)
	}
	saveEcommercePackageFixtureImage(t, svc, db, "small", "user")
	refs := supplementaryTestSheet(t, "large", "small")
	if _, err := svc.materializeVideoReplicationReferenceSheets("user", refs); err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(current, jpg.Bytes()) {
		t.Fatal("original 48 MP upload was modified")
	}
}
