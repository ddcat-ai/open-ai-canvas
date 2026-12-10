package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestReferenceTextSlotsRejectMissingDuplicateAndUnconfirmedCopy(t *testing.T) {
	draft, _ := referenceAnalysisFixture()
	draft.ProductName = "水杯"
	screen := &model.EcommerceReferenceScreen{TextLayerVersion: 1, Width: 100, Height: 200, TextRegions: []model.EcommerceReferenceTextRegion{{ID: "title"}, {ID: "body"}}}
	page := model.EcommercePlanTask{ImageType: "detail", ReferenceScreen: screen}
	for _, copy := range [][]model.EcommerceReferenceCopy{
		{{ID: "title", Text: "渐变外观"}},
		{{ID: "title", Text: "渐变外观"}, {ID: "title", Text: "便携"}},
		{{ID: "title", Text: "保温杯"}, {ID: "body", Text: "1200ml"}},
	} {
		for i := range copy {
			copy[i].Role = "copy"
		}
		page.ReferenceCopy = copy
		if err := validateReferenceCopy(draft, page, 0); err == nil {
			t.Fatal("invalid copy admitted")
		}
	}
	page.ReferenceCopy = []model.EcommerceReferenceCopy{{ID: "title", Text: "渐变外观", Role: "copy"}, {ID: "body", Text: "", Role: "copy"}}
	if err := validateReferenceCopy(draft, page, 0); err != nil {
		t.Fatal(err)
	}
	draft.NoText = true
	if err := validateReferenceCopy(draft, page, 0); err == nil {
		t.Fatal("no-text instruction ignored")
	}
}

func TestReferenceTextClearsReferenceProductMarkInsteadOfMovingOwnBrand(t *testing.T) {
	page := model.EcommercePlanTask{ReferenceCopy: []model.EcommerceReferenceCopy{{ID: "logo", Role: "product-mark", Text: "OPUS"}, {ID: "title", Role: "copy", Text: "渐变外观"}}}
	clearReferenceProductMarks(&page)
	if page.ReferenceCopy[0].Text != "" || page.ReferenceCopy[1].Text != "渐变外观" {
		t.Fatal("product printing mixed with editorial copy")
	}
}

func TestReferenceTextSizeAllowsSquare4KBeforeGeneration(t *testing.T) {
	if err := validateReferenceTextSize("4096x4096", "4k"); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"8192x8192", "1:1"} {
		if validateReferenceTextSize(size, "8k") == nil {
			t.Fatal("oversized render admitted", size)
		}
	}
}

func TestReferenceTextExecutionDoesNotReintroduceSourceClaims(t *testing.T) {
	draft, _ := referenceAnalysisFixture()
	draft.AutoPackage.Slots = []ecommercePackageSlot{{Kind: "detail", Ratio: "1:1"}}
	draft.AutoPackage.Slots[0].Title = "保温茶隔1200ml"
	draft.AutoPackage.Slots[0].Description = "316L内胆"
	prompt := ecommercePackageImagePrompt(draft, 0)
	if strings.Contains(prompt, "保温") || strings.Contains(prompt, "316L") || strings.Contains(prompt, "1200") {
		t.Fatal("source-product analysis leaked back into generation", prompt)
	}
}

func TestReferenceTextCoordinatesRejectInvalidNumbers(t *testing.T) {
	for _, x := range []float64{-1, 100, math.Inf(1), math.NaN()} {
		regions := []model.EcommerceReferenceTextRegion{{ID: "one", Confidence: .9, Polygon: [][2]float64{{x, 0}, {20, 0}, {20, 10}, {0, 10}}}}
		if err := validateReferenceTextRegions(regions, 100, 200); err == nil {
			t.Fatalf("invalid coordinate admitted %v", x)
		}
	}
}

func TestReferenceTextOCRCoordinatesSurviveRecognitionRoundTrips(t *testing.T) {
	// Actual first-screen OCR response, before model-output normalization.
	raw := `{"regions":[{"id":"text-1","sourceText":"1200ml","confidence":0.99293980995814,"polygon":[[80,80],[357,80],[357,147],[80,147]]}]}`
	var response referenceLayoutResponse
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		t.Fatal(err)
	}
	var recognition ecommercePackageRecognition
	if err := ecommerceParseJSON(`{"outline":[{"referenceScreen":{"width":658,"height":1340,"textLayerVersion":1}}]}`, &recognition); err != nil {
		t.Fatal(err)
	}
	recognition.Outline[0].ReferenceScreen.TextRegions = response.Regions
	for i := 0; i < 3; i++ {
		encoded, err := json.Marshal(recognition)
		if err != nil {
			t.Fatal(err)
		}
		var decoded ecommercePackageRecognition
		if err := ecommerceParseJSON(string(encoded), &decoded); err != nil {
			t.Fatal(err)
		}
		regions := decoded.Outline[0].ReferenceScreen.TextRegions
		if !reflect.DeepEqual(regions, response.Regions) {
			t.Fatalf("round trip %d changed OCR geometry: %#v", i, regions)
		}
		if err := validateReferenceTextRegions(regions, 658, 1340); err != nil {
			t.Fatal(err)
		}
		recognition = decoded
	}
}

func TestReferenceTextCoordinatesRejectDegeneratePolygons(t *testing.T) {
	for _, polygon := range [][][2]float64{
		{{0, 0}, {0, 0}, {0, 0}, {0, 0}},
		{{10, 10}, {20, 10}, {30, 10}, {40, 10}},
		{{10, 10}, {20, 20}, {10, 20}, {20, 10}},
		{{10, 10}, {20, 10}, {20, 10}, {10, 20}},
	} {
		regions := []model.EcommerceReferenceTextRegion{{ID: "one", Confidence: .9, Polygon: polygon}}
		if validateReferenceTextRegions(regions, 100, 200) == nil {
			t.Fatalf("degenerate geometry admitted: %v", polygon)
		}
	}
}

func TestReferenceTextFailureResumesStagedImageWithoutGeneration(t *testing.T) {
	t.Setenv("CANVAS_LOCAL_THUMBNAILS", "off")
	s, db := newMediaRecoveryTestService(t)
	picture := mediaTestPNG(t)
	project := model.EcommerceProject{ID: "reference-project", UserID: "media-user", Name: "reference"}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	source, err := s.UploadResourceFile("media-user", "source.png", int64(len(picture)), "image", 2, 3, 0, bytes.NewReader(picture), "layout-source")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	runtime := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input referenceLayoutRequest
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&input) != nil || input.Action != "finalize" || !bytes.Equal(input.Generated, picture) || !input.DetailPhotoGrid {
			t.Error("unexpected layout request")
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(referenceLayoutResponse{Image: picture})
	}))
	defer runtime.Close()
	t.Setenv("CANVAS_REFERENCE_LAYOUT_URL", runtime.URL)
	task := seedMediaTask(t, db, providerConfig{})
	contract := referenceTextContract{Version: 1, SourceID: source.ID, Regions: []model.EcommerceReferenceTextRegion{}, Replacements: []model.EcommerceReferenceCopy{}, ProductTexts: []string{"OPUS"}, DetailPhotoGrid: true}
	input, _ := json.Marshal(canvasGenerationInput{Mode: "image", Metadata: map[string]any{"ecommerceProjectId": project.ID, "referenceTextLayer": contract}})
	task.InputJSON = string(input)
	if err := db.Model(task).Update("input_json", task.InputJSON).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(withProviderAnalytics(context.Background(), s, *task), mediaExecutionTaskKey{}, *task)
	_, handled, failure := recoverProtocolMedia(ctx, providerConfig{}, "image", []protocol.MediaReference{{DataURL: dataURL("image/png", picture)}})
	var recovery *mediaRecoveryError
	if !handled || !errors.As(failure, &recovery) || recovery.stage != "reference_text" || !recovery.retryable {
		t.Fatalf("layout failure lost recovery: %v", failure)
	}
	saved, err := s.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := s.decodeMediaCheckpoint(saved)
	if err != nil {
		t.Fatal(err)
	}
	if len(checkpoint.Items) != 1 {
		t.Fatal("missing staged image")
	}
	path := s.mediaTempPath(checkpoint.Items[0].TempName)
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, picture) {
		t.Fatal("failed layout changed original provider image", err)
	}
	if err := s.handleMediaRecoveryFailure(saved, failure); err != nil {
		t.Fatal(err)
	}
	saved, err = s.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	expires := time.Now().Add(time.Hour)
	saved.LeaseOwner, saved.LeaseExpiresAt = "worker-b", &expires
	if err := db.Model(saved).Updates(map[string]any{"lease_owner": saved.LeaseOwner, "lease_expires_at": expires}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.referenceTextFile(saved, path, string(input)); err != nil || calls.Load() != 2 {
		t.Fatal("layout did not retry from original image", err)
	}
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, picture) {
		t.Fatal("successful layout overwrote upstream original", err)
	}
	if _, err := s.referenceTextFile(saved, path, string(input)); err != nil || calls.Load() != 2 {
		t.Fatal("storage retry invoked OCR again", err)
	}
	if !documentReferencesResources(string(input), map[string]struct{}{source.ID: {}}) {
		t.Fatal("text contract source is not protected from deletion")
	}
	result, err := s.resumeTaskMedia(context.Background(), saved)
	if err != nil || result == nil || calls.Load() != 2 {
		t.Fatalf("layout did not resume alone: %v calls=%d", err, calls.Load())
	}
	if _, err := os.Stat(path + ".layout.png"); !os.IsNotExist(err) {
		t.Fatal("completed layout staging was not removed", err)
	}
	var orders int64
	if err := db.Model(&model.BillingOrder{}).Count(&orders).Error; err != nil || orders != 0 {
		t.Fatal("recovery created a billing order", err, orders)
	}
}

func TestReferenceTextPublicMetadataCannotInstallContract(t *testing.T) {
	s, _, _, _ := creationTestService(t)
	req := creationTextRequest()
	req.Input["metadata"] = map[string]any{"referenceTextLayer": map[string]any{"version": 1, "sourceResourceId": "other-user-source"}}
	task, err := s.CreateTask("user", req)
	if err != nil {
		t.Fatal(err)
	}
	input, err := s.decryptTaskInputJSON(task.InputJSON)
	if err != nil || strings.Contains(input, "referenceTextLayer") {
		t.Fatal("public metadata installed internal text contract", err)
	}
}

func TestReferenceTextEcommerceRetryKeepsOriginalTaskAndBilling(t *testing.T) {
	s, db := newMediaRecoveryTestService(t)
	features := defaultFeatureAvailability()
	features.EcommerceEnabled = true
	saveAdmissionFeatures(t, s, features)
	task := seedMediaTask(t, db, providerConfig{})
	checkpoint := &mediaCheckpoint{Mode: "image", StartedAt: time.Now(), Items: []mediaCheckpointItem{{TempName: "result-test", MIMEType: "image/png"}}}
	if err := s.saveMediaCheckpoint(task, checkpoint, "reference_text"); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(task).Updates(map[string]any{"status": model.TaskStatusFailed, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	plan, _ := json.Marshal(model.EcommercePlan{Images: []model.EcommercePlanTask{{ID: "screen-1", TaskID: task.ID}}})
	project := model.EcommerceProject{ID: "retry-reference", UserID: task.UserID, Revision: 1, Status: "partial_success", DraftJSON: `{"execution":{"id":"reference-run","status":"partial_success","stage":"submitted"}}`, PlanJSON: string(plan)}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.RetryEcommerceExecution(task.UserID, project.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	saved, err := s.repo.Task(task.ID)
	if err != nil || saved.Status != model.TaskStatusQueued {
		t.Fatal("original task was not requeued", err)
	}
	var tasks, orders int64
	if err := db.Model(&model.Task{}).Count(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Count(&orders).Error; err != nil {
		t.Fatal(err)
	}
	if tasks != 1 || orders != 0 {
		t.Fatal("delivery retry created generation or billing", tasks, orders)
	}
}

func TestReferenceDetailPhotoFallbackExcludesOriginalStructureInstructions(t *testing.T) {
	draft := EcommerceDraft{ImageType: "detail", ReferenceMode: "detail", DetailCreationMode: "reference", AutoPackage: &EcommerceAutoPackage{ReferenceAnalysisVersion: 1}}
	page := model.EcommercePlanTask{MainVisual: "三张完整外观局部裁图：盖顶、提绳和杯底，替换参考茶隔组件爆炸分层。", Composition: "爆炸图垂直居中", SceneAdaptation: "三段间距沿用原爆炸图节奏", ReferenceScreen: &model.EcommerceReferenceScreen{TextLayerVersion: 1}}
	if !referenceDetailPhotoGrid(page) {
		t.Fatal("visible-photo fallback was not identified")
	}
	prompt := ecommerceExecutionImagePrompt(draft, model.EcommercePlan{}, page)
	for _, sourceOnly := range []string{"爆炸图", "茶隔组件", "三段间距"} {
		if strings.Contains(prompt, sourceOnly) {
			t.Fatalf("source structure leaked into fallback instruction: %s", sourceOnly)
		}
	}
	page.MainVisual = "按用户提供的本商品拆解图展示真实盖体、密封圈和连接关系"
	if referenceDetailPhotoGrid(page) {
		t.Fatal("documented disassembly was replaced with a photo fallback")
	}
}
