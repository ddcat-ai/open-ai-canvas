package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/viralvideo"
)

func assertViralDraftRejectedUnchanged(t *testing.T, svc *Service, project *model.VideoReplicationProject, userID string, input ViralVideoDraftInput, message string) {
	t.Helper()
	before, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateViralVideoDraft(userID, project.ID, input); err == nil || message != "" && !strings.Contains(err.Error(), message) {
		t.Fatalf("expected rejection %q, got %v", message, err)
	}
	after, err := svc.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("rejected save changed project or revision: before=%+v after=%+v error=%v", before, after, err)
	}
}

func TestViralAuditCreateManualScriptWithServerID(t *testing.T) {
	svc, project, _ := viralTestProject(t)
	script := viralState(project).Scripts[0]
	script.ID, script.Source, script.Title = "", "model", "用户填写剧本"
	input := ViralVideoDraftInput{Revision: project.StoryboardRevision, Script: &script}
	view, err := svc.UpdateViralVideoDraft(project.UserID, project.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	created := view.Analysis.Viral.Scripts[1]
	if len(view.Analysis.Viral.Scripts) != 2 || !strings.HasPrefix(created.ID, "script_") || created.Source != "manual" || view.Analysis.Viral.SelectedScriptID != created.ID || view.Analysis.Viral.Stage != "scripts" || view.StoryboardRevision != input.Revision+1 {
		t.Fatalf("invalid manual creation: %+v", view)
	}
	if script.ID != "" || script.Source != "model" {
		t.Fatal("save mutated caller input")
	}
	assertViralDraftRejectedUnchanged(t, svc, project, project.UserID, input, "项目已更新")

	input.Revision = view.StoryboardRevision
	view, err = svc.UpdateViralVideoDraft(project.UserID, project.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	second := view.Analysis.Viral.Scripts[2]
	if len(view.Analysis.Viral.Scripts) != 3 || second.ID == created.ID || second.Source != "manual" {
		t.Fatalf("server did not create a distinct manual script: %+v", view.Analysis.Viral.Scripts)
	}
	input.Revision = view.StoryboardRevision
	assertViralDraftRejectedUnchanged(t, svc, project, project.UserID, input, "最多三条")

	created.Title, created.Source = "用户修改剧本", "model"
	view, err = svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: view.StoryboardRevision, Script: &created})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Analysis.Viral.Scripts) != 3 || view.Analysis.Viral.Scripts[1].ID != created.ID || view.Analysis.Viral.Scripts[1].Title != created.Title || view.Analysis.Viral.Scripts[1].Source != "manual" {
		t.Fatalf("editing created another candidate or changed its origin: %+v", view.Analysis.Viral.Scripts)
	}
	created.ID = "another-project-script"
	assertViralDraftRejectedUnchanged(t, svc, project, project.UserID, ViralVideoDraftInput{Revision: view.StoryboardRevision, Script: &created}, "待编辑剧本不存在")
	assertViralDraftRejectedUnchanged(t, svc, project, "another-user", ViralVideoDraftInput{Revision: view.StoryboardRevision, Script: &script}, "")
}

func TestViralAuditManualScriptValidationIsAtomic(t *testing.T) {
	cases := []struct {
		name   string
		change func(*viralvideo.Script)
		want   string
	}{
		{"missing hook", func(s *viralvideo.Script) { s.Hook = "" }, "开场钩子"},
		{"wrong duration", func(s *viralvideo.Script) { s.Shots[0].Seconds = 14 }, "不一致"},
		{"foreign image", func(s *viralvideo.Script) { s.Shots[0].ReferenceIDs = []string{"foreign-image"} }, "不存在的图片"},
		{"duplicate shots", func(s *viralvideo.Script) { s.Shots = append(s.Shots, s.Shots[0]) }, "标识为空或重复"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			svc, project, _ := viralTestProject(t)
			script := viralState(project).Scripts[0]
			script.ID = ""
			item.change(&script)
			assertViralDraftRejectedUnchanged(t, svc, project, project.UserID, ViralVideoDraftInput{Revision: project.StoryboardRevision, Script: &script}, item.want)
		})
	}
}

func TestViralAuditScriptSavesRequireCurrentConfirmedFacts(t *testing.T) {
	for _, mode := range []string{"array", "create", "edit"} {
		for _, condition := range []string{"unconfirmed", "changed brief", "stale materials", "analyzing", "generating", "composing"} {
			t.Run(mode+"/"+condition, func(t *testing.T) {
				svc, project, _ := viralTestProject(t)
				state := viralState(project)
				input := ViralVideoDraftInput{Revision: project.StoryboardRevision}
				script := state.Scripts[0]
				if mode == "array" {
					input.Scripts = &state.Scripts
				} else {
					input.Script = &script
					if mode == "create" {
						script.ID = ""
					}
				}
				want := "请先确认商品信息"
				switch condition {
				case "unconfirmed":
					state.Confirmed = false
					if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"analysis_json": viralAnalysisJSON(state)}); err != nil {
						t.Fatal(err)
					}
				case "changed brief":
					brief := state.Brief
					brief.Name = "另一件商品"
					input.Brief = &brief
				case "stale materials":
					state.AssetDigest = "stale"
					if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"analysis_json": viralAnalysisJSON(state)}); err != nil {
						t.Fatal(err)
					}
					want = "素材已变化"
				default:
					if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"status": condition}); err != nil {
						t.Fatal(err)
					}
					want = "项目正在处理"
				}
				assertViralDraftRejectedUnchanged(t, svc, project, project.UserID, input, want)
			})
		}
	}
}

func TestViralAuditScriptArrayPreservesTrustedOrigins(t *testing.T) {
	svc, project, _ := viralTestProject(t)
	state := viralState(project)
	state.Scripts[0].Source = "model"
	manual := state.Scripts[0]
	manual.ID, manual.Source = "existing-manual", "manual"
	state.Scripts = append(state.Scripts, manual)
	if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"analysis_json": viralAnalysisJSON(state)}); err != nil {
		t.Fatal(err)
	}
	scripts := append([]viralvideo.Script{}, state.Scripts...)
	scripts[0].Source, scripts[1].Source = "manual", "model"
	newScript := scripts[0]
	newScript.ID, newScript.Source = "new-manual", "model"
	scripts = append(scripts, newScript)
	selected := newScript.ID
	options := state.Options
	options.Scene = "新的室内场景"
	view, err := svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: project.StoryboardRevision, Brief: &state.Brief, Options: &options, Scripts: &scripts, SelectedScriptID: &selected})
	if err != nil {
		t.Fatal(err)
	}
	stored := view.Analysis.Viral
	if !stored.Confirmed || len(stored.Scripts) != 3 || stored.Scripts[0].Source != "model" || stored.Scripts[1].Source != "manual" || stored.Scripts[2].Source != "manual" || stored.SelectedScriptID != selected {
		t.Fatalf("client source spoofing or options invalidated trusted origins: %+v", stored)
	}
	if scripts[0].Source != "manual" || scripts[1].Source != "model" || scripts[2].Source != "model" {
		t.Fatal("array save mutated caller input")
	}
	modelScript := stored.Scripts[0]
	modelScript.Source, modelScript.Title = "manual", "已编辑的模型候选"
	view, err = svc.UpdateViralVideoDraft(project.UserID, project.ID, ViralVideoDraftInput{Revision: view.StoryboardRevision, Script: &modelScript})
	if err != nil || view.Analysis.Viral.Scripts[0].Source != "model" {
		t.Fatalf("single edit lost model origin: %+v %v", view, err)
	}
	assertViralDraftRejectedUnchanged(t, svc, project, project.UserID, ViralVideoDraftInput{Revision: view.StoryboardRevision, Script: &modelScript, Scripts: &scripts}, "只提交")
}

func TestViralAuditManualConfirmationBindsCurrentMaterials(t *testing.T) {
	for _, oldDigest := range []string{"", "stale"} {
		t.Run("digest="+oldDigest, func(t *testing.T) {
			svc, project, _ := viralTestProject(t)
			state := viralState(project)
			state.AssetDigest, state.ReferenceContext, state.Confirmed = oldDigest, "旧参考视频信息", false
			if err := svc.repo.UpdateVideoReplicationProject(project.UserID, project.ID, map[string]any{"analysis_json": viralAnalysisJSON(state)}); err != nil {
				t.Fatal(err)
			}
			input := ViralVideoDraftInput{Revision: project.StoryboardRevision, Brief: &state.Brief, Confirmed: true}
			assertViralDraftRejectedUnchanged(t, svc, project, project.UserID, input, "手工填写")
			input.ManualBrief, input.Brief = true, nil
			assertViralDraftRejectedUnchanged(t, svc, project, project.UserID, input, "手工填写")
			input.Brief = &state.Brief
			view, err := svc.UpdateViralVideoDraft(project.UserID, project.ID, input)
			if err != nil {
				t.Fatal(err)
			}
			assets, err := svc.repo.VideoReplicationAssets(project.UserID, project.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !view.Analysis.Viral.Confirmed || view.Analysis.Viral.ReferenceContext != "" || view.Analysis.Viral.AssetDigest != videoReplicationMediaDigest(assets) || view.Analysis.Viral.BriefSource != "manual" {
				t.Fatalf("manual confirmation retained old context: %+v", view.Analysis.Viral)
			}
		})
	}
}

func TestViralAuditMissingModelNamesTheImageStage(t *testing.T) {
	svc, _, project := viralAuditFixture(t)
	if _, err := svc.viralTextConfig(project.UserID, true); err == nil || !strings.Contains(err.Error(), "商品图片识别") || !strings.Contains(err.Error(), "手工填写") || strings.Contains(err.Error(), "视频理解") {
		t.Fatalf("incorrect image-only configuration error: %v", err)
	}
}

func TestViralAuditImageOnlyModelDoesNotRequireVideo(t *testing.T) {
	svc, db, project := viralAuditFixture(t)
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "image-only-fixture")
	profile.Text.References.MaxImages, profile.Text.References.MaxVideos = 1, 0
	selected := model.ChannelModel{ID: "image-only-text", ChannelID: "channel", ModelKey: "image-only-fixture", Capability: "text", Protocol: model.ChannelInterfaceChatCompletion, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}
	if err := db.Create(&selected).Error; err != nil {
		t.Fatal(err)
	}
	setting := VideoReplicationSetting{Vision: &EcommerceAgentModelRef{ChannelModelID: selected.ID, ChannelID: selected.ChannelID, ModelKey: selected.ModelKey}}
	encoded, err := json.Marshal(setting)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: string(encoded)}); err != nil {
		t.Fatal(err)
	}
	cfg, err := svc.viralTextConfig(project.UserID, true)
	if err != nil {
		t.Fatalf("image-only model was rejected: %v", err)
	}
	if cfg.TextProvider == nil || cfg.TextProvider.CapabilityConfig == nil || cfg.TextProvider.CapabilityConfig.Text == nil || cfg.TextProvider.CapabilityConfig.Text.References.MaxImages != 1 || cfg.TextProvider.CapabilityConfig.Text.References.MaxVideos != 0 {
		t.Fatal("resolved capability was not the image-only model")
	}
}
