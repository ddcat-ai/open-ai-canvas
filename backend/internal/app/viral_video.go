package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
	"yingce/backend/internal/viralvideo"
)

const VideoReplicationTypeViral = "viral"

type ViralVideoDraftInput struct {
	Revision         int                         `json:"revision"`
	Title            *string                     `json:"title,omitempty"`
	Brief            *viralvideo.Brief           `json:"brief,omitempty"`
	Confirmed        bool                        `json:"confirmed"`
	ManualBrief      bool                        `json:"manualBrief,omitempty"`
	Scripts          *[]viralvideo.Script        `json:"scripts,omitempty"`
	Options          *viralvideo.Options         `json:"options,omitempty"`
	Script           *viralvideo.Script          `json:"script,omitempty"`
	SelectedScriptID *string                     `json:"selectedScriptId,omitempty"`
	Parameters       *VideoReplicationParameters `json:"parameters,omitempty"`
}

type ViralVideoAnalyzeInput struct {
	Revision       int    `json:"revision"`
	Stage          string `json:"stage"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func (s *Service) requireViralVideo() error {
	for _, feature := range []string{FeatureEcommerce, FeatureEcommerceVideo, FeatureVideoWorkbench} {
		if err := s.RequireFeature(feature); err != nil {
			return err
		}
	}
	setting, err := s.videoReplicationSetting()
	if err != nil {
		return err
	}
	if setting.ViralDisabled {
		return &AppError{Status: 403, Code: 403, Message: "爆款策划暂未开放"}
	}
	return nil
}

func viralState(project *model.VideoReplicationProject) viralvideo.State {
	var analysis VideoReplicationAnalysis
	if json.Unmarshal([]byte(project.AnalysisJSON), &analysis) == nil && analysis.Viral != nil {
		return *analysis.Viral
	}
	return viralvideo.DefaultState()
}

func viralAnalysisJSON(state viralvideo.State) string {
	raw, _ := json.Marshal(VideoReplicationAnalysis{Viral: &state})
	return string(raw)
}

func (s *Service) invalidateViralVideoAssets(project *model.VideoReplicationProject) error {
	state := viralState(project)
	state.Stage, state.Confirmed = "materials", false
	state.AssetDigest, state.ReferenceContext, state.CapabilityDigest, state.SelectedScriptID, state.RequestKey = "", "", "", "", ""
	state.Scripts, state.Skills = []viralvideo.Script{}, []viralvideo.SkillVersion{}
	return s.repo.InvalidateViralVideoPlan(project.UserID, project.ID, viralAnalysisJSON(state))
}

func viralImageIDs(assets []model.VideoReplicationAsset) map[string]bool {
	ids := map[string]bool{}
	for _, asset := range assets {
		if strings.HasPrefix(asset.MimeType, "image/") {
			ids[asset.ID] = true
		}
	}
	return ids
}

func viralRequirement(assets []model.VideoReplicationAsset) error {
	products, images, videos, voices, voiceMs := 0, 0, 0, 0, int64(0)
	for _, asset := range assets {
		switch asset.Category {
		case model.VideoReplicationAssetProductImage:
			products++
			images++
		case model.VideoReplicationAssetProductDetailImage:
			images++
		case model.VideoReplicationAssetReferenceVideo:
			videos++
		case model.VideoReplicationAssetVoiceAudio:
			voices++
			voiceMs += asset.DurationMs
			if asset.DurationMs <= 0 {
				return BadAuthRequest("参考音色尚未取得真实时长，请重新上传")
			}
		default:
			return BadAuthRequest("爆款策划只接受商品图、分镜参考图、参考视频与音色")
		}
	}
	if products < 1 || products > 9 || images > 18 || videos > 1 || voices > 3 || voiceMs > 15000 {
		return BadAuthRequest("需要 1–9 张商品图，分镜参考图最多 9 张，参考视频最多 1 个，音色最多 3 段且合计不超过 15 秒")
	}
	return nil
}

// Serialize edits with submissions so a confirmed snapshot cannot change between
// budget admission and task creation. The repository also enforces revisions.
func (s *Service) lockViralEdit(project *model.VideoReplicationProject) (func(), error) {
	if project.VideoType != VideoReplicationTypeViral {
		return func() {}, nil
	}
	if err := s.requireViralVideo(); err != nil {
		return nil, err
	}
	_, release, err := s.lockVideoReplicationBudget(project.ID)
	if err != nil {
		return nil, err
	}
	fresh, err := s.repo.VideoReplicationProject(project.UserID, project.ID)
	if err != nil {
		release()
		return nil, err
	}
	if fresh.StoryboardRevision != project.StoryboardRevision || fresh.Status == model.VideoReplicationStatusAnalyzing || fresh.Status == model.VideoReplicationStatusGenerating || fresh.Status == model.VideoReplicationStatusComposing {
		release()
		return nil, creationConflict("项目正在处理或已在其他窗口更新，请刷新后再编辑")
	}
	runs, err := s.repo.VideoReplicationRuns(project.UserID, project.ID)
	if err != nil {
		release()
		return nil, err
	}
	for _, run := range runs {
		if videoReplicationRunActive(run.Status) {
			release()
			return nil, creationConflict("视频仍在生成，请等待完成或取消后再编辑")
		}
	}
	return release, nil
}

func (s *Service) UpdateViralVideoDraft(userID, id string, input ViralVideoDraftInput) (*VideoReplicationProjectView, error) {
	if err := s.requireViralVideo(); err != nil {
		return nil, err
	}
	project, err := s.repo.VideoReplicationProject(userID, id)
	if err != nil {
		return nil, videoReplicationNotFound(err)
	}
	if project.VideoType != VideoReplicationTypeViral {
		return nil, BadAuthRequest("此项目不是爆款策划")
	}
	release, err := s.lockViralEdit(project)
	if err != nil {
		return nil, err
	}
	defer release()
	assets, err := s.repo.VideoReplicationAssets(userID, id)
	if err != nil {
		return nil, err
	}
	state := viralState(project)
	if input.Scripts != nil && input.Script != nil {
		return nil, BadAuthRequest("请只提交完整候选列表或单条剧本")
	}
	storedSources := make(map[string]string, len(state.Scripts))
	for _, script := range state.Scripts {
		storedSources[script.ID] = script.Source
	}
	changed := false
	if input.Options != nil {
		if err := viralvideo.ValidateOptions(*input.Options); err != nil {
			return nil, BadAuthRequest(err.Error())
		}
		changed = !reflect.DeepEqual(state.Options, *input.Options)
		state.Options = *input.Options
	}
	if input.Brief != nil {
		if err := viralvideo.ValidateBrief(*input.Brief); err != nil {
			return nil, BadAuthRequest(err.Error())
		}
		briefChanged := !reflect.DeepEqual(state.Brief, *input.Brief)
		changed = changed || briefChanged
		state.Brief = *input.Brief
		if briefChanged {
			state.Confirmed = false
		}
	}
	if input.Confirmed {
		if err := viralRequirement(assets); err != nil {
			return nil, err
		}
		if err := viralvideo.ValidateBrief(state.Brief); err != nil {
			return nil, BadAuthRequest(err.Error())
		}
		digest := videoReplicationMediaDigest(assets)
		if state.AssetDigest != digest {
			if !input.ManualBrief || input.Brief == nil {
				return nil, BadAuthRequest("素材已变更，请重新识别商品或明确选择手工填写商品信息")
			}
			state.ReferenceContext = ""
		}
		state.AssetDigest = digest
		if input.ManualBrief {
			state.BriefSource = "manual"
		}
		state.Confirmed, state.Stage = true, "settings"
	}
	if input.Scripts != nil || input.Script != nil {
		if !state.Confirmed {
			return nil, BadAuthRequest("请先确认商品信息")
		}
		if state.AssetDigest != videoReplicationMediaDigest(assets) {
			return nil, BadAuthRequest("素材已变化，请重新确认商品信息")
		}
	}
	if changed {
		state.Scripts, state.SelectedScriptID, state.Skills = []viralvideo.Script{}, "", nil
	}
	if input.Scripts != nil {
		if len(*input.Scripts) > 3 {
			return nil, BadAuthRequest("每个策划最多三条剧本")
		}
		seen := map[string]bool{}
		scripts := make([]viralvideo.Script, len(*input.Scripts))
		for i, script := range *input.Scripts {
			if strings.TrimSpace(script.ID) == "" || len(script.ID) > 80 || seen[script.ID] {
				return nil, BadAuthRequest("剧本标识为空或重复")
			}
			seen[script.ID] = true
			if err := viralvideo.ValidateScript(script, state.Options.Seconds, viralImageIDs(assets)); err != nil {
				return nil, BadAuthRequest(err.Error())
			}
			if source, exists := storedSources[script.ID]; exists {
				script.Source = source
			} else {
				script.Source = "manual"
			}
			scripts[i] = script
		}
		state.Scripts = scripts
		if len(state.Scripts) > 0 {
			state.Stage = "scripts"
			if _, err := viralvideo.Selected(state); err != nil && input.SelectedScriptID == nil {
				state.SelectedScriptID = state.Scripts[0].ID
			}
		} else {
			state.Stage, state.SelectedScriptID = "settings", ""
		}
	}
	if input.Script != nil {
		script := *input.Script
		if err := viralvideo.ValidateScript(script, state.Options.Seconds, viralImageIDs(assets)); err != nil {
			return nil, BadAuthRequest(err.Error())
		}
		if script.ID == "" {
			if len(state.Scripts) >= 3 {
				return nil, BadAuthRequest("每个策划最多三条剧本")
			}
			script.ID = "script_" + strings.ReplaceAll(newID(), "-", "")
			script.Source = "manual"
			state.Scripts = append(state.Scripts, script)
			state.Stage = "scripts"
			if input.SelectedScriptID == nil || *input.SelectedScriptID == "" {
				input.SelectedScriptID = &script.ID
			}
		} else {
			found := false
			for i := range state.Scripts {
				if state.Scripts[i].ID == script.ID {
					script.Source = storedSources[script.ID]
					state.Scripts[i], found = script, true
					break
				}
			}
			if !found {
				return nil, BadAuthRequest("待编辑剧本不存在")
			}
		}
	}
	if input.SelectedScriptID != nil && (len(state.Scripts) > 0 || *input.SelectedScriptID != "") {
		state.SelectedScriptID = *input.SelectedScriptID
		if _, err := viralvideo.Selected(state); err != nil {
			return nil, BadAuthRequest(err.Error())
		}
	}
	if input.Title != nil || input.Parameters != nil {
		if err := applyVideoReplicationInput(project, VideoReplicationProjectInput{Title: input.Title, Parameters: input.Parameters}); err != nil {
			return nil, err
		}
	}
	state.RequestKey = ""
	values := map[string]any{"title": project.Title, "parameters_json": project.ParametersJSON, "analysis_json": viralAnalysisJSON(state), "storyboard_json": "", "plan_json": "", "plan_confirmed_at": nil, "status": model.VideoReplicationStatusDraft, "stage": "策划草稿已保存", "error": "", "progress": 0}
	updated, err := s.repo.UpdateViralVideoProject(userID, id, input.Revision, values)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, creationConflict("项目已更新或正在处理，请刷新后再保存")
	}
	project, err = s.repo.VideoReplicationProject(userID, id)
	if err != nil {
		return nil, err
	}
	return s.videoReplicationView(project)
}

func (s *Service) StartViralVideoAnalysis(userID, id string, input ViralVideoAnalyzeInput) (*VideoReplicationProjectView, error) {
	if err := s.requireViralVideo(); err != nil {
		return nil, err
	}
	if input.Stage != "recognize" && input.Stage != "script" {
		return nil, BadAuthRequest("策划阶段无效")
	}
	if !videoReplicationKeyPattern.MatchString(input.IdempotencyKey) {
		return nil, BadAuthRequest("提交标识无效")
	}
	project, err := s.repo.VideoReplicationProject(userID, id)
	if err != nil {
		return nil, videoReplicationNotFound(err)
	}
	if project.VideoType != VideoReplicationTypeViral {
		return nil, BadAuthRequest("此项目不是爆款策划")
	}
	state := viralState(project)
	if state.RequestKey == input.IdempotencyKey {
		return s.videoReplicationView(project)
	}
	release, err := s.lockViralEdit(project)
	if err != nil {
		return nil, err
	}
	defer release()
	assets, err := s.repo.VideoReplicationAssets(userID, id)
	if err != nil {
		return nil, err
	}
	if err := viralRequirement(assets); err != nil {
		return nil, err
	}
	if err := viralvideo.ValidateOptions(state.Options); err != nil {
		return nil, BadAuthRequest(err.Error())
	}
	if input.Stage == "script" {
		if !state.Confirmed || state.AssetDigest != videoReplicationMediaDigest(assets) {
			return nil, BadAuthRequest("素材已变化或商品尚未确认，请重新确认商品信息")
		}
		if err := viralvideo.ValidateBrief(state.Brief); err != nil {
			return nil, BadAuthRequest(err.Error())
		}
	}
	if _, err := s.viralTextConfig(userID, input.Stage == "recognize"); err != nil {
		return nil, err
	}
	state.RequestKey, state.Stage, state.RuleVersion = input.IdempotencyKey, input.Stage, viralvideo.RuleVersion
	state.Scripts, state.SelectedScriptID = []viralvideo.Script{}, ""
	if input.Stage == "recognize" {
		state.Confirmed = false
	}
	lease := time.Now().Add(videoReplicationAnalysisLease).UTC().Truncate(time.Microsecond)
	claimed, err := s.repo.ClaimViralVideoAnalysis(userID, id, input.Revision, lease, viralAnalysisJSON(state), map[bool]string{true: "正在识别商品", false: "正在创作候选剧本"}[input.Stage == "recognize"])
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, creationConflict("项目已更新或正在处理，请刷新后重试")
	}
	go s.runViralVideoAnalysis(userID, id, lease, input.Stage, state, assets)
	project, err = s.repo.VideoReplicationProject(userID, id)
	if err != nil {
		return nil, err
	}
	return s.videoReplicationView(project)
}

func (s *Service) viralTextConfig(userID string, vision bool) (ecommerceProviderConfig, error) {
	cfg := ecommerceProviderConfig{Mode: "live", TextTimeout: 360 * time.Second}
	setting, err := s.videoReplicationSetting()
	if err != nil {
		return cfg, err
	}
	selected := setting.Planning
	stage := "剧本策划"
	if vision {
		selected, stage = setting.Vision, "商品图片识别"
		cfg.TextTimeout = 240 * time.Second
	}
	var ref EcommerceAgentModelRef
	if !videoReplicationRefEmpty(selected) {
		ref = *selected
	} else {
		ecommerce, err := s.EcommerceAgentSetting()
		if err != nil {
			return cfg, err
		}
		ref = ecommerce.planningRef()
		if vision {
			ref = ecommerce.visionRef()
		}
	}
	resolved, err := s.ecommerceConfiguredTextFor(userID, cfg, ref, stage)
	if err != nil {
		return cfg, &AppError{Status: 503, Code: 503, Message: "爆款策划的" + stage + "模型不可用，请在后台配置电商视频模型；也可先手工填写商品信息与剧本：" + err.Error()}
	}
	return resolved, nil
}

func (s *Service) viralSkillContext(userID string, ids []string) (string, []viralvideo.SkillVersion, error) {
	versions := []viralvideo.SkillVersion{}
	for _, id := range ids {
		skill, err := s.SkillDetail(userID, id)
		if err != nil {
			return "", nil, err
		}
		versions = append(versions, viralvideo.SkillVersion{ID: id, Name: skill.SkillName, VersionID: skill.VersionID, ContentHash: skill.ContentHash})
	}
	text, err := s.EcommerceSkillPrompt(userID, ids)
	if err != nil {
		return "", nil, err
	}
	for _, version := range versions {
		skill, err := s.SkillDetail(userID, version.ID)
		if err != nil {
			return "", nil, err
		}
		if skill.VersionID != version.VersionID || skill.ContentHash != version.ContentHash || !skill.IsAdded || skill.Status != 1 {
			return "", nil, creationConflict("技能版本已变化，请重新策划")
		}
	}
	return text, versions, nil
}

func (s *Service) runViralVideoAnalysis(userID, id string, lease time.Time, stage string, state viralvideo.State, assets []model.VideoReplicationAsset) {
	ctx, cancel := context.WithTimeout(withVideoReplicationCostScope(context.Background(), userID, id), videoReplicationAnalysisTimeout)
	defer cancel()
	fail := func(err error) {
		slog.Warn("viral video analysis failed", "projectId", id, "stage", stage, "error", err)
		_, _ = s.repo.UpdateVideoReplicationAnalysis(userID, id, lease, map[string]any{"status": model.VideoReplicationStatusFailed, "stage": "策划未完成", "error": clipText(videoReplicationFriendlyError(err.Error()), 600), "analysis_lease_until": nil})
	}
	defer func() {
		if r := recover(); r != nil {
			fail(fmt.Errorf("策划异常：%v", r))
		}
	}()
	select {
	case videoReplicationAnalysisSlots <- struct{}{}:
		defer func() { <-videoReplicationAnalysisSlots }()
	case <-ctx.Done():
		fail(ctx.Err())
		return
	}
	if err := s.requireViralVideo(); err != nil {
		fail(err)
		return
	}
	cfg, err := s.viralTextConfig(userID, stage == "recognize")
	if err != nil {
		fail(err)
		return
	}
	if stage == "recognize" {
		if err := s.recognizeViralProduct(ctx, cfg, userID, id, assets, &state); err != nil {
			fail(err)
			return
		}
		state.Confirmed, state.Stage, state.AssetDigest = false, "confirm", videoReplicationMediaDigest(assets)
		state.BriefSource = "model"
	} else {
		text, versions, err := s.viralSkillContext(userID, state.Options.SkillIDs)
		if err != nil {
			fail(err)
			return
		}
		var result struct {
			Scripts []viralvideo.Script `json:"scripts"`
		}
		refs := viralReferences(assets)
		if err := s.requireViralVideo(); err != nil {
			fail(err)
			return
		}
		if err := s.videoReplicationChatJSON(ctx, cfg, "viral-script", id, viralvideo.ScriptSystem, viralvideo.PlanningPrompt(state, refs, text), nil, nil, &result); err != nil {
			fail(err)
			return
		}
		if len(result.Scripts) != state.Options.Count {
			fail(fmt.Errorf("模型返回 %d 条剧本，需要 %d 条，请重新策划", len(result.Scripts), state.Options.Count))
			return
		}
		for i := range result.Scripts {
			result.Scripts[i].ID = fmt.Sprintf("script_%s", strings.ReplaceAll(newID(), "-", "")[:12])
			result.Scripts[i].Source = "model"
			for j := range result.Scripts[i].Shots {
				result.Scripts[i].Shots[j].ID = fmt.Sprintf("shot_%d", j+1)
			}
			if err := viralvideo.ValidateScript(result.Scripts[i], state.Options.Seconds, viralImageIDs(assets)); err != nil {
				fail(err)
				return
			}
		}
		state.Scripts, state.Skills, state.Stage = result.Scripts, versions, "scripts"
		state.SelectedScriptID = result.Scripts[0].ID
	}
	updated, err := s.repo.UpdateVideoReplicationAnalysis(userID, id, lease, map[string]any{"status": model.VideoReplicationStatusAnalyzed, "stage": map[bool]string{true: "商品识别完成，请确认信息", false: "剧本已生成，可编辑与预览"}[stage == "recognize"], "progress": 100, "error": "", "analysis_json": viralAnalysisJSON(state), "storyboard_revision": gorm.Expr("storyboard_revision + 1"), "analysis_lease_until": nil})
	if err != nil || !updated {
		slog.Warn("viral result was not saved", "projectId", id, "error", err)
	}
}

func (s *Service) recognizeViralProduct(ctx context.Context, cfg ecommerceProviderConfig, userID, id string, assets []model.VideoReplicationAsset, state *viralvideo.State) error {
	images, videos, labels := []string{}, []string{}, []string{}
	for _, asset := range assets {
		if strings.HasPrefix(asset.MimeType, "image/") {
			data, _, _, err := s.ecommerceReference(userID, "/api/resources/"+asset.ResourceID+"/file")
			if err != nil {
				return err
			}
			images, labels = append(images, data), append(labels, asset.ID+" "+videoReplicationCategoryLabels[asset.Category])
		}
		if asset.Category == model.VideoReplicationAssetReferenceVideo {
			ffmpeg, err := renderFfmpegBinary()
			if err != nil {
				return err
			}
			err = s.withVideoReplicationResourceFile(userID, asset.ResourceID, videoReplicationMaxVideoBytes, func(_ *model.Resource, path string) error {
				probe, err := probeVideoReplicationFile(ctx, path)
				if err != nil {
					return err
				}
				uri, err := s.prepareVideoReplicationVisionInput(ctx, cfg, userID, id, asset.ID, ffmpeg, path, probe, 1)
				if err == nil {
					videos = append(videos, uri)
				}
				return err
			})
			if err != nil {
				return fmt.Errorf("可选参考视频无法分析：%w", err)
			}
		}
	}
	if cfg.TextProvider != nil && cfg.TextProvider.CapabilityConfig != nil && cfg.TextProvider.CapabilityConfig.Text != nil && len(images) > cfg.TextProvider.CapabilityConfig.Text.References.MaxImages {
		return BadAuthRequest("商品与参考图片数量超过后台识图模型能力，请减少图片或调整模型")
	}
	var result struct {
		ecommerceagent.Brief
		ReferenceContext string `json:"referenceContext"`
	}
	prompt := ecommerceagent.BuildVisionPrompt(ecommerceagent.Request{Query: state.Brief.Name + " " + state.Options.Instruction, Platform: state.Options.Platform, Language: state.Options.Language})
	prompt += "\n图片按顺序对应：" + strings.Join(labels, "；") + "。只用商品图片识别本商品，分镜参考图片和可选视频只提取创意上下文。额外返回 referenceContext 字符串，概括参考场景、动作、运镜与声音，不把参考商品的参数混入本商品。卖点只写可见设计；没有附带参考时写空字符串。"
	if err := s.requireViralVideo(); err != nil {
		return err
	}
	if err := s.videoReplicationChatJSON(ctx, cfg, "viral-recognize", id, ecommerceagent.SystemVision, prompt, images, videos, &result); err != nil {
		return err
	}
	state.Brief = viralvideo.Brief{Name: firstNonEmpty(state.Brief.Name, result.Category), Category: result.Category, Features: append(result.Structure, result.Colorway...), SellingPoints: result.SellingPoints, Audience: result.TargetUser, Scenarios: result.UsageScenes, UncertainFacts: result.VisualRisks}
	state.ReferenceContext = clipText(result.ReferenceContext, 4000)
	return viralvideo.ValidateBrief(state.Brief)
}

func viralReferences(assets []model.VideoReplicationAsset) []viralvideo.Reference {
	refs := []viralvideo.Reference{}
	for _, category := range []string{model.VideoReplicationAssetProductImage, model.VideoReplicationAssetProductDetailImage, model.VideoReplicationAssetVoiceAudio} {
		for _, asset := range assets {
			if asset.Category != category {
				continue
			}
			kind, role := "image", "商品"
			if category == model.VideoReplicationAssetProductDetailImage {
				role = "分镜参考"
			}
			if category == model.VideoReplicationAssetVoiceAudio {
				kind, role = "audio", "音色"
			}
			refs = append(refs, viralvideo.Reference{AssetID: asset.ID, ResourceID: asset.ResourceID, Kind: kind, Role: role, Name: asset.Name, Seconds: float64(asset.DurationMs) / 1000})
		}
	}
	return refs
}
