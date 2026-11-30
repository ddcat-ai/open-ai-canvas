package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestCloudAgentWorkspaceAdmissionAndGovernance(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	home := &CloudAgentPageContext{Kind: "workspace", PageID: "home"}
	for _, page := range []CloudAgentPageContext{{Kind: "workspace", PageID: "noSuchPage"}, {Kind: "workspace", PageID: "home", ProjectID: "injected"}, {Kind: "drama", ProjectID: "p", PageID: "channels"}} {
		if validateCloudAgentPageContextShape(page) == nil {
			t.Fatalf("accepted mixed or unknown context: %+v", page)
		}
	}
	req := cloudAgentDramaPageRequest(home, "workspace-gates-check", "read_only")
	req.WorkspaceAdmin = true
	root, err := service.CreateCloudAgentRun("user", req, "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := service.repo.CloudAgent("user", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	if state.Request.WorkspaceAdmin || !cloudAgentToolAllowed(state.Request, agenttool.WorkspaceOpen) {
		t.Fatal("incorrect server-derived permissions")
	}
	for _, name := range []string{agenttool.AdminChannelRead, agenttool.AdminChannelUpdate, agenttool.WorkspaceCanvasCreate, agenttool.DramaShotRead, agenttool.DramaStudioRead} {
		if cloudAgentToolAllowed(state.Request, name) {
			t.Fatalf("exposed %s", name)
		}
	}
	open := func(pageID string) error {
		_, err := cloudAgentWorkspaceOpen(service.repo, "user", &state, cloudAgentStoryboardCall(t, agenttool.WorkspaceOpen, "open", map[string]any{"pageId": pageID}))
		return err
	}
	for _, id := range []string{"channels", "storage", "image", "https://example.invalid"} {
		if open(id) == nil {
			t.Fatalf("entered %s", id)
		}
	}
	if open("home") != nil || open("canvases") != nil {
		t.Fatal("ordinary user lost personal routes")
	}
	if err = service.authorizeAgentPage("user", &CloudAgentPageContext{Kind: "workspace", PageID: "channels"}); err == nil {
		t.Fatal("forged admin page")
	}
	if err = db.Model(&model.User{}).Where("id = ?", "user").Update("role", model.UserRoleAdmin).Error; err != nil {
		t.Fatal(err)
	}
	if err = open("channels"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"auto", "request_approval", "read_only"} {
		adminReq := CloudAgentRequest{PageContext: home, WorkspaceAdmin: true, PermissionMode: mode}
		for _, name := range []string{agenttool.WorkspaceCanvasCreate, agenttool.AdminChannelUpdate} {
			if cloudAgentToolAllowed(adminReq, name) != (mode != "read_only") || !agenttool.Of(name).ApprovalRequired(mode) {
				t.Fatalf("wrong %s gate for %s", name, mode)
			}
		}
	}
	if err = db.Model(&model.User{}).Where("id = ?", "user").Update("status", "disabled").Error; err != nil {
		t.Fatal(err)
	}
	if open("home") == nil {
		t.Fatal("disabled user retained navigation access")
	}
}

func TestCloudAgentWorkspaceChannelApprovalAndRevocation(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	setRole := func(role model.UserRole) {
		if err := db.Model(&model.User{}).Where("id = ?", "user").Update("role", role).Error; err != nil {
			t.Fatal(err)
		}
	}
	setRole(model.UserRoleAdmin)
	storedCredential := newID()
	if err := db.Model(&model.ModelChannel{}).Where("id = ?", "channel").Updates(map[string]any{"api_key": storedCredential, "base_url": "https://internal-address.invalid"}).Error; err != nil {
		t.Fatal(err)
	}
	read := cloudAgentStoryboardCall(t, agenttool.AdminChannelRead, "read", map[string]any{})
	result, err := cloudAgentAdminChannelRead(service.repo, "user", nil, read)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), storedCredential) || strings.Contains(string(encoded), "internal-address") {
		t.Fatal("channel secret or address leaked")
	}
	row, err := service.repo.AdminSystemChannel("channel")
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"channelId": row.ID, "expectedUpdatedAt": row.UpdatedAt, "concurrencyLimit": 3, "enabled": false}
	call := cloudAgentStoryboardCall(t, agenttool.AdminChannelUpdate, "edit-group", args)
	preview, err := previewAgentChannelUpdate(service.repo, "user", nil, call, service)
	if err != nil || len(preview.Items[0].Details) != 2 {
		t.Fatalf("preview %v: %v", preview, err)
	}
	setRole(model.UserRoleUser)
	if _, err = applyAgentChannelUpdate(service.repo, "user", nil, call, service); err == nil {
		t.Fatal("revoked admin used approval")
	}
	if _, err = cloudAgentAdminChannelRead(service.repo, "user", nil, read); err == nil {
		t.Fatal("revoked admin read channel")
	}
	setRole(model.UserRoleAdmin)
	root, err := service.CreateCloudAgentRun("user", cloudAgentDramaPageRequest(&CloudAgentPageContext{Kind: "workspace", PageID: "channels"}, "channel-runtime-approval", "auto"), "")
	if err != nil {
		t.Fatal(err)
	}
	run, _ := service.repo.CloudAgent("user", root.ID)
	state, _ := cloudAgentDecode(run)
	state.ActiveTaskID, state.Calls, state.CallIndex = "", []cloudAgentCall{call}, 0
	if err := service.repo.MutateCloudAgent("user", run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		current.Status = "running"
		return cloudAgentSave(current, &state)
	}); err != nil {
		t.Fatal(err)
	}
	run, _ = service.repo.CloudAgent("user", root.ID)
	if err = service.advanceCloudAgentTool(run, &state); err != nil {
		t.Fatal(err)
	}
	run, _ = service.repo.CloudAgent("user", root.ID)
	state, _ = cloudAgentDecode(run)
	if run.Status != "waiting_approval" || state.Approval == nil {
		t.Fatal("auto mode missed approval")
	}
	for range 2 {
		if err = service.DecideCloudAgentApproval("user", run.ID, state.Approval.ID, "approve", ""); err != nil {
			t.Fatal(err)
		}
	}
	row, err = service.repo.AdminSystemChannel("channel")
	if err != nil || row.ConcurrencyLimit != 3 || row.Enabled || row.APIKey != storedCredential {
		t.Fatal("wrong persisted update", err)
	}
	var auditCount int64
	if err = db.Model(&model.AdminAuditEvent{}).Where("action = ?", "agent.channel.update").Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatalf("audit count: %v %v", auditCount, err)
	}
	if _, err = applyAgentChannelUpdate(service.repo, "user", nil, call, service); err == nil {
		t.Fatal("stale approval committed")
	}
	args["expectedUpdatedAt"], args["baseUrl"] = row.UpdatedAt, "https://elsewhere.invalid"
	if _, err = previewAgentChannelUpdate(service.repo, "user", nil, cloudAgentStoryboardCall(t, agenttool.AdminChannelUpdate, "unsafe", args), service); err == nil {
		t.Fatal("sensitive field accepted")
	}
}

func TestCloudAgentWorkspaceAdminApprovalIsRevokedAfterDemotion(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	if err := db.Model(&model.User{}).Where("id = ?", "user").Update("role", model.UserRoleAdmin).Error; err != nil {
		t.Fatal(err)
	}
	row, err := service.repo.AdminSystemChannel("channel")
	if err != nil {
		t.Fatal(err)
	}
	call := cloudAgentStoryboardCall(t, agenttool.AdminChannelUpdate, "demotion-call", map[string]any{
		"channelId":         row.ID,
		"expectedUpdatedAt": row.UpdatedAt,
		"enabled":           false,
	})
	run, err := service.CreateCloudAgentRun("user", cloudAgentDramaPageRequest(&CloudAgentPageContext{Kind: "workspace", PageID: "channels"}, "demotion-run", "auto"), "")
	if err != nil {
		t.Fatal(err)
	}
	execution, err := service.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(execution)
	if err != nil {
		t.Fatal(err)
	}
	state.Calls, state.CallIndex = []cloudAgentCall{call}, 0
	if err := service.repo.MutateCloudAgent("user", run.ID, execution.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		current.Status = "running"
		return cloudAgentSave(current, &state)
	}); err != nil {
		t.Fatal(err)
	}
	execution, err = service.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.advanceCloudAgentTool(execution, &state); err != nil {
		t.Fatal(err)
	}
	execution, err = service.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err = cloudAgentDecode(execution)
	if err != nil || state.Approval == nil || execution.Status != "waiting_approval" {
		t.Fatalf("approval was not created: status=%s approval=%v err=%v", execution.Status, state.Approval, err)
	}
	if err := db.Model(&model.User{}).Where("id = ?", "user").Update("role", model.UserRoleUser).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.DecideCloudAgentApproval("user", run.ID, state.Approval.ID, "approve", ""); err == nil {
		t.Fatal("demoted administrator retained an administrator approval")
	}
	execution, err = service.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if execution.Status != "failed" {
		t.Fatalf("revoked administrator approval left run active: %s", execution.Status)
	}
	row, err = service.repo.AdminSystemChannel("channel")
	if err != nil {
		t.Fatal(err)
	}
	if !row.Enabled {
		t.Fatal("revoked administrator approval changed the channel")
	}
}

func TestCloudAgentPromptCacheSeparatesAdministratorToolkit(t *testing.T) {
	ordinary := CloudAgentRequest{PermissionMode: "auto", ChannelID: "channel", ChannelModelKey: "model"}
	administrator := ordinary
	administrator.WorkspaceAdmin = true
	if cloudAgentPromptCacheIdentity(ordinary, cloudAgentPolicySnapshot{}) == cloudAgentPromptCacheIdentity(administrator, cloudAgentPolicySnapshot{}) {
		t.Fatal("administrator and ordinary toolkits share a prompt cache identity")
	}
}

func TestCloudAgentWorkspaceBrowserControls(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	page := &CloudAgentPageContext{Kind: "workspace", PageID: "storage"}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{PageContext: page, PermissionMode: "auto"}}
	command := cloudAgentStoryboardCall(t, agenttool.WorkspaceControl, "fill", map[string]any{"action": "invoke", "label": "storageOrigin"})
	form := cloudAgentStoryboardCall(t, agenttool.WorkspaceFormAction, "locate", map[string]any{"action": "press", "label": "当前站点"})
	for _, role := range []model.UserRole{model.UserRoleAdmin, model.UserRoleUser} {
		if err := db.Model(&model.User{}).Where("id = ?", "user").Update("role", role).Error; err != nil {
			t.Fatal(err)
		}
		_, commandErr := cloudAgentWorkspaceControl(service.repo, "user", state, command)
		_, formErr := applyAgentFormAction(service.repo, "user", page, form, service)
		if (commandErr == nil) != (role == model.UserRoleAdmin) || (formErr == nil) != (role == model.UserRoleAdmin) {
			t.Fatalf("%s: command %v, form %v", role, commandErr, formErr)
		}
		state.Request.PermissionMode = "read_only"
		if _, err := cloudAgentWorkspaceControl(service.repo, "user", state, command); err == nil {
			t.Fatal("read-only storage draft")
		}
		if cloudAgentToolAllowed(state.Request, agenttool.WorkspaceFormAction) {
			t.Fatal("read-only form write")
		}
		state.Request.PermissionMode = "auto"
	}
	state.Request.PageContext = &CloudAgentPageContext{Kind: "workspace", PageID: "home"}
	if _, err := cloudAgentWorkspaceControl(service.repo, "user", state, command); err == nil {
		t.Fatal("unregistered page command")
	}
	if err := authorizeAgentWorkspaceSource(service.repo, "user", CloudAgentRequest{CanvasID: "missing"}); err == nil {
		t.Fatal("missing source canvas")
	}
}

func TestCloudAgentWorkspaceControlAndReadKeysConverge(t *testing.T) {
	search := cloudAgentStoryboardCall(t, agenttool.WorkspaceControl, "search-2", map[string]any{"action": "search", "query": "对象存储"})
	state := &cloudAgentRuntime{Canonical: canonicalAgentRequest{Messages: []map[string]any{
		{"role": "assistant", "tool_calls": []map[string]any{{"id": "search-1", "type": "function", "function": map[string]any{"name": agenttool.WorkspaceControl, "arguments": `{"action":"search","query":"对象存储"}`}}}},
		{"role": "tool", "tool_call_id": "search-1", "content": `{"status":"requested","control":{"action":"search","label":"","query":"对象存储"}}`},
	}}}
	if !cloudAgentPreviousWorkspaceControl(state, search) {
		t.Fatal("same page search was not recognized as an already requested action")
	}
	makeCall := func(name, arguments string) cloudAgentCall {
		var call cloudAgentCall
		call.Function.Name, call.Function.Arguments = name, arguments
		return call
	}
	for _, pair := range [][2]cloudAgentCall{
		{makeCall(agenttool.AdminChannelRead, `{}`), makeCall(agenttool.AdminChannelRead, `{"page":1,"search":""}`)},
		{makeCall(agenttool.WorkspaceRead, `{"section":"consumption"}`), makeCall(agenttool.WorkspaceRead, `{"days":30,"section":"consumption"}`)},
	} {
		if cloudAgentReadCacheKey(pair[0]) != cloudAgentReadCacheKey(pair[1]) {
			t.Fatalf("semantically identical read arguments produced different keys: %q vs %q", pair[0].Function.Arguments, pair[1].Function.Arguments)
		}
	}
}

func TestCloudAgentNavigationRequiresBrowserArrivalReceipt(t *testing.T) {
	for _, call := range []cloudAgentCall{
		cloudAgentStoryboardCall(t, agenttool.WorkspaceOpen, "open-page", map[string]any{"pageId": "projects"}),
		cloudAgentStoryboardCall(t, agenttool.WorkspaceCanvasCreate, "open-canvas", map[string]any{"title": "新画布", "open": true}),
		cloudAgentStoryboardCall(t, agenttool.DramaOpenView, "open-view", map[string]any{"view": "overview"}),
		cloudAgentStoryboardCall(t, agenttool.DramaProjectCreate, "create-project", map[string]any{"title": "作品", "sourceText": "正文", "sourceFormat": "novel"}),
	} {
		if !cloudAgentPageObservationRequired(call, map[string]any{"status": "requested", "destination": map[string]any{"pageId": "projects"}}) {
			t.Fatalf("navigation call %s did not require browser receipt", call.Function.Name)
		}
		if cloudAgentPageObservationRequired(call, map[string]any{"status": "requested"}) {
			t.Fatalf("navigation call %s required a receipt without a destination", call.Function.Name)
		}
	}
	state := &cloudAgentRuntime{Canonical: canonicalAgentRequest{Messages: []map[string]any{{
		"role": "assistant",
		"tool_calls": []map[string]any{{
			"id":       "open-page",
			"function": map[string]any{"name": agenttool.WorkspaceOpen, "arguments": `{"pageId":"projects"}`},
		}},
	}}}}
	if action, ok := cloudAgentPageObservationAction(state, "open-page"); !ok || action != "navigate" {
		t.Fatalf("navigation receipt action = %q, %t", action, ok)
	}
}

func TestCloudAgentPageObservationResumesTheWaitingRun(t *testing.T) {
	service, _, _, _ := creationTestService(t)
	root, err := service.CreateCloudAgentRun("user", cloudAgentDramaPageRequest(&CloudAgentPageContext{Kind: "workspace", PageID: "home"}, "page-observation", "auto"), "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := service.repo.CloudAgent("user", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	call := cloudAgentStoryboardCall(t, agenttool.WorkspaceControl, "inspect-call", map[string]any{"action": "inspect"})
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	state.Canonical.Messages = []map[string]any{
		{"role": "assistant", "tool_calls": []map[string]any{{"id": call.ID, "function": map[string]any{"name": call.Function.Name, "arguments": call.Function.Arguments}}}},
		{"role": "tool", "tool_call_id": call.ID, "content": `{"status":"requested","control":{"action":"inspect"}}`},
	}
	state.PendingPageObservation = &cloudAgentPageObservation{CallID: call.ID, Tool: agenttool.WorkspaceControl}
	if err := service.repo.MutateCloudAgent("user", root.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		current.Status = "waiting_user"
		return cloudAgentSave(current, &state)
	}); err != nil {
		t.Fatal(err)
	}
	pending := cloudAgentPendingPageObservationView(&state)
	if pending == nil || pending.CallID != call.ID || pending.Tool != agenttool.WorkspaceControl || pending.Action != "inspect" || pending.Arguments == "" || pending.Result["status"] != "requested" {
		t.Fatalf("pending page observation snapshot is incomplete: %+v", pending)
	}
	err = service.ObserveCloudAgentPage("user", root.ID, CloudAgentPageObservationRequest{
		CallID:  call.ID,
		Action:  "inspect",
		Message: "已读取 2 个可用控件",
		Controls: []CloudAgentPageControl{
			{Label: "连接测试", Type: "button", Executable: true},
			{Label: "SecretKey", Type: "password", Executable: false},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	after, err := service.repo.CloudAgent("user", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "running" {
		t.Fatalf("page observation did not resume run: %s", after.Status)
	}
	state, err = cloudAgentDecode(after)
	if err != nil || state.PendingPageObservation != nil {
		t.Fatalf("page observation was not consumed: %v %+v", err, state.PendingPageObservation)
	}
	contentFound := false
	for _, message := range state.Canonical.Messages {
		if stringField(message, "pageObservationCallId") == call.ID && strings.Contains(stringField(message, "content"), "SecretKey") {
			contentFound = true
		}
	}
	if !contentFound {
		t.Fatal("page observation was not written to model context")
	}
	if err := service.ObserveCloudAgentPage("user", root.ID, CloudAgentPageObservationRequest{CallID: call.ID, Action: "inspect", Message: "重复回执"}); err != nil {
		t.Fatalf("duplicate page observation should be idempotent: %v", err)
	}
}

func TestCloudAgentPageObservationTimeoutFailsWithoutBrowserReceipt(t *testing.T) {
	service, _, _, _ := creationTestService(t)
	root, err := service.CreateCloudAgentRun("user", cloudAgentDramaPageRequest(&CloudAgentPageContext{Kind: "workspace", PageID: "home"}, "page-observation-timeout", "auto"), "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := service.repo.CloudAgent("user", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	call := cloudAgentStoryboardCall(t, agenttool.WorkspaceControl, "timeout-call", map[string]any{"action": "inspect"})
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	requestedAt := time.Now().Add(-cloudAgentPageObservationTimeout - time.Second)
	state.Canonical.Messages = []map[string]any{
		{"role": "assistant", "tool_calls": []map[string]any{{"id": call.ID, "function": map[string]any{"name": call.Function.Name, "arguments": call.Function.Arguments}}}},
		{"role": "tool", "tool_call_id": call.ID, "content": `{"status":"requested","control":{"action":"inspect"}}`},
	}
	state.PendingPageObservation = &cloudAgentPageObservation{CallID: call.ID, Tool: agenttool.WorkspaceControl, RequestedAt: requestedAt}
	if err := service.repo.MutateCloudAgent("user", root.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		current.Status = "waiting_user"
		return cloudAgentSave(current, &state)
	}); err != nil {
		t.Fatal(err)
	}
	run, err = service.repo.CloudAgent("user", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err = cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	if !cloudAgentPageObservationExpired(run, &state, time.Now()) {
		t.Fatal("expired page observation was not recognized")
	}
	if err := service.expireCloudAgentPageObservation(run, &state); err != nil {
		t.Fatal(err)
	}
	after, err := service.repo.CloudAgent("user", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "failed" || !strings.Contains(after.FailureMessage, "未收到浏览器回执") {
		t.Fatalf("timeout did not fail honestly: status=%s message=%q", after.Status, after.FailureMessage)
	}
	if state.PendingPageObservation != nil {
		t.Fatal("timeout retained the pending browser observation")
	}
}

func TestCloudAgentWorkspaceCanvasOwnershipAndRollback(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	call := cloudAgentStoryboardCall(t, agenttool.WorkspaceCanvasCreate, "new", map[string]any{"title": " 海边分镜 ", "open": true})
	if _, err := previewAgentCanvasCreate(service.repo, "user", nil, call, service); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("checkpoint failed")
	err := service.repo.Transaction(func(tx *repository.Repository) error {
		if _, err := applyAgentCanvasCreate(tx, "user", nil, call, service); err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	rows, _, err := service.repo.AgentCanvasDirectory("user", "海边", 0, 20)
	if err != nil || len(rows) != 0 {
		t.Fatal("failed checkpoint retained canvas", err)
	}
	value, err := applyAgentCanvasCreate(service.repo, "user", nil, call, service)
	if err != nil {
		t.Fatal(err)
	}
	result := value.(map[string]any)
	id := result["canvasId"].(string)
	if result["destination"].(map[string]any)["canvasId"] != id {
		t.Fatal("created wrong navigation target")
	}
	raw, err := service.UserCanvasProject("user", id)
	if err != nil || !strings.Contains(string(raw), "海边分镜") {
		t.Fatal("editor cannot read persisted canvas", err)
	}
	if err = db.Create(&model.User{ID: "outsider", Username: "outsider", Role: model.UserRoleAdmin, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	open := cloudAgentStoryboardCall(t, agenttool.WorkspaceOpen, "enter", map[string]any{"canvasId": id})
	if _, err := cloudAgentWorkspaceOpen(service.repo, "outsider", nil, open); err == nil {
		t.Fatal("admin entered a different user's personal canvas")
	}
	if _, err := cloudAgentWorkspaceOpen(service.repo, "user", nil, open); err != nil {
		t.Fatal(err)
	}
}

func TestCloudAgentStorageDiagnosisRedactsAndSeparatesReachability(t *testing.T) {
	service, _, _, _ := creationTestService(t)
	t.Setenv("CANVAS_PUBLIC_BASE_URL", "https://env-sentinel.invalid")
	for _, test := range []struct{ base, source, status string }{{"", "environment", "public_https_format"}, {"https://store-sentinel.invalid/api", "settings", "invalid_format"}, {"https://127.0.0.1", "settings", "not_public_https_format"}} {
		raw, _ := json.Marshal(map[string]any{"publicBaseUrl": test.base, "bucket": "bucket-sentinel", "accessKeySecret": "secret-sentinel", "enabled": true})
		if err := service.repo.SaveSystemSetting(&model.SystemSetting{Key: ossSettingKey, ValueJSON: string(raw)}); err != nil {
			t.Fatal(err)
		}
		for _, admin := range []bool{true, false} {
			value, err := agentStorageDiagnosis(service.repo, admin)
			if err != nil {
				t.Fatal(err)
			}
			result := value.(map[string]any)
			encoded, _ := json.Marshal(value)
			if strings.Contains(string(encoded), "sentinel") || result["reachability"] != "not_tested" || result["canManage"] != admin {
				t.Fatal("diagnosis leaked configuration or claimed reachability")
			}
			if admin && (result["addressSource"] != test.source || result["localAddressStatus"] != test.status) {
				t.Fatal(result)
			}
			if !admin && (result["addressSource"] != nil || result["settingsPageId"] != nil) {
				t.Fatal("ordinary user received admin details")
			}
		}
	}
}

func TestCloudAgentDramaModelCatalogAndApprovedSelection(t *testing.T) {
	service, db, page := cloudAgentDramaPageFixture(t)
	profile := dramaVideoFixture()
	profile.Resolutions, profile.DefaultResolution = []string{"480p", "720p", "1080p"}, "720p"
	config := mustEncodeModelCapabilityConfig(t, &ModelCapabilityConfig{Version: 1, Video: &profile})
	video := &model.ChannelModel{ID: "video-option", ChannelID: "channel", ModelKey: "video-candidate", DisplayName: "候选模型", Capability: "video", Protocol: model.ChannelInterfaceVolcengineArkVideo, Enabled: true, PriceConfigured: true, BillingMode: "fixed_request", UnitPriceMicrocredits: 240, CapabilityConfigJSON: config}
	if err := db.Create(video).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModelPriceTier{ID: "video-price-tier", ChannelModelID: video.ID, SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 240, PriceConfigured: true, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	read := cloudAgentStoryboardCall(t, agenttool.DramaModelList, "catalog", map[string]any{"capability": "video"})
	state := &cloudAgentRuntime{Request: CloudAgentRequest{PageContext: page}}
	result, err := cloudAgentDramaModels(service.repo, "user", state, read, service)
	if err != nil {
		t.Fatal(err)
	}
	catalog := result.(map[string]any)
	options := catalog["options"].([]DramaModelOption)
	if len(options) != 1 || options[0].Choice.ModelKey != video.ModelKey || options[0].PriceLabel != "0.00024 积分/次" {
		t.Fatalf("incorrect user directory: %+v", catalog)
	}
	update := func(selection any) cloudAgentCall {
		return cloudAgentStoryboardCall(t, agenttool.DramaSettingsUpdate, "choose", map[string]any{"fields": map[string]any{"videoModel": selection}, "expectedRevision": 0})
	}
	for _, invalid := range []any{map[string]any{"channelId": "other", "modelKey": video.ModelKey}, map[string]any{"logicalModelId": "other", "channelId": "channel", "modelKey": video.ModelKey}, map[string]any{"channelId": "channel", "modelKey": video.ModelKey, "priceLabel": "免费"}} {
		if _, err := previewCloudAgentDramaSettings(service.repo, "user", page, update(invalid), service); err == nil {
			t.Fatal("accepted forged selection")
		}
	}
	call := update(map[string]any{"channelId": "channel", "modelKey": video.ModelKey})
	preview, err := previewCloudAgentDramaSettings(service.repo, "user", page, call, service)
	if err != nil || !strings.Contains(preview.Items[0].Details[0], options[0].PriceLabel) {
		t.Fatalf("approval omits real price: %+v %v", preview, err)
	}
	admin := &model.User{ID: "group-admin", Role: model.UserRoleAdmin}
	group, err := service.CreateUserGroup(admin, UserGroupRequest{Code: "limited", Name: "受限", BadgeLabel: "受限", BadgeStyle: "vip", RatioBasisPoints: 10000, PointsPerUSD: CreditScale, PointsPerCNY: CreditScale})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpdateUser(admin, "user", UpdateUserRequest{UserGroup: &group.Code}); err != nil {
		t.Fatal(err)
	}
	if _, err := applyCloudAgentDramaSettings(service.repo, "user", page, call, service); err == nil {
		t.Fatal("revoked model written after approval")
	}
	result, err = cloudAgentDramaModels(service.repo, "user", state, read, service)
	if err != nil || len(result.(map[string]any)["options"].([]DramaModelOption)) != 0 {
		t.Fatal("restricted group sees video option", err)
	}
	if _, err := service.UpdateUserGroup(admin, group.ID, UserGroupRequest{Name: "受限", BadgeLabel: "受限", BadgeStyle: "vip", RatioBasisPoints: 10000, PointsPerUSD: CreditScale, PointsPerCNY: CreditScale, ChannelIDs: []string{"channel"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := applyCloudAgentDramaSettings(service.repo, "user", page, call, service); err != nil {
		t.Fatal(err)
	}
	row, err := service.repo.DramaProduction(page.ProjectID)
	if err != nil || row.Revision != 1 || parseDramaSettings(row.SettingsJSON).Models.Video != options[0].Choice {
		t.Fatal("model selection not persisted from catalog", err)
	}
}
