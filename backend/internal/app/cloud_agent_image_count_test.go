package app

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestCloudAgentImageCountRespectsModelCapability(t *testing.T) {
	for _, tc := range []struct {
		name        string
		enabled     bool
		minimum     float64
		wantCount   string
		unavailable bool
	}{
		{name: "explicit single image", enabled: true, minimum: 1, wantCount: "1"},
		{name: "implicit single image"},
		{name: "only multiple images", enabled: true, minimum: 2, unavailable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db, args := agentMediaFixture(t)
			const modelKey = "agent-test-image-count"
			profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), modelKey)
			count := protocol.ImageParameter{Name: "count", Label: "生成数量", Type: "integer", Binding: "imageCount", Enabled: &tc.enabled}
			if tc.enabled {
				maximum := 4.0
				count.Min, count.Max, count.Default = &tc.minimum, &maximum, 2
			}
			profile.Image.Parameters = []protocol.ImageParameter{count}
			for _, row := range []any{
				&model.ChannelModel{ID: "image-count-cm", ChannelID: "channel", ModelKey: modelKey, Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile), BillingMode: "fixed_request", PriceConfigured: true, Enabled: true},
				&model.ChannelModelPriceTier{ID: "image-count-tier", ChannelModelID: "image-count-cm", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 1, PriceConfigured: true, Enabled: true},
			} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			args.Mode, args.ChannelModelKey, args.Duration, args.VideoGenerateAudio = "image", modelKey, 0, nil
			args.Size, args.Quality, args.NodeID, args.SourceNodeID = "", "", "image-count-node", ""
			args.ReferenceNodeIDs = []string{}
			run, state := agentMediaRun(t, s, args, "request_approval")
			if strings.Contains(state.Calls[0].Function.Arguments, `"count"`) {
				t.Fatal("tool call must omit count")
			}
			if err := s.advanceCloudAgentTool(run, &state); err != nil {
				t.Fatal(err)
			}
			run, state = agentInterjectionState(t, s, run.ID)
			var tasks int64
			if err := db.Model(&model.Task{}).Where("type = ?", "canvas_image").Count(&tasks).Error; err != nil || tasks != 0 {
				t.Fatalf("image tasks before approval = %d, err = %v", tasks, err)
			}
			if tc.unavailable {
				if run.Status != "failed" || state.Approval != nil || len(state.ToolRepairs) != 0 || !strings.Contains(run.FailureMessage, cloudAgentSingleImageOnly) {
					t.Fatalf("unsupported single image: state=%s approval=%v repairs=%v failure=%q", run.Status, state.Approval != nil, state.ToolRepairs, run.FailureMessage)
				}
				return
			}
			if run.Status != "waiting_approval" || state.Approval == nil {
				t.Fatalf("expected approval, got state=%s failure=%q", run.Status, run.FailureMessage)
			}
			approveAgentMediaDraft(t, s, run.ID)
			_, state = agentInterjectionState(t, s, run.ID)
			task, err := s.repo.TaskForUser("user", state.MediaTaskID)
			if err != nil {
				t.Fatal(err)
			}
			var input canvasGenerationInput
			if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
				t.Fatal(err)
			}
			if input.Config.Count != tc.wantCount {
				t.Fatalf("submitted count = %q, want %q", input.Config.Count, tc.wantCount)
			}
		})
	}
}
