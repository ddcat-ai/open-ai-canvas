package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

func voiceTestWAV(seconds int) []byte {
	data := make([]byte, 44+seconds*16000)
	copy(data, "RIFF")
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], 8000)
	binary.LittleEndian.PutUint32(data[28:], 16000)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(len(data)-44))
	return data
}

func TestManagedVoiceLifecycle(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	svc, db := newMediaRecoveryTestService(t)
	runtime, err := newPluginRuntime(svc.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.pluginRuntime = runtime
	svc.coordinator = platform.NewCoordinatorWithRedis(nil, t.Name())
	actor := &model.User{ID: newID(), Username: "voice-user", Role: model.UserRoleAdmin}
	var designs, clones, speech atomic.Int32
	var reject, missingID atomic.Bool
	var url string
	preview := voiceTestWAV(1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/voice_design":
			designs.Add(1)
			if missingID.Load() {
				fmt.Fprint(w, `{"base_resp":{"status_code":0}}`)
				return
			}
			if reject.Load() {
				fmt.Fprint(w, `{"base_resp":{"status_code":1001}}`)
				return
			}
			fmt.Fprintf(w, `{"base_resp":{"status_code":0},"voice_id":"vendor-secret","trial_audio":"%x"}`, preview)
		case "/v1/get_voice":
			var payload struct {
				Collection string `json:"voice_type"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			fmt.Fprintf(w, `{"base_resp":{"status_code":0},"%s":[{"voice_id":"another-user"}],"has_more":false}`, payload.Collection)
		case "/v1/files/upload":
			if r.FormValue("purpose") != "voice_clone" {
				t.Error("wrong file purpose")
			}
			file, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
			} else {
				file.Close()
			}
			fmt.Fprint(w, `{"base_resp":{"status_code":0},"file":{"file_id":9007199254740993}}`)
		case "/v1/voice_clone":
			var payload struct {
				FileID  int64  `json:"file_id"`
				VoiceID string `json:"voice_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.FileID != 9007199254740993 || !strings.HasPrefix(payload.VoiceID, "vc") {
				t.Error("incorrect upload reference", err)
			}
			clones.Add(1)
			fmt.Fprintf(w, `{"base_resp":{"status_code":0},"demo_audio":"%s/preview"}`, url)
		case "/v1/t2a_v2":
			var payload struct {
				Voice struct {
					ID string `json:"voice_id"`
				} `json:"voice_setting"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Voice.ID != "vendor-secret" {
				t.Error("missing private voice", err)
			}
			speech.Add(1)
			fmt.Fprintf(w, `{"base_resp":{"status_code":0},"data":{"audio":"%s/preview"}}`, url)
		case "/preview":
			w.Header().Set("Content-Type", "audio/wav")
			w.Write(preview)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	url = server.URL
	channel := model.ModelChannel{ID: newID(), Scope: model.ChannelScopeSystem, Enabled: true, Name: "音色测试", APIKey: "test-key", BaseURL: url}
	if err := svc.encryptSystemChannelSecrets(&channel); err != nil {
		t.Fatal(err)
	}
	item := model.ChannelModel{ID: newID(), ChannelID: channel.ID, ModelKey: "speech-2.8-hd", Capability: "audio", Protocol: model.ChannelInterfaceMiniMaxSpeech, Enabled: true, BillingMode: "fixed_request", CapabilityConfigJSON: "null"}
	tier := newSelectionPriceTier(newID(), "{}", item.ModelKey, "fixed_request")
	tier.ChannelModelID = item.ID
	for _, row := range []any{actor, &channel, &item, &tier, &model.CreditAccount{UserID: actor.ID, AvailableMicrocredits: 10000000}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"creditsEnabled":true,"taskCenterEnabled":true}`}); err != nil {
		t.Fatal(err)
	}
	sel := VoiceSelection{ChannelID: channel.ID, Model: item.ModelKey}
	rate := int64(500000)
	rates := VoiceRateRequest{Selection: sel, TargetID: item.ID, Rates: VoiceRates{Clone: &rate, Design: &rate}}
	if err := svc.SaveVoiceRates(&model.User{ID: "other"}, rates); err == nil {
		t.Fatal("non-admin set prices")
	}
	if err := svc.SaveVoiceRates(actor, rates); err != nil {
		t.Fatal(err)
	}
	req := VoiceCreateRequest{Selection: sel, TargetID: item.ID, Name: "旁白", SubmissionID: newID(), Action: "design", PreviewText: "测试试听", Description: "平静男声", MaxCharge: &rate}
	run := func(t *testing.T, id string) {
		t.Helper()
		if err := svc.taskWorker().processNextTask(); err != nil {
			t.Fatal(err)
		}
		task, err := svc.repo.TaskForUser(actor.ID, id)
		if err != nil || task.Status != model.TaskStatusSucceeded || strings.Contains(task.ResultJSON, "vendor-secret") {
			t.Fatalf("task %s %s %v", task.Status, task.Error, err)
		}
		order, err := svc.repo.BillingOrder(task.BillingOrderID)
		if err != nil || order.Status != model.BillingStatusSettled {
			t.Fatalf("order: %+v %v", order, err)
		}
		var calls []model.ApiCallLog
		if err := db.Where("task_id = ?", id).Find(&calls).Error; err != nil || len(calls) == 0 {
			t.Fatal("missing voice call audit", err)
		}
		for _, call := range calls {
			if call.RequestBody != "" || call.ResponseBody != "" || call.GenerationContentJSON != "" {
				t.Fatal("private voice payload recorded", call.RequestKind)
			}
		}
	}
	underpriced := req
	underpriced.MaxCharge = new(int64)
	if _, err := svc.CreateVoiceTask(actor.ID, underpriced); err == nil {
		t.Fatal("accepted price above confirmed ceiling")
	}
	id, err := svc.CreateVoiceTask(actor.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := svc.CreateVoiceTask(actor.ID, req); err != nil || again != id {
		t.Fatal("duplicate", err)
	}
	run(t, id)
	account, err := svc.repo.CreditAccount(actor.ID)
	if err != nil || account.AvailableMicrocredits != 10000000-rate {
		t.Fatal("incorrect charge for duplicate submission", err)
	}
	library, err := svc.VoiceLibrary(context.Background(), actor, sel, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(library.Profiles) != 1 || library.Profiles[0].ActivateBefore == nil || library.Profiles[0].SampleResourceID == "" || designs.Load() != 1 {
		t.Fatalf("library: %+v", library)
	}
	if _, err := svc.ownedVoice("other", id); err == nil {
		t.Fatal("cross-user access")
	}
	t.Run("logical selection stays on the owning channel", func(t *testing.T) {
		access, err := svc.userGroupAccess(actor.ID)
		if err != nil {
			t.Fatal(err)
		}
		spec := CapabilitySpec{Capability: "audio"}
		other := item
		other.ID, other.ChannelID = newID(), newID()
		svc.routeCatalogTTL = time.Minute
		svc.routeCatalog = &routeCatalogSnapshot{LoadedAt: time.Now(), CatalogVersion: svc.currentRouteCatalogVersion(), Models: map[string]cachedLogicalModel{
			"speaker": {Model: model.LogicalModel{ID: "speaker", Capability: "audio"}, ProductSpec: spec, Routes: []cachedLogicalRoute{
				{Route: model.LogicalModelRoute{ID: "other", Enabled: true, Priority: 100, Weight: 1}, ChannelModel: other, CapabilitySpec: spec},
				{Route: model.LogicalModelRoute{ID: "owner", Enabled: true, Priority: 1, Weight: 1}, ChannelModel: item, CapabilitySpec: spec},
			}},
		}}
		for _, intent := range []ModelRequestIntent{
			{Capability: "audio", Options: map[string]any{"audioVoice": "profile:" + id}},
			ModelRequestIntentFromTaskInput(map[string]any{"mode": "audio", "config": map[string]any{"voiceProfileId": id}}, "canvas_audio", "audio"),
		} {
			route, err := svc.ResolveLogicalModel(access, "speaker", intent)
			if err != nil || route.ChannelModel.ChannelID != channel.ID {
				t.Fatal("selected a different account", err)
			}
		}
	})
	create := func(config map[string]any) (*model.Task, error) {
		config["channelId"] = channel.ID
		config["model"] = item.ModelKey
		return svc.CreateTask(actor.ID, CreateTaskRequest{Type: "canvas_audio", Prompt: "你好", Input: map[string]any{"mode": "audio", "config": config}})
	}
	if _, err := create(map[string]any{"audioVoice": "vendor-secret"}); err == nil {
		t.Fatal("accepted raw voice ID")
	}
	_, err = svc.CreateTask(actor.ID, CreateTaskRequest{Type: "canvas_audio", Prompt: "你好", Input: map[string]any{
		"mode": "audio", "config": map[string]any{"channelId": channel.ID, "model": item.ModelKey},
		"metadata": map[string]any{"providerOptions": map[string]any{" minimax-speech ": map[string]any{"voice": "vendor-secret"}}},
	}})
	if err == nil {
		t.Fatal("accepted raw voice ID through provider options")
	}
	task, err := create(map[string]any{"voiceProfileId": id, "audioFormat": "wav"})
	if err != nil {
		t.Fatal(err)
	}
	run(t, task.ID)
	saved, err := svc.ownedVoice(actor.ID, id)
	if err != nil || saved.ActivatedAt == nil || speech.Load() != 1 {
		t.Fatal("synthesis did not activate voice", err)
	}
	t.Run("clone", func(t *testing.T) {
		req := req
		if _, err := exec.LookPath("ffprobe"); err != nil {
			t.Skip("requires ffprobe")
		}
		sample := voiceTestWAV(11)
		res, err := svc.UploadResourceFile(actor.ID, "sample.wav", int64(len(sample)), "audio", 0, 0, 0, bytes.NewReader(sample))
		if err != nil {
			t.Fatal(err)
		}
		req.Action, req.Description, req.ResourceID, req.SubmissionID = "clone", "", res.ID, newID()
		if _, err := svc.CreateVoiceTask(actor.ID, req); err == nil {
			t.Fatal("missing consent")
		}
		req.Consent = true
		id, err := svc.CreateVoiceTask(actor.ID, req)
		if err != nil {
			t.Fatal(err)
		}
		run(t, id)
		saved, err := svc.ownedVoice(actor.ID, id)
		if err != nil || saved.RemoteID != "vc"+id || saved.SampleResourceID == "" || saved.SampleResourceID == res.ID || clones.Load() != 1 {
			t.Fatal("invalid cloned voice", err)
		}
	})
	t.Run("explicit rejection refunds reservation", func(t *testing.T) {
		reject.Store(true)
		defer reject.Store(false)
		req.SubmissionID = newID()
		id, err := svc.CreateVoiceTask(actor.ID, req)
		if err != nil {
			t.Fatal(err)
		}
		workerErr := svc.taskWorker().processNextTask()
		task, err := svc.repo.TaskForUser(actor.ID, id)
		if err != nil || task.Status != model.TaskStatusFailed || !strings.Contains(task.Error, "拒绝音色") {
			t.Fatal("unexpected rejection result", task, err, workerErr)
		}
		order, err := svc.repo.BillingOrder(task.BillingOrderID)
		if err != nil || order.Status != model.BillingStatusRefunded {
			t.Fatalf("order not refunded: %v %v", order, err)
		}
	})
	t.Run("unconfirmed creation keeps the order for review", func(t *testing.T) {
		missingID.Store(true)
		defer missingID.Store(false)
		before := designs.Load()
		req.SubmissionID = newID()
		id, err := svc.CreateVoiceTask(actor.ID, req)
		if err != nil {
			t.Fatal(err)
		}
		workerErr := svc.taskWorker().processNextTask()
		task, err := svc.repo.TaskForUser(actor.ID, id)
		if err != nil || task.Status != model.TaskStatusFailed {
			t.Fatal("unconfirmed creation must not succeed", err, workerErr)
		}
		order, err := svc.repo.BillingOrder(task.BillingOrderID)
		if err != nil || order.Status != model.BillingStatusUncertain {
			t.Fatal("order must remain under review", order, err)
		}
		if _, err := svc.ownedVoice(actor.ID, id); err == nil {
			t.Fatal("unconfirmed profile should not be selectable")
		}
		if again, err := svc.CreateVoiceTask(actor.ID, req); err != nil || again != id {
			t.Fatal("replay did not return original task", err)
		}
		if _, err := svc.processVoiceTask(context.Background(), *task); !isRouteDispatchUncertain(err) || designs.Load() != before+1 {
			t.Fatal("dispatch was not protected against replay", err)
		}
	})
	t.Run("expired profile is unavailable until upstream confirms activation", func(t *testing.T) {
		if err := db.Model(&model.VoiceProviderBinding{}).Where("profile_id = ?", id).Updates(map[string]any{
			"activated_at": nil, "activate_before": time.Now().Add(-time.Hour),
		}).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := create(map[string]any{"voiceProfileId": id}); err == nil {
			t.Fatal("accepted an expired voice")
		}
	})
}
