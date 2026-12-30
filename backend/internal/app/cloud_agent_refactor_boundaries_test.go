package app

import "testing"

func TestCloudAgentPrevisPatchOperationDispatchBoundaries(t *testing.T) {
	scene := map[string]any{"id": "scene-1"}
	if _, err := cloudAgentPrevisApplyPatchOperation(scene, cloudAgentPrevisPatchOperation{Type: "unknown_operation", ID: "target"}, 0); err == nil {
		t.Fatal("unknown operation type must be rejected")
	}
	if _, err := cloudAgentPrevisApplyPatchOperation(scene, cloudAgentPrevisPatchOperation{Type: "scene_update", ID: "other-scene"}, 0); err == nil {
		t.Fatal("scene_update with a different scene id must be rejected")
	}
	if _, err := cloudAgentPrevisApplyPatchOperation(scene, cloudAgentPrevisPatchOperation{Type: "object_add", ID: ""}, 0); err == nil {
		t.Fatal("empty operation id must be rejected")
	}
}

func TestCloudAgentCanvasStateRequestValidationBoundaries(t *testing.T) {
	if _, err := cloudAgentCanvasStateSelected(cloudAgentCanvasStateRequest{offset: -1}); err == nil {
		t.Fatal("negative offset must be rejected")
	}
	if _, err := cloudAgentCanvasStateSelected(cloudAgentCanvasStateRequest{includeRelated: true}); err == nil {
		t.Fatal("includeRelated without focus nodes must be rejected")
	}
	if _, err := cloudAgentCanvasStateSelected(cloudAgentCanvasStateRequest{connectionOffset: -1}); err == nil {
		t.Fatal("negative connection offset must be rejected")
	}
}
