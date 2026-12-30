package app

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

func TestModelReleaseSurvivesUpgradeAndRestart(t *testing.T) {
	allowLoopbackProviderTest(t)
	t.Setenv("REDIS_URL", "")
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", t.TempDir())
	svc, db := newMediaRecoveryTestService(t)
	var err error
	svc.coordinator, err = platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	restart := func() {
		t.Helper()
		svc.pluginRuntime, err = newPluginRuntime(svc.dataDir)
		if err != nil {
			t.Fatal(err)
		}
	}
	restart()
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests = append(requests, req.Method+" "+req.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"original-job","status":"processing"}`)
	}))
	defer server.Close()
	channel := model.ModelChannel{ID: "release-channel", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: server.URL, APIKey: "fixture"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	const providerID = "release-video"
	archive := func(version, path string) []byte {
		return testPluginPackage(t, []byte(fmt.Sprintf(`{"apiVersion":"yingce.plugin/v2","id":"release-family","version":%q,"name":"Release test","author":"Test","documentation":"# Test","contributes":{"providers":[{"id":"release-video","label":"Release video","capabilities":["video"],"scopes":["admin.system-channel","canvas"],"detachedPolling":true,"create":{"method":"POST","path":"/%[2]s/jobs","body":{"model":{"$ref":"request.model"}}},"poll":{"method":"GET","path":"/%[2]s/jobs/{{taskId}}"},"cancel":{"method":"DELETE","path":"/%[2]s/jobs/{{taskId}}"},"response":{"taskIdPaths":["id"],"statusPaths":["status"]}}]}}`, version, path)))
	}
	install := func(version, path string) PluginView {
		t.Helper()
		item, err := svc.InstallPluginForAdmin(admin, archive(version, path), "release.yingce-plugin")
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	save := func(key, digest string, previous *model.ChannelModel) *model.ChannelModel {
		t.Helper()
		req := ChannelModelRequest{ModelKey: key, Protocol: providerID, ProtocolRelease: digest, Capability: "video", CapabilityConfig: DefaultModelCapabilityConfigForModel(providerID, key), PriceTiers: []ChannelModelPriceTierRequest{{BillingMode: "fixed_request", PriceConfigured: true}}}
		id := ""
		if previous != nil {
			id, req.ExpectedUpdatedAt, req.ExpectedPriceVersion = previous.ID, previous.UpdatedAt, previous.PriceVersion
		}
		row, err := svc.SaveAdminChannelModel(admin, channel.ID, id, req)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	userID := testGroupUserID(svc)
	taskRequest := func(key string) CreateTaskRequest {
		return CreateTaskRequest{Type: "canvas_video", Prompt: "test", Input: map[string]any{"mode": "video", "config": map[string]any{"channelId": channel.ID, "model": key, "protocolRelease": "client-value"}}}
	}
	create := func(key string) *model.Task {
		t.Helper()
		job, err := svc.CreateTask(userID, taskRequest(key))
		if err != nil {
			t.Fatal(err)
		}
		stored, err := svc.repo.Task(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	run := func(task *model.Task) {
		t.Helper()
		_, _, err := svc.processTask(t.Context(), *task)
		var pending providerStatePendingError
		if !errors.As(err, &pending) || pending.TaskID != "original-job" {
			t.Fatalf("dispatch: %v", err)
		}
	}
	first := install("1.0.0", "first")
	oldSKU := save("standard", "", nil)
	unboundSKU := save("legacy-unbound", "", nil)
	if err := db.Model(unboundSKU).UpdateColumn("protocol_release", "").Error; err != nil {
		t.Fatal(err)
	}
	oldJob := create(oldSKU.ModelKey)
	var binding taskProtocolBinding
	if err := json.Unmarshal([]byte(oldJob.ProtocolBindingJSON), &binding); err != nil || binding.Digest != first.SHA256 || binding.PluginID != "release-family" || binding.ProviderID != providerID {
		t.Fatalf("bad admitted binding: %v %v", binding, err)
	}
	attempt, err := svc.beginTaskRouteAttempt(oldJob)
	if err != nil || attempt.ProtocolBindingJSON != oldJob.ProtocolBindingJSON || attempt.ChannelModelID != oldSKU.ID || attempt.ChannelID != channel.ID {
		t.Fatalf("attempt binding: %v", err)
	}
	run(oldJob)
	second := install("2.0.0", "second")
	if _, err := svc.InstallPluginForAdmin(admin, archive("1.0.0", "modified"), "changed.yingce-plugin"); err == nil {
		t.Fatal("replaced archived release")
	}
	if _, err := selectModelRelease(svc.protocolRegistry(), "other-provider", first.SHA256); err == nil {
		t.Fatal("accepted unrelated provider")
	}
	if _, err := svc.ResolveSystemProxyContract(providerID, strings.Repeat("0", 64)); err == nil {
		t.Fatal("unknown release fell back to the current version")
	}
	historical := *oldJob
	historical.ProtocolBindingJSON, historical.ProviderRequestID, historical.Status = "", "original-job", model.TaskStatusFailed
	if _, err := svc.queryFailedVideoTask(t.Context(), &historical, userID); err == nil || !strings.Contains(err.Error(), "历史任务缺少可核验的插件版本") {
		t.Fatalf("historical receipt without a snapshot used an ambiguous release: %v", err)
	}
	newSKU := save("flash", second.SHA256, nil)
	if first.SHA256 != save(oldSKU.ModelKey, "", oldSKU).ProtocolRelease {
		t.Fatal("ordinary edit upgraded the old model")
	}
	run(create(oldSKU.ModelKey))
	newJob := create(newSKU.ModelKey)
	run(newJob)
	catalog, err := svc.ModelCatalogForGuest()
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Channels) != 1 || !slices.ContainsFunc(catalog.Channels[0].Models, func(item PublicChannelModel) bool {
		return item.ID == unboundSKU.ID && item.Available
	}) {
		t.Fatal("available unbound video model missing from public catalog")
	}
	queued := create(unboundSKU.ModelKey)
	queuedBinding, err := decodeTaskProtocolBinding(queued.ProtocolBindingJSON)
	if err != nil || queuedBinding.Digest != second.SHA256 || queuedBinding.Version != "2.0.0" {
		t.Fatalf("unbound model task did not pin the current release: %v, %v", queuedBinding, err)
	}
	storedSKU, err := svc.repo.ChannelModel(unboundSKU.ID)
	if err != nil || storedSKU.ProtocolRelease != "" {
		t.Fatalf("reading the catalog or admitting a task changed the unbound model: %v", err)
	}
	for _, target := range []struct {
		digest string
		path   string
	}{{first.SHA256, "/first/jobs"}, {second.SHA256, "/second/jobs"}} {
		contract, err := svc.ResolveSystemProxyContract(providerID, target.digest)
		if err != nil || !slices.Equal(contract.DeclaredPostPaths(), []string{target.path}) {
			t.Fatalf("proxy uses wrong release: %v %v", contract.DeclaredPostPaths(), err)
		}
		wantVersion := "1.0.0"
		if target.digest == second.SHA256 {
			wantVersion = "2.0.0"
		}
		if trace := contract.LogProtocol(); trace.ProtocolPluginVersion != wantVersion || trace.ProtocolPluginID != "release-family" || trace.ProtocolProviderID != providerID || trace.ProtocolPluginName != "Release test" {
			t.Fatalf("proxy protocol for %s = %+v", target.path, trace)
		}
	}
	oldSKU, err = svc.repo.ChannelModel(oldSKU.ID)
	if err != nil {
		t.Fatal(err)
	}
	save("standard-renamed", second.SHA256, oldSKU)
	restart()
	resumed, err := svc.repo.Task(oldJob.ID)
	if err != nil || resumed.ProviderRequestID != "original-job" {
		t.Fatalf("lost receipt: %v", err)
	}
	run(resumed)
	if want := []string{"POST /v1/first/jobs", "POST /v1/first/jobs", "POST /v1/second/jobs", "GET /v1/first/jobs/original-job"}; !slices.Equal(requests, want) {
		t.Fatal(requests)
	}
	page, err := svc.AdminAPICallLogs(admin, APICallLogQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct{ taskID, version string }{{oldJob.ID, "1.0.0"}, {newJob.ID, "2.0.0"}} {
		index := slices.IndexFunc(page.Logs, func(log model.ApiCallLog) bool { return log.TaskID == sample.taskID && log.RequestKind == "create" })
		if index < 0 {
			t.Fatalf("missing request for task %s", sample.taskID)
		}
		entry := page.Logs[index]
		want := model.APICallProtocol{ProtocolPluginID: "release-family", ProtocolPluginName: "Release test", ProtocolPluginVersion: sample.version, ProtocolProviderID: providerID}
		if entry.APICallProtocol != want || sample.taskID == oldJob.ID && entry.PollCount != 1 {
			t.Fatalf("request after upgrade and poll: protocol=%+v, polls=%d", entry.APICallProtocol, entry.PollCount)
		}
		detail, err := svc.AdminAPICallLog(admin, entry.ID)
		if err != nil || detail.APICallProtocol != want {
			t.Fatalf("request detail lost original release: %v, %v", detail, err)
		}
		data, err := svc.AdminAPICallLogsCSV(admin, APICallLogQuery{IDs: []string{entry.ID}})
		if err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
		if err != nil || len(rows) != 2 || len(rows[1]) < 4 || !slices.Equal(rows[1][len(rows[1])-4:], []string{want.ProtocolPluginID, want.ProtocolPluginName, want.ProtocolPluginVersion, want.ProtocolProviderID}) {
			t.Fatalf("CSV lost original release: %v, %v", rows, err)
		}
	}
	cancelInput, err := svc.providerCancellationInput(resumed)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.cancelProviderTask(t.Context(), cancelInput, resumed.ProviderRequestID); err != nil {
		t.Fatal(err)
	}
	if requests[len(requests)-1] != "DELETE /v1/first/jobs/original-job" {
		t.Fatal(requests)
	}
	if _, err := svc.SetPluginEnabled("release-family", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.providerCancellationInput(resumed); err == nil {
		t.Fatal("disabled release still executable")
	}
	if _, err := svc.SetPluginEnabled("release-family", true); err != nil {
		t.Fatal(err)
	}
	if err := svc.UninstallPlugin("release-family"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateTask(userID, taskRequest(unboundSKU.ModelKey)); err == nil {
		t.Fatal("unbound model admitted a new task after the plugin was withdrawn")
	}
	if _, _, err := svc.processTask(t.Context(), *queued); err == nil || !strings.Contains(err.Error(), "已撤下") {
		t.Fatalf("withdrawn release submitted queued task: %v", err)
	}
	if err := db.Model(resumed).Update("status", model.TaskStatusFailed).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueryFailedVideoTask(t.Context(), userID, resumed.ID); err != nil {
		t.Fatal(err)
	}
	if requests[len(requests)-1] != "GET /v1/first/jobs/original-job" || len(requests) != 6 {
		t.Fatal(requests)
	}
	if err := db.Model(&channel).Update("base_url", server.URL+"/other-region").Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.processTask(t.Context(), *resumed); err == nil || !strings.Contains(err.Error(), "原任务") || len(requests) != 6 {
		t.Fatalf("wrong region: %v %v", requests, err)
	}
	if err := os.WriteFile(filepath.Join(svc.pluginRuntime.packageDir, first.SHA256+".yingce-plugin"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newPluginRuntime(svc.dataDir); err == nil || !strings.Contains(err.Error(), "摘要校验失败") {
		t.Fatalf("corrupt archive: %v", err)
	}
}
