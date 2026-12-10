package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"
)

// Exercise the creation approval path and a shop image submission against one
// service, including execution, settlement, resource access and receipt replay.
func TestWorkspaceModesShareWalletAndRecoverTheirOwnOutputs(t *testing.T) {
	t.Setenv("AI_MODE", "live")
	t.Setenv("TEXT_API_KEY", "")
	t.Setenv("REDIS_URL", "")
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	base, db, runID, guard := ecommerceCreationTestService(t)
	svc := New(base.repo, base.dataDir)
	t.Cleanup(func() { _ = svc.Close() })

	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	var textCalls, imageCalls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/chat/completions":
			textCalls.Add(1)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"创作输出"},"finish_reason":"stop"}]}`)
		case "/v1/images/generations":
			imageCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]string{"b64_json": base64.StdEncoding.EncodeToString(pngBytes.Bytes())}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(provider.Close)
	if err := db.Model(&model.ModelChannel{}).Where("id = ?", "channel").Updates(map[string]any{"base_url": provider.URL + "/v1", "api_key": "fixture-key", "api_format": "openai"}).Error; err != nil {
		t.Fatal(err)
	}
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), "gpt-image-2")
	for _, row := range []any{
		&model.ChannelModel{ID: "shop-image", ChannelID: "channel", ModelKey: "gpt-image-2", ProviderModelKey: "gpt-image-2", Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile), Enabled: true, BillingMode: "fixed_request", UnitPriceMicrocredits: 200, PriceConfigured: true},
		&model.ChannelModelPriceTier{ID: "shop-tier", ChannelModelID: "shop-image", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 200, PriceConfigured: true, Enabled: true},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	text := creationTextRequest()
	text.Input["textOptions"] = map[string]any{"stream": false}
	submission, err := svc.PrepareCreationSubmission("user", runID, CreationRequest{CreationGuard: guard, ItemKey: "mode-check", Request: text})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveCreationSubmissions("user", runID, CreationRequest{CreationGuard: guard, SubmissionIDs: []string{submission.ID}}); err != nil {
		t.Fatal(err)
	}
	execute := CreationRequest{CreationGuard: guard, SubmissionID: submission.ID}
	creative, err := svc.ExecuteCreationSubmission("user", runID, execute)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	request := WorkbenchTaskInput{Kind: WorkbenchKindImage, EcommerceProjectID: project.ID, Model: "gpt-image-2", ChannelID: "channel", Prompt: "测试商品主图", Parameters: map[string]any{"size": "1024x1024", "count": 1}, ClientSubmissionID: "mode-shop-image-submission"}
	shop, err := svc.CreateWorkbenchTask("user", request, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}

	reopened := New(base.repo, base.dataDir)
	t.Cleanup(func() { _ = reopened.Close() })
	if again, err := reopened.ExecuteCreationSubmission("user", runID, execute); err != nil || again.ID != creative.ID {
		t.Fatalf("creative receipt replay failed: %v", err)
	}
	if again, err := reopened.CreateWorkbenchTask("user", request, "", ""); err != nil || again.ID != shop.ID {
		t.Fatalf("shop receipt replay failed: %v", err)
	}
	if creative.ID == shop.ID || textCalls.Load() != 1 || imageCalls.Load() != 1 {
		t.Fatalf("task IDs %q and %q, upstream calls %d and %d", creative.ID, shop.ID, textCalls.Load(), imageCalls.Load())
	}
	for _, id := range []string{creative.ID, shop.ID} {
		stored, err := reopened.repo.TaskForUser("user", id)
		if err != nil || stored.Status != model.TaskStatusSucceeded || stored.BillingOrderID == "" {
			t.Fatalf("task %s: %+v %v", id, stored, err)
		}
		if _, err := reopened.Task("other", id); err == nil {
			t.Fatalf("another account could read %s", id)
		}
		var consumes int64
		if err := db.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ? AND user_id = ? AND type = ?", stored.BillingOrderID, "user", model.CreditLedgerConsume).Count(&consumes).Error; err != nil || consumes != 1 {
			t.Fatalf("task %s settled %d times: %v", id, consumes, err)
		}
		if id == creative.ID {
			var output struct{ Text string }
			if json.Unmarshal([]byte(stored.ResultJSON), &output) != nil || output.Text != "创作输出" {
				t.Fatalf("missing creative result: %s", stored.ResultJSON)
			}
			continue
		}
		var output struct{ Images []struct{ ResourceID string } }
		if json.Unmarshal([]byte(stored.ResultJSON), &output) != nil || len(output.Images) != 1 || stored.ProjectID != project.ID {
			t.Fatalf("missing shop image result: %s", stored.ResultJSON)
		}
		resourceID := output.Images[0].ResourceID
		_, content, err := reopened.OpenResource("user", resourceID)
		if err != nil {
			t.Fatal(err)
		}
		result, err := io.ReadAll(content)
		_ = content.Close()
		if err != nil || !bytes.Equal(result, pngBytes.Bytes()) {
			t.Fatalf("stored image is different: %v", err)
		}
		if _, otherContent, err := reopened.OpenResource("other", resourceID); err == nil {
			_ = otherContent.Close()
			t.Fatal("another account could open the image")
		}
	}
	var account model.CreditAccount
	if err := db.First(&account, "user_id = ?", "user").Error; err != nil || account.AvailableMicrocredits != 9700 || account.ReservedMicrocredits != 0 {
		t.Fatalf("shared balance after 100 + 200 microcredits: %+v %v", account, err)
	}
}
