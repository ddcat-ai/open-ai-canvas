package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/model"
)

func TestStoryboardFirstFrameWorkerSendsContinuityWithPersonalTemplate(t *testing.T) {
	allowLoopbackProviderTest(t)
	service, _, _, _ := creationTestService(t)
	if err := service.EnsureDefaultPromptTemplates(); err != nil {
		t.Fatal(err)
	}
	imageData := base64.StdEncoding.EncodeToString(testPNG(t, 1, 1))
	received := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/v1/images/generations" {
			http.Error(writer, "unexpected image endpoint", http.StatusNotFound)
			return
		}
		var body struct {
			Prompt string `json:"prompt"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		received <- body.Prompt
		writer.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(writer).Encode(map[string]any{"data": []map[string]string{{"b64_json": imageData}}}); err != nil {
			t.Error(err)
		}
	}))
	defer upstream.Close()

	const custom = "按我的构图表现拆信的近景。"
	const ending = "人物用左手托住红信。\n窗边逆光。"
	const expected = custom + "\n承接上镜：" + ending
	for _, scenario := range []struct{ name, template, ending, want string }{
		{"multiline", custom, "  " + ending + "\n", expected},
		{"already-in-template", expected, ending, expected},
		{"independent", custom, "", custom},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			user := &model.User{ID: "user"}
			if _, err := service.UpdateUserPromptCustomization(user, promptOperationStoryboardFirstFrame, UserPromptCustomizationRequest{Mode: "rewrite", Content: scenario.template}); err != nil {
				t.Fatal(err)
			}
			input := canvasGenerationInput{
				Mode: "image", Prompt: "画布上的原始草稿",
				Config:   providerConfig{BaseURL: upstream.URL, APIKey: "test", InterfaceType: "openai-image", Model: "gpt-image-2", Size: "auto", Quality: "auto"},
				Metadata: map[string]any{"promptTemplateOperation": promptOperationStoryboardFirstFrame, "promptTemplateVariables": map[string]string{"continuityFromPreviousShot": scenario.ending}},
			}
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.processCanvasGenerationTask(t.Context(), user.ID, "", "canvas_image", "", string(raw)); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-received:
				if got != scenario.want {
					t.Fatalf("upstream prompt = %q, want %q", got, scenario.want)
				}
			default:
				t.Fatal("the image worker did not submit a request")
			}
		})
	}
}
