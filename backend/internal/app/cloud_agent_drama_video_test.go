package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func dramaVideoAgentFixture(t *testing.T, emptyCanvas bool) (*Service, *gorm.DB, cloudAgentMediaArgs) {
	t.Helper()
	service, db, args := agentMediaFixture(t)
	settings := DramaSettings{Models: DramaModels{Video: DramaModelChoice{ChannelID: args.ChannelID, ModelKey: args.ChannelModelKey}}}
	settings.AspectRatio = "9:16"
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.Project{ID: "drama-video-project", UserID: "user", Name: "序章"},
		&model.DramaProduction{ProjectID: "drama-video-project", UserID: "user", SettingsJSON: string(settingsJSON), BudgetMicrocredits: 83000000},
		&model.DramaEpisode{ID: "drama-ep", ProjectID: "drama-video-project", Number: 1, Title: "雷种未死"},
		&model.DramaCast{ID: "cast-1", ProjectID: "drama-video-project", Kind: "character", Name: "陆昭"},
		&model.DramaCast{ID: "cast-2", ProjectID: "drama-video-project", Kind: "character", Name: "苏锦"},
		&model.DramaCast{ID: "cast-3", ProjectID: "drama-video-project", Kind: "prop", Name: "雷种"},
		&model.DramaCast{ID: "cast-4", ProjectID: "drama-video-project", Kind: "scene", Name: "雷种识海"},
		&model.DramaShot{ID: "drama-shot", ProjectID: "drama-video-project", EpisodeID: "drama-ep", Position: 1, CastIDsJSON: `["cast-1","cast-2"]`, PropIDsJSON: `["cast-3"]`, SceneCastID: "cast-4", Scene: "雷种识海", DurationMs: 8388},
		&model.DramaSegment{ID: "drama-segment", ProjectID: "drama-video-project", EpisodeID: "drama-ep", VideoPrompt: strings.Repeat("这是保存的剧情段正文。", 60) + "最后一镜停在雷种。", PromptStatus: model.DramaMediaReady},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	canvas := map[string]any{"project_id": "drama-video-project"}
	if emptyCanvas {
		canvas["payload_json"] = `{"nodes":[],"connections":[]}`
	}
	if err := db.Model(&model.CanvasProject{}).Where("id = ?", "agent-canvas").Updates(canvas).Error; err != nil {
		t.Fatal(err)
	}
	args.SourceNodeID, args.ReferenceNodeIDs, args.SnapshotHash = "", []string{}, ""
	args.Prompt, args.Title = "模型根据摘要重写的提示词", "与第一段无关的任意画布标题"
	return service, db, args
}

func TestCloudAgentDramaVideoTrialRequiresTargetAndAllProjectReferences(t *testing.T) {
	service, db, args := dramaVideoAgentFixture(t, true)
	run, state := agentMediaRun(t, service, args, "request_approval")
	state.Request.Prompt = "保持原样，直接出第 1 段试跑看效果"
	state.event(run.ID, "tool_completed", map[string]any{"toolName": "workspace_read"})
	state.event(run.ID, "tool_completed", map[string]any{"toolName": "model_list", "arguments": `{"mode":"video","referenceNodeIds":[]}`})
	if _, _, err := service.prepareCloudAgentMedia(run, &state, agentMediaCall(args)); err == nil || !strings.Contains(err.Error(), "videoTarget") {
		t.Fatalf("ambiguous empty canvas trial accepted: %v", err)
	}
	segmentIndex := 0
	args.VideoTarget = &cloudAgentDramaVideoTarget{Kind: "drama_segment", EpisodeID: "drama-ep", SegmentIndex: &segmentIndex}
	state.Calls = []cloudAgentCall{agentMediaCall(args)}
	_, _, err := service.prepareCloudAgentMedia(run, &state, state.Calls[0])
	for _, name := range []string{"陆昭", "苏锦", "雷种", "雷种识海"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("missing project reference %s was not reported: %v", name, err)
		}
	}
	if err := service.advanceCloudAgentTool(run, &state); err != nil {
		t.Fatal(err)
	}
	failed := slices.IndexFunc(state.Events, func(event CloudAgentEvent) bool { return event.Type == "tool_failed" })
	if failed < 0 {
		t.Fatal("no project state receipt")
	}
	receipt, _ := state.Events[failed].Payload["result"].(map[string]any)
	if receipt["reason"] != "drama_reference_unavailable" || receipt["retryable"] != false || receipt["guidance"] != nil {
		t.Fatalf("project state failure offered parameter repair: %+v", receipt)
	}
	canvas, err := service.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.Task{}).Where("type = ?", "canvas_video").Count(&count).Error; err != nil || count != 0 || state.Approval != nil || canvas.PayloadJSON != `{"nodes":[],"connections":[]}` {
		t.Fatalf("rejection changed the canvas or submitted a video: %s, %d, %+v, %v", canvas.PayloadJSON, count, state.Approval, err)
	}
	args.VideoTarget = &cloudAgentDramaVideoTarget{Kind: "standalone"}
	request, plan, err := service.prepareCloudAgentMedia(run, &state, agentMediaCall(args))
	if err != nil || request.Operation != "text_to_video" || !strings.Contains(cloudAgentMediaApprovalPreview(plan, "").Items[0].Details[0], "独立画布视频") {
		t.Fatalf("independent text-only generation = %+v, %v", request, err)
	}
}

func TestCloudAgentDramaVideoTrialUsesOriginalPromptOrderedResourcesAndApprovalSnapshot(t *testing.T) {
	service, db, args := dramaVideoAgentFixture(t, false)
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "drama-segment").Update("reference_cast_ids_json", `["cast-2","cast-1"]`).Error; err != nil {
		t.Fatal(err)
	}
	for id, resource := range map[string]string{"cast-2": "ref-two", "cast-1": "ref-one"} {
		if err := db.Model(&model.DramaCast{}).Where("id = ?", id).Updates(map[string]any{"image_resource_id": resource, "image_status": model.DramaMediaReady}).Error; err != nil {
			t.Fatal(err)
		}
	}
	segmentIndex := 0
	args.VideoTarget = &cloudAgentDramaVideoTarget{Kind: "drama_segment", EpisodeID: "drama-ep", SegmentIndex: &segmentIndex}
	args.Duration, args.Size = 5, "16:9"
	run, state := agentMediaRun(t, service, args, "request_approval")
	state.Calls[0].Function.Arguments = `{"mode":"video","referenceNodeIds":[],"videoTarget":{"kind":"drama_segment","episodeId":"drama-ep","segmentIndex":0}}`
	req, plan, err := service.prepareCloudAgentMedia(run, &state, state.Calls[0])
	if err != nil {
		t.Fatal(err)
	}
	detail, err := service.DramaEpisodeDetail("user", "drama-video-project", "drama-ep")
	if err != nil {
		t.Fatal(err)
	}
	spec := detail.Segments[0].Request
	if !strings.Contains(req.Prompt, "最后一镜停在雷种。") || strings.Contains(req.Prompt, "根据摘要重写") || !slices.Equal(plan.Args.ReferenceNodeIDs, []string{"hero", "cat"}) || plan.Args.Size != spec.Size || plan.Args.Duration != spec.Seconds || plan.Args.VideoGenerateAudio == nil || *plan.Args.VideoGenerateAudio != spec.GenerateAudio || plan.Args.ChannelID != args.ChannelID || plan.Args.ChannelModelKey != args.ChannelModelKey {
		t.Fatalf("real trial inputs = %+v, prompt suffix = %v", plan.Args, strings.Contains(req.Prompt, "最后一镜停在雷种。"))
	}
	if err := service.advanceCloudAgentTool(run, &state); err != nil {
		t.Fatal(err)
	}
	waiting, err := service.CloudAgentRun("user", run.ID)
	if err != nil || waiting.Approval == nil {
		t.Fatalf("trial did not reach approval: %v %v", waiting, err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "drama-segment").Update("video_prompt_override", "用户已另存新稿").Error; err != nil {
		t.Fatal(err)
	}
	if err := service.DecideCloudAgentApproval("user", run.ID, waiting.Approval.ID, "approve", ""); err != nil {
		t.Fatal(err)
	}
	if err := service.advanceCloudAgentByID("user", run.ID); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.Task{}).Where("type = ?", "canvas_video").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("project changed after approval but video was submitted: %d, %v", count, err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "drama-segment").Update("reference_cast_ids_json", `[]`).Error; err != nil {
		t.Fatal(err)
	}
	args.NodeID = "new-text-only-video"
	req, _, err = service.prepareCloudAgentMedia(run, &state, agentMediaCall(args))
	if err != nil || req.Operation != "text_to_video" {
		t.Fatalf("original without references = %s, %v", req.Operation, err)
	}
	args.VideoTarget.EpisodeID = "foreign-episode"
	if _, _, err := service.prepareCloudAgentMedia(run, &state, agentMediaCall(args)); err == nil {
		t.Fatalf("foreign target = %v", err)
	}
}

func TestCloudAgentDramaVideoTrialBatchAndProjectedCanvasEdit(t *testing.T) {
	service, db, args := dramaVideoAgentFixture(t, true)
	payload := `{"nodes":[{"id":"projected","type":"video","title":"精修试片","metadata":{"status":"idle","prompt":"用户手改的精修提示词","seconds":"5","size":"16:9","dramaRef":{"projectId":"drama-video-project","kind":"segment","id":"drama-segment","episodeId":"drama-ep","segmentIndex":0}}}],"connections":[]}`
	if err := db.Model(&model.CanvasProject{}).Where("id = ?", "agent-canvas").Update("payload_json", payload).Error; err != nil {
		t.Fatal(err)
	}
	args.NodeID, args.Prompt = "projected", ""
	run, state := agentMediaRun(t, service, args, "request_approval")
	state.RuntimeRunID = run.ID
	call := cloudAgentCall{ID: "project-batch"}
	call.Function.Name, call.Function.Arguments = "canvas_preflight", `{"mode":"video","items":[{"nodeId":"projected"}]}`
	result, err := cloudAgentHandleCanvasPreflight(service.repo, "user", &state, call, service)
	if err != nil || result.(map[string]any)["failed"] != 1 {
		t.Fatalf("missing project inputs passed static batch preflight: %v, %v", result, err)
	}
	call.Function.Name, call.Function.Arguments = "generate_media_batch", `{"mode":"video","channelId":"channel","channelModelKey":"seedance-test","items":[{"nodeId":"projected"}]}`
	state.Calls = []cloudAgentCall{call}
	if err := service.advanceCloudAgentTool(run, &state); err != nil || state.Approval != nil || state.MediaBatch != nil {
		t.Fatalf("missing references reached batch approval: %+v %v", state.Approval, err)
	}
	args.VideoTarget = &cloudAgentDramaVideoTarget{Kind: "standalone"}
	if _, _, err := service.prepareCloudAgentMedia(run, &state, agentMediaCall(args)); err == nil || !strings.Contains(err.Error(), "已有剧情段绑定") {
		t.Fatalf("bound segment accepted standalone override: %v", err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "drama-segment").Update("reference_cast_ids_json", `[]`).Error; err != nil {
		t.Fatal(err)
	}
	args.VideoTarget = nil
	request, plan, err := service.prepareCloudAgentMedia(run, &state, agentMediaCall(args))
	if err != nil || request.Prompt != "用户手改的精修提示词" || plan.Args.Duration != 5 || plan.Args.Size != "16:9" || plan.Args.VideoTarget.Kind != "canvas_edit" {
		t.Fatalf("edited projected draft = %+v, %v", plan, err)
	}
}
