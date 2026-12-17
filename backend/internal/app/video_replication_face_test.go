package app

import (
	"encoding/json"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func seedVideoFaceReference(t *testing.T, db *gorm.DB, owner, original, prepared string) {
	t.Helper()
	if err := db.AutoMigrate(&model.Resource{}); err != nil {
		t.Fatal(err)
	}
	key := normalizedResourceUploadKey([]string{"video-face-white:v1:" + original})
	if err := db.Create(&model.Resource{ID: prepared, UserID: owner, Kind: "image", Status: model.ResourceStatusReady, Width: 768, Height: 768, MimeType: "image/png", UploadKey: key}).Error; err != nil {
		t.Fatal(err)
	}
}

func withVideoFaceIDs(t *testing.T, raw string, refs map[string]string) string {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatal(err)
	}
	fields["faceReferenceIds"] = refs
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestVideoReplicationFaceProfileOnlyRequestsFacialFeatures(t *testing.T) {
	item := VideoReplicationAssetView{VideoReplicationAsset: model.VideoReplicationAsset{Category: model.VideoReplicationAssetFaceImage}, whiteFaceReference: true}
	prompt := videoReplicationMaterialPrompt(item, "")
	for _, want := range []string{"白底", "五官", "脸型", "肤色", `"appearance"`, `"consistency"`} {
		if !strings.Contains(prompt, want) {
			t.Errorf("人脸建档缺少 %s", want)
		}
	}
	for _, field := range []string{`"product"`, `"outfit"`, `"hair"`, `"framing"`, `"background"`} {
		if strings.Contains(prompt, field) {
			t.Errorf("白底副本不应该要求建档 %s", field)
		}
	}
	item.whiteFaceReference = false
	item.Category = model.VideoReplicationAssetModelImage
	if !strings.Contains(videoReplicationMaterialPrompt(item, ""), `"outfit"`) {
		t.Error("模特素材应保留服装描述")
	}
}

func TestVideoReplicationFaceBindingInvalidatesCachedAnalysisAndPlan(t *testing.T) {
	assets := []model.VideoReplicationAsset{{ID: "face", Category: model.VideoReplicationAssetFaceImage, ResourceID: "photo", IsPrimary: true}}
	p := &model.VideoReplicationProject{VideoType: "face", ParametersJSON: `{"replaceMode":"face","faceConsent":true}`}
	originalAnalysis := videoReplicationAnalysisDigest(assets, videoReplicationParameters(p))
	originalPlan := videoReplicationPlanDigest(p, assets)
	for _, prepared := range []string{"white-a", "white-b"} {
		p.ParametersJSON = withVideoFaceIDs(t, p.ParametersJSON, map[string]string{"photo": prepared})
		analysis := videoReplicationAnalysisDigest(assets, videoReplicationParameters(p))
		plan := videoReplicationPlanDigest(p, assets)
		if analysis == originalAnalysis || plan == originalPlan {
			t.Errorf("白底人脸副本变更后仍复用旧分析或分镜，analysis=%t plan=%t", analysis == originalAnalysis, plan == originalPlan)
		}
		originalAnalysis, originalPlan = analysis, plan
	}
}

func TestVideoReplicationFaceStartRejectsUnprocessedPhotoBeforeBilling(t *testing.T) {
	params := VideoReplicationParameters{ReplaceMode: "face", FaceConsent: true, ChannelID: "system", Model: "video", ReferenceMode: "reference", MaxReferenceImages: 3, ShotSeconds: []int{10}}
	svc, project, db := videoReplicationAcceptanceProject(t, params, 1)
	if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"video_type": "face"}); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"front", "side"} {
		if err := db.Create(&model.VideoReplicationAsset{ID: newID(), UserID: project.UserID, ProjectID: project.ID, Category: model.VideoReplicationAssetFaceImage, ResourceID: id, IsPrimary: i == 0, SortOrder: i}).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedVideoFaceReference(t, db, project.UserID, "front", "clean-front")
	seedVideoFaceReference(t, db, project.UserID, "other", "stale")
	seedVideoFaceReference(t, db, "another-owner", "side", "foreign")
	seedVideoFaceReference(t, db, project.UserID, "side", "processing")
	if err := db.Model(&model.Resource{}).Where("id = ?", "processing").Update("status", "uploading").Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		refs map[string]string
	}{
		{"missing", nil},
		{"incomplete", map[string]string{"front": "clean-front"}},
		{"original", map[string]string{"front": "clean-front", "side": "side"}},
		{"foreign", map[string]string{"front": "clean-front", "side": "foreign"}},
		{"wrong source", map[string]string{"front": "clean-front", "side": "stale"}},
		{"not ready", map[string]string{"front": "clean-front", "side": "processing"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in VideoReplicationStartInput
			raw := withVideoFaceIDs(t, `{"segmentSeconds":10,"maxVideoTasks":1}`, tc.refs)
			if err := json.Unmarshal([]byte(raw), &in); err != nil {
				t.Fatal(err)
			}
			_, err := svc.StartVideoReplication(project.UserID, project.ID, in)
			if err == nil || !strings.Contains(err.Error(), "白底人脸") {
				t.Fatalf("启动前应拦截无效白底人脸副本，实际 %v", err)
			}
		})
	}
	if _, err := svc.StartVideoReplicationAnalysis(project.UserID, project.ID, 0); err == nil || !strings.Contains(err.Error(), "白底人脸") {
		t.Fatalf("直接分析也不能绕过人脸处理，实际 %v", err)
	}
	var n int64
	if err := db.Model(&model.BillingOrder{}).Count(&n).Error; err != nil || n != 0 || len(videoReplicationRunsByShot(t, svc, project)) != 0 {
		t.Fatalf("拦截前不应产生账单或分镜任务，orders=%d err=%v", n, err)
	}
}

func TestVideoReplicationFaceAnalysisProtectsCleanPhotoUntilGeneration(t *testing.T) {
	svc, _ := newVideoReplicationTestService(t)
	raw, err := json.Marshal(VideoReplicationAnalysis{FaceReferenceResourceIDs: []string{"clean-front", "clean-side"}})
	if err != nil {
		t.Fatal(err)
	}
	project := &model.VideoReplicationProject{ID: newID(), UserID: "owner", VideoType: "face", AnalysisJSON: string(raw)}
	if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
		t.Fatal(err)
	}
	refs, err := svc.repo.VideoReplicationResourceReferences(project.UserID, []string{"clean-front", "clean-side", "detached"})
	if err != nil || len(refs) != 2 {
		t.Fatalf("分析后未生成的白底副本不应被清理 %+v %v", refs, err)
	}
}

func TestVideoReplicationFaceMultipleAnglesPreserveOriginalAssets(t *testing.T) {
	svc, db := newVideoReplicationTestService(t)
	project := &model.VideoReplicationProject{UserID: "owner", VideoType: "face"}
	source := []model.VideoReplicationAsset{
		{ID: "clip", Category: model.VideoReplicationAssetReferenceVideo, ResourceID: "video"},
		{ID: "front", Category: model.VideoReplicationAssetFaceImage, ResourceID: "original-front", IsPrimary: true},
		{ID: "side", Category: model.VideoReplicationAssetFaceImage, ResourceID: "original-side"},
		{ID: "voice", Category: model.VideoReplicationAssetVoiceAudio, ResourceID: "speech"},
	}
	for _, id := range []string{"front", "side"} {
		seedVideoFaceReference(t, db, project.UserID, "original-"+id, "clean-"+id)
	}
	params := VideoReplicationParameters{ReplaceMode: "face", FaceConsent: true, ReferenceMode: "reference", MaxReferenceImages: 3, FaceReferenceIDs: map[string]string{"original-front": "clean-front", "original-side": "clean-side"}}
	prepared, err := svc.videoReplicationFaceAssets(project, params, source)
	if err != nil {
		t.Fatal(err)
	}
	if prepared[0].ResourceID != "video" || prepared[3].ResourceID != "speech" || source[1].ResourceID != "original-front" || source[2].ResourceID != "original-side" {
		t.Fatalf("不能改写项目原图、原片或音色素材 %+v", source)
	}
	refs, err := videoReplicationPreparedReferences("face", params, prepared, nil)
	if err != nil || len(refs) != 2 || refs[0]["resourceId"] != "clean-front" || refs[1]["resourceId"] != "clean-side" || refs[0]["assetId"] != "front" || refs[1]["assetId"] != "side" {
		t.Fatalf("多角度参考图绑定不正确 %+v, %v", refs, err)
	}
	params.FaceConsent = false
	if _, err := svc.videoReplicationFaceAssets(project, params, source); err == nil || !strings.Contains(err.Error(), "肖像授权") {
		t.Fatalf("未确认授权仍使用人脸素材 %v", err)
	}
	project.VideoType = "model"
	untouched, err := svc.videoReplicationFaceAssets(project, params, source)
	if err != nil || untouched[1].ResourceID != "original-front" || strings.Contains(videoReplicationPersonSwapRule("model", params, []map[string]string{{"category": "model_image"}}), "白底") {
		t.Fatalf("其他替换模式受换脸影响 %v", err)
	}
}
