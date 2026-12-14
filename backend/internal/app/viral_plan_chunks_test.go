package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/viraldirector"
)

func viralChunkFixture(seconds int) (ViralScript, *ViralScriptInputs, []int) {
	plan := ViralScript{
		Title: "锁定的完整故事", Hook: "从角色的具体阻碍展开",
		Overview: []string{"@图片1 商品、@图片2人物在@图片3场景内完成目标"}, SceneLighting: []string{"同一房间的柔和自然光"}, Forbidden: []string{"不虚构商品参数"},
		Director:   &ViralDirectorPlan{Tone: "自然", Pacing: "按事件推进", HookFirstFrame: "人物马上遇到阻碍", HookBy3s: "阻碍已经可见", HookProductLink: "@图片1 与人物的目标有关", HookPayoff: "操作后回到起点验证变化", PropPolicy: "依照已确认素材", OpeningStyle: "行动直接开场", EditStyle: "动作与视线衔接"},
		TextDesign: &ViralTextDesign{Font: "sans-bold", Primary: "#FFFFFF", Accent: "#222222", Layout: "避让人物", Reason: "保持可读"},
	}
	for i := 0; i < seconds/5; i++ {
		plan.Shots = append(plan.Shots, ViralScriptShot{Start: float64(i * 5), End: float64((i + 1) * 5), Visual: fmt.Sprintf("@图片2人物在@图片3中用@图片1完成第%d步具体事件", i+1)})
	}
	for i, role := range viraldirector.Structure("pain-solve") {
		plan.Narrative = append(plan.Narrative, ViralNarrativeBeat{Role: role, Shot: []int{1, max(1, len(plan.Shots)/2), len(plan.Shots)}[i], Action: []string{"人物立即面对具体阻碍并尝试行动", "人物使用已确认商品完成解决动作", "人物回到相同条件观察真实变化"}[i]})
	}
	inputs := &ViralScriptInputs{Format: "pain-solve", Mode: "studio", DirectorVersion: "2026-11-18.1", GenerateAudio: true}
	var cuts []int
	for end := 15; end <= seconds; end += 15 {
		cuts = append(cuts, end)
	}
	return plan, inputs, cuts
}

func viralChunkExpanded(chunk viralScriptChunkContext) []viralScriptChunkShot {
	shots := append([]viralScriptChunkShot(nil), chunk.Shots...)
	for i := range shots {
		shots[i].Visual += "；人物完成动作后抬眼确认结果"
		shots[i].Camera = "中景固定机位"
		shots[i].Performance = "观察阻碍后实施明确动作"
		shots[i].Evidence = "@图片1中可见的真实外形"
		shots[i].Transition = "沿人物视线接下一镜并保持持物位置"
		shots[i].Delivery = "平静陈述，句末自然停顿"
		shots[i].Sound = "保留现场环境声"
	}
	return shots
}

func viralChunkRequest(t *testing.T, r *http.Request) (string, string, bool, int) {
	t.Helper()
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
		Stream    bool `json:"stream"`
		MaxTokens int  `json:"max_tokens"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Error(err)
		return "", "", false, 0
	}
	var system, prompt string
	for _, message := range body.Messages {
		var content string
		if value, ok := message.Content.(string); ok {
			content = value
		} else if values, ok := message.Content.([]any); ok {
			for _, value := range values {
				if block, ok := value.(map[string]any); ok {
					text, _ := block["text"].(string)
					content += text
				}
			}
		}
		if message.Role == "system" {
			system += content
		} else if message.Role == "user" {
			prompt += content
		}
	}
	return system, prompt, body.Stream, body.MaxTokens
}

func viralChunkContextFromPrompt(t *testing.T, prompt string) viralScriptChunkContext {
	t.Helper()
	_, raw, ok := strings.Cut(prompt, "【批次上下文】\n")
	if !ok {
		t.Error("missing chunk context")
		return viralScriptChunkContext{}
	}
	raw, _, _ = strings.Cut(raw, "\n【仅展开本批】")
	var chunk viralScriptChunkContext
	if err := json.Unmarshal([]byte(raw), &chunk); err != nil {
		t.Error(err)
	}
	return chunk
}

func viralChunkRespond(w http.ResponseWriter, value any, stream bool) {
	content, _ := json.Marshal(value)
	if raw, ok := value.(string); ok {
		content = []byte(raw)
	}
	if stream {
		w.Header().Set("Content-Type", "text/event-stream")
		frame, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": string(content)}}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", frame)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}}})
}

func viralChunkProvider(url string) ecommerceProviderConfig {
	return ecommerceProviderConfig{TextProvider: &providerConfig{InterfaceType: "chat-completion", BaseURL: url, Model: "chunk-test", APIKey: "test"}, TextTimeout: time.Second, TextOutputTokens: 34816, TextThinkingLevel: ThinkingLevelOff, TextMetadata: map[string]any{"source": "viral-script", "stage": "planning"}}
}

func TestViralScriptChunksCompleteLongTimelines(t *testing.T) {
	for _, seconds := range []int{60, 90, 120, 300} {
		t.Run(fmt.Sprint(seconds), func(t *testing.T) {
			svc, _, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			plan, inputs, cuts := viralChunkFixture(seconds)
			plan.Shots[0].Voiceover = "【@音频1】先看看这里。"
			plan.Shots[len(plan.Shots)-1].Voiceover = "【@音频2】现在看清楚了。"
			if seconds == 90 {
				inputs.StudioStoryID = "confirmed-story"
			}
			// Preserve half-second edits even where an eight-shot chunk boundary
			// lands on them; later batches still use global absolute timecodes.
			if seconds == 60 {
				plan.Shots[0].End, plan.Shots[1].Start = 0.5, 0.5
			}
			var structures, chunks, deltas atomic.Int32
			seen := map[int]bool{}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				system, prompt, stream, tokens := viralChunkRequest(t, r)
				if tokens <= 0 || tokens >= 34816 {
					t.Errorf("phase did not reduce output allowance: %d", tokens)
				}
				if seconds == 60 && !stream {
					t.Error("outer output callback was lost")
				}
				if strings.Contains(system, "【阶段：全片结构规划】") {
					structures.Add(1)
					viralChunkRespond(w, plan, stream)
					return
				}
				chunks.Add(1)
				chunk := viralChunkContextFromPrompt(t, prompt)
				if len(chunk.Shots) == 0 || len(chunk.Shots) > 8 || len(chunk.Timeline) != len(plan.Shots) || len(chunk.Global.Shots) != 0 {
					t.Errorf("invalid chunk envelope: %+v", chunk)
				}
				if chunk.FirstShot > 1 && len(chunk.PreviousShots) == 0 {
					t.Error("later chunk lost accepted preceding shots")
				}
				if chunk.LastShot < len(plan.Shots) && chunk.NextShot == nil {
					t.Error("chunk end lost the next global event")
				}
				for _, shot := range chunk.Shots {
					if seen[shot.Shot] {
						t.Errorf("accepted shot %d regenerated", shot.Shot)
					}
					seen[shot.Shot] = true
				}
				expanded := viralChunkExpanded(chunk)
				if seconds == 90 && chunk.LastShot == len(plan.Shots) {
					expanded[len(expanded)-1].Voiceover = "【@音频1】改成其他台词。"
				}
				viralChunkRespond(w, map[string]any{"title": "不得覆盖的后批标题", "narrative": []any{}, "shots": expanded}, stream)
			}))
			defer upstream.Close()
			ctx := context.Background()
			if seconds == 60 {
				ctx = withEcommerceOutputDelta(ctx, func(string) { deltas.Add(1) })
			}
			got, err := svc.planViralScriptChunks(ctx, viralChunkProvider(upstream.URL), "project", "导演要求", "全片创作要求", inputs, seconds, cuts, []string{"1", "2", "3"}, []string{"1", "2", "3"}, []string{"1", "2"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if structures.Load() != 1 || chunks.Load() != int32(seconds/30) || len(got.Shots) != len(plan.Shots) || !viralTimelineMatches(got.Shots, seconds) || !viralTimelineMatchesSegmentCuts(got.Shots, cuts) {
				t.Fatalf("incomplete or repeated planning: structures=%d chunks=%d shots=%d", structures.Load(), chunks.Load(), len(got.Shots))
			}
			if got.Title != plan.Title || !reflect.DeepEqual(got.Narrative, plan.Narrative) || !reflect.DeepEqual(got.Director, plan.Director) {
				t.Fatal("chunk response replaced locked global plan")
			}
			if got.Shots[0].Voiceover != plan.Shots[0].Voiceover || got.Shots[len(got.Shots)-1].Voiceover != plan.Shots[len(plan.Shots)-1].Voiceover || (seconds == 60 && deltas.Load() == 0) {
				t.Fatal("voice binding, dialogue, or stream callback lost")
			}
			for i, shot := range got.Shots {
				if shot.Start != plan.Shots[i].Start || shot.End != plan.Shots[i].End {
					t.Fatalf("shot %d timing changed", i+1)
				}
			}
		})
	}
}

func TestViralScriptChunksRejectBadStructureBeforeExpansion(t *testing.T) {
	for _, defect := range []string{"opening", "missing-header", "unknown-image", "unknown-voice", "missing-material", "gap", "muted-dialogue", "display-dialogue"} {
		t.Run(defect, func(t *testing.T) {
			svc, _, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			plan, inputs, cuts := viralChunkFixture(90)
			switch defect {
			case "opening":
				plan.Narrative[0].Shot = 2
			case "missing-header":
				plan.Director = nil
			case "unknown-image":
				plan.Forbidden = []string{"不要改动@图片9外观"}
			case "unknown-voice":
				plan.Shots[0].Voiceover = "【@音频9】你好。"
			case "missing-material":
				for i := range plan.Shots {
					plan.Shots[i].Visual = "@图片1商品完成确定的演示动作"
				}
			case "gap":
				plan.Shots[1].Start += 0.5
			case "muted-dialogue":
				inputs.GenerateAudio = false
				plan.Shots[0].Voiceover = "不应出现的台词"
			case "display-dialogue":
				inputs.DisplayOnly = true
				plan.Shots[0].Voiceover = "不应出现的台词"
			}
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				system, _, stream, _ := viralChunkRequest(t, r)
				if !strings.Contains(system, "【阶段：全片结构规划】") {
					t.Error("invalid global plan reached expansion")
				}
				viralChunkRespond(w, plan, stream)
			}))
			defer upstream.Close()
			_, err := svc.planViralScriptChunks(context.Background(), viralChunkProvider(upstream.URL), "project", "导演要求", "原始要求", inputs, 90, cuts, []string{"1", "2", "3"}, []string{"1", "2", "3"}, []string{"1", "2"}, nil)
			if err == nil || calls.Load() != 3 {
				t.Fatalf("structure retry bound lost: calls=%d err=%v", calls.Load(), err)
			}
		})
	}
}

func TestViralScriptChunksRepairOpeningBeforeExpanding(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	plan, inputs, cuts := viralChunkFixture(60)
	var structures, chunks atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		system, prompt, stream, _ := viralChunkRequest(t, r)
		if strings.Contains(system, "【阶段：全片结构规划】") {
			attempt := structures.Add(1)
			response := plan
			response.Narrative = append([]ViralNarrativeBeat(nil), plan.Narrative...)
			if attempt == 1 {
				response.Narrative[0].Shot = 2
			} else if !strings.Contains(prompt, "叙事结构须从首镜展开") || !strings.Contains(prompt, "不能只改镜号") {
				t.Error("opening retry omitted the actual-event correction")
			}
			viralChunkRespond(w, response, stream)
			return
		}
		chunks.Add(1)
		if structures.Load() != 2 {
			t.Error("expanded before validating the corrected global story")
		}
		chunk := viralChunkContextFromPrompt(t, prompt)
		viralChunkRespond(w, map[string]any{"shots": viralChunkExpanded(chunk)}, stream)
	}))
	defer upstream.Close()
	got, err := svc.planViralScriptChunks(context.Background(), viralChunkProvider(upstream.URL), "project", "导演要求", "原始要求", inputs, 60, cuts, []string{"1", "2", "3"}, []string{"1", "2", "3"}, nil, nil)
	if err != nil || structures.Load() != 2 || chunks.Load() != 2 || got.Narrative[0].Shot != 1 {
		t.Fatalf("opening was not repaired before expansion: structures=%d chunks=%d err=%v", structures.Load(), chunks.Load(), err)
	}
}

func TestViralScriptChunksRetryOnlyFailedChunk(t *testing.T) {
	for _, defect := range []string{"json", "time", "missing-material", "unknown-image", "unknown-voice", "transition", "event", "voice", "count", "number"} {
		t.Run(defect, func(t *testing.T) {
			svc, _, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			plan, inputs, cuts := viralChunkFixture(90)
			plan.Shots[6].Voiceover = "【@音频1】这是下一步。"
			const incompleteVisual = "人物在场景中操作@图片1"
			attempts := map[int]int{}
			var firstAccepted []viralScriptChunkShot
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				system, prompt, stream, _ := viralChunkRequest(t, r)
				if strings.Contains(system, "【阶段：全片结构规划】") {
					viralChunkRespond(w, plan, stream)
					return
				}
				chunk := viralChunkContextFromPrompt(t, prompt)
				attempts[chunk.FirstShot]++
				shots := viralChunkExpanded(chunk)
				if chunk.FirstShot == 1 {
					firstAccepted = append([]viralScriptChunkShot(nil), shots...)
				}
				if chunk.FirstShot == 7 {
					if !reflect.DeepEqual(chunk.PreviousShots, firstAccepted[len(firstAccepted)-2:]) {
						t.Error("failed chunk lost the accepted preceding state")
					}
					if attempts[7] == 1 {
						switch defect {
						case "json":
							viralChunkRespond(w, "invalid JSON response", stream)
							return
						case "time":
							shots[0].Start = 0
						case "missing-material":
							shots[0].Visual = incompleteVisual
						case "unknown-image":
							shots[0].Evidence = "参考@图片8"
						case "unknown-voice":
							shots[1].Voiceover = "【@音频8】继续。"
						case "transition":
							shots[len(shots)-1].Transition = ""
						case "event":
							shots[0].Event = "另一个不相关的事件"
						case "voice":
							shots[0].Voiceover = "【@音频2】这是下一步。"
						case "count":
							shots = shots[:len(shots)-1]
						case "number":
							shots[0].Shot = 1
						}
					} else if !strings.Contains(prompt, "只修正本批") {
						t.Error("local retry omitted corrective feedback")
					}
				}
				viralChunkRespond(w, map[string]any{"shots": shots}, stream)
			}))
			defer upstream.Close()
			got, err := svc.planViralScriptChunks(context.Background(), viralChunkProvider(upstream.URL), "project", "导演要求", "原始要求", inputs, 90, cuts, []string{"1", "2", "3"}, []string{"1", "2", "3"}, []string{"1", "2"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			wantAttempts := map[int]int{1: 1, 7: 2, 13: 1}
			if defect == "missing-material" {
				wantAttempts[7] = 1
				if want := incompleteVisual + "（素材引用：@图片2、@图片3）"; got.Shots[6].Visual != want {
					t.Fatalf("locked material references were not restored: %q", got.Shots[6].Visual)
				}
			}
			if !reflect.DeepEqual(attempts, wantAttempts) {
				t.Fatalf("unexpected chunk attempts: got %v, want %v", attempts, wantAttempts)
			}
			for i := range firstAccepted {
				if !reflect.DeepEqual(got.Shots[i], firstAccepted[i].ViralScriptShot) {
					t.Fatalf("accepted shot %d changed after later retry", i+1)
				}
			}
		})
	}
}

func TestViralScriptChunksStopOnProviderFailure(t *testing.T) {
	for _, failure := range []string{"unauthorized", "cancelled", "deadline"} {
		t.Run(failure, func(t *testing.T) {
			svc, _, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			_, inputs, cuts := viralChunkFixture(60)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var calls atomic.Int32
			release := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				calls.Add(1)
				if failure == "unauthorized" {
					http.Error(w, `{"error":{"message":"unauthorized"}}`, http.StatusUnauthorized)
					return
				}
				if failure == "cancelled" {
					cancel()
				}
				select {
				case <-r.Context().Done():
				case <-release:
				}
			}))
			defer upstream.Close()
			cfg := viralChunkProvider(upstream.URL)
			if failure == "deadline" {
				cfg.TextTimeout = 50 * time.Millisecond
			}
			_, err := svc.planViralScriptChunks(ctx, cfg, "project", "导演要求", "原始要求", inputs, 60, cuts, []string{"1"}, []string{"1", "2", "3"}, nil, nil)
			close(release)
			if err == nil || (failure != "deadline" && calls.Load() != 1) ||
				(failure == "deadline" && (calls.Load() < 2 || calls.Load() > viralScriptStructureAttempts)) {
				t.Fatalf("provider failure retried: calls=%d err=%v", calls.Load(), err)
			}
			if failure == "cancelled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation lost: %v", err)
			}
			if failure == "deadline" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("phase deadline lost: %v", err)
			}
		})
	}
}

func TestViralScriptPhaseConfigKeepsThinkingAndBoundsCalls(t *testing.T) {
	cfg := viralChunkProvider("https://example.invalid")
	cfg.TextTimeout = 360 * time.Second
	structure := viralScriptPhaseConfig(cfg, "structure", min(180*time.Second, viralScriptCallTimeout(cfg)), 9856)
	chunk := viralScriptPhaseConfig(cfg, "chunk", min(120*time.Second, viralScriptCallTimeout(cfg)), 7168)
	if structure.TextTimeout != 180*time.Second || chunk.TextTimeout != 120*time.Second || chunk.TextThinkingLevel != ThinkingLevelOff || chunk.TextMetadata["source"] != "viral-script" || chunk.TextMetadata["stage"] != "planning" {
		t.Fatal("phase configuration changed thinking mapping or timeout bound")
	}
	if _, ok := cfg.TextMetadata["planningPhase"]; ok {
		t.Fatal("phase metadata mutated the shared caller configuration")
	}
}

func TestViralScriptChunkRangeAndDeadlineContracts(t *testing.T) {
	shots := []ViralScriptShot{{Start: 0, End: 0.5}, {Start: 0.5, End: 30.5}, {Start: 30.5, End: 65.5}, {Start: 65.5, End: 66}}
	if got := viralScriptChunkRanges(shots); !reflect.DeepEqual(got, [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 4}}) {
		t.Fatalf("chunking split or stretched an existing shot: %v", got)
	}
	var fast []ViralScriptShot
	for i := 0; i < 20; i++ {
		fast = append(fast, ViralScriptShot{Start: float64(i) / 2, End: float64(i+1) / 2})
	}
	if got := viralScriptChunkRanges(fast); !reflect.DeepEqual(got, [][2]int{{0, 8}, {8, 16}, {16, 20}}) {
		t.Fatalf("fast shots exceeded the chunk count limit: %v", got)
	}
	planning, cancelPlanning := context.WithTimeout(context.Background(), videoReplicationAnalysisTimeout)
	defer cancelPlanning()
	structure, cancelStructure, err := viralScriptStructureContext(planning, 180*time.Second, 45)
	if err != nil {
		t.Fatal(err)
	}
	structureDeadline, ok := structure.Deadline()
	structureBudget := time.Until(structureDeadline)
	cancelStructure()
	if !ok || structureBudget < 399*time.Second || structureBudget > 400*time.Second {
		t.Fatalf("45-second outline retries share an unexpectedly short budget: %v", structureBudget)
	}
	parent, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	phase, cancelPhase, err := viralScriptPhaseContext(parent, 120*time.Second, 3)
	if err != nil {
		t.Fatal(err)
	}
	deadline, ok := phase.Deadline()
	remaining := time.Until(deadline)
	cancelPhase()
	if !ok || remaining <= 19*time.Second || remaining > 20*time.Second {
		t.Fatalf("did not reserve 240 seconds and split the remaining budget: %v", remaining)
	}
	short, cancelShort := context.WithTimeout(context.Background(), 239*time.Second)
	defer cancelShort()
	if _, _, err := viralScriptPhaseContext(short, time.Minute, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("insufficient final-review budget accepted: %v", err)
	}
	plan, inputs, _ := viralChunkFixture(60)
	inputs.TextOverlays = true
	outline := []viralScriptChunkShot{{Shot: 1, Event: plan.Shots[0].Visual, ViralScriptShot: plan.Shots[0]}}
	expanded := viralChunkExpanded(viralScriptChunkContext{Shots: outline})
	for _, overlay := range []string{"", "@图片1", `""`, "【@音频1】", " “ ” "} {
		expanded[0].Overlay = overlay
		if err := validateViralScriptChunk(expanded, outline, len(plan.Shots), inputs); err == nil {
			t.Fatalf("empty normalized first-shot overlay %q accepted until final whole-script validation", overlay)
		}
	}
	expanded[0].Overlay = "先看这个细节"
	if err := validateViralScriptChunk(expanded, outline, len(plan.Shots), inputs); err != nil {
		t.Fatal(err)
	}
}

func TestViralScriptChunks47sStudioFlowRecoversNestedSegmentsAndRejectsEmpty(t *testing.T) {
	cuts := []int{15, 30, 43, 47}
	baseHeader := map[string]any{
		"title":         "地铁降噪反转",
		"hook":          "嘈杂车厢一秒变静音",
		"overview":      []string{"@图片1耳机与@图片2林晓、@图片3陈澈在地铁车厢的反转故事"},
		"sceneLighting": []string{"早高峰地铁车厢冷白荧光"},
		"forbidden":     []string{"不编造未确认降噪分贝数值"},
		"director": map[string]any{
			"tone": "都市爽剧", "pacing": "快慢有度", "hookFirstFrame": "林晓紧握手机眉头紧锁",
			"hookBy3s": "戴上@图片1瞬间隔绝喧闹", "hookProductLink": "@图片1解决通话嘈杂阻碍",
			"hookPayoff": "顺利拿下客户方案", "propPolicy": "仅用已确认素材",
			"openingStyle": "冲突直接开场", "editStyle": "动作视线剪辑",
		},
		"textDesign": map[string]any{"font": "sans-bold", "primary": "#FFFFFF", "accent": "#222222", "layout": "避让主体", "reason": "清晰可读"},
	}
	makeSegments := func() []map[string]any {
		return []map[string]any{
			{"shots": []map[string]any{
				{"start": 0, "end": 5, "visual": "@图片2林晓在地铁接电话遇到噪音", "voiceover": "【@音频1】别挂，给我十秒。"},
				{"seconds": 5, "visual": "@图片3陈澈在一旁冷笑挑衅", "voiceover": "【@音频2】这就慌了？"},
				{"seconds": 5, "visual": "@图片2拿出@图片1耳机准备佩戴"},
			}},
			{"shots": []map[string]any{
				{"seconds": 7.5, "visual": "@图片2戴上@图片1并轻触降噪开关"},
				{"seconds": 7.5, "visual": "@图片2神情松弛继续与客户清晰沟通"},
			}},
			{"shots": []map[string]any{
				{"seconds": 6.5, "visual": "@图片3惊讶地看着@图片2和@图片1"},
				{"seconds": 6.5, "visual": "@图片2完成方案确认露出会心微笑"},
			}},
			{"shots": []map[string]any{
				{"seconds": 4, "visual": "@图片1近景特写与@图片2自信收尾"},
			}},
		}
	}

	for _, variant := range []string{"nested-narrative-object", "nested-narrative-array", "missing-then-top-level"} {
		t.Run(variant, func(t *testing.T) {
			svc, _, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			inputs := &ViralScriptInputs{Format: "", Mode: "studio", DirectorVersion: "2026-11-18.1", GenerateAudio: true, StudioStoryID: "story-47"}
			var structures atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				system, prompt, stream, _ := viralChunkRequest(t, r)
				if strings.Contains(system, "【阶段：全片结构规划】") {
					attempt := structures.Add(1)
					if !strings.Contains(system, "各段时长依次为 [15 15 13 4] 秒") || !strings.Contains(system, "结束秒数依次为 [15 30 43 47]") || !strings.Contains(system, "【遵循已确认剧情与产品出场时段】") || !strings.Contains(system, "严禁无视产品最佳出场时段而把商品（@图片1）提前塞进 0–3 秒首镜") || !strings.Contains(system, "本次无需输出 narrative") {
						t.Errorf("unexpected studio structure system prompt: %s", system)
					}
					payload := map[string]any{}
					for k, v := range baseHeader {
						payload[k] = v
					}
					switch variant {
					case "nested-narrative-object":
						payload["narrative"] = map[string]any{
							"productClarity": map[string]any{"identity": "镜头3交代@图片1耳机", "usage": "镜头4戴上开机", "proof": "镜头5通话清晰"},
							"segments":       makeSegments(),
						}
					case "nested-narrative-array":
						payload["narrative"] = []map[string]any{{"segments": makeSegments()}}
					case "missing-then-top-level":
						if attempt == 1 {
							// Omit segments completely; expect explicit segments error without narrative mismatch text.
						} else {
							if !strings.Contains(prompt, "顶层缺少 segments 数组") || strings.Contains(prompt, "不能只改镜号") {
								t.Errorf("unexpected retry prompt for free studio flow: %s", prompt)
							}
							payload["segments"] = makeSegments()
						}
					}
					viralChunkRespond(w, payload, stream)
					return
				}
				chunk := viralChunkContextFromPrompt(t, prompt)
				viralChunkRespond(w, map[string]any{"shots": viralChunkExpanded(chunk)}, stream)
			}))
			defer upstream.Close()
			got, err := svc.planViralScriptChunks(context.Background(), viralChunkProvider(upstream.URL), "project", "导演要求", "已确认剧情要求", inputs, 47, cuts, []string{"1", "2", "3"}, []string{"1", "2", "3"}, []string{"1", "2"}, nil)
			if err != nil {
				t.Fatalf("%s failed: %v", variant, err)
			}
			if !viralTimelineMatches(got.Shots, 47) || !viralTimelineMatchesSegmentCuts(got.Shots, cuts) {
				t.Fatalf("%s produced invalid 47s timeline: %+v", variant, got.Shots)
			}
			wantStructures := int32(1)
			if variant == "missing-then-top-level" {
				wantStructures = 2
			}
			if structures.Load() != wantStructures {
				t.Fatalf("%s structure attempts=%d, want %d", variant, structures.Load(), wantStructures)
			}
			if variant == "nested-narrative-object" && (got.ProductClarity == nil || !strings.Contains(got.ProductClarity.Identity, "@图片1")) {
				t.Fatalf("nested productClarity was not recovered: %+v", got.ProductClarity)
			}
		})
	}
}

func TestViralScriptChunks47sUnboundAudioMissingRefAndAltVisual(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	cuts := []int{15, 30, 43, 47}
	inputs := &ViralScriptInputs{Format: "", Mode: "studio", DirectorVersion: "2026-11-18.1", GenerateAudio: true, StudioStoryID: "story-47", studioChoicesPrompt: "模板 [ancient-drama] 古风名人短剧\n以古风名人穿越现代的小冲突开场"}
	var structures atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		system, prompt, stream, _ := viralChunkRequest(t, r)
		if strings.Contains(system, "【阶段：全片结构规划】") {
			attempt := structures.Add(1)
			if !strings.Contains(system, "【无参考音色】") || !strings.Contains(system, "@图片4") || !strings.Contains(system, "【已选创作模板与方向】") || !strings.Contains(system, "古风名人短剧") {
				t.Errorf("structure prompt omitted unbound-audio, required-ref, or studio-choice guidance: %s", system)
			}
			// Attempt 1 intentionally omits @图片4; verify retry feedback names @图片4 explicitly.
			seg4Visual := "@图片1近景特写与@图片2自信走出地铁车门"
			if attempt == 2 {
				if !strings.Contains(prompt, "@图片4") {
					t.Errorf("missing reference retry did not name @图片4: %s", prompt)
				}
				seg4Visual = "电话另一端@图片4王姐点头确认方案，切回@图片2戴着@图片1走出车门"
			}
			payload := map[string]any{
				"title":         "十秒切回自己的节奏",
				"hook":          "早高峰地铁急刹触发耳机反转",
				"overview":      []string{"@图片1耳机与@图片2林晓、@图片3陈澈、@图片4王姐在@图片5地铁的反转"},
				"sceneLighting": []string{"车厢冷白荧光灯"},
				"forbidden":     []string{"不编造未确认参数"},
				"productClarity": map[string]any{
					"identity": "镜头2交代@图片1耳机", "usage": "镜头3佩戴并按键", "proof": "镜头4通话清晰",
				},
				"director": map[string]any{
					"tone": "写实", "pacing": "紧凑", "hookFirstFrame": "林晓紧握扶手",
					"hookBy3s": "外放噪音盖过电话", "hookProductLink": "@图片1解决通勤嘈杂",
					"hookPayoff": "顺利确认方案", "propPolicy": "仅用已提供素材",
					"openingStyle": "冲突开场", "editStyle": "动作切镜",
				},
				"textDesign": map[string]any{"font": "sans-bold", "primary": "#FFFFFF", "accent": "#222222", "layout": "留白", "reason": "清晰"},
				"segments": []map[string]any{
					{"shots": []map[string]any{
						{"seconds": 7.5, "visual": "@图片5车厢里@图片2急促通话，@图片3在一旁外放视频", "voiceover": "【@音频4】你那边太吵，先挂了吧。"},
						{"seconds": 7.5, "visual": "@图片2迅速从包里拿出@图片1头戴式耳机", "voiceover": "【@音频2】别挂，给我十秒。"},
					}},
					{"shots": []map[string]any{
						{"seconds": 15, "visual": "@图片2戴上@图片1并按下侧面实体按键"},
					}},
					{"shots": []map[string]any{
						{"seconds": 13, "visual": "@图片3惊讶挑眉，@图片2在@图片5平静完成方案沟通"},
					}},
					{"shots": []map[string]any{
						// Alternative field name 'event' + stray blank shot should both normalize cleanly.
						{"seconds": 4, "event": seg4Visual},
						{"seconds": 0, "visual": ""},
					}},
				},
			}
			viralChunkRespond(w, payload, stream)
			return
		}
		if !strings.Contains(system, "严禁写入 @音频N") {
			t.Errorf("chunk prompt omitted unbound-audio rule: %s", system)
		}
		chunk := viralChunkContextFromPrompt(t, prompt)
		expanded := viralChunkExpanded(chunk)
		if chunk.FirstShot == 1 {
			// Verify stray @音频 tags emitted during expansion are also stripped when no voices are bound.
			expanded[0].Voiceover = "【@音频4】你那边太吵，先挂了吧。"
		}
		viralChunkRespond(w, map[string]any{"shots": expanded}, stream)
	}))
	defer upstream.Close()
	got, err := svc.planViralScriptChunks(context.Background(), viralChunkProvider(upstream.URL), "project", "导演要求", "已确认剧情要求", inputs, 47, cuts, []string{"2", "3", "4", "5"}, []string{"1", "2", "3", "4", "5"}, nil, nil)
	if err != nil {
		t.Fatalf("unexpected failure for 47s unbound-audio studio flow: %v", err)
	}
	if structures.Load() != 2 || !viralTimelineMatches(got.Shots, 47) || !viralTimelineMatchesSegmentCuts(got.Shots, cuts) {
		t.Fatalf("unexpected structure attempts=%d or timeline=%+v", structures.Load(), got.Shots)
	}
	for _, shot := range got.Shots {
		if strings.Contains(shot.Voiceover, "@音频") {
			t.Fatalf("unbound audio tag leaked into final script: %q", shot.Voiceover)
		}
	}
}
