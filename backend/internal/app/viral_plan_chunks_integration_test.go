package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/viraldirector"
)

func TestViralSegmentTimelineCoversEveryPublishedDuration(t *testing.T) {
	// Distinct duration ranges of the seven models offered by the script workbench.
	for _, bounds := range [][2]int{{1, 15}, {2, 30}, {4, 15}, {4, 30}, {5, 30}, {15, 15}} {
		var allowed []int
		for seconds := bounds[0]; seconds <= bounds[1]; seconds++ {
			allowed = append(allowed, seconds)
		}
		for target := 4; target <= 120; target++ {
			segments := viralGenerationSegments(target, allowed)
			cuts := viralScriptSegmentCuts(segments, target)
			var shots []ViralScriptShot
			start := 0
			for i, cut := range cuts {
				if !slices.Contains(allowed, segments[i]) || cut-start > segments[i] || (i < len(cuts)-1 && cut-start != segments[i]) {
					t.Fatalf("%v, %ds: invalid segment plan %v with cuts %v", bounds, target, segments, cuts)
				}
				shots = append(shots, ViralScriptShot{Start: float64(start), End: float64(cut), Visual: "一个完整事件"})
				start = cut
			}
			if !viralTimelineMatches(shots, target) || !viralTimelineMatchesSegmentCuts(shots, cuts) {
				t.Fatalf("%v, %ds: no complete timeline for segments %v with cuts %v", bounds, target, segments, cuts)
			}
		}
	}
}

func TestViralPlanningSwitchesToChunksAndReviewsCompleteScript(t *testing.T) {
	for _, seconds := range []int{4, 7, 16, 44, 45, 49, 59, 60, 90, 119, 120} {
		t.Run(fmt.Sprint(seconds), func(t *testing.T) {
			svc, db, _, _ := creationTestService(t)
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			t.Setenv("BRAVE_SEARCH_API_KEY", "")
			plan, _, _ := viralChunkFixture((seconds + 4) / 5 * 5)
			plan.Shots[len(plan.Shots)-1].End = float64(seconds)
			generateAudio := seconds == 45 || seconds == 60
			const ambiguousVisual = "主观画面里只能看见@图片1的杯身和标签"
			const overloadedVisual = "@图片2泡茶、取杯、倒水、递给同伴、两人相视互动，最后展示@图片1"
			const repairedSubjectiveVisual = "@图片2的右手从画面右侧伸入，握住桌上的@图片1，杯身停在画面中央"
			const repairedOverloadedVisual = "@图片2把商品从桌边递到同伴伸开的掌心"
			const restoredOverloadedVisual = repairedOverloadedVisual + "（素材引用：@图片1）"
			if seconds == 60 {
				var shots []ViralScriptShot
				for _, shot := range plan.Shots {
					first, second := shot, shot
					first.End = (shot.Start + shot.End) / 2
					second.Start = first.End
					shots = append(shots, first, second)
				}
				plan.Shots = shots
				for i, role := range viraldirector.Structure(viraldirector.DramaCommerceFormat) {
					plan.Narrative[i].Role = role
					plan.Narrative[i].Shot = []int{1, 12, 24}[i]
				}
				plan.Shots[2].Visual = ambiguousVisual
				plan.Shots[20].Visual = overloadedVisual
			}
			const voiceover = "我试试看。"
			const repairedVoiceover = "我刚刚试了好几次，终于发现原来是这么用的。"
			if generateAudio {
				plan.Shots[0].Voiceover = voiceover
			}
			badTimeline := plan
			badTimeline.Shots = append([]ViralScriptShot(nil), plan.Shots...)
			if seconds == 4 {
				badTimeline.Shots[0].End = 5
			} else if seconds == 45 {
				badTimeline.Shots[2].End, badTimeline.Shots[3].Start = 16, 16
			}
			structures, chunks, complete, reviews, repairs := 0, 0, 0, 0, 0
			const repairedVisual = "@图片2人物在@图片3内用@图片1按已确认的步骤展示使用结果"
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				system, prompt, stream, _ := viralChunkRequest(t, r)
				switch {
				case strings.Contains(system, "独立脚本质检员"):
					reviews++
					if !strings.Contains(system, studioContinuityReview) {
						t.Error("missing continuity review")
					}
					var reviewed struct {
						Shots []ViralScriptShot `json:"shots"`
					}
					if err := json.NewDecoder(strings.NewReader(prompt)).Decode(&reviewed); err != nil || len(reviewed.Shots) == 0 || reviewed.Shots[len(reviewed.Shots)-1].End < float64(seconds) || !strings.Contains(prompt, `"shot":1`) {
						t.Error("review did not receive the end of the complete script")
					}
					issues := []viralScriptReviewIssue{}
					if seconds == 60 && !strings.Contains(prompt, "用户确认的模特穿米色外套") {
						t.Error("review lost the edited material description used to write the shots")
					}
					if seconds == 60 && reviews == 1 {
						if !strings.Contains(prompt, "最后展示商品；人物完成动作后抬眼确认结果（素材引用：@图片1）") {
							t.Error("shot 21 lost its locked product reference during expansion")
						}
						issues = append(issues,
							viralScriptReviewIssue{Shot: 3, Quote: "只能看见@图片1的杯身", Detail: "主观画面没有明确手如何入画接触商品"},
							viralScriptReviewIssue{Shot: 21, Quote: "泡茶、取杯、倒水", Detail: "2.5秒内包含过多连续动作，请留下一个可拍事件"},
						)
					}
					if seconds == 60 && reviews == 2 && (!strings.Contains(prompt, repairedSubjectiveVisual) || !strings.Contains(prompt, restoredOverloadedVisual)) {
						t.Error("final review did not receive both repaired shots")
					}
					if seconds == 45 {
						switch reviews {
						case 1:
							issues = append(issues, viralScriptReviewIssue{Shot: 36, Quote: plan.Shots[1].Visual, Detail: "幻觉镜号"})
						case 2:
							if !strings.Contains(prompt, "重新审查") {
								t.Error("the invalid shot number was not rejected")
							}
							issues = append(issues, viralScriptReviewIssue{Shot: 2, Field: "visual", Detail: "用确切的使用动作体现已有结果"})
						case 3:
							if !strings.Contains(prompt, repairedVisual) {
								t.Error("final review did not receive the localized repair")
							}
							fallthrough
						case 4:
							issues = append(issues, viralScriptReviewIssue{Shot: 7, Quote: reviewed.Shots[6].Visual, Detail: "第6镜松手后未交代站位，第8镜才拿到湿巾，物理交互断裂"}, viralScriptReviewIssue{Shot: 9, Quote: reviewed.Shots[8].Visual, Detail: "缺少摆动原因"})
						case 5:
							if !strings.Contains(prompt, "松手后自然停止") || strings.Contains(prompt, "擅自增加对白") {
								t.Error("incorrect linked repair")
							}
							issues = append(issues, viralScriptReviewIssue{Shot: 2, Quote: repairedVoiceover, Detail: "台词时长严重溢出，建议缩短"})
						}
					}
					viralChunkRespond(w, map[string]any{"pass": len(issues) == 0, "issues": issues}, stream)
				case strings.Contains(system, "分镜修订编导"):
					repairs++
					if !strings.Contains(prompt, `"actionHistory":[`) || !strings.Contains(system, studioShotContinuity) {
						t.Error("missing cross-shot repair context")
					}
					if seconds == 60 {
						if !strings.Contains(system, "【单镜头可拍性】") || !strings.Contains(prompt, "2.5秒内包含过多连续动作") {
							t.Error("localized repair omitted the review feedback or execution constraints")
						}
						evidence := "商品已确认的外观"
						if repairs == 1 {
							evidence = "不存在的素材@图片99"
						} else if !strings.Contains(prompt, "脚本引用不存在的素材@图片99") {
							t.Error("the second localized repair lost the rejected patch's concrete validation error")
						}
						viralChunkRespond(w, map[string]any{"shots": []viralScriptChunkShot{
							{Shot: 3, ViralScriptShot: ViralScriptShot{Visual: repairedSubjectiveVisual, Camera: "操作者主观视角，固定桌面高度", Performance: "右手伸入并拿起杯子", Transition: "手持杯子停在胸前，接下一镜"}},
							{Shot: 21, ViralScriptShot: ViralScriptShot{Visual: repairedOverloadedVisual, Camera: "中景固定机位", Performance: "右侧人物递杯，左侧人物伸手接住", Evidence: evidence, Transition: "沿递杯动作接下一镜"}},
						}}, stream)
						return
					}
					if seconds == 45 && repairs >= 2 {
						var req struct {
							Requests []struct {
								Shot    int
								Current ViralScriptShot
							}
						}
						if json.Unmarshal([]byte(prompt), &req) != nil || len(req.Requests) != 4 {
							t.Error("expected 6-9 as a single repair")
							return
						}
						var patch []viralScriptChunkShot
						for i, r := range req.Requests {
							if r.Shot != 6+i {
								t.Error("wrong repair scope")
							}
							r.Current.Visual += "，" + []string{"松手", "走到同侧", "拿起湿巾", "松手后自然停止"}[i]
							if i == 0 {
								r.Current.Voiceover = "擅自增加对白"
							}
							patch = append(patch, viralScriptChunkShot{Shot: r.Shot, ViralScriptShot: r.Current})
						}
						viralChunkRespond(w, map[string]any{"shots": patch}, stream)
						return
					}
					shot := viralScriptChunkShot{Shot: 2, ViralScriptShot: ViralScriptShot{Visual: repairedVisual, Camera: "中景", Performance: "角色展示明确结果", Evidence: "@图片2", Transition: "同动作衔接下一镜", Voiceover: repairedVoiceover, Delivery: "自然说话"}}
					viralChunkRespond(w, map[string]any{"shots": []viralScriptChunkShot{shot}}, stream)
				case strings.Contains(system, "阶段：全片结构规划"):
					structures++
					if !strings.Contains(system, studioCausality) {
						t.Error("structure missing audience test")
					}
					if seconds == 60 && !strings.Contains(system, "【单镜头可拍性】") {
						t.Error("long-script structure planner omitted shot execution constraints")
					}
					if seconds == 45 && structures == 1 {
						viralChunkRespond(w, `{"segments":[`, stream)
						return
					}
					if seconds == 45 {
						if !strings.Contains(prompt, "模型返回不是合法 JSON") || strings.Contains(prompt, "输出 JSON：") || !strings.Contains(system, "结束秒数依次为 [15 30 45]") {
							t.Error("structure retry did not use the compact, segment-based format")
						}
						var segments []map[string]any
						for start := 0; start < len(plan.Shots); start += 3 {
							var shots []map[string]any
							for i, shot := range plan.Shots[start : start+3] {
								shots = append(shots, map[string]any{"seconds": i + 1, "visual": shot.Visual, "voiceover": shot.Voiceover})
							}
							segments = append(segments, map[string]any{"shots": shots})
						}
						outline := plan
						outline.Shots = nil
						viralChunkRespond(w, struct {
							ViralScript
							Segments []map[string]any `json:"segments"`
						}{outline, segments}, stream)
						return
					}
					viralChunkRespond(w, plan, stream)
				case strings.Contains(system, "阶段：分批镜头展开"):
					chunks++
					if seconds == 45 && structures != 2 {
						t.Error("shot expansion started before the invalid structure was corrected")
					}
					chunk := viralChunkContextFromPrompt(t, prompt)
					expanded := viralChunkExpanded(chunk)
					if seconds == 60 && chunk.FirstShot <= 21 && chunk.LastShot >= 21 {
						shot := &expanded[21-chunk.FirstShot]
						shot.Visual = strings.Replace(shot.Visual, "最后展示@图片1", "最后展示商品", 1)
					}
					if seconds == 45 {
						for i := range expanded {
							expanded[i].Start, expanded[i].End, expanded[i].Event = 0, 0, ""
						}
						if chunk.FirstShot == 1 {
							expanded[0].Voiceover, expanded[0].Delivery = "", ""
						}
					}
					viralChunkRespond(w, map[string]any{"shots": expanded}, stream)
				default:
					complete++
					if seconds == 4 || seconds == 45 {
						viralChunkRespond(w, badTimeline, stream)
						return
					}
					result := plan
					result.Shots = append([]ViralScriptShot(nil), plan.Shots...)
					for i := range result.Shots {
						result.Shots[i].Camera = "中景固定机位"
						result.Shots[i].Evidence = "@图片1真实外观"
						result.Shots[i].Performance = "人物根据阻碍实施行动"
						result.Shots[i].Transition = "沿视线衔接下一镜"
					}
					viralChunkRespond(w, result, stream)
				}
			}))
			defer upstream.Close()
			channel := model.ModelChannel{ID: "chunk-pipeline", Scope: model.ChannelScopeSystem, Enabled: true, BaseURL: upstream.URL, APIKey: "test"}
			profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "chunk-pipeline")
			profile.Text.References.MaxImages = 3
			planner := model.ChannelModel{ID: "chunk-pipeline-model", ChannelID: channel.ID, ModelKey: "chunk-pipeline", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}
			setting := model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"planning":{"channelModelId":"chunk-pipeline-model","channelId":"chunk-pipeline","modelKey":"chunk-pipeline"}}`}
			for _, row := range []any{&channel, &planner, &setting} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			project := &model.VideoReplicationProject{ID: newID(), UserID: "user", Status: model.VideoReplicationStatusAnalyzing}
			if err := svc.repo.CreateVideoReplicationProject(project); err != nil {
				t.Fatal(err)
			}
			analysis := &VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: ViralInsight{Name: "水杯", Category: "日用"}}}
			for i := 1; i <= 3; i++ {
				analysis.Viral.Materials = append(analysis.Viral.Materials, ViralMaterialAnalysis{Name: fmt.Sprintf("图片%d", i), ResourceID: fmt.Sprint(i), Description: "用户确认的可见素材"})
			}
			options := &ViralPlanOptions{Mode: "studio", Format: "pain-solve", Scene: "电商带货"}
			if seconds == 60 {
				options.Format, options.DramaStyle = viraldirector.DramaCommerceFormat, "reference"
				options.Descriptions = map[string]string{"2": "【人物】用户确认的模特穿米色外套"}
			}
			batch, err := svc.planViralScripts(context.Background(), "user", project, VideoReplicationParameters{Viral: options, TargetSeconds: seconds, ShotSeconds: []int{15}, GenerateAudio: generateAudio}, nil, analysis, func(string, int) {})
			if err != nil {
				t.Fatal(err)
			}
			if len(batch.Scripts) != 1 {
				t.Fatalf("expected one complete script, got %d", len(batch.Scripts))
			}
			actual, segments := batch.scriptTimeline(batch.Scripts[0])
			cuts := viralScriptSegmentCuts(segments, actual)
			wantReviews := 1
			if seconds == 45 {
				wantReviews = 5
			} else if seconds == 60 {
				wantReviews = 2
			}
			if !viralTimelineMatches(batch.Scripts[0].Shots, actual) || !viralTimelineMatchesSegmentCuts(batch.Scripts[0].Shots, cuts) || reviews != wantReviews {
				t.Fatalf("complete script not validated: scripts=%d reviews=%d", len(batch.Scripts), reviews)
			}
			if generateAudio && (!batch.Inputs.GenerateAudio || batch.Scripts[0].Shots[0].Voiceover != voiceover || batch.Scripts[0].Shots[0].Delivery == "") {
				t.Fatal("planning lost the audio setting, locked dialogue, or default delivery")
			}
			if seconds == 45 && (repairs != 3 || batch.Scripts[0].Shots[1].Visual != repairedVisual || batch.Scripts[0].Shots[0].Visual == repairedVisual) {
				t.Fatal("content review did not repair only its targeted shot")
			}
			if seconds == 45 {
				script := batch.Scripts[0]
				shot := script.Shots[1]
				if actual != seconds || len(cuts) != 3 || cuts[0] != 15 || cuts[1] != 30 || cuts[2] != seconds || shot.Voiceover != repairedVoiceover || !viralDialogueFits(shot.Voiceover, shot.End-shot.Start) {
					t.Fatalf("expected intact dialogue within 45 seconds and fixed cuts, got %ds %v: %+v", actual, cuts, shot)
				}
				input := viralDirectInput(VideoReplicationParameters{Viral: options, GenerateAudio: true}, *batch)
				if err := validateViralExecutionDialogue(script, input.Segments); err != nil {
					t.Fatalf("revised script could not be submitted for video generation: %v", err)
				}
			}
			if seconds == 60 && (repairs != 2 || batch.Scripts[0].Shots[2].Visual != repairedSubjectiveVisual ||
				batch.Scripts[0].Shots[20].Visual != restoredOverloadedVisual || batch.Scripts[0].Shots[20].Start != 50 || batch.Scripts[0].Shots[20].End != 52.5 ||
				batch.Scripts[0].Shots[19].Visual != plan.Shots[19].Visual+"；人物完成动作后抬眼确认结果") {
				t.Fatal("content review did not recover the two shots after an invalid patch")
			}
			if seconds == 60 {
				input := viralDirectInput(VideoReplicationParameters{Viral: options}, *batch)
				if !strings.Contains(input.Segments[3].Prompt, "5–7.5 秒："+restoredOverloadedVisual) {
					t.Fatal("the downstream video prompt lost the restored image reference")
				}
			}
			if seconds == 4 && (structures != 1 || chunks != 1 || complete != 1) {
				t.Fatalf("4-second timeline was not recovered: structure=%d chunks=%d complete=%d", structures, chunks, complete)
			}
			if seconds > 4 && seconds < 45 && (structures != 0 || chunks != 0 || complete != 1) {
				t.Fatalf("short path changed: structure=%d chunks=%d complete=%d", structures, chunks, complete)
			}
			wantStructures := 1
			if seconds == 45 {
				wantStructures = 2
			}
			if seconds >= 45 && (structures != wantStructures || chunks < 2 || complete != 0) {
				t.Fatalf("long path did not use validated batches: structure=%d chunks=%d complete=%d", structures, chunks, complete)
			}
		})
	}
}
