package protocol

import (
	"context"
	"testing"
)

func TestVideoDraftManifestUsesModelDeclarationAndIndependentFinalize(t *testing.T) {
	adapter, err := LoadManifest([]byte(`{
		"apiVersion":"yingce.plugin/v2",
		"id":"video-draft-test","version":"1.0.0","name":"Video Draft Test","author":"Test","documentation":"# Video Draft Test",
		"contributes":{"providers":[{
			"id":"video-draft-test","label":"Video Draft Test","capabilities":["video"],"scopes":["canvas"],
			"videoDrafts":{"example-video":{"resolution":"360p","finalResolutions":["720p"]}},
			"create":{"method":"POST","path":"/videos","body":{"preview":{"$ref":"request.videoDraft.create"}}},
			"finalizeDraft":{"method":"POST","path":"/videos/{{taskId}}/finish","body":{"quality":{"$ref":"request.resolution"}}},
			"response":{"taskIdPaths":["task_id"]}
		}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	capability := adapter.Metadata().VideoDrafts["example-video"]
	if capability.Resolution != "360p" || len(capability.FinalResolutions) != 1 || capability.FinalResolutions[0] != "720p" {
		t.Fatalf("video draft capability = %#v", capability)
	}
	request := GenerationRequest{Capability: CapabilityVideo, Model: "example-video", Resolution: "360p", VideoDraft: &VideoDraftRequest{Create: true}}
	create, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if create.Path != "/videos" || manifestTestBody(t, create)["preview"] != true {
		t.Fatalf("draft request = %#v", create)
	}
	request.Resolution = "720p"
	request.VideoDraft = &VideoDraftRequest{TaskID: "preview/id"}
	finalize, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if finalize.Path != "/videos/preview%2Fid/finish" || manifestTestBody(t, finalize)["quality"] != "720p" {
		t.Fatalf("finalize request = %#v", finalize)
	}
}
