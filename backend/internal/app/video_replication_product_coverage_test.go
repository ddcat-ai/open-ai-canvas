package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

const toyProductSource = "开头左上手持灰色条纹鸟；右上手持白色猫头鹰；前景黑色长嘴鸟。后半段灰鸟被猫叼咬后遮挡，再次出现。"

func TestVideoReplicationProductCoverageSurvivesUnchangedActionPlanning(t *testing.T) {
	f := newVideoReplicationCostFixture(t)
	if err := f.db.Model(&model.ModelChannel{}).Where("id = ?", "ch-1").Updates(map[string]any{"api_key": "fixture-key", "api_format": "openai"}).Error; err != nil {
		t.Fatal(err)
	}
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "vision-test")
	profile.Text.References.MaxImages, profile.Text.References.MaxVideos = 16, 1
	if err := f.db.Model(&model.ChannelModel{}).Where("id = ?", "cm-text").Updates(map[string]any{"protocol": model.ChannelInterfaceChatCompletion, "capability_config_json": mustEncodeModelCapabilityConfig(t, profile)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.svc.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"vision":{"channelModelId":"cm-text"}}`}); err != nil {
		t.Fatal(err)
	}
	pixels, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/N3sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.svc.dataDir, "resources")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "toy.png"), pixels, 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.Resource{ID: "toy", UserID: "owner", Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png", Provider: "local", ObjectKey: "toy.png", Size: int64(len(pixels))}).Error; err != nil {
		t.Fatal(err)
	}
	f.reply.Store(func(w http.ResponseWriter, r *http.Request) {
		if f.calls.Load() == 1 {
			videoReplicationVoiceBudgetReply(w, VideoReplicationStructure{SourceLook: "三款鸟玩具", NewSubject: "新猫头鹰玩具", Segments: []VideoReplicationStructureSegment{{Index: 1, Source: toyProductSource, Action: "沿用原片动作", Presence: "hand"}}})
			return
		}
		videoReplicationVoiceBudgetReply(w, VideoReplicationStoryboard{Shots: []VideoReplicationShot{{Prompt: "狗与新玩具互动", ProductSource: "导演遗漏了后排玩具"}}})
	})
	assets := []model.VideoReplicationAsset{{ID: "toy-asset", Category: model.VideoReplicationAssetProductImage, ResourceID: "toy", IsPrimary: true}}
	analysis := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{DurationMs: 10000, Shots: []VideoReplicationSourceShot{{StartMs: 0, EndMs: 10000, KeyframeResourceID: "toy"}}}}}
	params := VideoReplicationParameters{ReplaceMode: "combination", AudioMode: "mute", ShotSeconds: []int{10}, SegmentSeconds: 10}
	board, err := f.svc.planVideoReplicationAutoStoryboard(context.Background(), f.cfg("vision-test"), &model.VideoReplicationProject{ID: "proj-1", UserID: "owner", VideoType: "product,model"}, params, assets, analysis)
	if err != nil {
		t.Fatal(err)
	}
	if f.calls.Load() != 2 || len(board.Shots) != 1 || board.Shots[0].ProductSource != toyProductSource || board.Shots[0].Adaptation != "" {
		t.Fatalf("unchanged action or director text displaced source evidence: %+v", board)
	}
	raw, err := json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	saved := videoReplicationStoryboard(&model.VideoReplicationProject{StoryboardJSON: string(raw)})
	if saved == nil || saved.Shots[0].ProductSource != toyProductSource {
		t.Fatal("saved storyboard lost product locations")
	}
}

func TestVideoReplicationProductCoverageReachesFinalRequestOrBlocks(t *testing.T) {
	for _, limit := range []int{8000, 500} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			params := VideoReplicationParameters{ReplaceMode: "combination", ChannelID: "system", Model: "video", ReferenceMode: "reference", MaxReferenceImages: 10, ShotSeconds: []int{10}, AudioMode: "mute", PromptMaxChars: limit}
			svc, project, db := videoReplicationAcceptanceProject(t, params, 1)
			board := videoReplicationStoryboard(project)
			board.Shots[0].ProductSource = toyProductSource
			board.Shots[0].Prompt = strings.Repeat("狗与玩具自然互动。", 250)
			raw, _ := json.Marshal(board)
			if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"video_type": "product,model", "storyboard_json": string(raw)}); err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&model.VideoReplicationAsset{ID: newID(), ProjectID: project.ID, UserID: project.UserID, Category: model.VideoReplicationAssetModelImage, ResourceID: "res-dog", IsPrimary: true}).Error; err != nil {
				t.Fatal(err)
			}
			refreshVideoReplicationPhysicalFixture(t, svc, project)
			if _, err := svc.ConfirmVideoReplicationPlan(project.UserID, project.ID, VideoReplicationPlanInput{Strategy: VideoReplicationStrategySegmented, AudioMode: videoReplicationAudioMute, LipSyncAcknowledged: true}); err != nil {
				t.Fatal(err)
			}
			_, err := svc.GenerateVideoReplication(project.UserID, project.ID, VideoReplicationGenerateInput{IdempotencyKey: "product-coverage"}, "")
			runs := videoReplicationRunsByShot(t, svc, project)["shot_0"]
			if limit == 500 {
				if len(runs) != 0 {
					t.Fatal("insufficient prompt budget created a generation run")
				}
				fresh, readErr := svc.repo.VideoReplicationProject(project.UserID, project.ID)
				if readErr != nil || (err == nil && !strings.Contains(fresh.PauseReason, "提示词上限不足")) {
					t.Fatalf("budget failure not reported: %v, %v, %+v", err, readErr, fresh)
				}
				var count int64
				if countErr := db.Model(&model.Task{}).Count(&count).Error; countErr != nil || count != 0 {
					t.Fatalf("budget rejection created tasks: %d, %v", count, countErr)
				}
				return
			}
			if len(runs) != 1 {
				t.Fatalf("missing final generation attempt: %v, %+v", err, runs)
			}
			for _, want := range []string{toyProductSource, "@图片1 中的新商品", "同框的同类商品不同款式都要换", "不合并或删除", "人物或动物替换完成不代表商品已替换"} {
				if !strings.Contains(runs[0].Prompt, want) {
					t.Fatalf("final request lost %q: %s", want, runs[0].Prompt)
				}
			}
		})
	}
}

func TestVideoReplicationProductCoverageKeepsSegmentAndSelectionScope(t *testing.T) {
	refs := []map[string]string{{"category": model.VideoReplicationAssetModelImage}, {"category": model.VideoReplicationAssetProductImage}}
	board := VideoReplicationStoryboard{Shots: []VideoReplicationShot{{ID: "first", ProductSource: toyProductSource}, {ID: "last", ProductSource: "片尾白鸟悬挂在树上"}}}
	params := VideoReplicationParameters{ReplaceMode: "combination"}
	segment := videoReplicationProductCoverage("product,model", params, board, "first", refs)
	if !strings.Contains(segment, toyProductSource) || strings.Contains(segment, "片尾白鸟") || !strings.Contains(segment, "@图片2 中的新商品") {
		t.Fatalf("wrong segment or reference binding: %s", segment)
	}
	whole := videoReplicationProductCoverage("product,model", params, board, videoReplicationNativeShotID, refs)
	if !strings.Contains(whole, toyProductSource) || !strings.Contains(whole, "片尾白鸟") {
		t.Fatal("whole-video request dropped a product segment")
	}
	if videoReplicationProductCoverage("model", params, board, "first", refs) != "" {
		t.Fatal("animal-only replacement changed products")
	}
	for _, limited := range []VideoReplicationParameters{
		{SubjectHint: "前景黑色长嘴鸟", ReplaceMode: "combination"},
		{ReplaceMode: "precise-product", RegionTarget: "左上灰鸟", Regions: []VideoReplicationRegion{{X: .1, Y: .1, W: .2, H: .2}}},
	} {
		rule := videoReplicationProductCoverage("product,model", limited, board, "first", refs)
		if strings.Contains(rule, "不同款式都要换") || (!strings.Contains(rule, "未框选的同款和其他物品保持原样") && !strings.Contains(rule, "不扩大到其他款式")) {
			t.Fatalf("product scope widened explicit selection: %s", rule)
		}
	}
	board.Shots[0].Prompt = "玩具展示"
	board.Shots[0].ProductSource = strings.Repeat("灰", 601)
	if _, err := normalizeVideoReplicationStoryboard(board, nil); err == nil {
		t.Fatal("overlong product record was silently truncated")
	}
}
