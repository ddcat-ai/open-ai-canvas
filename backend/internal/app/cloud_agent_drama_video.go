package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type cloudAgentDramaVideoTarget struct {
	Kind         string `json:"kind"`
	EpisodeID    string `json:"episodeId,omitempty"`
	SegmentIndex *int   `json:"segmentIndex,omitempty"`
}

type cloudAgentDramaVideoBasis struct {
	Hash    string
	Binding map[string]any
	Summary string
}

func cloudAgentDramaVideoStateError(args *cloudAgentMediaArgs, reason, message string) error {
	return &cloudAgentMediaAdmissionError{error: &AppError{Status: 409, Code: 409, Reason: ErrorReason(reason), Message: message}, Reason: reason, NodeID: args.NodeID, ErrorClass: cloudAgentToolErrorAdmission, RequiredAction: "report_to_user"}
}

func cloudAgentDramaVideoTargetSchema() map[string]any {
	return map[string]any{
		"type": "object", "description": "短剧精修画布的视频目标。按原段试跑用 drama_segment，采用作品原文、模型、规格和有序参考。精修已投送的节点用 canvas_edit，保留画布编辑并核对项目参考，已有绑定可省略。用户另要独立画布视频才用 standalone",
		"properties": map[string]any{
			"kind":         map[string]any{"type": "string", "enum": []string{"drama_segment", "canvas_edit", "standalone"}},
			"episodeId":    map[string]any{"type": "string", "description": "剧情段所属集 ID"},
			"segmentIndex": map[string]any{"type": "integer", "minimum": 0, "description": "本集剧情段下标，从 0 开始"},
		}, "required": []string{"kind"}, "additionalProperties": false,
	}
}

func cloudAgentDramaReferenceNodeID(nodes map[string]map[string]any, kind, resourceID, preferred string, used []string) string {
	if resourceID == "" {
		return ""
	}
	selected := ""
	for id, node := range nodes {
		meta, _ := node["metadata"].(map[string]any)
		if node["type"] != kind || meta["storageKey"] != "resource:"+resourceID || slices.Contains(used, id) {
			continue
		}
		if id == preferred {
			return id
		}
		if selected == "" || id < selected {
			selected = id
		}
	}
	return selected
}

func cloudAgentResolveDramaVideo(repo *repository.Repository, canvas *model.CanvasProject, nodes map[string]map[string]any, args *cloudAgentMediaArgs) error {
	if args.Mode != "video" {
		if args.VideoTarget != nil {
			return cloudAgentFieldError("videoTarget", "invalid_value", "只有短剧精修画布的视频生成可以指定视频目标")
		}
		return nil
	}
	linked, err := dramaLinkedCanvas(repo, canvas)
	if err != nil {
		return err
	}
	if !linked {
		if args.VideoTarget != nil {
			return cloudAgentFieldError("videoTarget", "invalid_value", "当前画布未关联本账号的短剧作品")
		}
		return nil
	}
	bound, isBound := cloudAgentDramaRefOf(nodes[args.NodeID], nodes)
	if isBound && bound.Kind == "segment" {
		if bound.EpisodeID == "" || bound.SegmentIndex == nil {
			return cloudAgentFieldError("nodeId", "invalid_value", "剧情段节点的绑定不完整，请从精修画布左栏重新投送该段")
		}
		kind := "canvas_edit"
		if target := args.VideoTarget; target != nil {
			if (target.Kind != "drama_segment" && target.Kind != "canvas_edit") || (target.EpisodeID != "" && target.EpisodeID != bound.EpisodeID) || (target.SegmentIndex != nil && *target.SegmentIndex != *bound.SegmentIndex) {
				return cloudAgentFieldError("videoTarget", "conflict", "已有剧情段绑定，请使用节点所属的原段。独立视频须另建节点")
			}
			kind = target.Kind
		}
		args.VideoTarget = &cloudAgentDramaVideoTarget{Kind: kind, EpisodeID: bound.EpisodeID, SegmentIndex: bound.SegmentIndex}
	}
	target := args.VideoTarget
	if target == nil {
		return cloudAgentFieldError("videoTarget", "required", "此画布关联短剧。试跑已有剧情段须用 drama_get_context 精读该段，传 videoTarget.kind=drama_segment、episodeId 和从 0 开始的 segmentIndex。用户另要独立画布视频时才用 standalone")
	}
	if target.Kind == "standalone" && target.EpisodeID == "" && target.SegmentIndex == nil {
		return nil
	}
	canvasEdit := target.Kind == "canvas_edit" && isBound && bound.Kind == "segment"
	if (!canvasEdit && target.Kind != "drama_segment") || target.EpisodeID == "" || target.SegmentIndex == nil || *target.SegmentIndex < 0 {
		return cloudAgentFieldError("videoTarget", "invalid_value", "剧情段目标须提供本作品的 episodeId 与非负 segmentIndex，独立视频只传 kind=standalone")
	}
	detail, err := cloudAgentDramaPageService(repo, args.dramaService).DramaEpisodeDetail(canvas.UserID, canvas.ProjectID, target.EpisodeID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cloudAgentFieldError("videoTarget.episodeId", "not_found", "本作品中找不到这一集，请重新读取短剧目录")
	}
	if err != nil {
		return err
	}
	index := slices.IndexFunc(detail.Segments, func(segment DramaSegmentView) bool { return segment.Index == *target.SegmentIndex })
	if index == -1 || detail.Segments[index].ID == "" || (isBound && bound.Kind == "segment" && bound.ID != detail.Segments[index].ID) {
		return cloudAgentFieldError("videoTarget.segmentIndex", "not_found", "目标剧情段已变化，请重新读取本集或从精修画布左栏刷新该段")
	}
	return cloudAgentUseDramaVideoSegment(canvas.ProjectID, detail.Episode, detail.Segments[index], nodes, args)
}

func cloudAgentUseDramaVideoSegment(projectID string, episode model.DramaEpisode, segment DramaSegmentView, nodes map[string]map[string]any, args *cloudAgentMediaArgs) error {
	request := segment.Request
	exact := args.VideoTarget.Kind == "drama_segment"
	type input struct{ resourceID, kind, label string }
	var required []input
	var missing []string
	for _, reference := range request.References {
		label := reference.Label + "「" + reference.Name + "」"
		if !reference.Sent || reference.ResourceID == "" {
			missing = append(missing, label)
			continue
		}
		required = append(required, input{reference.ResourceID, "image", label})
	}
	if len(missing) > 0 {
		return cloudAgentDramaVideoStateError(args, "drama_reference_unavailable", "项目段声明的参考图尚不能随请求发送："+strings.Join(missing, "、")+"。请先补齐对应设定图或核对制作台参考设置，再从精修画布左栏投送剧情段。"+request.Warning)
	}
	if request.FirstFramePending {
		return cloudAgentDramaVideoStateError(args, "drama_first_frame_pending", "所选剧情段依赖上一段的尾帧，请在制作台先完成上一段")
	}
	if request.FirstFrameResourceID != "" {
		required = append(required, input{request.FirstFrameResourceID, "image", "上一段尾帧"})
	}
	for _, reference := range request.AudioReferences {
		if reference.Sent {
			required = append(required, input{reference.ResourceID, "audio", reference.Label + "「" + reference.Name + "」"})
		}
	}
	if exact && (len(request.UnknownReferences) > 0 || strings.TrimSpace(segment.VideoPrompt) == "") {
		return cloudAgentDramaVideoStateError(args, "drama_prompt_unavailable", "请先在制作台补齐本段视频提示词并核对参考编号，再按原段试跑")
	}
	if exact && (len(args.ReferenceTransientIDs) > 0 || args.SourceNodeID != "" || args.VideoEndFrameNodeID != "" || args.ConfigurationChange != nil) {
		return cloudAgentFieldError("videoTarget", "invalid_combination", "按项目原段试跑会采用既有提示词、首帧和参考。额外素材请先在制作台调整或另建独立视频")
	}
	selected := make([]string, 0, len(required))
	var labels []string
	startFrame := ""
	for position, ref := range required {
		preferred := ""
		if position < len(args.ReferenceNodeIDs) {
			preferred = args.ReferenceNodeIDs[position]
		}
		id := cloudAgentDramaReferenceNodeID(nodes, ref.kind, ref.resourceID, preferred, selected)
		if id == "" {
			missing = append(missing, ref.label)
			continue
		}
		selected = append(selected, id)
		labels = append(labels, ref.label)
		if ref.resourceID == request.FirstFrameResourceID && ref.label == "上一段尾帧" && !request.TailFrameAsReference {
			startFrame = id
		}
	}
	if len(missing) > 0 {
		return cloudAgentDramaVideoStateError(args, "drama_reference_not_on_canvas", "项目参考尚未投送到当前画布："+strings.Join(missing, "、")+"。请从精修画布左栏把该剧情段和所需素材投送到画布，再使用已就绪的节点")
	}
	if (len(args.ReferenceNodeIDs) > 0 && !slices.Equal(args.ReferenceNodeIDs, selected)) || (args.VideoStartFrameNodeID != "" && args.VideoStartFrameNodeID != startFrame) {
		return cloudAgentFieldError("referenceNodeIds", "conflict", "提供的参考与项目段的真实资源、编号或首帧不一致。请精读原段并让服务端按真实顺序取图")
	}
	dependencies := map[string]any{"kind": args.VideoTarget.Kind, "segmentId": segment.ID, "images": request.References, "audios": request.AudioReferences, "firstFrame": request.FirstFrameResourceID, "tailFrameAsReference": request.TailFrameAsReference}
	if exact {
		if segment.VideoModel.Empty() || request.Seconds <= 0 || (request.Size == "" && request.Resolution == "") {
			return cloudAgentDramaVideoStateError(args, "drama_spec_unavailable", "本段视频模型、画幅或时长不可用，请核对制作台的生成依据。"+request.Warning)
		}
		dependencies["prompt"], dependencies["header"] = segment.VideoPrompt, request.Header
		dependencies["model"], dependencies["seconds"], dependencies["size"], dependencies["resolution"], dependencies["generateAudio"] = segment.VideoModel, request.Seconds, request.Size, request.Resolution, request.GenerateAudio
	}
	basis := creationHash(dependencies)
	if (args.dramaVideo != nil && args.dramaVideo.Hash != basis) || (args.Prepared != nil && args.Prepared.DramaVideoHash != basis) {
		return creationConflict("项目剧情段提示词或参考已变化，请重新读取并审批本段")
	}
	if exact && args.dramaVideo == nil && args.Prepared == nil {
		args.Prompt = strings.TrimSpace(strings.TrimSpace(request.Header) + "\n\n" + segment.VideoPrompt)
		args.LogicalModelID, args.ChannelID, args.ChannelModelKey = segment.VideoModel.LogicalModelID, segment.VideoModel.ChannelID, segment.VideoModel.ModelKey
		args.Duration, args.Size, args.Quality, args.VideoGenerateAudio = request.Seconds, request.Size, request.Resolution, &request.GenerateAudio
	} else if !exact && strings.TrimSpace(args.Prompt) == "" {
		args.Prompt = cloudAgentMediaBatchNodePrompt(nodes[args.NodeID])
	}
	args.ReferenceNodeIDs, args.VideoStartFrameNodeID = selected, startFrame
	binding := map[string]any{"projectId": projectID, "kind": "segment", "id": segment.ID, "episodeId": episode.ID, "segmentIndex": segment.Index}
	if segment.VideoResourceID != "" {
		binding["baseResourceId"] = segment.VideoResourceID
	}
	references := strings.Join(labels, "、")
	if references == "" {
		references = "项目段原本没有媒体参考"
	}
	mode := "采用画布精修设置"
	if exact {
		mode = "采用原段提示词和制作规格"
	}
	args.dramaVideo = &cloudAgentDramaVideoBasis{Hash: basis, Binding: binding, Summary: fmt.Sprintf("项目第%d集第%d段《%s》，%s，%s", episode.Number, segment.Index+1, segment.Title, mode, references)}
	return nil
}

func (args cloudAgentMediaArgs) dramaVideoApprovalLabel() string {
	if args.dramaVideo != nil {
		return args.dramaVideo.Summary
	}
	if args.VideoTarget != nil && args.VideoTarget.Kind == "standalone" {
		return "独立画布视频，未继承项目剧情段的提示词和参考，结果仅保留在画布"
	}
	return ""
}
