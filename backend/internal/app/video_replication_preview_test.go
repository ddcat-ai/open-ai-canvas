package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestVideoReplicationWakeAfterCommit(t *testing.T) {
	s := &Service{videoReplicationSyncWake: make(chan struct{}, 1)}
	for _, task := range []model.Task{{Type: "canvas_video", Status: model.TaskStatusRunning}, {Type: "canvas_text", Status: model.TaskStatusSucceeded}} {
		s.wakeVideoReplicationAfterTask(&task)
	}
	if len(s.videoReplicationSyncWake) != 0 {
		t.Fatal("unexpected wake")
	}
	for _, kind := range []string{"canvas_video", model.TaskTypeTimelineRender} {
		task := &model.Task{Type: kind, Status: model.TaskStatusSucceeded}
		s.wakeVideoReplicationAfterTask(task)
		s.wakeVideoReplicationAfterTask(task)
		if len(s.videoReplicationSyncWake) != 1 {
			t.Fatal("wake lost or unbounded queue")
		}
		<-s.videoReplicationSyncWake
	}
}

func TestVideoReplicationPreviewResourceAndRaces(t *testing.T) {
	s, db := newVideoReplicationTestService(t)
	o := model.VideoReplicationOutput{ID: "out", ProjectID: "p", UserID: "u", Status: "checking", ResourceID: "raw"}
	if err := db.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
	read := func() VideoReplicationOutputView {
		t.Helper()
		rows, err := s.repo.VideoReplicationOutputs("u", "p")
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		return replicationOutputView(rows[0])
	}
	if ok, err := s.repo.ClaimVideoReplicationOutputCheck(o.ID); err != nil || !ok {
		t.Fatal("claim", err)
	}
	save := func(user string) {
		t.Helper()
		if err := s.repo.SaveVideoReplicationPreview(user, "out", `{"previewResourceId":"composite"}`); err != nil {
			t.Fatal(err)
		}
	}
	save("intruder")
	if v := read(); v.PreviewReady {
		t.Fatal("unowned preview")
	}
	save("u")
	if err := s.repo.AdvanceVideoReplicationRender("out", "running", map[string]any{"status": "checking"}); err != nil {
		t.Fatal(err)
	}
	if v := read(); !v.PreviewReady || v.Status != "inspecting" || v.ResourceID != "composite" || v.Quality != nil {
		t.Fatalf("missing or mislabeled preview %+v", v)
	}
	if ok, err := s.repo.ClaimVideoReplicationOutputCheck(o.ID); err != nil || ok {
		t.Fatal("duplicate claim", err)
	}
	if err := s.repo.UpdateVideoReplicationOutput(o.ID, map[string]any{"status": "succeeded", "resource_id": "composite", "quality_json": `{"passed":true}`}); err != nil {
		t.Fatal(err)
	}
	save("u")
	if v := read(); v.PreviewReady || v.Quality == nil || !v.Quality.Passed {
		t.Fatalf("stale preview overwrote verdict %+v", v)
	}
}

// Keep the mock vision provider blocked while the real output and original are
// probed, sampled and exported. The viewer must not wait for a model verdict.
func TestVideoReplicationPreviewBeforeVision(t *testing.T) {
	bin := requireVideoReplicationFFmpeg(t)
	f := newVideoReplicationCostFixture(t)
	svc, db := f.svc, f.db
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AutoMigrate(&model.AgentStorageUsage{}, &model.VideoReplicationProject{}, &model.VideoReplicationAsset{}, &model.VideoReplicationShotRun{}, &model.VideoReplicationOutput{}))
	must(db.Create(&model.AgentStorageUsage{UserID: "owner"}).Error)
	must(db.Model(&model.ModelChannel{}).Where("id=?", "ch-1").Updates(map[string]any{"api_key": "fixture-key", "api_format": "openai"}).Error)
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "vision-test")
	profile.Text.References.MaxImages = 12
	must(db.Model(&model.ChannelModel{}).Where("id=?", "cm-text").Updates(map[string]any{"protocol": model.ChannelInterfaceChatCompletion, "capability_config_json": mustEncodeModelCapabilityConfig(t, profile)}).Error)
	must(svc.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"vision":{"channelModelId":"cm-text"}}`}))
	must(svc.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true}`}))
	dir := filepath.Join(svc.dataDir, "resources")
	must(os.MkdirAll(dir, 0700))
	makeReplicationClip(t, bin, filepath.Join(dir, "source.mp4"), 2, 2, false)
	makeReplicationClip(t, bin, filepath.Join(dir, "generated.mp4"), 4, 1, true)
	must(extractVideoReplicationFrame(context.Background(), bin, filepath.Join(dir, "generated.mp4"), 1300, filepath.Join(dir, "product.jpg")))
	project := model.VideoReplicationProject{ID: "preview", Status: model.VideoReplicationStatusComposing, VideoType: "product", UserID: "owner", ParametersJSON: `{"replaceMode":"product"}`}
	must(db.Create(&project).Error)
	for _, id := range []string{"source", "generated", "product"} {
		r := model.Resource{ID: id, UserID: "owner", Kind: "video", Provider: "local", Status: model.ResourceStatusReady, ObjectKey: id + ".mp4", MimeType: "video/mp4"}
		category := model.VideoReplicationAssetReferenceVideo
		if id == "product" {
			r.Kind, r.ObjectKey, r.MimeType = "image", "product.jpg", "image/jpeg"
			category = model.VideoReplicationAssetProductImage
		}
		must(db.Create(&r).Error)
		if id != "generated" {
			must(db.Create(&model.VideoReplicationAsset{ID: "asset-" + id, ProjectID: project.ID, UserID: project.UserID, Category: category, ResourceID: id, IsPrimary: true, DurationMs: 4000}).Error)
		}
	}
	o := model.VideoReplicationOutput{ID: "output", ProjectID: project.ID, UserID: project.UserID, Status: "checking", ResourceID: "generated", DurationMs: 4000}
	must(db.Create(&o).Error)
	blocked := make(chan struct{}, 1)
	release := make(chan struct{})
	defer func() {
		if release != nil {
			close(release)
		}
	}()
	gate := release
	f.reply.Store(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content json.RawMessage }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		sheets := 0
		for _, m := range req.Messages {
			var parts []struct {
				Image struct{ URL string } `json:"image_url"`
			}
			if json.Unmarshal(m.Content, &parts) != nil {
				continue
			}
			for _, p := range parts {
				if p.Image.URL == "" {
					continue
				}
				img, err := jpeg.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.TrimPrefix(p.Image.URL, "data:image/jpeg;base64,"))))
				if err != nil {
					t.Error(err)
					continue
				}
				if img.Height >= 1344 && img.Width == 760 {
					sheets++
				}
			}
		}
		if sheets != 2 {
			t.Errorf("expected two complete 3x3 portrait sheets, got %d", sheets)
		}
		blocked <- struct{}{}
		<-gate
		videoReplicationVoiceBudgetReply(w, map[string]any{"targets": []any{}})
	})
	start := time.Now()
	svc.runVideoReplicationQuality(project.UserID, o, true)
	select {
	case <-blocked:
	case <-time.After(15 * time.Second):
		t.Fatal("vision was never called")
	}
	must(svc.syncVideoReplication(context.Background(), &project))
	view, err := svc.videoReplicationView(&project)
	must(err)
	if len(view.Outputs) != 1 || !view.Outputs[0].PreviewReady || view.Outputs[0].Status != "inspecting" || view.Outputs[0].Quality != nil || view.Status != model.VideoReplicationStatusComposing || view.Progress != 98 {
		t.Fatalf("review blocked preview or falsely passed: %+v", view)
	}
	t.Logf("playable while upstream review is pending after %v", time.Since(start))
	comparison, err := svc.PrepareVideoReplicationComparison(context.Background(), project.UserID, project.ID, o.ID)
	must(err)
	comparison.Close()
	close(release)
	release = nil
	stop := time.Now().Add(5 * time.Second)
	for {
		rows, err := svc.repo.VideoReplicationOutputs(project.UserID, project.ID)
		must(err)
		current := replicationOutputView(rows[0])
		if current.Status == "quality_failed" {
			if current.PreviewReady || current.ResourceID != "generated" || current.Quality == nil || current.Quality.Passed || f.calls.Load() != 1 {
				t.Fatal("review lost or duplicated", current)
			}
			break
		}
		if current.Status != "inspecting" || time.Now().After(stop) {
			t.Fatalf("missing evidence certified or review hung: %+v", current)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
