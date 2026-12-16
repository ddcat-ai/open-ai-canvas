package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestVideoReplicationTimeoutHistoryViews(t *testing.T) {
	svc, project, _ := videoReplicationAcceptanceProject(t, VideoReplicationParameters{}, 1)
	const raw = "分段规划失败：素材与原片的关系未能确认：Post \"https://example.invalid/v1/chat/completions?token=hidden\": 等待模型响应超时，请稍后重试"
	err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{
		"status": model.VideoReplicationStatusFailed, "error": raw, "stage": "分析失败", "pause_reason": raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	summaries, err := svc.VideoReplicationProjects(project.UserID, 24, false)
	if err != nil || len(summaries) != 1 {
		t.Fatalf("list: %v (%d)", err, len(summaries))
	}
	gallery, err := svc.VideoReplicationGallery(project.UserID, 24)
	if err != nil || len(gallery) != 1 {
		t.Fatalf("gallery: %v (%d)", err, len(gallery))
	}
	detail, err := svc.VideoReplicationProject(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []any{summaries[0], gallery[0], detail} {
		b, err := json.Marshal(item)
		if err != nil || !strings.Contains(string(b), "素材匹配超时") || strings.Contains(string(b), "example.invalid") || strings.Contains(string(b), "hidden") {
			t.Fatalf("unsafe or unhelpful history for %T: %v", item, err)
		}
	}
	saved, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || saved.Error != raw || saved.Status != model.VideoReplicationStatusFailed {
		t.Fatalf("read changed original failure: %v", err)
	}
}

func TestVideoReplicationPublicMessages(t *testing.T) {
	p := model.VideoReplicationProject{Status: model.VideoReplicationStatusAnalyzing, Stage: "首次素材匹配超时，正在重试"}
	replicationPublicMessages(&p)
	if !strings.Contains(p.Stage, "正在重试") {
		t.Fatalf("retry progress lost: %q", p.Stage)
	}
	for _, raw := range []string{"第 1 段缺少投影效果，请重新分析", "已暂停：继续提交将超过确认预算 3.00 积分", "正在自动重试素材匹配", ""} {
		if got := replicationPublicMessage(raw); got != raw {
			t.Fatalf("lost actionable detail: %q", got)
		}
	}
	for _, raw := range []string{"Post https://example.invalid: context deadline exceeded", "材料读取失败；上游：secret", "dial tcp 192.0.2.1:443: i/o timeout"} {
		if got := replicationPublicMessage(raw); strings.ContainsAny(got, "0123456789") || strings.Contains(got, "example.invalid") || strings.Contains(got, "secret") {
			t.Fatalf("raw details leaked: %q", got)
		}
	}
}
