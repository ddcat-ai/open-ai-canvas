package app

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

var dramaCapabilities = []string{"text", "image", "video"}

// dramaModelIntent 是短剧流水线对各能力的最低要求：参考图走文生图；视频只要求能生成视频，
// 生成方式（尾帧续接需要图生视频，并行出片只需参考图生视频或文生视频）由 dramaVideoProfile 按能力合同判断。
func dramaModelIntent(capability string) *ModelRequestIntent {
	switch capability {
	case "image":
		return &ModelRequestIntent{Capability: "image", Operation: "text_to_image"}
	case "video":
		return &ModelRequestIntent{Capability: "video"}
	}
	return &ModelRequestIntent{Capability: "text"}
}

// capabilityMatchNeedsImage 判断能力不匹配里是否有图片输入数量不足（模型声明了最少参考图数）。
func capabilityMatchNeedsImage(match CapabilityMatch) bool {
	for _, issue := range match.Issues {
		if issue.Kind == "input" && issue.Name == "image" {
			return true
		}
	}
	return false
}

// 目录尚未组装剧情段素材；同时接受纯文本和单张参考图入口，实际素材数量在提交时校验。
func (s *Service) resolveDramaLogicalModel(access *userGroupAccess, id, capability string) (*RoutedModel, error) {
	intent := *dramaModelIntent(capability)
	routed, err := s.ResolveLogicalModel(access, id, intent)
	if err != nil && capability == "video" {
		intent.Inputs = map[string]int{"image": 1}
		return s.ResolveLogicalModel(access, id, intent)
	}
	return routed, err
}

// dramaSegmentOperation 是剧情段视频在该衔接方式下的主要生成方式，用于报价与能力校验。
func dramaSegmentOperation(settings DramaSettings, profile dramaVideoProfile) (string, map[string]int) {
	if !settings.parallelVideo() {
		return profile.tailFrameOperation(false), map[string]int{"image": 1}
	}
	if profile.supports("reference_to_video") {
		return "reference_to_video", map[string]int{"image": 1}
	}
	return "text_to_video", nil
}

// validateDramaVideoSettings 在保存设置时确认视频模型能按作品画幅出片，并支持所选的段落衔接方式。
func (s *Service) validateDramaVideoSettings(settings DramaSettings) error {
	switch settings.SoundMode {
	case "", production.SoundOnSet, production.SoundSilent, production.SoundAsWritten:
	default:
		return BadAuthRequest("请选择同期声、按导演稿配乐或静音")
	}
	if len([]rune(settings.WorldNotes)) > 1500 {
		return BadAuthRequest("世界锚卡不能超过 1500 字")
	}
	if settings.Models.Video.Empty() {
		return nil
	}
	profile, err := s.dramaVideoProfile(settings.Models.Video)
	if err != nil {
		return BadAuthRequest("视频模型不可用于短剧：" + err.Error())
	}
	if issue := profile.screen(settings.AspectRatio, profile.effectiveResolution(settings.VideoResolution)).Issue; issue != "" {
		return BadAuthRequest(issue)
	}
	if issue := profile.continuityIssue(settings); issue != "" {
		return BadAuthRequest(issue)
	}
	return nil
}

// dramaModelOptions 列出某能力下的平台模型：可由服务端无人值守执行的进入 options，
// 其余带原因进入 unavailable。候选与创作端目录同源（不带意图过滤），避免“别处能选、这里看不到”。
func (s *Service) dramaModelOptions(userID string, capability string) ([]DramaModelOption, []DramaModelUnavailable, error) {
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, nil, err
	}
	options := []DramaModelOption{}
	unavailable := []DramaModelUnavailable{}
	seen := map[string]bool{}
	add := func(choice DramaModelChoice, key, icon string, available bool) {
		if seen[key] {
			return
		}
		seen[key] = true
		reason := ""
		if !available {
			reason = "模型暂不可用或未配置有效价格"
		} else {
			reason = s.dramaChoiceIssue(access, choice, capability)
		}
		if reason != "" {
			unavailable = append(unavailable, DramaModelUnavailable{Choice: choice, Reason: reason})
			return
		}
		options = append(options, s.dramaModelOption(choice, capability, icon))
	}
	frontendEnabled, err := s.FeatureEnabled(FeatureFrontendModels)
	if err != nil {
		return nil, nil, err
	}
	if frontendEnabled {
		models, err := s.PublicLogicalModels(access, nil)
		if err != nil {
			return nil, nil, err
		}
		for _, item := range models {
			if normalizeCapability(item.Capability) != capability {
				continue
			}
			price := item.PriceLabel
			if item.PricingMode == "unified" {
				price = dramaSinglePriceLabel(price, item.BillingMode, item.UnitPriceMicrocredits, item.InputPriceMicrocredits, item.OutputPriceMicrocredits)
			} else if len(item.PriceTiers) == 1 {
				tier := item.PriceTiers[0]
				price = dramaSinglePriceLabel(price, tier.BillingMode, tier.UnitPriceMicrocredits, tier.InputTokenPriceMicrocredits, tier.OutputTokenPriceMicrocredits)
			}
			add(DramaModelChoice{LogicalModelID: item.ID, Label: item.Name, PriceLabel: price}, "l:"+item.ID, item.Icon, item.Available)
		}
	}
	catalog, err := s.ModelCatalog(access, nil)
	if err != nil {
		return nil, nil, err
	}
	for _, channel := range catalog.Channels {
		for _, item := range channel.Models {
			if normalizeCapability(item.Capability) != capability {
				continue
			}
			label := firstNonEmpty(item.DisplayName, item.ModelKey)
			price := item.PriceLabel
			if len(item.PriceTiers) == 1 {
				tier := item.PriceTiers[0]
				price = dramaSinglePriceLabel(price, tier.BillingMode, tier.UnitPriceMicrocredits, tier.InputTokenPriceMicrocredits, tier.OutputTokenPriceMicrocredits)
				if len(tier.TokenPriceRules) > 0 {
					price += "，分时与上下文规则另计"
				}
			}
			add(DramaModelChoice{ChannelID: channel.ID, ModelKey: item.ModelKey, Label: label, PriceLabel: price}, "c:"+channel.ID+":"+item.ModelKey, item.Icon, item.Available)
		}
	}
	return options, unavailable, nil
}

func dramaSinglePriceLabel(label, mode string, unit, input, output int64) string {
	switch mode {
	case "fixed_request":
		return formatCreditAmount(unit) + " 积分/次"
	case "per_second":
		return formatCreditAmount(unit) + " 积分/秒"
	case "token":
		return fmt.Sprintf("基础价 输入 %s / 输出 %s 积分/百万 Token", formatCreditAmount(input), formatCreditAmount(output))
	default:
		return label
	}
}

// dramaChoiceIssue 返回模型不能用于短剧的原因；空串表示可用。
func (s *Service) dramaChoiceIssue(access *userGroupAccess, choice DramaModelChoice, capability string) string {
	intent := dramaModelIntent(capability)
	if choice.LogicalModelID != "" {
		if _, err := s.resolveDramaLogicalModel(access, choice.LogicalModelID, capability); err != nil {
			return dramaIntentIssue(capability, err.Error())
		}
	} else {
		row, err := s.repo.ChannelModelByKey(choice.ChannelID, choice.ModelKey)
		if err != nil {
			return "模型不存在或已下架"
		}
		if normalizeCapability(row.Capability) != "audio" {
			config, err := normalizedChannelModelCapability(row, s.protocolRegistry())
			if err != nil {
				return "模型能力配置无效：" + err.Error()
			}
			spec, err := CapabilitySpecFromModelCapabilityConfig(config, row.Capability)
			if err != nil {
				return "模型能力配置无效：" + err.Error()
			}
			match := MatchCapability(spec, *intent)
			// 只在缺参考图时改按一张参考图再匹配；其他原因不重试，避免给不收图片的模型多报一条“不支持图片输入”。
			if !match.Matched && capability == "video" && capabilityMatchNeedsImage(match) {
				intent.Inputs = map[string]int{"image": 1}
				match = MatchCapability(spec, *intent)
			}
			if !match.Matched {
				return dramaIntentIssue(capability, strings.Join(match.Reasons, "；"))
			}
		}
	}
	if capability == "video" {
		profile, err := s.dramaVideoProfile(choice)
		if err != nil {
			return err.Error()
		}
		// 一个作品画幅都给不出的模型对短剧没有用；能给出部分画幅的由前端按作品画幅置灰。
		if len(profile.ratios()) == 0 {
			return profile.screen(production.AspectRatios[0], "").Issue
		}
	}
	if capability == "image" {
		// 场景与道具参考图固定横版 16:9：给不出接近尺寸的模型会把它们画成方图。
		if request := s.dramaImageRequestFor(choice, production.AssetImageRatio, ""); request.Issue != "" {
			return request.Issue
		}
	}
	return ""
}

// validateDramaImageSettings 在保存设置时确认角色、道具、场景各自的图片模型能按该类参考图的画幅与分辨率出图，
// 避免开工后每张参考图都失败。模型能力读不到时交给提交时校验。
func (s *Service) validateDramaImageSettings(models DramaModels, assets production.AssetSettings) error {
	labels := map[string]string{"character": "角色", "prop": "道具", "scene": "场景"}
	for _, kind := range []string{"character", "prop", "scene"} {
		choice := models.imageFor(kind)
		if choice.Empty() {
			continue
		}
		ratio := production.AssetImageRatio
		if kind == "character" {
			ratio = assets.CharacterRatio
		}
		if request := s.dramaImageRequestFor(choice, ratio, assets.ResolutionFor(kind)); request.Issue != "" {
			return BadAuthRequest(labels[kind] + "参考图设置与图片模型不匹配：" + request.Issue)
		}
	}
	return nil
}

// validateDramaModelOverrides 确认单独指定的步骤模型与参考图模型都在当前用户可用的短剧模型目录里，防止提交任意渠道标识。
func (s *Service) validateDramaModelOverrides(userID string, models DramaModels) error {
	for _, item := range []struct {
		capability string
		choice     DramaModelChoice
	}{{"text", models.BibleText}, {"text", models.ScriptText}, {"text", models.PromptText}, {"image", models.CharacterImage}, {"image", models.PropImage}, {"image", models.SceneImage}} {
		if item.choice.Empty() {
			continue
		}
		if err := s.requireDramaModelOption(userID, item.capability, item.choice); err != nil {
			return err
		}
	}
	return nil
}

// validateDramaSkills 确认各文字步骤选定的技能文件都可读。
func (s *Service) validateDramaSkills(userID string, settings DramaSettings) error {
	for _, item := range []struct {
		label string
		ref   *DramaSkillRef
	}{{"资产提取", settings.BibleSkill}, {"分集规划", settings.PlanSkill}, {"分镜拆分", settings.ScriptSkill}, {"视频提示词", settings.PromptSkill}} {
		if err := s.validateDramaWritingSkill(userID, item.ref, item.label); err != nil {
			return err
		}
	}
	return nil
}

func dramaIntentIssue(capability, reason string) string {
	switch capability {
	case "image":
		return "短剧参考图需要文生图：" + reason
	case "video":
		return "短剧需要可生成视频的模型：" + reason
	}
	return reason
}

func (s *Service) DramaModelCatalog(userID string) (DramaModelCatalog, error) {
	result := DramaModelCatalog{Options: map[string][]DramaModelOption{}}
	result.Unavailable = map[string][]DramaModelUnavailable{}
	for _, capability := range dramaCapabilities {
		options, unavailable, err := s.dramaModelOptions(userID, capability)
		if err != nil {
			return result, err
		}
		result.Options[capability] = options
		result.Unavailable[capability] = unavailable
		// 新作品默认竖屏、尾帧续接；新建页按用户实际选的画幅与衔接方式重新挑选。
		defaults := DramaSettings{Settings: production.Settings{AspectRatio: production.AspectRatios[0]}, VideoContinuity: DramaContinuityTailFrame}
		if option, ok := preferredDramaOption(options, defaults); ok {
			setDramaModelChoice(&result.Defaults, capability, option.Choice)
		}
	}
	return result, nil
}

// preferredDramaOption 返回第一个可用的候选；视频模型还要能按作品画幅出片并支持作品的段落衔接方式。
// 视频模型优先选不强制参考图的：没有参考设定的剧情段（如空镜）发不出参考图，强制参考图的模型会让这些段提交失败。
// 都不满足时不替用户挑一个开工后才失败的模型，由调用方提示没有可用模型。
func preferredDramaOption(options []DramaModelOption, settings DramaSettings) (DramaModelOption, bool) {
	for _, allowRequiredReference := range []bool{false, true} {
		for _, option := range options {
			if option.Capability != "video" {
				return option, true
			}
			if (option.MinReferenceImages > 0) == allowRequiredReference && dramaVideoOptionFits(option, settings) {
				return option, true
			}
		}
	}
	return DramaModelOption{}, false
}

// 分辨率不参与挑选：先选模型，模型给不出作品分辨率时按模型默认出片。
func dramaVideoOptionFits(option DramaModelOption, settings DramaSettings) bool {
	return (settings.parallelVideo() || option.TailFrameChain) && slices.Contains(option.VideoRatios, settings.AspectRatio)
}

// dramaVideoResolutionKey 让 720、720p、720P、4k、2160p 这类写法按同一档位比较。
// 必须先转小写再归一化，否则大写 720P 会被补成 720Pp。
func dramaVideoResolutionKey(value string) string {
	return normalizeVideoResolution(strings.ToLower(strings.TrimSpace(value)))
}

func setDramaModelChoice(models *DramaModels, capability string, choice DramaModelChoice) {
	switch capability {
	case "text":
		models.Text = choice
	case "image":
		models.Image = choice
	case "video":
		models.Video = choice
	}
}

// resolveDramaModels 为未选择的能力补齐默认模型；新用户无需进入任何模型配置即可启动。
// 视频模型按作品的段落衔接方式挑选（尾帧续接需要图生视频）。
func (s *Service) resolveDramaModels(userID string, settings DramaSettings) (DramaModels, error) {
	models := settings.Models
	for _, capability := range dramaCapabilities {
		if !models.choice(capability).Empty() {
			continue
		}
		options, _, err := s.dramaModelOptions(userID, capability)
		if err != nil {
			return models, err
		}
		if option, ok := preferredDramaOption(options, settings); ok {
			setDramaModelChoice(&models, capability, option.Choice)
		}
	}
	return models, nil
}

func missingDramaCapabilities(models DramaModels) []string {
	labels := map[string]string{"text": "文本", "image": "图片", "video": "视频"}
	missing := []string{}
	for _, capability := range dramaCapabilities {
		if models.choice(capability).Empty() {
			missing = append(missing, labels[capability])
		}
	}
	return missing
}

// dramaVideoProfile 是视频模型能力合同中短剧需要的部分：时长档位、支持的生成方式、参考图上限、
// 是否同步生成声音，以及换算作品画幅所需的比例与分辨率声明。
type dramaVideoProfile struct {
	Durations  production.DurationOptions
	Operations []string
	// MinImages 是模型要求的最少参考图数（含首帧）；剧情段发不出这么多张时预演就报出，不提交。
	MinImages int
	// 角色声音样本共享本次请求的参考音频段数和总时长上限。
	MaxAudios             int
	MaxTotalAudioDuration *int
	GenerateAudio         bool
	// PromptMaxChars 是提示词字符上限（含系统追加的参考图说明），与任务准入同一份能力合同；0 表示不限。
	PromptMaxChars int
	video          *VideoCapabilityConfig
}

// screen 把作品画幅与分辨率换算成本模型的画面参数，与任务准入使用同一份能力合同；resolution 为空按模型默认。
func (p dramaVideoProfile) screen(ratio string, resolution string) dramaVideoScreen {
	return dramaVideoScreenFor(p.video, ratio, resolution)
}

// effectiveResolution 是模型实际会用的分辨率：作品指定且模型给得出时沿用，否则退回模型默认（空串）。
// 分辨率不挡模型选择；报价、保存校验与实际提交都走这一个口径，避免旧分辨率把新模型的价格档筛掉或提交失败。
func (p dramaVideoProfile) effectiveResolution(resolution string) string {
	if resolution == "" || p.video == nil {
		return ""
	}
	key := dramaVideoResolutionKey(resolution)
	tier := dramaResolutionTier(resolution)
	for _, label := range p.video.Resolutions {
		if dramaVideoResolutionKey(label) == key || (p.video.FixedScreenSpec != nil && tier != "" && dramaResolutionTier(label) == tier) {
			return resolution
		}
	}
	return ""
}

// ratios 是本模型能准确给出的作品画幅（按 production.AspectRatios 的顺序）。
func (p dramaVideoProfile) ratios() []string {
	ratios := []string{}
	for _, ratio := range production.AspectRatios {
		if p.screen(ratio, "").Issue == "" {
			ratios = append(ratios, ratio)
		}
	}
	return ratios
}

// supports 与 MatchCapability 一致：未声明生成方式的模型视为不限制。
func (p dramaVideoProfile) supports(operation string) bool {
	if len(p.Operations) == 0 {
		return true
	}
	for _, item := range p.Operations {
		if item == operation {
			return true
		}
	}
	return false
}

func (p dramaVideoProfile) maxSeconds() int {
	return dramaMaxVideoSeconds(p.Durations)
}

// continuityIssue 返回模型不支持作品段落衔接方式的原因；空串表示可用。
func (p dramaVideoProfile) continuityIssue(settings DramaSettings) string {
	if !settings.parallelVideo() && !p.supportsTailFrame() {
		return "所选视频模型不支持短剧尾帧续接，请在制作设置里改用“并行出片”或换用支持续接的模型"
	}
	return ""
}

func (p dramaVideoProfile) tailFrameMode() string {
	if p.video == nil {
		return ""
	}
	return p.video.referenceContract.DramaTailFrameMode(p.video.providerModel)
}

func (p dramaVideoProfile) tailFrameOperation(withReferenceImages bool) string {
	mode := p.tailFrameMode()
	if p.supports("reference_to_video") && (mode == protocol.DramaTailFrameOmni ||
		mode == protocol.DramaTailFrameReference && (withReferenceImages || !p.supports("image_to_video"))) {
		return "reference_to_video"
	}
	return "image_to_video"
}

func (p dramaVideoProfile) supportsTailFrame() bool {
	operation := p.tailFrameOperation(false)
	return p.tailFrameMode() != protocol.DramaTailFrameParallel && p.supports(operation) &&
		(p.video == nil || p.video.maxImagesFor(operation) > 0)
}

// dramaModelUnavailable 说明作品保存的模型为什么不能用、去哪里改。渠道模型被删除或停用后，
// 流水线和制作台不能只显示数据库的 record not found。
func dramaModelUnavailable(capability string, choice DramaModelChoice, reason string) error {
	label := map[string]string{"text": "文本", "image": "图片", "video": "视频"}[capability]
	message := fmt.Sprintf("%s模型「%s」%s，请在制作设置里改选", label, firstNonEmpty(choice.ModelKey, choice.LogicalModelID, choice.Label), reason)
	if capability == "video" {
		message += "；单独指定过视频模型的剧情段需重新选择"
	}
	return InvalidModelSelection(message)
}

func (s *Service) dramaVideoProfile(choice DramaModelChoice) (dramaVideoProfile, error) {
	if choice.LogicalModelID != "" {
		// 只读取能力画像；用户授权在任务准入时按分组校验。
		routed, err := s.resolveDramaLogicalModel(nil, choice.LogicalModelID, "video")
		if err != nil {
			return dramaVideoProfile{}, err
		}
		if routed == nil {
			return dramaVideoProfile{}, errors.New("视频模型路由不存在")
		}
		return s.dramaVideoProfileForModel(&routed.ChannelModel)
	}
	if choice.ChannelID != "" && choice.ModelKey != "" {
		row, err := s.repo.ChannelModelByKey(choice.ChannelID, choice.ModelKey)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return dramaVideoProfile{}, dramaModelUnavailable("video", choice, "已下线或停用")
		}
		if err != nil {
			return dramaVideoProfile{}, err
		}
		return s.dramaVideoProfileForModel(row)
	}
	return dramaVideoProfile{}, errors.New("请选择视频模型")
}

func (s *Service) dramaVideoProfileForModel(row *model.ChannelModel) (dramaVideoProfile, error) {
	capability, err := normalizedChannelModelCapability(row, s.protocolRegistry())
	if err != nil {
		return dramaVideoProfile{}, err
	}
	if capability == nil || capability.Video == nil {
		return dramaVideoProfile{}, errors.New("模型未声明视频能力")
	}
	video := capability.Video
	options := dramaDurationOptions(video.Duration)
	// 不声明同步生成声音的模型也可以用：段视频没有对白与音效，由用户在选模型时自行取舍。
	profile := dramaVideoProfile{Durations: options, Operations: video.Operations, MinImages: max(video.References.MinImages, 0), MaxAudios: max(video.References.MaxAudios, 0), MaxTotalAudioDuration: video.References.MaxTotalAudioDuration, GenerateAudio: video.GenerateAudio.Supported, PromptMaxChars: max(video.References.PromptMaxChars, 0), video: video}
	if profile.maxSeconds() <= 0 {
		return profile, errors.New("未声明可生成时长，无法按剧情段切分")
	}
	if !profile.supports("reference_to_video") && !profile.supports("text_to_video") {
		return profile, errors.New("短剧需要支持参考图生视频或文生视频（开场段与并行出片）")
	}
	return profile, nil
}

func dramaVideoProfileChoice(choice DramaModelChoice) DramaModelChoice {
	if choice.LogicalModelID != "" {
		return DramaModelChoice{LogicalModelID: choice.LogicalModelID}
	}
	return DramaModelChoice{ChannelID: choice.ChannelID, ModelKey: choice.ModelKey}
}

func (s *Service) dramaPreviewVideoProfiles(segments []DramaSegmentView) func(DramaModelChoice) (dramaVideoProfile, error) {
	choices := make(map[DramaModelChoice]struct{}, len(segments))
	var keys []repository.ChannelModelKey
	for _, segment := range segments {
		choice := dramaVideoProfileChoice(segment.VideoModel)
		if _, seen := choices[choice]; seen {
			continue
		}
		choices[choice] = struct{}{}
		if choice.LogicalModelID == "" && choice.ChannelID != "" && choice.ModelKey != "" {
			keys = append(keys, repository.ChannelModelKey{ChannelID: choice.ChannelID, ModelKey: choice.ModelKey})
		}
	}
	rows, loadErr := s.repo.ChannelModelCapabilitiesByKeys(keys)
	byKey := make(map[repository.ChannelModelKey]model.ChannelModel, len(rows))
	for _, row := range rows {
		byKey[repository.ChannelModelKey{ChannelID: row.ChannelID, ModelKey: row.ModelKey}] = row
	}
	type result struct {
		profile dramaVideoProfile
		err     error
	}
	profiles := make(map[DramaModelChoice]result, len(choices))
	for choice := range choices {
		var resolved result
		if choice.LogicalModelID != "" || choice.ChannelID == "" || choice.ModelKey == "" {
			resolved.profile, resolved.err = s.dramaVideoProfile(choice)
		} else if loadErr != nil {
			resolved.err = loadErr
		} else if row, ok := byKey[repository.ChannelModelKey{ChannelID: choice.ChannelID, ModelKey: choice.ModelKey}]; ok {
			resolved.profile, resolved.err = s.dramaVideoProfileForModel(&row)
		} else {
			resolved.err = dramaModelUnavailable("video", choice, "已下线或停用")
		}
		profiles[choice] = resolved
	}
	return func(choice DramaModelChoice) (dramaVideoProfile, error) {
		resolved := profiles[dramaVideoProfileChoice(choice)]
		return resolved.profile, resolved.err
	}
}

func (s *Service) quoteDramaChoice(userID string, choice DramaModelChoice, intent ModelRequestIntent) (int64, bool) {
	if choice.Empty() {
		return 0, false
	}
	var quote *LogicalModelQuote
	var err error
	if choice.LogicalModelID != "" {
		quote, err = s.QuoteLogicalModel(userID, choice.LogicalModelID, intent)
	} else {
		quote, err = s.QuoteChannelModel(userID, ChannelModelQuoteRequest{ChannelID: choice.ChannelID, ModelKey: choice.ModelKey, Intent: intent})
	}
	if err != nil || quote == nil {
		return 0, false
	}
	return quote.AmountMicrocredits, true
}

// EstimateDrama 依据真实报价估算整部剧的费用区间；数量按经验比例推算，结果只用于预算决策。
func (s *Service) EstimateDrama(userID string, req DramaEstimateRequest) (DramaEstimate, error) {
	req.Settings.EpisodeMode = firstNonEmpty(req.Settings.EpisodeMode, req.EpisodeMode)
	settings := req.Settings.normalized()
	models, err := s.resolveDramaModels(userID, settings)
	if err != nil {
		return DramaEstimate{}, err
	}
	chapters := max(req.ChapterCount, 1)
	words := max(req.WordCount, chapters*1000)
	// 竖屏短剧每集约 90 秒，对应原文 2000-3000 字；章节过短时按字数折算。
	episodes := int(math.Round(float64(words) / 2500 * 90 / float64(settings.EpisodeSeconds)))
	planCalls := 0
	if settings.EpisodeMode == DramaEpisodeModeChapter {
		perEpisode := settings.ChaptersPerEpisode
		episodes = (chapters + perEpisode - 1) / perEpisode
	} else {
		planCalls = max((chapters+dramaPlanBatchChapters-1)/dramaPlanBatchChapters, (words+dramaPlanBatchRunes-1)/dramaPlanBatchRunes)
	}
	episodes = max(episodes, 1)
	shotsPerEpisode := settings.Storyboard.ShotTarget(settings.EpisodeSeconds)
	profile, err := s.dramaVideoProfile(models.Video)
	if err != nil {
		return DramaEstimate{}, err
	}
	limits := settings.Storyboard.SegmentLimits(profile.Durations)
	segmentSeconds, err := limits.TargetRequestSeconds(profile.Durations)
	if err != nil {
		return DramaEstimate{}, err
	}
	segmentsPerEpisode := max(1, int(math.Ceil(float64(settings.EpisodeSeconds)/float64(segmentSeconds))))
	casts := min(60, 12+episodes/3)
	estimate := DramaEstimate{
		Episodes:        episodes,
		Shots:           episodes * shotsPerEpisode,
		Images:          casts,
		Videos:          episodes * segmentsPerEpisode,
		TextCalls:       1 + planCalls + episodes*(1+segmentsPerEpisode),
		DurationMinutes: episodes * settings.EpisodeSeconds / 60,
	}
	textCost, okText := s.quoteDramaChoice(userID, models.textFor(DramaStepScript), ModelRequestIntent{Capability: "text"})
	// 参考图按每类实际提交的模型、尺寸与分辨率报价，避免按模型默认档位低估；角色、道具、场景按等量估算。
	var imageTotal int64
	imagePriced, okImage := 0, false
	for _, kind := range []string{"character", "prop", "scene"} {
		choice := models.imageFor(kind)
		ratio := production.AssetImageRatio
		if kind == "character" {
			ratio = settings.Assets.CharacterRatio
		}
		imageIntent := *dramaModelIntent("image")
		if request := s.dramaImageRequestFor(choice, ratio, settings.Assets.ResolutionFor(kind)); request.Issue == "" {
			imageIntent.Options = map[string]any{}
			if request.Size != "" {
				imageIntent.Options["size"] = request.Size
			}
			if request.Resolution != "" {
				imageIntent.Options["imageResolution"] = request.Resolution
			}
		}
		if cost, ok := s.quoteDramaChoice(userID, choice, imageIntent); ok {
			imageTotal += cost
			imagePriced++
			okImage = true
		}
	}
	var imageCost int64
	if imagePriced > 0 {
		imageCost = imageTotal / int64(imagePriced)
	}
	operation, inputs := dramaSegmentOperation(settings, profile)
	// 与剧情段提交时的画面参数和声音开关一致，价格档可能按分辨率与是否出声区分。
	videoOptions := map[string]any{"videoSeconds": itoa(segmentSeconds), "videoGenerateAudio": strconv.FormatBool(settings.generateAudio(profile.GenerateAudio))}
	if screen := profile.screen(settings.AspectRatio, profile.effectiveResolution(settings.VideoResolution)); screen.Issue == "" {
		screen.apply(videoOptions)
	}
	videoCost, okVideo := s.quoteDramaChoice(userID, models.Video, ModelRequestIntent{Capability: "video", Operation: operation, Inputs: inputs, Options: videoOptions})
	total := int64(estimate.TextCalls)*textCost + int64(estimate.Images)*imageCost + int64(estimate.Videos)*videoCost
	sample := textCost*int64(2+segmentsPerEpisode) + int64(casts)*imageCost + int64(segmentsPerEpisode)*videoCost
	estimate.Priced = okText || okImage || okVideo
	estimate.MinMicrocredits = total * 9 / 10
	// 上限包含失败重试与返工的余量。
	estimate.MaxMicrocredits = total * 14 / 10
	estimate.SampleMicrocredit = sample
	notes := []string{}
	if !(okText && okImage && okVideo) {
		notes = append(notes, "部分模型暂无报价，费用按已知部分估算")
	}
	if missing := missingDramaCapabilities(models); len(missing) > 0 {
		notes = append(notes, "尚无可用的"+strings.Join(missing, "、")+"模型")
	}
	estimate.Note = strings.Join(notes, "；")
	return estimate, nil
}

// dramaImageSpec 读取图片模型的能力合同；与云端 Agent 生图选项同一加载方式。
func (s *Service) dramaImageSpec(choice DramaModelChoice) (CapabilitySpec, map[string]any, bool) {
	defaults := map[string]any{}
	if choice.LogicalModelID != "" {
		snapshot, err := s.routeCatalogSnapshot()
		if err != nil {
			return CapabilitySpec{}, nil, false
		}
		cached, exists := snapshot.Models[choice.LogicalModelID]
		if !exists {
			return CapabilitySpec{}, nil, false
		}
		return cached.ProductSpec, cached.Defaults, true
	}
	if choice.ChannelID == "" {
		return CapabilitySpec{}, nil, false
	}
	item, err := s.repo.ChannelModelByKey(choice.ChannelID, choice.ModelKey)
	if err != nil {
		return CapabilitySpec{}, nil, false
	}
	profile, err := normalizedChannelModelCapability(item, s.protocolRegistry())
	if err != nil {
		return CapabilitySpec{}, nil, false
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(profile, item.Capability)
	if err != nil {
		return CapabilitySpec{}, nil, false
	}
	applyChannelCapabilityDefaults(defaults, "image", profile)
	return spec, defaults, true
}

// dramaAssetRatios 与 production.AssetSettings.Normalized 接受的角色参考图画幅一致。
var dramaAssetRatios = []string{"16:9", "4:3", "1:1", "3:4", "9:16"}

// 参考图画幅允许的偏差：宽高比的对数差不超过 0.18（约 ±20%）。16:9 可以落到 3:2，
// 不会落到 4:3 或 1:1；超出时直接报错，不能让模型悄悄出方图。
const dramaRatioTolerance = 0.18

// DramaImageTiers 是参考图可指定的分辨率档位，与模型能力合同的 tier 命名一致。
var DramaImageTiers = []string{"1k", "1.5k", "2k", "4k", "8k"}

// 允许自定义像素尺寸的模型按档位的像素总量换算宽高。
var dramaTierPixels = map[string]float64{"1k": 1024 * 1024, "1.5k": 1536 * 1536, "2k": 2048 * 2048, "4k": 4096 * 4096}

// dramaImageRequest 是一次参考图生成的尺寸参数：size 是模型真正接受的取值（像素或比例），
// resolution 是明确指定的分辨率档位；Issue 非空表示所选模型给不出这个画幅或档位。
type dramaImageRequest struct {
	Size       string
	Resolution string
	Issue      string
}

func (r dramaImageRequest) apply(config map[string]any) {
	if r.Size != "" {
		config["size"] = r.Size
	}
	if r.Resolution != "" {
		config["imageResolution"] = r.Resolution
	}
}

// dramaImageRequestFor 把期望画幅与档位换算成所选模型的尺寸参数。流水线无人值守、按张计费，
// 参考图画幅直接决定视频里人物与场景的构图，因此只在比例足够接近时替换，绝不退到模型默认的方图。
func (s *Service) dramaImageRequestFor(choice DramaModelChoice, ratio, tier string) dramaImageRequest {
	spec, defaults, ok := s.dramaImageSpec(choice)
	if !ok {
		// 能力合同读不到（例如测试替身或刚下架）时按原比例提交，由任务准入严格校验。
		return dramaImageRequest{Size: ratio}
	}
	return dramaImageRequestForSpec(spec, defaults, ratio, tier)
}

func dramaImageRequestForSpec(spec CapabilitySpec, defaults map[string]any, ratio, tier string) dramaImageRequest {
	target, ok := dramaRatioValue(ratio)
	if !ok {
		return dramaImageRequest{Issue: "参考图画幅无效：" + ratio}
	}
	constraint, declared := spec.Options["size"]
	if !declared || (spec.ImageSize != nil && spec.ImageSize.Parameter == "none") {
		return dramaImageRequest{Issue: "所选图片模型不能指定画幅，参考图会按模型默认尺寸（通常是 1:1）出图；请换用能指定尺寸的图片模型"}
	}
	tier = strings.ToLower(strings.TrimSpace(tier))
	if tier != "" && !dramaImageTierAvailable(spec, tier) {
		return dramaImageRequest{Issue: "所选图片模型不支持 " + strings.ToUpper(tier) + " 分辨率"}
	}
	if tier == "" {
		tier = dramaDefaultImageTier(spec, defaults)
	}
	request := dramaImageRequest{}
	if constraint, independent := spec.Options["imageResolution"]; independent && tier != "" && matchOptionConstraint("imageResolution", constraint, tier) {
		// 档位比较不分大小写，下发时仍用声明的原值（如 2K）。
		request.Resolution = dramaDeclaredOptionValue(constraint, tier)
	}
	candidates := dramaSizeCandidates(spec, constraint, tier)
	best, bestRatio, bestScore := "", "", math.Inf(1)
	for _, candidate := range candidates {
		value, ok := dramaRatioValue(firstNonEmpty(candidate.ratio, candidate.value))
		if !ok {
			continue
		}
		score := math.Abs(math.Log(value) - math.Log(target))
		if score < bestScore-1e-9 {
			best, bestRatio, bestScore = candidate.value, firstNonEmpty(candidate.ratio, candidate.value), score
		}
	}
	if best != "" && bestScore <= dramaRatioTolerance {
		request.Size = best
		return request
	}
	if dramaSizeAllowsCustom(constraint) {
		if spec.ImageSize != nil && spec.ImageSize.Parameter == "size" {
			if tier == "8k" && !(target >= 1.0/3 && target <= 3) {
				return dramaImageRequest{Issue: "8K 图片宽高比不能超过 3:1"}
			}
			request.Size = dramaCustomPixelSize(target, tier)
		} else {
			request.Size = ratio
		}
		return request
	}
	if best == "" {
		return dramaImageRequest{Issue: "所选图片模型没有声明可用的画面尺寸，无法按 " + ratio + " 出图"}
	}
	return dramaImageRequest{Issue: fmt.Sprintf("所选图片模型没有接近 %s 的尺寸（最接近的是 %s），参考图会变形或变成方图；请换用支持 %s 的图片模型，或改参考图画幅", ratio, dramaRatioLabel(bestRatio), ratio)}
}

// dramaDeclaredOptionValue 在声明值里查找给定档位并返回声明原值，不区分大小写。
func dramaDeclaredOptionValue(constraint OptionConstraint, value string) string {
	for _, candidate := range constraint.Values {
		if text, ok := candidate.(string); ok && strings.EqualFold(strings.TrimSpace(text), value) {
			return text
		}
	}
	return value
}

type dramaSizeCandidate struct {
	value string
	ratio string
}

// dramaSizeCandidates 列出模型在该档位下接受的尺寸；档位没有专属预设时使用全部声明值。
func dramaSizeCandidates(spec CapabilitySpec, constraint OptionConstraint, tier string) []dramaSizeCandidate {
	candidates := []dramaSizeCandidate{}
	if spec.ImageSize != nil && len(spec.ImageSize.Presets) > 0 {
		inTier := false
		for _, preset := range spec.ImageSize.Presets {
			if tier != "" && preset.Tier == tier {
				inTier = true
				break
			}
		}
		for _, preset := range spec.ImageSize.Presets {
			if inTier && preset.Tier != tier {
				continue
			}
			value := strings.TrimSpace(preset.Ratio)
			if spec.ImageSize.Parameter == "size" {
				value = strings.TrimSpace(preset.Size)
			}
			if value != "" && matchOptionConstraint("size", constraint, value) {
				candidates = append(candidates, dramaSizeCandidate{value: value, ratio: strings.TrimSpace(preset.Ratio)})
			}
		}
		if inTier {
			return candidates
		}
	}
	for _, value := range constraint.Values {
		if text := strings.TrimSpace(stringValue(value)); text != "" && text != "*" {
			candidates = append(candidates, dramaSizeCandidate{value: text})
		}
	}
	return candidates
}

func dramaSizeAllowsCustom(constraint OptionConstraint) bool {
	for _, value := range constraint.Values {
		if normalizedScalar(value) == "*" {
			return true
		}
	}
	return false
}

// dramaImageTierAvailable 判断模型是否提供该档位：独立分辨率参数按其取值，否则按尺寸预设的档位。
func dramaImageTierAvailable(spec CapabilitySpec, tier string) bool {
	if constraint, independent := spec.Options["imageResolution"]; independent {
		if tier == "8k" {
			// 通配值不能令旧模型自动开启高分辨率。
			for _, value := range constraint.Values {
				if strings.EqualFold(strings.TrimSpace(stringValue(value)), tier) {
					return true
				}
			}
			return false
		}
		return matchOptionConstraint("imageResolution", constraint, tier)
	}
	if spec.ImageSize != nil {
		for _, preset := range spec.ImageSize.Presets {
			if preset.Tier == tier {
				return true
			}
		}
	}
	return false
}

// dramaImageTiersFor 返回模型可选的分辨率档位（按 DramaImageTiers 排序）。
func dramaImageTiersFor(spec CapabilitySpec) []string {
	tiers := []string{}
	for _, tier := range DramaImageTiers {
		if dramaImageTierAvailable(spec, tier) {
			tiers = append(tiers, tier)
		}
	}
	return tiers
}

// dramaDefaultImageTier 是作品未指定分辨率时的档位：模型默认分辨率，其次是默认尺寸所在的预设档位。
func dramaDefaultImageTier(spec CapabilitySpec, defaults map[string]any) string {
	if tier := strings.ToLower(stringValue(defaults["imageResolution"])); tier != "" && tier != "auto" && dramaImageTierAvailable(spec, tier) {
		return tier
	}
	if spec.ImageSize == nil || len(spec.ImageSize.Presets) == 0 {
		return ""
	}
	defaultSize := stringValue(defaults["size"])
	for _, preset := range spec.ImageSize.Presets {
		if defaultSize != "" && (strings.EqualFold(preset.Size, defaultSize) || preset.Ratio == defaultSize) {
			return preset.Tier
		}
	}
	return spec.ImageSize.Presets[0].Tier
}

// dramaCustomPixelSize 按档位像素总量换算宽高，取 16 的倍数。
func dramaCustomPixelSize(ratio float64, tier string) string {
	if tier == "8k" {
		w, h := image8KDimensions(ratio)
		return fmt.Sprintf("%dx%d", w, h)
	}
	pixels := dramaTierPixels[tier]
	if pixels == 0 {
		pixels = dramaTierPixels["1k"]
	}
	height := math.Sqrt(pixels / ratio)
	width := height * ratio
	round := func(value float64) int { return max(16, int(math.Round(value/16))*16) }
	return fmt.Sprintf("%dx%d", round(width), round(height))
}

// dramaRatioLabel 把 "1024x1024" 这类像素值显示成约分后的比例。
func dramaRatioLabel(value string) string {
	ratio, ok := dramaRatioValue(value)
	if !ok {
		return value
	}
	for _, label := range []string{"21:9", "16:9", "3:2", "4:3", "1:1", "3:4", "2:3", "9:16"} {
		if known, _ := dramaRatioValue(label); math.Abs(math.Log(known)-math.Log(ratio)) < 0.02 {
			return label
		}
	}
	return value
}

// dramaImageRatioMismatch 检查生成结果的实际画幅；宽高未知（如部分 WebP）时不判断。
func dramaImageRatioMismatch(width, height int, ratio string) bool {
	target, ok := dramaRatioValue(ratio)
	if !ok || width <= 0 || height <= 0 {
		return false
	}
	return math.Abs(math.Log(float64(width)/float64(height))-math.Log(target)) > dramaRatioTolerance
}

// dramaRatioValue 解析 "9:16" 或 "1024x1824" 为宽高比；auto 等非尺寸值返回 false。
func dramaRatioValue(value string) (float64, bool) {
	value = strings.TrimSpace(strings.ToLower(value))
	separator := ":"
	if !strings.Contains(value, ":") {
		separator = "x"
	}
	left, right, found := strings.Cut(value, separator)
	if !found {
		return 0, false
	}
	width, widthErr := strconv.ParseFloat(strings.TrimSpace(left), 64)
	height, heightErr := strconv.ParseFloat(strings.TrimSpace(right), 64)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return 0, false
	}
	return width / height, true
}

// dramaVideoScreen 是剧情段视频按作品画幅出片时发送的画面参数。声明了比例参数的模型发 Size；
// 能力里带 fixedScreenSpec 的模型（如 AutoDL）用完整分辨率标签表达横竖，任务准入会清空它们的 size，
// 只能发 Resolution（例如 768p竖）。Issue 非空表示所选模型给不出这个画幅。
type dramaVideoScreen struct {
	Size       string
	Resolution string
	Issue      string
}

func (s dramaVideoScreen) apply(config map[string]any) {
	if s.Size != "" {
		config["size"] = s.Size
	}
	if s.Resolution != "" {
		config["vquality"] = s.Resolution
	}
}

// dramaVideoScreenFor 只按能力合同声明的取值换算；给不出时返回原因，不让上游按默认画幅（多为横屏）出片。
// resolution 是作品指定的分辨率档位，为空时不发分辨率，由任务准入按模型默认补齐；模型没有这一档时返回原因，不悄悄降档。
func dramaVideoScreenFor(video *VideoCapabilityConfig, ratio string, resolution string) dramaVideoScreen {
	target, ok := dramaRatioValue(ratio)
	if !ok {
		return dramaVideoScreen{Issue: "作品画幅无效：" + ratio}
	}
	if video == nil {
		return dramaVideoScreen{Issue: "模型未声明视频能力"}
	}
	if video.FixedScreenSpec != nil {
		return dramaLabeledVideoScreen(video, ratio, target, resolution)
	}
	if len(video.Ratios) == 0 {
		return dramaVideoScreen{Issue: "所选视频模型没有声明可选画幅，无法保证按 " + ratio + " 出片；请在后台为该模型配置画面比例，或换用其他视频模型"}
	}
	if !videoRatioAllowed(video.Ratios, ratio) {
		return dramaVideoScreen{Issue: fmt.Sprintf("所选视频模型不支持 %s 画幅（可选 %s），请换用支持 %s 的视频模型", ratio, strings.Join(video.Ratios, "、"), ratio)}
	}
	if resolution == "" {
		return dramaVideoScreen{Size: ratio}
	}
	if name := videoResolutionNameRequest(video, resolution); name != "" {
		return dramaVideoScreen{Size: ratio, Resolution: name}
	}
	if len(video.Resolutions) == 0 {
		return dramaVideoScreen{Issue: fmt.Sprintf("所选视频模型不提供可选分辨率，无法按 %s 出片；请把视频分辨率改为“模型默认”，或换用其他视频模型", resolution)}
	}
	return dramaVideoScreen{Issue: fmt.Sprintf("所选视频模型不支持 %s 分辨率（可选 %s），请改选分辨率或换用其他视频模型", resolution, strings.Join(video.Resolutions, "、"))}
}

// dramaLabeledVideoScreen 从分辨率标签里挑与作品画幅一致的一档：作品指定了分辨率时只取同档，
// 否则优先模型默认分辨率，其次与默认同档（默认 768p横、作品竖屏时取 768p竖），再按后台配置的顺序取第一个。
func dramaLabeledVideoScreen(video *VideoCapabilityConfig, ratio string, target float64, resolution string) dramaVideoScreen {
	matches := []string{}
	for _, label := range video.Resolutions {
		if value, ok := dramaResolutionLabelRatio(label); ok && math.Abs(math.Log(value)-math.Log(target)) <= dramaRatioTolerance {
			matches = append(matches, label)
		}
	}
	if len(matches) == 0 {
		return dramaVideoScreen{Issue: fmt.Sprintf("所选视频模型的分辨率里没有 %s 画幅（可选 %s），请换用其他视频模型，或在后台为该模型添加对应分辨率", ratio, strings.Join(video.Resolutions, "、"))}
	}
	if resolution != "" {
		tier := dramaResolutionTier(resolution)
		for _, label := range matches {
			if strings.EqualFold(label, resolution) || (tier != "" && dramaResolutionTier(label) == tier) {
				return dramaVideoScreen{Resolution: label}
			}
		}
		return dramaVideoScreen{Issue: fmt.Sprintf("所选视频模型没有 %s 画幅的 %s 分辨率（可选 %s），请改选分辨率或换用其他视频模型", ratio, resolution, strings.Join(matches, "、"))}
	}
	for _, label := range matches {
		if strings.EqualFold(label, video.DefaultResolution) {
			return dramaVideoScreen{Resolution: label}
		}
	}
	if tier := dramaResolutionTier(video.DefaultResolution); tier != "" {
		for _, label := range matches {
			if dramaResolutionTier(label) == tier {
				return dramaVideoScreen{Resolution: label}
			}
		}
	}
	return dramaVideoScreen{Resolution: matches[0]}
}

var (
	dramaLabelPixelsPattern = regexp.MustCompile(`(\d{2,5})\s*[*xX×]\s*(\d{2,5})`)
	dramaLabelRatioPattern  = regexp.MustCompile(`(\d{1,2})\s*:\s*(\d{1,2})`)
	dramaLabelTierPattern   = regexp.MustCompile(`^\s*(\d{3,4})\s*[pP]`)
)

// dramaResolutionLabelRatio 读出分辨率标签表达的宽高比：写了像素（768*1344）或比例（1:1）的按数值，
// 否则“竖”按 9:16、“横”按 16:9；读不出方向时返回 false，这一档不参与画幅匹配。
func dramaResolutionLabelRatio(label string) (float64, bool) {
	for _, pattern := range []*regexp.Regexp{dramaLabelPixelsPattern, dramaLabelRatioPattern} {
		if match := pattern.FindStringSubmatch(label); match != nil {
			width, _ := strconv.ParseFloat(match[1], 64)
			height, _ := strconv.ParseFloat(match[2], 64)
			if width > 0 && height > 0 {
				return width / height, true
			}
		}
	}
	switch {
	case strings.Contains(label, "竖"):
		return 9.0 / 16.0, true
	case strings.Contains(label, "横"):
		return 16.0 / 9.0, true
	}
	return 0, false
}

// dramaResolutionTier 是分辨率标签的清晰度档位，例如 768p竖 与 768p横 同为 768。
func dramaResolutionTier(label string) string {
	if match := dramaLabelTierPattern.FindStringSubmatch(label); match != nil {
		return match[1]
	}
	return ""
}

// dramaSizeRejected 判断准入错误是否只因尺寸参数；只看结构化字段，不解析文案。

func (s *Service) dramaModelOption(choice DramaModelChoice, capability, icon string) DramaModelOption {
	option := DramaModelOption{Choice: choice, Capability: capability, Label: choice.Label, PriceLabel: choice.PriceLabel, Icon: icon}
	if capability == "video" {
		if profile, err := s.dramaVideoProfile(choice); err == nil {
			option.MaxVideoSeconds = profile.maxSeconds()
			option.VideoDuration = &profile.video.Duration
			option.MaxAudios = profile.MaxAudios
			option.MinReferenceImages = profile.MinImages
			option.TailFrameChain = profile.supportsTailFrame()
			option.VideoRatios = profile.ratios()
			audio := profile.GenerateAudio
			option.GenerateAudio = &audio
			option.VideoResolutions, option.DefaultVideoResolution = dramaVideoResolutionsFor(profile.video)
		}
	}
	if capability == "image" {
		if spec, defaults, ok := s.dramaImageSpec(choice); ok {
			option.ImageResolutions = dramaImageTiersFor(spec)
			option.DefaultImageResolution = dramaDefaultImageTier(spec, defaults)
			for _, ratio := range dramaAssetRatios {
				if dramaImageRequestForSpec(spec, defaults, ratio, "").Issue == "" {
					option.ImageRatios = append(option.ImageRatios, ratio)
				}
			}
		}
	}
	return option
}

// dramaVideoResolutionsFor 是作品可指定的视频分辨率档位与模型默认档位。用分辨率标签区分横竖的模型
// （fixedScreenSpec，如 768p竖 / 768p横）按清晰度合并成一档（768p），横竖由作品画幅决定。
func dramaVideoResolutionsFor(video *VideoCapabilityConfig) ([]string, string) {
	if video == nil {
		return nil, ""
	}
	tierOf := func(label string) string {
		label = strings.TrimSpace(label)
		if video.FixedScreenSpec != nil {
			if tier := dramaResolutionTier(label); tier != "" {
				return tier + "p"
			}
		}
		return label
	}
	values := []string{}
	for _, label := range video.Resolutions {
		if value := tierOf(label); value != "" && !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	fallback := ""
	if value := tierOf(video.DefaultResolution); slices.Contains(values, value) {
		fallback = value
	}
	return values, fallback
}

// dramaDurationOptions 只取能力合同里生效的那组时长声明：枚举只用档位，范围只用上下限与步长。
// 合同切换过选择方式时另一组字段可能残留旧值，混用会选出任务准入拒绝的秒数。
func dramaDurationOptions(duration VideoDurationConfig) production.DurationOptions {
	switch duration.Selection {
	case "enum":
		return production.DurationOptions{Values: append([]int(nil), duration.Values...)}
	case "range":
		return production.DurationOptions{Min: duration.Min, Max: duration.Max, Step: duration.Step}
	}
	return production.DurationOptions{Values: duration.Values, Min: duration.Min, Max: duration.Max, Step: duration.Step}
}

// dramaMaxVideoSeconds 是视频模型单次可生成的最长秒数，也是一个剧情段的时长上限。
func dramaMaxVideoSeconds(options production.DurationOptions) int {
	longest := options.Max
	for _, value := range options.Values {
		longest = max(longest, value)
	}
	return longest
}

func dramaWritingSkillError(err error, ref *DramaSkillRef, label string) error {
	var appErr *AppError
	if errors.As(err, &appErr) && appErr.Status == 400 {
		return BadAuthRequest(label + "技能「" + firstNonEmpty(ref.SkillName, ref.SkillID) + "」不可用：" + err.Error())
	}
	return err
}

func (s *Service) validateDramaWritingSkill(userID string, ref *DramaSkillRef, label string) error {
	if ref == nil || strings.TrimSpace(ref.SkillID) == "" {
		return nil
	}
	reader, err := s.skillDomain().OpenWritingSkill(userID, ref.SkillID, "")
	if err == nil {
		_, err = reader.ReadText(firstNonEmpty(ref.Path, "SKILL.md"))
	}
	return dramaWritingSkillError(err, ref, label)
}

const (
	zenPerformance = "references/performance-action-timing.md"
	zenCamera      = "references/camera-audio-continuity.md"
	zenSeedance25  = "references/seedance-2.5.md"
	zenSeedance20  = "references/seedance-2.0.md"
	zenWan30       = "references/wan-3.0.md"
	zenMiniMaxH3   = "references/minimax-h3.md"
	laoliH3Skill   = "laoli-h3-director"
	h3Format       = "references/h3-format.md"
	h3Density      = "references/dialogue-density.md"
	h3Camera       = "references/camera-four-axis-h3.md"
	h3Movement     = "references/camera-movement.md"
)

var zenVideoModelVersion = regexp.MustCompile(`(?:^|[^a-z0-9])(seedance|wan|minimax)[-_. ]?(h?[0-9]+(?:[.-][0-9]+)?)(?:$|[^a-z0-9])`)

func zenModelWritingGuide(profile *dramaVideoProfile) string {
	if profile == nil || profile.video == nil {
		return ""
	}
	if match := zenVideoModelVersion.FindStringSubmatch(strings.ToLower(profile.video.providerModel)); match != nil {
		switch match[1] + "/" + strings.ReplaceAll(match[2], "-", ".") {
		case "seedance/2.5":
			return zenSeedance25
		case "seedance/2.0":
			return zenSeedance20
		case "wan/3.0":
			return zenWan30
		case "minimax/h3":
			return zenMiniMaxH3
		}
		return ""
	}
	switch profile.video.providerID {
	case "volcengine-ark-seedance-25":
		return zenSeedance25
	case "dashscope-wan3-video", "coolhs-wan3-relay", "rolldek-wan-video":
		return zenWan30
	case "metaso-h3", "dashscope-minimax-video", "wenew-h3-video":
		return zenMiniMaxH3
	}
	return ""
}

func dramaWritingGuides(skillID, path, step string, profile *dramaVideoProfile) (guides []string, curated bool) {
	switch skillID {
	case "laoli-script-adaptation":
		if path == "SKILL.md" {
			switch step {
			case DramaStepBible:
				guides = []string{"references/story-bible-and-ip.md"}
			case DramaStepPlan:
				guides = []string{"references/episode-planning.md"}
			case DramaStepScript:
				guides = []string{"references/dialogue-naturalization.md", "references/six-stage-pipeline.md"}
			}
		}
	case "yingce-short-drama-workflow":
		if path == "SKILL.md" {
			switch step {
			case DramaStepScript:
				guides = []string{"references/studio-storyboard.md"}
			case DramaStepPrompt:
				guides = []string{"references/studio-segment-prompt.md"}
			}
		}
	case "laoli-camera-decisions":
		methods := []string{"references/context-mapping.md", "references/emotion-anchor-table.md", "references/forbidden-zone-whitelist.md"}
		if step == DramaStepScript && (path == "SKILL.md" || slices.Contains(methods, path)) {
			guides = methods
		}
	case "zen-drama-assets":
		if step == DramaStepBible && path == "SKILL.md" {
			guides = []string{"references/asset-design-guide.md"}
		}
	case "zen-drama-storyboard":
		methods := []string{"references/shot-craft.md", "references/blocking-playbooks.md"}
		if step == DramaStepScript && (path == "SKILL.md" || slices.Contains(methods, path)) {
			guides = methods
		}
	case laoliH3Skill:
		methods := []string{h3Format, h3Density, h3Camera, h3Movement}
		if step == DramaStepPrompt && (path == "SKILL.md" || slices.Contains(methods, path)) {
			guides = methods
		}
	case "zen-drama-video-prompts":
		if step == DramaStepPrompt {
			switch path {
			case "SKILL.md", zenPerformance, zenCamera:
				if modelGuide := zenModelWritingGuide(profile); modelGuide != "" {
					guides = append(guides, modelGuide)
				}
				guides = append(guides, zenPerformance, zenCamera)
			case zenSeedance25, zenSeedance20, zenMiniMaxH3, zenWan30:
				guides = []string{zenPerformance, zenCamera}
			}
		}
	default:
		return nil, false
	}
	return guides, true
}

func (s *Service) dramaWritingSkillForStep(userID string, ref *DramaSkillRef, step, label string, profile *dramaVideoProfile) (*production.WritingSkill, error) {
	if ref == nil || strings.TrimSpace(ref.SkillID) == "" {
		return nil, nil
	}
	reader, err := s.skillDomain().OpenWritingSkill(userID, ref.SkillID, "")
	if err != nil {
		return nil, dramaWritingSkillError(err, ref, label)
	}
	path := firstNonEmpty(ref.Path, "SKILL.md")
	result := &production.WritingSkill{Name: firstNonEmpty(ref.SkillName, ref.SkillID), Path: path, VersionID: reader.VersionID}
	guides, curated := dramaWritingGuides(ref.SkillID, path, step, profile)
	queue := append([]string{path}, guides...)
	available := make(map[string]bool, len(reader.Paths))
	for _, name := range reader.Paths {
		available[name] = true
	}
	seen := make(map[string]bool)
	var content strings.Builder
	for len(queue) != 0 {
		filePath := queue[0]
		queue = queue[1:]
		if seen[filePath] {
			continue
		}
		seen[filePath] = true
		text, err := reader.ReadText(filePath)
		if err != nil {
			return nil, dramaWritingSkillError(err, ref, label)
		}
		if len(result.Files) != 0 {
			fmt.Fprintf(&content, "\n\n【同包方法文件 %s】\n", filePath)
		}
		content.WriteString(text)
		result.Files = append(result.Files, production.WritingSkillFile{Path: filePath, Content: text})
		if !curated {
			queue = append(queue, skillTextReferences(filePath, text, available, ".mdx", ".csv")...)
		}
	}
	result.Content = content.String()
	return result, nil
}
