package app

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestVideoReplicationFriendlyTransportErrors(t *testing.T) {
	endpoint := "https://model.example.test/v1/chat/completions?api_key=fixture-secret"
	deadline := fmt.Errorf("视频理解失败：%w", &url.Error{Op: "Post", URL: endpoint, Err: context.DeadlineExceeded})
	cases := []struct{ name, input, want string }{
		{"wrapped deadline", deadline.Error(), "视频理解失败：模型服务响应超时，请稍后重试"},
		{"ASCII legacy prefix", `视频理解失败:Post "` + endpoint + `": context deadline exceeded`, "视频理解失败：模型服务响应超时，请稍后重试"},
		{"client timeout", `Post "` + endpoint + `": net/http: request canceled (Client.Timeout exceeded while awaiting headers)`, "模型服务响应超时，请稍后重试"},
		{"body read timeout", "分段规划失败：read tcp 10.0.0.2:345 -> 10.0.0.1:443: i/o timeout", "分段规划失败：模型服务响应超时，请稍后重试"},
		{"cancelled", `Post "` + endpoint + `": context canceled`, "模型请求已取消"},
		{"EOF", `视频理解失败：Post "` + endpoint + `": unexpected EOF`, "视频理解失败：与模型服务的连接中断，请稍后重试"},
		{"reset", `Post "` + endpoint + `": read tcp 10.0.0.1:443: connection reset by peer`, "与模型服务的连接中断，请稍后重试"},
		{"DNS", `Post "` + endpoint + `": dial tcp: lookup model.example.test: no such host`, "模型服务地址无法解析，请联系管理员检查渠道配置"},
		{"certificate", `Post "` + endpoint + `": tls: failed to verify certificate: x509: certificate has expired`, "模型服务证书校验失败，请联系管理员检查渠道配置"},
		{"refused", `Post "` + endpoint + `": dial tcp 10.0.0.1:443: connect: connection refused`, "无法连接模型服务，请稍后重试或联系管理员检查渠道配置"},
		{"unknown transport", `Post "` + endpoint + `": unknown gateway error`, "模型服务请求失败，请稍后重试或联系管理员检查渠道配置"},
		{"URL does not classify cause", `Post "https://timeout.example.test/429/eof": unknown gateway error`, "模型服务请求失败，请稍后重试或联系管理员检查渠道配置"},
		{"sensitive header", "Authorization: Bearer fixture-secret", "模型服务请求失败，请稍后重试或联系管理员检查渠道配置"},
		{"local validation", "模型未返回镜头拆解", "模型未返回镜头拆解"},
		{"budget action", "积分不足，请充值后重试", "积分不足，请充值后重试"},
		{"stage only", "分析失败", "分析失败"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := videoReplicationFriendlyError(tc.input)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			for _, forbidden := range []string{"https://", "model.example.test", "fixture-secret", "dial tcp", "context deadline", "Post \""} {
				if strings.Contains(got, forbidden) {
					t.Fatalf("unsafe error returned: %q", got)
				}
			}
			if again := videoReplicationFriendlyError(got); again != got {
				t.Fatalf("formatting not idempotent: %q -> %q", got, again)
			}
		})
	}
}

func TestVideoReplicationLegacyErrorsAreSafeOnReadWithoutRewritingHistory(t *testing.T) {
	svc, project, db := videoReplicationAcceptanceProject(t, VideoReplicationParameters{}, 1)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	raw := `视频理解失败：Post "https://model.example.test/v1/chat/completions?api_key=fixture-secret": context deadline exceeded`
	want := "视频理解失败：模型服务响应超时，请稍后重试"
	if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"status": model.VideoReplicationStatusFailed, "stage": "分析失败", "error": raw, "pause_reason": raw}); err != nil {
		t.Fatal(err)
	}
	project, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.VideoReplicationShotRun{ID: newID(), ProjectID: project.ID, UserID: project.UserID, ShotID: "shot_0", Status: "failed", Error: raw}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.VideoReplicationOutput{ID: newID(), ProjectID: project.ID, UserID: project.UserID, Status: "failed", Error: raw}).Error; err != nil {
		t.Fatal(err)
	}
	view, err := svc.videoReplicationView(project)
	if err != nil {
		t.Fatal(err)
	}
	if view.Error != want || view.PauseReason != want || view.Stage != "分析失败" || len(view.Runs) != 1 || view.Runs[0].Error != want || len(view.Outputs) != 1 || view.Outputs[0].Error != want {
		t.Fatalf("unsafe view: %+v", view)
	}
	list, err := svc.VideoReplicationProjects(project.UserID, 30, false)
	if err != nil || len(list) != 1 || list[0].Error != want {
		t.Fatalf("unsafe user list: %+v %v", list, err)
	}
	actor := &model.User{ID: "test-admin", Role: "admin", Status: "active"}
	admin, err := svc.AdminVideoReplicationProjects(actor, 30)
	if err != nil || len(admin) != 1 || admin[0].Error != want {
		t.Fatalf("unsafe admin list: %+v %v", admin, err)
	}
	overview, err := svc.AdminVideoReplicationOverview(actor, 7)
	if err != nil || len(overview.RecentErrors) != 1 || overview.RecentErrors[0].Error != want {
		t.Fatalf("unsafe overview: %+v %v", overview, err)
	}
	stored, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || stored.Error != raw || stored.PauseReason != raw {
		t.Fatalf("read modified diagnostic history: %+v %v", stored, err)
	}
	if project.Error != raw {
		t.Fatal("view formatting mutated its input")
	}
}
