package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestPlazaAuthorizedSnapshotAndIndependentCopy(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	owner := &model.User{ID: "user"}
	reviewer := &model.User{ID: "plaza-reviewer", Username: "reviewer", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	viewer := &model.User{ID: "plaza-viewer", Username: "viewer", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, actor := range []*model.User{reviewer, viewer} {
		if err := db.Create(actor).Error; err != nil {
			t.Fatal(err)
		}
	}
	media := []byte("unique approved media")
	resource, _, err := s.storeResource(owner.ID, "image", "cover.png", "image/png", int64(len(media)), 1, 1, 0, bytes.NewReader(media), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"chatSessions":[{"secret":"private message"}],"nodes":[{"id":"input","type":"image","title":"待换图","metadata":{"content":"https://private.example/signed?token=discard","taskId":"do-not-copy"}},{"id":"style","type":"image","title":"授权参考","metadata":{"storageKey":"resource:` + resource.ID + `"}},{"id":"depth","type":"media-conversion","metadata":{"mediaConversion":{"operation":"depth","schemaVersion":1,"videoDepthOnly":true,"resultStorageKey":"resource:private"}}}],"connections":[{"id":"link","fromNodeId":"input","toNodeId":"depth"}]}`
	canvas := model.CanvasProject{ID: "my-studio", UserID: owner.ID, Title: "来源画布", PayloadJSON: raw}
	if err = db.Create(&canvas).Error; err != nil {
		t.Fatal(err)
	}
	input := PlazaSubmission{Title: "服饰演示", Author: "团队", Category: "电商", SourcePlatform: "影策原创", RightsNote: "原创作品及参考图授权", MediaType: "image", MediaResourceID: resource.ID, DisplayConsent: true, ProjectID: canvas.ID, FocusNodeID: "input", CopyNodeIDs: []string{"style"}, RemixRequested: true}
	if _, err = s.SubmitPlazaWork(viewer, "", input); err == nil {
		t.Fatal("another user's canvas submitted")
	}
	work, err := s.SubmitPlazaWork(owner, "", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PlazaMedia(nil, work.ID, "cover", ""); err == nil {
		t.Fatal("pending media became public")
	}
	if _, err = s.CopyPlazaCanvas(context.Background(), viewer, work.ID, false); err == nil {
		t.Fatal("pending work copied")
	}
	if _, err = s.CopyPlazaCanvas(context.Background(), viewer, work.ID, true); err == nil {
		t.Fatal("non-admin previewed")
	}
	if _, err = s.ReviewPlazaWork(reviewer, work.ID, PlazaReview{Action: "approve", AllowRemix: true}); err == nil {
		t.Fatal("approved without testing the snapshot")
	}
	if err = db.Model(&canvas).Update("payload_json", `{"nodes":[],"connections":[]}`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = s.CopyPlazaCanvas(context.Background(), reviewer, work.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReviewPlazaWork(reviewer, work.ID, PlazaReview{Action: "approve", AllowRemix: true}); err != nil {
		t.Fatal(err)
	}
	public, err := s.PlazaMedia(nil, work.ID, "cover", "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(public.Stream.Body)
	public.Stream.Body.Close()
	if err != nil || !bytes.Equal(media, data) {
		t.Fatalf("public media: %q %v", data, err)
	}
	copy, err := s.CopyPlazaCanvas(context.Background(), viewer, work.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.repo.CanvasProjectForUser(viewer.ID, copy.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"private.example", "do-not-copy", "private message", "resource:private", resource.ID} {
		if strings.Contains(got.PayloadJSON, private) {
			t.Fatalf("copied private or owner-bound value %q", private)
		}
	}
	if copy.FocusNodeID != "input" || copy.ProjectID == canvas.ID {
		t.Fatalf("copy %+v", copy)
	}
	var graph struct {
		Nodes       []map[string]any
		Connections []map[string]any
	}
	if err = json.Unmarshal([]byte(got.PayloadJSON), &graph); err != nil || len(graph.Nodes) != 3 || len(graph.Connections) != 1 {
		t.Fatalf("lost frozen graph %v", err)
	}
	if graph.Nodes[0]["metadata"].(map[string]any)["plazaReplacementInput"] != true || graph.Nodes[1]["metadata"].(map[string]any)["plazaReplacementInput"] != nil {
		t.Fatal("替换槽与已授权素材标记不正确")
	}
	dest := strings.TrimPrefix(graph.Nodes[1]["metadata"].(map[string]any)["storageKey"].(string), "resource:")
	if _, err = s.repo.ResourceForUser(viewer.ID, dest); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReviewPlazaWork(reviewer, work.ID, PlazaReview{Action: "unpublish"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PlazaMedia(nil, work.ID, "media", ""); err == nil {
		t.Fatal("withdrawn work still playable")
	}
	if _, err = s.CopyPlazaCanvas(context.Background(), viewer, work.ID, false); err == nil {
		t.Fatal("withdrawn work still copyable")
	}
	var count int64
	if err = db.Model(&model.Task{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("copy triggered generation: %d %v", count, err)
	}
}

func TestPlazaSnapshotPreservesWorkflowAndRejectsInvalidInput(t *testing.T) {
	project := model.CanvasProject{PayloadJSON: `{"nodes":[{"id":"src","type":"text","metadata":{"content":"光线"}},{"id":"out","type":"image","metadata":{"generationSpec":{"version":1,"mode":"image","prompt":"灯光","options":{"size":"1:1"},"referenceBindings":[{"id":"a","nodeId":"src","resourceId":"private-user-resource","mediaType":"text","role":"source-text","order":0,"resolution":"snapshot"}],"textInputMode":"append-sources"}}},{"id":"c","type":"colorgrade","metadata":{"colorGrade":{"brightness":88}}},{"id":"p","type":"panorama","metadata":{"panoramaConfig":{"projection":"spherical"}}},{"id":"s","type":"skill","metadata":{"skillSnapshot":{"name":"打光","template":"柔光","version":2,"tags":[]}}}],"connections":[{"id":"a","fromNodeId":"src","toNodeId":"out"}]}`}
	g, err := freezePlazaGraph(&project, "src", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"size":"1:1"`, `"brightness":88`, `"projection":"spherical"`, `"template":"柔光"`, `"resolution":"latest"`} {
		if !bytes.Contains(body, []byte(want)) {
			t.Fatalf("missing editable field %s", want)
		}
	}
	if bytes.Contains(body, []byte("private-user-resource")) {
		t.Fatal("generation binding retained private ID")
	}
	if _, err = freezePlazaGraph(&project, "out", nil); err == nil {
		t.Fatal("downstream output accepted as first input")
	}
	if _, err = freezePlazaGraph(&project, "src", []string{"src"}); err == nil {
		t.Fatal("replacement accepted as copied medium")
	}
	for _, node := range []string{`{"id":"n","type":"drawing"}`, `{"id":"n","type":"plugin-private"}`, `{"id":"n","type":"panorama","metadata":{"panoramaConfig":{"directImageUrl":"https://private.test"}}}`} {
		p := model.CanvasProject{PayloadJSON: `{"nodes":[{"id":"src","type":"text"},` + node + `]}`}
		if _, err = freezePlazaGraph(&p, "src", nil); err == nil {
			t.Fatalf("unsupported node accepted: %s", node)
		}
	}
}
