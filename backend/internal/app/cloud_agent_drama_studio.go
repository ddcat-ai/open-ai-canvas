package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
)

var dramaStudioViews = []string{"overview", "script", "board", "final", "cast", "inbox", "settings"}

func validDramaStudioView(view string) bool { return slices.Contains(dramaStudioViews, view) }

type dramaStudioParameter struct {
	name, label string
	number      func(*DramaSettings) *int
	text        func(*DramaSettings) *string
	min, max    int
	options     []string
}

var dramaStudioParameters = []dramaStudioParameter{
	{name: "concurrency", label: "同时生成数", number: func(settings *DramaSettings) *int { return &settings.Concurrency }, min: 1, max: 16},
	{name: "referenceLimit", label: "每段最多参考图（0 按模型上限）", number: func(settings *DramaSettings) *int { return &settings.ReferenceLimit }, max: dramaMaxReferenceLimit},
	{name: "episodeSeconds", label: "单集目标时长（秒）", number: func(settings *DramaSettings) *int { return &settings.EpisodeSeconds }, min: 30, max: production.MaxEpisodeSeconds},
	{name: "performance", label: "表演强度", number: func(settings *DramaSettings) *int { return &settings.Storyboard.Performance }, min: production.MinDirectionLevel, max: production.MaxDirectionLevel},
	{name: "cameraMotion", label: "运镜动感", number: func(settings *DramaSettings) *int { return &settings.Storyboard.CameraMotion }, min: production.MinDirectionLevel, max: production.MaxDirectionLevel},
	{name: "pacing", label: "镜头节奏", text: func(settings *DramaSettings) *string { return &settings.Storyboard.Pacing }, options: []string{production.PacingRapid, production.PacingFast, production.PacingStandard, production.PacingRelaxed, production.PacingSlow}},
	{name: "reviewMode", label: "审阅方式", text: func(settings *DramaSettings) *string { return &settings.ReviewMode }, options: []string{DramaReviewSample, DramaReviewEvery, DramaReviewAuto}},
	{name: "mediaMode", label: "素材生成方式", text: func(settings *DramaSettings) *string { return &settings.MediaMode }, options: []string{DramaMediaManual, DramaMediaAuto}},
	{name: "videoContinuity", label: "段落衔接", text: func(settings *DramaSettings) *string { return &settings.VideoContinuity }, options: []string{DramaContinuityScene, DramaContinuityTailFrame, DramaContinuityParallel}},
	{name: "soundMode", label: "视频声音", text: func(settings *DramaSettings) *string { return &settings.SoundMode }, options: []string{production.SoundOnSet, production.SoundAsWritten, production.SoundSilent}},
	{name: "videoResolution", label: "视频分辨率", text: func(settings *DramaSettings) *string { return &settings.VideoResolution }},
}

func dramaStudioSettingsSchema() map[string]any {
	properties := map[string]any{"videoModel": map[string]any{"type": "object", "description": "从本账号的短剧模型目录选择 logicalModelId 或 channelId + modelKey", "properties": map[string]any{"logicalModelId": map[string]any{"type": "string"}, "channelId": map[string]any{"type": "string"}, "modelKey": map[string]any{"type": "string"}}, "additionalProperties": false}}
	for _, field := range dramaStudioParameters {
		property := map[string]any{"description": field.label}
		switch {
		case field.number != nil:
			property["type"], property["minimum"], property["maximum"] = "integer", field.min, field.max
		case len(field.options) > 0:
			property["type"], property["enum"] = "string", field.options
		default:
			property["type"], property["maxLength"] = "string", 32
		}
		properties[field.name] = property
	}
	return map[string]any{"type": "object", "properties": properties, "additionalProperties": false, "minProperties": 1}
}

func (field dramaStudioParameter) value(settings *DramaSettings) any {
	if field.number != nil {
		return *field.number(settings)
	}
	return *field.text(settings)
}

func (field dramaStudioParameter) set(settings *DramaSettings, raw json.RawMessage) error {
	if field.number != nil {
		var value *int
		if json.Unmarshal(raw, &value) != nil || value == nil || *value < field.min || *value > field.max {
			return cloudAgentFieldError(field.name, "invalid_value", fmt.Sprintf("%s应为 %d 到 %d 的整数", field.label, field.min, field.max))
		}
		*field.number(settings) = *value
		return nil
	}
	var value *string
	if json.Unmarshal(raw, &value) != nil || value == nil || len(*value) > 32 || strings.TrimSpace(*value) != *value || (len(field.options) > 0 && !slices.Contains(field.options, *value)) {
		return cloudAgentFieldError(field.name, "invalid_value", field.label+"的取值无效")
	}
	*field.text(settings) = *value
	return nil
}

func cloudAgentReadDramaStudio(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, _ ...*Service) (any, error) {
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &struct{}{}); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	page := state.Request.PageContext
	target, err := cloudAgentDramaPageTarget(repo, userID, page, "", "")
	if err != nil {
		return nil, err
	}
	readAt := time.Now().UTC()
	summary, err := (&Service{repo: repo}).DramaSummary(userID, target.Project.ID)
	if err != nil {
		return nil, err
	}
	control := summary.Production
	values := map[string]any{}
	for _, field := range dramaStudioParameters {
		values[field.name] = field.value(&control.Settings)
	}
	result := map[string]any{
		"source": "drama_db", "readAt": readAt.Format(time.RFC3339Nano), "pageContext": page, "projectName": target.Project.Name,
		"status": control.Status, "pauseReason": control.PauseReason, "workflow": summary.Workflow, "inboxCount": summary.InboxCount,
		"settingsRevision": control.Revision, "settings": values, "aspectRatio": control.Settings.AspectRatio, "models": control.Settings.Models,
		"budgetMicrocredits": control.BudgetMicrocredits, "spentMicrocredits": control.SpentMicrocredits, "heldMicrocredits": control.HeldMicrocredits,
	}
	if target.Episode != nil {
		for _, episode := range summary.Episodes {
			if episode.ID == target.Episode.ID {
				result["episode"] = episode
				break
			}
		}
	}
	items := make([]DramaInboxItem, 0, min(8, len(summary.Inbox)))
	for _, item := range summary.Inbox {
		if page.EpisodeID != "" && item.EpisodeID != "" && item.EpisodeID != page.EpisodeID {
			continue
		}
		items = append(items, item)
		if len(items) == 8 {
			break
		}
	}
	result["inbox"] = items
	return result, nil
}

func cloudAgentOpenDramaView(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, _ ...*Service) (any, error) {
	var args struct {
		View          string `json:"view"`
		EpisodeID     string `json:"episodeId"`
		EpisodeNumber *int   `json:"episodeNumber"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if !validDramaStudioView(args.View) || (args.EpisodeNumber != nil && (*args.EpisodeNumber < 1 || args.EpisodeID != "")) {
		return nil, BadAuthRequest("请指定制作台页面和单一目标集")
	}
	target, err := cloudAgentDramaPageTarget(repo, userID, state.Request.PageContext, "", "")
	if err != nil {
		return nil, err
	}
	destination := CloudAgentPageContext{Kind: "drama", ProjectID: target.Project.ID, View: args.View}
	if args.View == "script" || args.View == "board" || args.View == "final" {
		if args.EpisodeNumber != nil {
			episode, err := repo.DramaEpisodeByNumber(target.Project.ID, *args.EpisodeNumber)
			if err != nil {
				return nil, dramaLookupError(err)
			}
			destination.EpisodeID = episode.ID
		} else {
			id := firstNonEmpty(args.EpisodeID, state.Request.PageContext.EpisodeID)
			if id == "" {
				return nil, BadAuthRequest("请指定要打开的集号或集 ID")
			}
			episode, err := repo.DramaEpisode(target.Project.ID, id)
			if err != nil {
				return nil, dramaLookupError(err)
			}
			destination.EpisodeID = episode.ID
		}
	} else if args.EpisodeID != "" || args.EpisodeNumber != nil {
		return nil, BadAuthRequest("作品级页面无需指定集")
	}
	return map[string]any{"destination": destination, "status": "requested"}, nil
}

type dramaStudioSettingsEdit struct {
	ProjectID string
	Revision  int64
	Settings  DramaSettings
	Preview   cloudAgentApprovalPreview
}

func cloudAgentDramaModels(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	var args struct {
		Capability string `json:"capability"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if !slices.Contains(dramaCapabilities, args.Capability) {
		return nil, BadAuthRequest("请选择文本、图片或视频能力")
	}
	target, err := cloudAgentDramaPageTarget(repo, userID, state.Request.PageContext, "", "")
	if err != nil {
		return nil, err
	}
	settings := parseDramaSettings(target.Production.SettingsJSON)
	options, unavailable, err := cloudAgentDramaPageService(repo, cloudAgentToolService(services)).dramaModelOptions(userID, args.Capability)
	if err != nil {
		return nil, err
	}
	available := make([]DramaModelOption, 0, len(options))
	for _, option := range options {
		if args.Capability == "video" && !dramaVideoOptionFits(option, settings) {
			reason := "当前作品需要尾帧续接，此模型适用于并行出片"
			if !slices.Contains(option.VideoRatios, settings.AspectRatio) {
				reason = "模型不支持作品画幅 " + settings.AspectRatio
			}
			unavailable = append(unavailable, DramaModelUnavailable{Choice: option.Choice, Reason: reason})
		} else {
			available = append(available, option)
		}
	}
	return map[string]any{"current": settings.Models.choice(args.Capability), "settingsRevision": target.Production.Revision, "aspectRatio": settings.AspectRatio, "videoContinuity": settings.VideoContinuity, "options": available, "unavailable": unavailable}, nil
}

func dramaAgentVideoChoice(studio *Service, userID string, raw json.RawMessage) (DramaModelChoice, error) {
	var ids struct {
		LogicalModelID string `json:"logicalModelId"`
		ChannelID      string `json:"channelId"`
		ModelKey       string `json:"modelKey"`
	}
	if err := decodeCloudAgentJSONObject(string(raw), &ids); err != nil {
		return DramaModelChoice{}, cloudAgentJSONArgumentError(err)
	}
	choice := DramaModelChoice{LogicalModelID: ids.LogicalModelID, ChannelID: ids.ChannelID, ModelKey: ids.ModelKey}
	if choice.Empty() || (ids.LogicalModelID != "" && (ids.ChannelID != "" || ids.ModelKey != "")) {
		return DramaModelChoice{}, BadAuthRequest("请使用目录中的一种完整模型标识")
	}
	option, err := studio.lookupDramaModelOption(userID, "video", choice)
	return option.Choice, err
}

func dramaApprovalModelLabel(choice DramaModelChoice) string {
	identity := choice.LogicalModelID
	if choice.ChannelID != "" {
		identity = choice.ChannelID + "/" + choice.ModelKey
	}
	return firstNonEmpty(strings.TrimSpace(strings.Join([]string{choice.Label, identity, choice.PriceLabel}, " ")), "未指定")
}

func prepareCloudAgentDramaSettings(repo *repository.Repository, userID string, page *CloudAgentPageContext, call cloudAgentCall, service *Service) (*dramaStudioSettingsEdit, error) {
	var args struct {
		ExpectedRevision *int64                     `json:"expectedRevision"`
		Fields           map[string]json.RawMessage `json:"fields"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if args.ExpectedRevision == nil || *args.ExpectedRevision < 0 || len(args.Fields) == 0 {
		return nil, BadAuthRequest("请先读取作品设置版本，并指定要修改的参数")
	}
	target, err := cloudAgentDramaPageTarget(repo, userID, page, "", "")
	if err != nil {
		return nil, err
	}
	if target.Production.Revision != *args.ExpectedRevision {
		return nil, dramaSettingsConflict()
	}
	settings := parseDramaSettings(target.Production.SettingsJSON)
	previousResolution := settings.VideoResolution
	names, changes := []string{}, []string{}
	for _, field := range dramaStudioParameters {
		raw, exists := args.Fields[field.name]
		if !exists {
			continue
		}
		before := field.value(&settings)
		if err := field.set(&settings, raw); err != nil {
			return nil, err
		}
		if after := field.value(&settings); before != after {
			names = append(names, field.label)
			changes = append(changes, fmt.Sprintf("%s　%v → %v", field.label, dramaSettingDisplay(before), dramaSettingDisplay(after)))
		}
		delete(args.Fields, field.name)
	}
	studio := cloudAgentDramaPageService(repo, service)
	if raw, ok := args.Fields["videoModel"]; ok {
		choice, err := dramaAgentVideoChoice(studio, userID, raw)
		if err != nil {
			return nil, err
		}
		if !dramaSameChoice(settings.Models.Video, choice) {
			names = append(names, "视频模型")
			changes = append(changes, "视频模型　"+dramaApprovalModelLabel(settings.Models.Video)+" → "+dramaApprovalModelLabel(choice))
			settings.Models.Video = choice
		}
		delete(args.Fields, "videoModel")
	}
	if len(args.Fields) > 0 {
		return nil, BadAuthRequest("包含制作台助手不支持的参数")
	}
	if len(changes) == 0 {
		return nil, BadAuthRequest("这些参数已经是指定值")
	}
	next, err := studio.prepareDramaSettings(userID, target.Production, settings)
	if err != nil {
		return nil, err
	}
	if settings.VideoResolution != previousResolution && settings.VideoResolution != "" {
		profile, err := studio.dramaVideoProfile(next.Models.Video)
		if err != nil {
			return nil, err
		}
		if profile.effectiveResolution(settings.VideoResolution) == "" {
			return nil, BadAuthRequest("当前视频模型不支持该分辨率，可在制作设置中查看可用档位")
		}
	}
	preview := cloudAgentApprovalPreview{Kind: "drama_settings", Title: "修改全剧制作参数", Description: "作用于整部作品的后续制作。模型价格为当前目录参考价，生成时依实际规格报价。运行中开启自动生成或提高并发可能继续消耗积分。", Items: []cloudAgentApprovalPreviewItem{{
		Operation: "update_drama_settings", NodeTitle: target.Project.Name, NodeTypeLabel: "作品设置", Fields: names, Details: changes, Summary: strings.Join(names, "、"),
	}}}
	return &dramaStudioSettingsEdit{ProjectID: target.Project.ID, Revision: target.Production.Revision, Settings: settings, Preview: preview}, nil
}

func dramaSettingDisplay(value any) any {
	labels := map[string]string{"": "模型默认", "manual": "手动放行", "auto": "自动", "sample": "先看样片", "every": "每集确认", "parallel": "并行出片", "tail_frame": "尾帧续接", "rapid": "极快", "fast": "快", "standard": "标准", "relaxed": "舒缓", "slow": "慢"}
	if key, ok := value.(string); ok {
		if label, found := labels[key]; found {
			return label
		}
	}
	return value
}

func previewCloudAgentDramaSettings(repo *repository.Repository, userID string, page *CloudAgentPageContext, call cloudAgentCall, service *Service) (cloudAgentApprovalPreview, error) {
	edit, err := prepareCloudAgentDramaSettings(repo, userID, page, call, service)
	if err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	return edit.Preview, nil
}

func applyCloudAgentDramaSettings(repo *repository.Repository, userID string, page *CloudAgentPageContext, call cloudAgentCall, service *Service) (any, error) {
	edit, err := prepareCloudAgentDramaSettings(repo, userID, page, call, service)
	if err != nil {
		return nil, err
	}
	applied, err := repo.UpdateDramaSettingsIfRevision(userID, edit.ProjectID, edit.Revision, map[string]any{"settings_json": encodeDramaSettings(edit.Settings)})
	if err != nil {
		return nil, err
	}
	if !applied {
		return nil, dramaSettingsConflict()
	}
	edit.Preview.Status = "applied"
	return map[string]any{"projectId": edit.ProjectID, "settingsRevision": edit.Revision + 1, "preview": edit.Preview}, nil
}
