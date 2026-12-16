package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func TestVideoReplicationOneClickQuote(t *testing.T) {
	// 实际复现：原片音乐分离提示，1 个视频、3 积分、音色 1 路、无额外参考图。
	project := &model.VideoReplicationProject{ID: "project", UserID: "user", VideoType: "product"}
	assets := []model.VideoReplicationAsset{{ID: "img", ResourceID: "image", Category: model.VideoReplicationAssetProductImage}}
	params := VideoReplicationParameters{Auto: true, SubmissionID: "one-click", Model: "selected", AutoEstimate: 3, MaxVideoTasks: 1, ReplaceMode: "product"}
	params.AutoScope = replicationAutoScope(project, params, assets)
	raw, _ := json.Marshal(params)
	project.ParametersJSON = string(raw)
	params = videoReplicationParameters(project)
	review := VideoReplicationExecution{VideoTasks: 1, VideoCredits: 3, ReferenceAudios: 1, AudioMode: videoReplicationAudioNative, ReferenceSeconds: []float64{10}}
	review.notice("口播会重新生成，背景音乐从原片分离。若分离失败，将在视频生成前停止。")
	review.matchesSubmission = params.AutoScope != "" && params.AutoScope == replicationAutoScope(project, params, assets)
	if !review.canStart(params) {
		t.Fatal("unchanged one-click order paused for background music")
	}
	for _, tc := range []struct {
		name   string
		change func(*VideoReplicationExecution, *VideoReplicationParameters)
	}{
		{"legacy", func(_ *VideoReplicationExecution, p *VideoReplicationParameters) { p.AutoScope = "" }},
		{"explicit preview", func(_ *VideoReplicationExecution, p *VideoReplicationParameters) { p.ConfirmFirst = true }},
		{"one extra microcredit", func(r *VideoReplicationExecution, _ *VideoReplicationParameters) { r.VideoCredits += .000001 }},
		{"extra image", func(r *VideoReplicationExecution, _ *VideoReplicationParameters) { r.ImageTasks++ }},
		{"extra video", func(r *VideoReplicationExecution, _ *VideoReplicationParameters) { r.VideoTasks++ }},
		{"model changed", func(_ *VideoReplicationExecution, p *VideoReplicationParameters) { p.Model = "other" }},
		{"new submission", func(_ *VideoReplicationExecution, p *VideoReplicationParameters) { p.SubmissionID = "new" }},
		{"unknown warning", func(r *VideoReplicationExecution, _ *VideoReplicationParameters) {
			r.Warnings = append(r.Warnings, "原片参考不完整")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, p := review, params
			tc.change(&r, &p)
			r.matchesSubmission = p.AutoScope != "" && p.AutoScope == replicationAutoScope(project, p, assets)
			if r.canStart(p) {
				t.Fatal("unapproved change accepted")
			}
		})
	}
	assets[0].ResourceID = "other"
	if params.AutoScope == replicationAutoScope(project, params, assets) {
		t.Fatal("different material reused submission")
	}
}
