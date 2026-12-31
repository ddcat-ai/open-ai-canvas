package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestFormatDramaUserErrorTranslatesDeveloperJargon(t *testing.T) {
	cases := []struct {
		raw      string
		kind     string
		forbid   string
		mustHave string
	}{
		{
			raw:      "作品改编失败：作品圣经解析失败：模型没有返回可解析的 JSON",
			kind:     "paused",
			forbid:   "JSON",
			mustHave: "作品设定整理",
		},
		{
			raw:      "分镜脚本解析失败：模型没有返回可解析的 JSON，请查看原任务或重新改编本集",
			kind:     "episode_error",
			forbid:   "JSON",
			mustHave: "剧本分镜",
		},
		{
			raw:      "HTTP 524 context deadline exceeded",
			kind:     "video",
			forbid:   "524",
			mustHave: "超时",
		},
		{
			raw:      "sensitive_words_detected",
			kind:     "video",
			forbid:   "sensitive_words",
			mustHave: "安全规范",
		},
	}
	for _, tc := range cases {
		got := formatDramaUserError(tc.raw, tc.kind)
		if strings.Contains(got, tc.forbid) {
			t.Fatalf("user error leaked dev term %q: %q", tc.forbid, got)
		}
		if !strings.Contains(got, tc.mustHave) {
			t.Fatalf("user error missing %q: %q", tc.mustHave, got)
		}
	}
}

func TestDramaBibleDeadlockFixAndAutoJSONRepair(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	summary := createTestDramaWithMedia(t, svc, DramaReviewAuto, DramaMediaManual)
	projectID := summary.Project.ID
	textCalls := 0
	repairCalls := 0
	svc.dramaTaskHook = func(user string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
		task, err := upstream.submit(user, req, timeline)
		if err != nil || req.Type != "canvas_text" {
			return task, err
		}
		sys := stringValue(req.Input["config"].(map[string]any)["systemPrompt"])
		if strings.Contains(sys, "JSON 格式化器") {
			repairCalls++
			raw, _ := json.Marshal(map[string]string{"mode": "text", "text": `{"logline":"退婚逆袭","tone":"爽燃","visualRules":"冷暖对比","characters":[{"name":"林晚","role":"主角","appearance":"黑衣长发","looks":[]}],"props":[],"scenes":[{"name":"客厅","appearance":"中式大厅"}]}`})
			task.ResultJSON = string(raw)
			return task, upstream.db.Save(task).Error
		}
		if strings.Contains(sys, "作品圣经") {
			textCalls++
			if textCalls == 1 {
				// 第一次故意返回纯 Markdown 散文（完全无 JSON 括号），触发 AI JSON 修复而非死锁。
				raw, _ := json.Marshal(map[string]string{"mode": "text", "text": strings.Repeat("角色：林晚，黑衣长发，主角；场景：客厅，中式大厅，灯光冷峻。", 4)})
				task.ResultJSON = string(raw)
				return task, upstream.db.Save(task).Error
			}
		}
		return task, nil
	}

	runDramaTicks(t, svc, projectID, 8)
	casts, err := svc.repo.DramaCasts(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if repairCalls != 1 || textCalls != 1 || len(casts) < 2 {
		t.Fatalf("expected 1 bible call + 1 auto json repair saving casts, got textCalls=%d repairCalls=%d casts=%d", textCalls, repairCalls, len(casts))
	}
}

func TestDramaTextTaskTransientAutoRetry(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	summary := createTestDramaWithMedia(t, svc, DramaReviewAuto, DramaMediaManual)
	projectID := summary.Project.ID
	bibleAttempts := 0
	svc.dramaTaskHook = func(user string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
		task, err := upstream.submit(user, req, timeline)
		if err != nil || req.Type != "canvas_text" {
			return task, err
		}
		sys := stringValue(req.Input["config"].(map[string]any)["systemPrompt"])
		if !strings.Contains(sys, "作品圣经") {
			return task, nil
		}
		bibleAttempts++
		if bibleAttempts == 1 {
			task.Status, task.ResultJSON, task.Error = model.TaskStatusFailed, "", "HTTP 503 service_unavailable"
			if err := upstream.db.Save(task).Error; err != nil {
				t.Fatal(err)
			}
			log := model.ApiCallLog{ID: newID(), TaskID: task.ID, Status: model.ApiCallStatusFailed, RequestKind: "create", StatusCode: 503, ErrorCode: "service_unavailable"}
			return task, upstream.db.Create(&log).Error
		}
		return task, nil
	}

	runDramaTicks(t, svc, projectID, 3)
	// 第一次 503 后项目不能被暂停，且作业进入退避重试排队。
	row, err := svc.repo.DramaProduction(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != model.DramaStatusRunning {
		t.Fatalf("project must stay running on transient text 503, got %s (%s)", row.Status, row.PauseReason)
	}
	if err := upstream.db.Model(&model.DramaJob{}).Where("project_id=? AND status=?", projectID, model.DramaJobQueued).Update("next_retry_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	runDramaTicks(t, svc, projectID, 5)
	if bibleAttempts != 2 {
		t.Fatalf("expected 2 bible attempts (1 fail + 1 auto retry), got %d", bibleAttempts)
	}
	row, err = svc.repo.DramaProduction(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Stage != model.DramaStageProduce {
		t.Fatalf("expected stage produce after text retry recovery, got %s", row.Stage)
	}
}

func TestDramaContentPolicyAutoSafeRewrite(t *testing.T) {
	svc, upstream := newDramaTestService(t)
	settings := DramaSettings{
		Models:          fakeDramaModels,
		MediaMode:       DramaMediaAuto,
		ReviewMode:      DramaReviewAuto,
		VideoContinuity: DramaContinuityParallel,
		Passthrough:     true,
		AutoSafeRewrite: true,
	}
	summary, err := svc.CreateDrama("usr-drama", CreateDramaRequest{
		Name:         "雨夜追逐",
		Start:        true,
		SourceFormat: model.DramaSourceStoryboard,
		Settings:     settings,
		Chapters:     []DramaChapterInput{{Title: "第1集", Text: "镜号,时长,动作\n01,4,雨夜持刀对峙"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	projectID := summary.Project.ID
	videoCalls := 0
	safeRewrites := 0
	svc.dramaTaskHook = func(user string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error) {
		task, err := upstream.submit(user, req, timeline)
		if err != nil {
			return task, err
		}
		if req.Type == "canvas_text" {
			sys := stringValue(req.Input["config"].(map[string]any)["systemPrompt"])
			if strings.Contains(sys, "合规润色") {
				safeRewrites++
				raw, _ := json.Marshal(map[string]string{"mode": "text", "text": "雨夜剪影对峙，眼神冷峻，光影紧张。"})
				task.ResultJSON = string(raw)
				return task, upstream.db.Save(task).Error
			}
			return task, nil
		}
		if req.Type == "canvas_video" {
			videoCalls++
			if videoCalls == 1 {
				task.Status, task.ResultJSON, task.Error = model.TaskStatusFailed, "", "content_policy"
				if err := upstream.db.Save(task).Error; err != nil {
					t.Fatal(err)
				}
				log := model.ApiCallLog{ID: newID(), TaskID: task.ID, Status: model.ApiCallStatusFailed, RequestKind: "create", StatusCode: 400, ErrorCode: "content_policy", ProviderStatus: "failed"}
				return task, upstream.db.Create(&log).Error
			}
			if !strings.Contains(req.Prompt, "雨夜剪影对峙") {
				t.Fatalf("second video call must use safe-rewritten prompt, got: %s", req.Prompt)
			}
		}
		return task, nil
	}

	runDramaTicks(t, svc, projectID, 15)
	if safeRewrites != 1 || videoCalls != 2 {
		t.Fatalf("expected 1 safe rewrite + 2 video calls, got safeRewrites=%d videoCalls=%d", safeRewrites, videoCalls)
	}
	detail, err := svc.DramaEpisodeDetail("usr-drama", projectID, summary.Episodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Segments[0].VideoStatus != model.DramaMediaReady {
		t.Fatalf("expected segment ready after safe rewrite, got %s (%s)", detail.Segments[0].VideoStatus, detail.Segments[0].VideoError)
	}
}
