package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

const dramaTailReferenceHeader = "以上一段尾帧作为本段的开场参考。"
const dramaTailReferenceLabel = "参考图0"

type dramaRevisionPayload struct {
	Revision          int64  `json:"revision"`
	NovelDialogueMode string `json:"novelDialogueMode,omitempty"`
	TimingFailed      bool   `json:"timingFailed,omitempty"`
	Seconds           int    `json:"seconds,omitempty"`
	ContentDurationMs int64  `json:"contentDurationMs,omitempty"`
	// MaxChars 是本次撰稿的实际正文上限，已扣除请求头并受制作台字数上限约束。
	MaxChars int `json:"maxChars,omitempty"`
	// Condensed 是本次撰写已做的自动精简次数。
	Condensed          int                       `json:"condensed,omitempty"`
	JSONRepaired       int                       `json:"jsonRepaired,omitempty"`
	SafeRewritten      int                       `json:"safeRewritten,omitempty"`
	SafeRewritePrompt  string                    `json:"safeRewritePrompt,omitempty"`
	SafeRewriting      bool                      `json:"safeRewriting,omitempty"`
	KeyframePending    bool                      `json:"keyframePending,omitempty"`
	KeyframeSkipped    bool                      `json:"keyframeSkipped,omitempty"`
	KeyframeResourceID string                    `json:"keyframeResourceId,omitempty"`
	ForceThinkingOff   bool                      `json:"forceThinkingOff,omitempty"`
	UseFallbackModel   bool                      `json:"useFallbackModel,omitempty"`
	QCRetries          int                       `json:"qcRetries,omitempty"`
	ReplayOnly         bool                      `json:"replayOnly,omitempty"`
	Rewrite            *dramaRewriteSteps        `json:"rewrite,omitempty"`
	PreviousWork       *dramaPreviousSegmentWork `json:"previousWork,omitempty"`
}

type dramaPreviousSegmentWork struct {
	Status         string  `json:"status,omitempty"`
	Error          string  `json:"error,omitempty"`
	VideoModelJSON *string `json:"videoModelJson,omitempty"`
}

func encodeDramaRevision(revision int64) string {
	b, _ := json.Marshal(dramaRevisionPayload{Revision: revision})
	return string(b)
}

func dramaPromptReady(segment model.DramaSegment) bool {
	if segment.PromptStatus == model.DramaPromptConflict || segment.PromptStatus == model.DramaPromptReview {
		return false
	}
	return (strings.TrimSpace(segment.VideoPromptOverride) != "" && (segment.PromptStatus == model.DramaMediaReady || segment.PromptStatus == model.DramaMediaStale)) || (segment.PromptStatus == model.DramaMediaReady && strings.TrimSpace(segment.VideoPrompt) != "")
}

func dramaSegmentVideoDone(segment model.DramaSegment) bool {
	return segment.VideoStatus == model.DramaMediaReady && segment.VideoResourceID != "" && segment.TailFrameResourceID != ""
}

func dramaSceneCut(shots []model.DramaShot, position int) bool {
	current := shots[position]
	currentScene := production.ShotScene{Name: current.Scene, CastID: current.SceneCastID, Transition: current.Transition}
	var previousScene production.ShotScene
	for index := position - 1; index >= 0; index-- {
		previous := shots[index]
		previousScene = production.ShotScene{Name: previous.Scene, CastID: previous.SceneCastID}
		if previousScene.HasLocation() {
			break
		}
	}
	return currentScene.CutsAfter(previousScene)
}

// 同场续接遇换场可独立起拍；用户指定逐段续接时必须保留跨场匹配。
func dramaContinuitySource(settings DramaSettings, previous *model.DramaSegment, sceneCut bool) *model.DramaSegment {
	if settings.parallelVideo() || sceneCut && settings.VideoContinuity == DramaContinuityScene {
		return nil
	}
	return previous
}

// dramaVideoWaitReason 说明第 index 段视频为何还不能提交；空串表示调度会提交它。调度与详情页共用。
func dramaVideoWaitReason(settings DramaSettings, p *model.DramaProduction, e *model.DramaEpisode, segments []model.DramaSegment, index int, shots []model.DramaShot, lookup func(string) (model.DramaCast, bool), extractPending, scoped bool) string {
	if wait := dramaProductionWait(p); !scoped && wait != "" {
		return wait
	}
	switch {
	case e.Stage == model.DramaEpisodeQueued || e.Stage == model.DramaEpisodeScript:
		return "等待本集剧本完成"
	case e.RewriteReviewRequired:
		return "等待确认本集重写后的全部提示词"
	case !scoped && segments[index].VideoStatus != model.DramaMediaQueued && dramaMediaHeld(settings, e):
		return "本集尚未放行生图"
	case settings.ReviewMode == DramaReviewSample && !p.SampleApproved && e.Number != 1:
		return "等待确认第 1 集样片"
	}
	if index > 0 && !settings.parallelVideo() && !dramaSegmentVideoDone(segments[index-1]) {
		start := slices.IndexFunc(shots, func(shot model.DramaShot) bool { return shot.SegmentIndex == segments[index].SegmentIndex })
		sceneCut := start > 0 && dramaSceneCut(shots, start)
		if dramaContinuitySource(settings, &segments[index-1], sceneCut) != nil {
			return "等待上一段视频生成（需要正片尾帧）"
		}
	}
	if !dramaPromptReady(segments[index]) {
		return "等待本段视频提示词撰写完成"
	}
	if extractPending {
		if p.Status == model.DramaStatusPaused {
			return "等待本集新增设定补全，尚未派发的补全作业需点“继续制作”后启动"
		}
		return "等待补全后出现角色、道具或场景的外貌"
	}
	// 核心角色防静默降级开关：主角/核心人物参考图失败时不退回纯文字硬拍，避免换脸废片。
	if settings.StrictCastReferences {
		if failedCore := dramaFailedCoreCharacters(segments[index].SegmentIndex, shots, lookup); len(failedCore) > 0 {
			return "等待主角参考图就绪：" + strings.Join(failedCore, "、")
		}
	}
	// 未生成的参考图在自动生图或已放行、且已有外貌依据时会被调度排队，同样要等。
	// 没有外貌的后出现设定不会自动生图，不能一直卡住出片。
	if names := dramaReferencesInProgress(segments[index].SegmentIndex, shots, lookup, settings, p); len(names) > 0 {
		return "等待参考图生成：" + strings.Join(names, "、")
	}
	return ""
}

// dramaReferencesInProgress 返回本段引用、仍在生成的参考图名称。等它们能提升角色一致性；
// 失败、锁定或从未请求的参考图不再等待，提交时改用文字设定（见 prepareDramaSegment）。
func dramaReferencesInProgress(segmentIndex int, shots []model.DramaShot, lookup func(string) (model.DramaCast, bool), settings DramaSettings, p *model.DramaProduction) []string {
	names := []string{}
	seen := map[string]bool{}
	for _, shot := range shots {
		if shot.SegmentIndex != segmentIndex {
			continue
		}
		for _, id := range dramaShotCastIDs(shot) {
			cast, ok := lookup(id)
			if !ok || seen[id] || cast.Locked {
				continue
			}
			seen[id] = true
			if !dramaCastImageRequested(cast, settings, p) && !(cast.ImageStatus == model.DramaMediaRunning && dramaCastHasImageBrief(cast)) {
				continue
			}
			name := cast.Name
			if cast.ParentID != "" && strings.TrimSpace(cast.LookName) != "" {
				name = cast.Name + "·" + cast.LookName
			}
			if p.Status == model.DramaStatusPaused && cast.ImageStatus == model.DramaMediaQueued {
				name += "（排队已暂停，点“继续制作”后启动）"
			}
			names = append(names, name)
		}
	}
	return names
}

func dramaCoreCharacterFailed(cast model.DramaCast) bool {
	return !cast.Locked && cast.Kind == "character" && cast.ParentID == "" &&
		cast.ImageStatus == model.DramaMediaFailed && dramaCastHasImageBrief(cast)
}

func dramaFailedCoreCharacters(segmentIndex int, shots []model.DramaShot, lookup func(string) (model.DramaCast, bool)) []string {
	var names []string
	seen := map[string]bool{}
	for _, shot := range shots {
		if shot.SegmentIndex != segmentIndex {
			continue
		}
		for _, id := range dramaShotCastIDs(shot) {
			if seen[id] {
				continue
			}
			seen[id] = true
			if cast, ok := lookup(id); ok && dramaCoreCharacterFailed(cast) {
				names = append(names, cast.Name)
			}
		}
	}
	return names
}

func segmentVideoChoice(segment model.DramaSegment, fallback DramaModelChoice) DramaModelChoice {
	var choice DramaModelChoice
	if json.Unmarshal([]byte(segment.VideoModelJSON), &choice) == nil && !choice.Empty() {
		return choice
	}
	return fallback
}

type dramaResourceLookup func(string) (*model.Resource, error)

type dramaSegmentPreparation struct {
	referencesOnly bool
	videoProfile   func(DramaModelChoice) (dramaVideoProfile, error)
	resource       dramaResourceLookup
	speakerIndex   *production.CastIndex
}

func (d dramaSegmentDraft) requestSeconds(settings DramaSettings, model production.DurationOptions) (int, error) {
	limits := settings.Storyboard.SegmentLimits(model)
	if d.passthrough {
		limits = production.SegmentLimits{}
	}
	return limits.RequestSeconds(d.view.DurationMs, model)
}

func (s *Service) prepareDramaSegment(settings DramaSettings, draft dramaSegmentDraft, segment model.DramaSegment, previous *model.DramaSegment, casts map[string]model.DramaCast) (DramaSegmentRequest, []any, []any, error) {
	preparation := dramaSegmentPreparation{videoProfile: s.dramaVideoProfile, resource: s.repo.Resource, speakerIndex: dramaSpeakerIndex(casts)}
	return preparation.prepare(settings, draft, segment, previous, casts)
}

// prepareDramaSegment is shared by the request preview and provider submission.
// Logical reference numbering stays stable for editing; the provider compiles it against the actual payload.
// 返回值依次是请求预演、随请求发送的参考图与参考音频（任务输入的媒体项）。
func (preparation dramaSegmentPreparation) prepare(settings DramaSettings, draft dramaSegmentDraft, segment model.DramaSegment, previous *model.DramaSegment, casts map[string]model.DramaCast) (DramaSegmentRequest, []any, []any, error) {
	previous = dramaContinuitySource(settings, previous, draft.input.NewScene)
	profile, err := preparation.videoProfile(segmentVideoChoice(segment, settings.Models.Video))
	if err != nil {
		// 视频模型不可用时详情页仍展示本段并给出 Warning；数组字段必须是 []，null 会让制作台渲染参考图时崩溃。
		return DramaSegmentRequest{AspectRatio: settings.AspectRatio, References: []DramaSegmentReference{}, AudioReferences: []DramaSegmentAudioReference{}}, nil, nil, fmt.Errorf("resolve segment %d video profile: %w", segment.SegmentIndex, err)
	}
	screen := profile.screen(settings.AspectRatio, profile.effectiveResolution(settings.VideoResolution))
	request, err := buildSegmentVideoRequest(settings, profile, draft, segment, screen)
	if err != nil {
		return request, nil, nil, err
	}
	header := []string{production.SegmentSoundDirection(request.GenerateAudio, settings.SoundMode)}
	if draft.input.WorldDirection != "" {
		header = append(header, "【作品世界锚卡】\n"+draft.input.WorldDirection)
	}
	header, refs, tailOnly, err := preparation.applySegmentContinuity(settings, profile, draft, previous, casts, &request, header)
	if err != nil {
		return request, nil, nil, err
	}
	header, refs, missing, overflow, err := preparation.attachSegmentReferences(settings, profile, draft, casts, &request, header, refs, previous != nil, tailOnly)
	if err != nil {
		return request, nil, nil, err
	}
	if preparation.referencesOnly {
		return request, refs, nil, nil
	}
	audios, header, err := preparation.attachSegmentAudio(profile, draft, segment, casts, &request, header, len(refs) > 0)
	if err != nil {
		return request, nil, nil, err
	}
	finalizeSegmentHeader(settings, draft, &request, header, missing, overflow)
	if err := validateSegmentPromptBody(profile, draft, segment, &request, screen, tailOnly, len(refs)); err != nil {
		return request, refs, audios, err
	}
	return request, refs, audios, nil
}

func buildSegmentVideoRequest(settings DramaSettings, profile dramaVideoProfile, draft dramaSegmentDraft, segment model.DramaSegment, screen dramaVideoScreen) (DramaSegmentRequest, error) {
	request := DramaSegmentRequest{MaxVideoSeconds: profile.maxSeconds(), AspectRatio: settings.AspectRatio, Size: screen.Size, Resolution: screen.Resolution, PromptMaxChars: profile.PromptMaxChars, GenerateAudio: profile.GenerateAudio, References: []DramaSegmentReference{}, AudioReferences: []DramaSegmentAudioReference{}, ModelMaxAudios: profile.MaxAudios}
	if draft.view.DurationMs > int64(request.MaxVideoSeconds)*1000 {
		return request, errors.New("剧情段超过所选视频模型的时长上限，请调整分镜时长或重新改编")
	}
	seconds, err := draft.requestSeconds(settings, profile.Durations)
	if err != nil {
		return request, fmt.Errorf("resolve segment %d video seconds: %w", segment.SegmentIndex, err)
	}
	request.Seconds = seconds
	if profile.video != nil {
		if err := dramaSegmentDurationError(segment.SegmentIndex, request.Seconds, profile.video.Duration); err != nil {
			return request, err
		}
	}
	request.GenerateAudio = settings.generateAudio(profile.GenerateAudio)
	return request, nil
}

func (preparation dramaSegmentPreparation) applySegmentContinuity(settings DramaSettings, profile dramaVideoProfile, draft dramaSegmentDraft, previous *model.DramaSegment, casts map[string]model.DramaCast, request *DramaSegmentRequest, header []string) ([]string, []any, bool, error) {
	refs := []any{}
	tailMode := profile.tailFrameMode()
	if previous != nil {
		if issue := profile.continuityIssue(settings); issue != "" {
			request.Warning = issue
			return nil, nil, false, errors.New(issue)
		}
		canSendReferenceImages := tailMode == protocol.DramaTailFrameReference && profile.video.maxImagesFor("reference_to_video") > 1 &&
			slices.ContainsFunc(draft.view.Request.References, func(ref DramaSegmentReference) bool {
				cast := casts[ref.CastID]
				return ref.CastID == "" || cast.ImageStatus == model.DramaMediaReady && cast.ImageResourceID != ""
			})
		request.Operation = profile.tailFrameOperation(canSendReferenceImages)
		request.TailFrameAsReference = request.Operation == "reference_to_video" && tailMode == protocol.DramaTailFrameReference
		role := "first_frame"
		if request.TailFrameAsReference {
			role = "reference_image"
			header = append(header, dramaTailReferenceHeader)
		} else {
			header = append(header, "首帧图为上一段正片的尾帧。")
		}
		request.FirstFramePending = previous.VideoStatus != model.DramaMediaReady || previous.TailFrameResourceID == ""
		if !request.FirstFramePending {
			request.FirstFrameResourceID = previous.TailFrameResourceID
			ref, err := preparation.resource.imageReference(previous.TailFrameResourceID, "first-frame", role)
			if err != nil {
				return nil, nil, false, fmt.Errorf("resolve tail frame reference: %w", err)
			}
			refs = append(refs, ref)
		}
	} else if profile.supports("reference_to_video") {
		request.Operation = "reference_to_video"
	} else {
		request.Operation = "text_to_video"
	}
	if !profile.supports(request.Operation) {
		return nil, nil, false, fmt.Errorf("所选模型不支持本段所需的 %s", request.Operation)
	}
	tailOnly := previous != nil && request.Operation == "image_to_video" &&
		(tailMode == protocol.DramaTailFrameReference || tailMode == protocol.DramaTailFrameOmni)
	return header, refs, tailOnly, nil
}

func (preparation dramaSegmentPreparation) attachSegmentReferences(settings DramaSettings, profile dramaVideoProfile, draft dramaSegmentDraft, casts map[string]model.DramaCast, request *DramaSegmentRequest, header []string, refs []any, hasPrevious bool, tailOnly bool) ([]string, []any, []string, []string, error) {
	request.ModelMaxImages = profile.video.maxImagesFor(request.Operation)
	request.ReferenceAttachmentsOnly = profile.video.attachmentsOnly
	if tailOnly {
		request.ModelMaxImages = min(request.ModelMaxImages, 1)
	}
	capacity := request.ModelMaxImages
	if hasPrevious {
		capacity--
	}
	if request.Operation == "text_to_video" {
		capacity = 0
	}
	settingLimited := settings.ReferenceLimit > 0 && settings.ReferenceLimit < capacity
	if settingLimited {
		capacity = settings.ReferenceLimit
	}
	request.ReferenceCapacity = max(capacity, 0)
	if request.Operation == "text_to_video" && len(draft.view.Request.References) > 0 {
		request.Warning = "所选视频模型不支持参考图生视频，本段按文生视频生成，人物、道具与场景只按文字设定"
	}
	// 没随请求发送的参考图按原因分开列出：未就绪的点名，超出上限的说明是哪种上限。
	var missing, overflow []string
	for _, reference := range draft.view.Request.References {
		mediaName := reference.Label
		headerLine := reference.Label + "：" + reference.Name
		if request.ReferenceAttachmentsOnly {
			mediaName = reference.Name
			headerLine = "随附参考图：" + reference.Name
		}
		if reference.CastID == "" {
			resource, err := preparation.resource(reference.ResourceID)
			if err != nil {
				return nil, nil, nil, nil, fmt.Errorf("resolve custom reference: %w", err)
			}
			if resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
				return nil, nil, nil, nil, errors.New("自定义参考图片已不可用，请移除后重新添加")
			}
			reference.Sent = capacity > 0
			if reference.Sent {
				ref, err := dramaImageReference(resource, mediaName, "")
				if err != nil {
					return nil, nil, nil, nil, fmt.Errorf("build custom reference: %w", err)
				}
				ref["id"] = dramaReferenceMediaID(reference)
				refs = append(refs, ref)
				capacity--
				header = append(header, headerLine)
			} else {
				header = append(header, "资产“"+reference.Name+"”未附图")
				if settingLimited {
					request.ReferenceLimited = true
				} else {
					overflow = append(overflow, reference.Label+" "+reference.Name)
				}
			}
			request.References = append(request.References, reference)
			continue
		}
		cast, exists := casts[reference.CastID]
		if !exists {
			return nil, nil, nil, nil, errors.New("剧情段引用的设定不存在")
		}
		reference.ResourceID = cast.ImageResourceID
		reference.Sent = capacity > 0 && cast.ImageStatus == model.DramaMediaReady && cast.ImageResourceID != ""
		if reference.Sent {
			ref, err := preparation.resource.imageReference(cast.ImageResourceID, mediaName, "")
			if err != nil {
				return nil, nil, nil, nil, fmt.Errorf("resolve cast reference: %w", err)
			}
			ref["id"] = dramaReferenceMediaID(reference)
			refs = append(refs, ref)
			capacity--
			if cast.Locked {
				// 用户锁定（含上传）的形象是硬约束，文字设定与图片冲突时以图片为准。
				headerLine += "（已锁定形象：" + map[string]string{"character": "五官、发型、服装", "prop": "外形、材质、颜色", "scene": "空间布局、陈设、光线"}[cast.Kind] + "必须与此图一致，文字描述与图片不符时以图片为准）"
			}
			header = append(header, headerLine)
		} else {
			header = append(header, "资产“"+reference.Name+"”未附图，请依据文字设定："+firstNonEmpty(cast.Appearance, cast.Description))
			ready := cast.ImageStatus == model.DramaMediaReady && cast.ImageResourceID != ""
			switch {
			case !ready:
				missing = append(missing, reference.Label+" "+reference.Name+"（"+dramaCastImageState(cast)+"）")
			case settingLimited:
				request.ReferenceLimited = true
			default:
				overflow = append(overflow, reference.Label+" "+reference.Name)
			}
		}
		request.References = append(request.References, reference)
	}
	if !request.ReferenceAttachmentsOnly && slices.ContainsFunc(request.References, func(ref DramaSegmentReference) bool { return ref.Sent }) {
		if err := profile.video.referenceContract.CheckNumbering(profile.video.providerID, profile.video.providerModel); err != nil {
			request.ReferenceCapacity = 0
			for index := range request.References {
				request.References[index].Sent = false
			}
			request.Warning = err.Error()
			return nil, nil, nil, nil, err
		}
	}
	return header, refs, missing, overflow, nil
}

func (preparation dramaSegmentPreparation) attachSegmentAudio(profile dramaVideoProfile, draft dramaSegmentDraft, segment model.DramaSegment, casts map[string]model.DramaCast, request *DramaSegmentRequest, header []string, hasImageRefs bool) ([]any, []string, error) {
	audios, err := preparation.audioReferences(request, profile, draft.shots, casts, hasImageRefs, segment.AudioCastIDsJSON)
	if err != nil {
		return nil, nil, fmt.Errorf("prepare segment %d audio references: %w", segment.SegmentIndex, err)
	}
	for _, reference := range request.AudioReferences {
		if reference.Sent {
			line := reference.Label + "：" + reference.Name
			if request.GenerateAudio {
				line += "的声音（本段对白的音色、语气与说话方式以此为准）"
			} else {
				line += "的口型节奏参考，成片静音"
			}
			header = append(header, line)
		}
	}
	return audios, header, nil
}

func finalizeSegmentHeader(settings DramaSettings, draft dramaSegmentDraft, request *DramaSegmentRequest, header []string, missing, overflow []string) {
	if request.Warning == "" {
		notes := []string{}
		if len(missing) > 0 {
			notes = append(notes, "参考图未就绪，本段按文字设定生成："+strings.Join(missing, "、")+"；重新生成参考图后再生成本段，形象更一致")
		}
		if request.ReferenceLimited {
			notes = append(notes, fmt.Sprintf("本段引用 %d 个设定，按每段最多 %d 张参考图发送，其余按文字设定；可在生成依据里手动调整", len(draft.view.Request.References), settings.ReferenceLimit))
		}
		if len(overflow) > 0 {
			notes = append(notes, fmt.Sprintf("超出视频模型参考图上限（%d 张，含首帧），按文字设定生成：%s", request.ModelMaxImages, strings.Join(overflow, "、")))
		}
		request.Warning = strings.Join(notes, "；")
	}
	request.Header = strings.Join(header, "\n")
}

func validateSegmentPromptBody(profile dramaVideoProfile, draft dramaSegmentDraft, segment model.DramaSegment, request *DramaSegmentRequest, screen dramaVideoScreen, tailOnly bool, refCount int) error {
	// 正文里的“参考图N”必须对应本段的参考图；换参考图后手写的提示词可能还留着旧编号。
	body := firstNonEmpty(segment.VideoPromptOverride, segment.VideoPrompt)
	draft.input.GenerateAudio = request.GenerateAudio
	request.ReviewNotes = production.SegmentReviewNotes(draft.input, body, draft.world.ForbiddenElements, draft.world.AllowedExceptions)
	missingDialogue := ""
	if body != "" {
		missingDialogue = production.SegmentDialogueIssue(draft.input.Shots, body)
		if missingDialogue != "" {
			request.ReviewNotes = append(request.ReviewNotes, missingDialogue)
		}
	}
	if unknown := production.UnknownReferenceTokens(body, len(request.References)); len(unknown) > 0 {
		request.UnknownReferences = unknown
		if request.ReferenceAttachmentsOnly {
			err := dramaAttachmentNumberingError(profile.video.providerID, unknown)
			request.Warning = err.Error()
			return err
		}
		request.Warning = fmt.Sprintf("提示词里的 %s 不是本段的参考图（本段共 %d 张），生成前请改成正确的编号", strings.Join(unknown, "、"), len(request.References))
	}
	used := make(map[string]bool)
	for _, label := range dramaPromptReferenceLabels(body) {
		used[label] = true
	}
	var unsent, unnumbered []string
	for _, reference := range request.References {
		if !used[reference.Label] {
			continue
		}
		name := reference.Label + "（" + reference.Name + "）"
		if !reference.Sent {
			unsent = append(unsent, name)
		} else if request.ReferenceAttachmentsOnly {
			unnumbered = append(unnumbered, name)
		}
	}
	if len(unsent) > 0 {
		request.Warning = "提示词引用的 " + strings.Join(unsent, "、") + " 未附图，无法对应模型图片；请补齐图片、调整参考图上限或修改正文中的引用后再生成"
		if tailOnly {
			request.Warning = "所选模型在尾帧续接时只能使用上一段尾帧，正文仍引用 " + strings.Join(unsent, "、") + "。请调整引用、改用并行出片或换用支持混合参考的模型"
		}
		return errors.New(request.Warning)
	}
	if len(unnumbered) > 0 {
		err := dramaAttachmentNumberingError(profile.video.providerID, unnumbered)
		request.Warning = err.Error()
		return err
	}
	// 给不出作品画幅时不提交：上游会按自己的默认画幅（多为横屏）出片，花了钱也用不上。
	if screen.Issue != "" {
		return errors.New(screen.Issue)
	}
	// 强制参考图的模型（如只做参考图生视频）：本段发不出这么多张时准入必然拒收，预演先说明，不提交。
	sent := refCount
	if request.FirstFramePending {
		sent++ // 上一段尾帧就绪后作为首帧发送
	}
	if sent < profile.MinImages {
		return fmt.Errorf("所选视频模型至少需要 %d 张参考图，本段只能发送 %d 张；请为本段补充已生成参考图的设定，或换用不强制参考图的视频模型", profile.MinImages, sent)
	}
	if missingDialogue != "" && strings.TrimSpace(segment.VideoPromptOverride) == "" {
		prompt := request.submissionPrompt(segment, map[string]any{})
		if request.PromptMaxChars <= 0 || utf8.RuneCountInString(prompt) <= request.PromptMaxChars {
			return fmt.Errorf("%s。请恢复定稿台词，或核对后保存导演手写稿", missingDialogue)
		}
	}
	return nil
}

// audioReferences 按对白或段级指定选择角色声音（造型归到所属角色），
// 能发送的写成“参考音频N”并返回任务输入的媒体项。只在参考图生视频时发送：上游要求参考音频与至少一张参考图同时提供，
// 以上一段尾帧作首帧的段不混用参考素材。没能发送的写明原因，该角色的对白按声线描述生成。
func (preparation dramaSegmentPreparation) audioReferences(request *DramaSegmentRequest, profile dramaVideoProfile, shots []model.DramaShot, casts map[string]model.DramaCast, hasImages bool, audioIDsJSON string) ([]any, error) {
	speakers, err := dramaSegmentAudioSpeakers(shots, casts, preparation.speakerIndex, audioIDsJSON)
	if err != nil {
		return nil, err
	}
	media := []any{}
	var totalAudioMs int64
	for _, cast := range speakers {
		reference := DramaSegmentAudioReference{CastID: cast.ID, Name: cast.Name, ResourceID: cast.VoiceSampleResourceID}
		switch {
		case cast.VoiceSampleResourceID == "":
			reference.Note = "角色尚未绑定声音样本"
		case profile.MaxAudios <= 0:
			reference.Note = "所选视频模型不支持参考音频"
		case request.Operation == "image_to_video":
			reference.Note = "当前模型用尾帧作首帧时不能附带音色。可改用支持图音多参的并行出片，或在剪辑中放置独立配音"
		case request.Operation != "reference_to_video":
			reference.Note = "本段按文生视频生成，不能附带参考音频"
		case !hasImages:
			reference.Note = "本段没有可发送的参考图，参考音频需要与参考图一起发送"
		case len(media) >= profile.MaxAudios:
			reference.Note = fmt.Sprintf("超出视频模型参考音频上限（%d 段）", profile.MaxAudios)
		default:
			resource, err := preparation.resource(cast.VoiceSampleResourceID)
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, err
			}
			switch {
			case resource == nil || resource.Status != model.ResourceStatusReady || resource.Kind != "audio":
				reference.Note = "声音样本已不可用，请重新指定"
			case !addReferenceDuration(&totalAudioMs, resource.DurationMs, profile.MaxTotalAudioDuration):
				reference.Note = fmt.Sprintf("加入该声音样本后，参考音频总时长超过 %d 秒，请换一段更短的样本", *profile.MaxTotalAudioDuration)
			default:
				reference.Sent = true
				reference.Label = fmt.Sprintf("参考音频%d", len(media)+1)
				media = append(media, map[string]any{"id": reference.Label, "name": reference.Label, "type": resource.MimeType, "mimeType": resource.MimeType, "storageKey": "resource:" + resource.ID, "bytes": resource.Size, "durationMs": resource.DurationMs})
			}
		}
		request.AudioReferences = append(request.AudioReferences, reference)
	}
	return media, nil
}

func dramaSpeakerIndex(casts map[string]model.DramaCast) *production.CastIndex {
	index := production.NewCastIndex()
	for _, cast := range casts {
		if cast.Kind == "character" && cast.ParentID == "" {
			index.Add(cast.ID, append([]string{cast.Name}, decodeStringList(cast.AliasesJSON)...)...)
		}
	}
	return index
}

func dramaSegmentAudioSpeakers(shots []model.DramaShot, casts map[string]model.DramaCast, index *production.CastIndex, audioIDsJSON string) ([]model.DramaCast, error) {
	if strings.TrimSpace(audioIDsJSON) != "" {
		var speakers []model.DramaCast
		for _, id := range decodeStringList(audioIDsJSON) {
			cast, ok := casts[id]
			if !ok || cast.Kind != "character" || cast.ParentID != "" {
				return nil, errors.New("参考音色角色已不存在，请重新选择")
			}
			speakers = append(speakers, cast)
		}
		return speakers, nil
	}
	result := []model.DramaCast{}
	seen := map[string]bool{}
	for _, shot := range shots {
		if strings.TrimSpace(shot.Dialogue) == "" || production.IsNarrator(shot.Speaker) {
			continue
		}
		id, ok := index.Lookup(shot.Speaker)
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		if cast := casts[id]; cast.VoiceSampleResourceID != "" {
			result = append(result, cast)
		}
	}
	return result, nil
}

// dramaSegmentDurationError 用任务准入同一份时长合同核对取整后的秒数：不被接受时点名段号、秒数与可选范围，
// 而不是提交后才收到泛化的拒绝。segmentIndex 从 0 开始。
func dramaSegmentDurationError(segmentIndex int, seconds int, duration VideoDurationConfig) error {
	if videoDurationAllowed(duration, seconds) {
		return nil
	}
	return fmt.Errorf("第 %d 段需要 %d 秒，所选模型只支持 %s；请调整分镜时长或换用其他视频模型", segmentIndex+1, seconds, videoDurationSupportLabel(duration))
}

// dramaCastImageState 是没能随请求发送的参考图当前状态，写进段视频的限制说明。
func dramaCastImageState(cast model.DramaCast) string {
	switch cast.ImageStatus {
	case model.DramaMediaFailed:
		return "生成失败"
	case model.DramaMediaQueued, model.DramaMediaRunning:
		return "生成中"
	}
	return "未生成"
}

func (s *Service) dramaResourceReference(userID, id, name, role string) (map[string]any, error) {
	resource, err := s.repo.ResourceForUser(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, dramaReject(errors.New("参考图片不存在或无权使用，请重新选择"))
	}
	if err != nil {
		return nil, err
	}
	ref, err := dramaImageReference(resource, name, role)
	return ref, dramaReject(err)
}

func (lookup dramaResourceLookup) imageReference(id, name, role string) (map[string]any, error) {
	resource, err := lookup(id)
	if err != nil {
		return nil, err
	}
	return dramaImageReference(resource, name, role)
}

func dramaImageReference(resource *model.Resource, name, role string) (map[string]any, error) {
	if resource.Status != model.ResourceStatusReady || !strings.HasPrefix(resource.MimeType, "image/") {
		return nil, errors.New("参考图片不可用")
	}
	ref := map[string]any{"id": name, "name": name, "type": resource.MimeType, "mimeType": resource.MimeType, "storageKey": "resource:" + resource.ID, "bytes": resource.Size, "width": resource.Width, "height": resource.Height}
	if role != "" {
		ref["role"] = role
	}
	return ref, nil
}

// dramaMediaRef 是提交视频任务时参考图/参考音频媒体项的已核对字段。
type dramaMediaRef struct {
	ID         string
	Name       string
	MimeType   string
	StorageKey string
	Size       int64
	Width      int
	Height     int
	Role       string
	DurationMs int64
}

// dramaMediaRefs 把 prepare 返回的媒体项（[]any，元素是 map[string]any）收窄成结构体。
// 形状不符时返回业务错误，而不是让未检查的断言在后台调度 goroutine 里 panic。
func dramaMediaRefs(items []any) ([]dramaMediaRef, error) {
	refs := make([]dramaMediaRef, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("参考素材格式无效，请重新选择参考素材")
		}
		ref := dramaMediaRef{}
		if ref.ID, ok = m["id"].(string); !ok {
			return nil, errors.New("参考素材格式无效，请重新选择参考素材")
		}
		if ref.Name, ok = m["name"].(string); !ok {
			return nil, errors.New("参考素材格式无效，请重新选择参考素材")
		}
		if ref.MimeType, ok = m["mimeType"].(string); !ok {
			return nil, errors.New("参考素材格式无效，请重新选择参考素材")
		}
		if ref.StorageKey, ok = m["storageKey"].(string); !ok || !strings.HasPrefix(ref.StorageKey, "resource:") || ref.StorageKey == "resource:" {
			return nil, errors.New("参考素材格式无效，请重新选择参考素材")
		}
		ref.Size, _ = m["bytes"].(int64)
		ref.Width, _ = m["width"].(int)
		ref.Height, _ = m["height"].(int)
		ref.DurationMs, _ = m["durationMs"].(int64)
		ref.Role, _ = m["role"].(string)
		refs = append(refs, ref)
	}
	return refs, nil
}

func (request DramaSegmentRequest) bindVideoReferences(metadata map[string]any) string {
	bindings := dramaReferenceBindings(request.References)
	header := request.Header
	if request.TailFrameAsReference {
		bindings = append(bindings, dramaReferenceBinding{Label: dramaTailReferenceLabel, MediaID: "first-frame"})
		header = strings.Replace(header, dramaTailReferenceHeader, "以"+dramaTailReferenceLabel+"作为本段的开场参考。", 1)
	} else if request.FirstFrameResourceID != "" {
		metadata["videoStartFrameNodeId"] = "first-frame"
	}
	metadata[dramaReferenceBindingsKey] = bindings
	if request.ReferenceAttachmentsOnly && header != "" {
		metadata[dramaAttachmentHeaderKey] = header
	}
	return header
}

func (request DramaSegmentRequest) submissionPrompt(segment model.DramaSegment, metadata map[string]any) string {
	body := firstNonEmpty(segment.VideoPromptOverride, segment.VideoPrompt)
	return strings.TrimSpace(request.bindVideoReferences(metadata) + "\n\n" + body)
}

var errDramaVideoWaiting = errors.New("正在等待本段视频的生成条件")

func (r *dramaRun) submitSegmentVideo(job *model.DramaJob) (*model.Task, bool, error) {
	segment, err := r.s.repo.DramaSegment(r.project.ID, job.ShotID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	payload := dramaRevisionPayload{Revision: segment.Revision}
	if job.PayloadJSON != "" {
		var queued dramaRevisionPayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &queued); err != nil {
			return nil, false, dramaReject(err)
		}
		if queued.Revision == segment.Revision {
			payload.PreviousWork = queued.PreviousWork
			payload.SafeRewritten = queued.SafeRewritten
			payload.SafeRewritePrompt = queued.SafeRewritePrompt
			payload.KeyframeResourceID = queued.KeyframeResourceID
			payload.KeyframeSkipped = queued.KeyframeSkipped
			payload.UseFallbackModel = queued.UseFallbackModel
			payload.QCRetries = queued.QCRetries
		} else if job.AutoRetry > 0 {
			return nil, true, nil
		}
	}
	initial, _ := json.Marshal(payload)
	job.PayloadJSON = string(initial)
	if segment.VideoStatus != "" && segment.VideoStatus != model.DramaMediaQueued {
		return nil, true, nil
	}
	episode, err := r.s.repo.DramaEpisode(r.project.ID, segment.EpisodeID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	explicit := segment.VideoStatus == model.DramaMediaQueued
	eligibleStage := episode.Stage == model.DramaEpisodeVideo ||
		((episode.Stage == model.DramaEpisodePrompts || episode.Stage == model.DramaEpisodeReview) && (explicit || !r.needsReview(episode)))
	if !eligibleStage || episode.RewriteReviewRequired || r.sampleBlocked(episode) || (!job.RunWhilePaused && !explicit && r.mediaHeld(episode)) {
		if job.RunWhilePaused {
			return nil, false, errDramaVideoWaiting
		}
		return nil, true, nil
	}
	if !dramaPromptReady(*segment) {
		if job.RunWhilePaused {
			return nil, false, errDramaVideoWaiting
		}
		return nil, false, dramaReject(errors.New("请先完成并确认本段视频提示词"))
	}
	shots, err := r.s.repo.DramaShots(episode.ID)
	if err != nil {
		return nil, false, err
	}
	rows, err := r.s.repo.DramaSegments(episode.ID)
	if err != nil {
		return nil, false, err
	}
	casts := map[string]model.DramaCast{}
	for _, cast := range r.casts {
		casts[cast.ID] = cast
	}
	var previous *model.DramaSegment
	for index := range rows {
		if index > 0 && rows[index].ID == segment.ID {
			previous = &rows[index-1]
			break
		}
	}
	for _, draft := range buildDramaSegmentDrafts(r.settings, r.meta, shots, casts, rows) {
		if draft.view.Index != segment.SegmentIndex {
			continue
		}
		draft.passthrough = episode.Passthrough
		opening := dramaContinuitySource(r.settings, previous, draft.input.NewScene) == nil
		videoChoice := segmentVideoChoice(*segment, r.settings.Models.Video)
		if fallback, switched := r.resolveDramaFallbackModel("video", videoChoice, payload.UseFallbackModel); switched {
			videoChoice = fallback
		}
		// 关键帧先行模式：新场景开场段（无上段尾帧）先生成高清起幅关键帧图，再用 I2V 驱动动作。
		if r.settings.KeyframeFirst && opening && !payload.KeyframeSkipped && payload.KeyframeResourceID == "" {
			profile, err := r.s.dramaVideoProfile(videoChoice)
			if err != nil {
				return nil, false, dramaReject(err)
			}
			if profile.supports("image_to_video") && !r.settings.Models.imageFor("scene").Empty() {
				// 准入或绑定失败不能直接改投视频。只有已提交且明确失败的关键帧才走一次回退。
				task, err := r.submitSegmentKeyframe(job, &payload, draft, casts)
				return task, false, err
			}
		}
		effectiveSegment := *segment
		if strings.TrimSpace(payload.SafeRewritePrompt) != "" {
			effectiveSegment.VideoPromptOverride = payload.SafeRewritePrompt
		}
		request, refs, audios, err := r.s.prepareDramaSegment(r.settings, draft, effectiveSegment, previous, casts)
		if err != nil {
			return nil, false, dramaReject(err)
		}
		if segment.PromptSeconds > 0 && segment.PromptSeconds != request.Seconds {
			return nil, false, dramaReject(errors.New("所选模型时长档位与提示词不同，请先用该模型重新撰写提示词"))
		}
		if len(request.UnknownReferences) > 0 {
			return nil, false, dramaReject(errors.New(request.Warning))
		}
		if request.FirstFramePending {
			return nil, false, errDramaVideoWaiting
		}
		// 若本段已生成起幅关键帧且无上段尾帧，将关键帧设为首帧切入 image_to_video。
		if opening && payload.KeyframeResourceID != "" {
			kfRef, err := r.s.dramaResourceReference(r.project.UserID, payload.KeyframeResourceID, "first-frame", "first_frame")
			if err != nil {
				return nil, false, err
			}
			refs = append([]any{kfRef}, refs...)
			request.FirstFrameResourceID = payload.KeyframeResourceID
			request.Operation = "image_to_video"
		}
		media, err := dramaMediaRefs(append(append([]any{}, refs...), audios...))
		if err != nil {
			return nil, false, dramaReject(err)
		}
		for _, ref := range media {
			if _, err := r.s.repo.ResourceForUser(r.project.UserID, strings.TrimPrefix(ref.StorageKey, "resource:")); err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil, false, dramaReject(errors.New("视频引用素材不存在或无权使用，请重新选择"))
				}
				return nil, false, err
			}
		}
		metadata := r.metadata(job)
		metadata["videoEditOperation"] = request.Operation
		prompt := request.submissionPrompt(effectiveSegment, metadata)
		// 画面参数与声音开关取自预演：比例或分辨率标签按模型能力合同换算，不出声的模型显式关闭声音。
		config := map[string]any{"videoSeconds": itoa(request.Seconds), "videoGenerateAudio": strconv.FormatBool(request.GenerateAudio)}
		dramaVideoScreen{Size: request.Size, Resolution: request.Resolution}.apply(config)
		if chars := utf8.RuneCountInString(prompt); request.PromptMaxChars > 0 && chars > request.PromptMaxChars {
			if strings.TrimSpace(segment.VideoPromptOverride) != "" {
				return nil, false, dramaReject(fmt.Errorf("手动改写的视频提示词加上作品设定、声音和素材说明共 %d 个字符，超过所选视频模型上限 %d 个字符。请精简改写内容，或恢复模型版本后按上限重新撰写", chars, request.PromptMaxChars))
			}
			if r.production.Status != model.DramaStatusRunning {
				return nil, false, dramaReject(fmt.Errorf("本段提示词加上作品设定、声音和素材说明共 %d 个字符，超过所选视频模型上限 %d 个字符。请精简或重新撰写本段提示词后再生成", chars, request.PromptMaxChars))
			}
			// 模型撰写的版本放不下（换了上限更小的模型，或参考图说明变长）：退回待撰写，按当前上限重写后再提交，不截断。
			if _, err := r.s.repo.UpdateDramaSegmentRevision(segment.ID, segment.Revision, map[string]any{"prompt_status": "", "prompt_error": ""}); err != nil {
				return nil, false, err
			}
			return nil, true, nil
		}
		payload.Seconds = request.Seconds
		if episode.Passthrough {
			payload.ContentDurationMs = draft.view.DurationMs
		} else if strings.TrimSpace(segment.VideoPromptOverride) == "" {
			payload.ContentDurationMs = segment.PromptContentDurationMs
		}
		encoded, _ := json.Marshal(payload)
		job.PayloadJSON = string(encoded)
		input := map[string]any{"config": config, "referenceImages": refs, "metadata": metadata}
		if len(audios) > 0 {
			input["referenceAudios"] = audios
		}
		task, err := r.createTaskWith(job, videoChoice, "video", request.Operation, prompt, input)
		return task, false, err
	}
	return nil, false, dramaReject(errors.New("剧情段没有对应分镜"))
}

func (r *dramaRun) applySegmentVideo(job *model.DramaJob, task *model.Task) error {
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return &dramaResultIssue{message: "读取视频任务版本失败：" + err.Error()}
	}
	segment, err := r.s.repo.DramaSegment(r.project.ID, job.ShotID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// 重新拆镜已删除原段。付费结果留在任务中，不给已不存在的段创建版本。
		return nil
	}
	if err != nil {
		return err
	}
	resourceID, err := dramaTaskResource(task)
	if err != nil {
		return err
	}
	resource, err := r.outputResource(resourceID, "video")
	if err != nil {
		return err
	}
	// 入库时优先记素材实长，探测不到时保留请求时长。
	durationMs := int64(payload.Seconds) * 1000
	seconds := payload.Seconds
	if resource.DurationMs > 0 {
		durationMs = resource.DurationMs
		seconds = int((durationMs + 999) / 1000)
	}
	current := segment.Revision == payload.Revision
	sameOutput := current && segment.VideoResourceID == resourceID && segment.VideoContentDurationMs == payload.ContentDurationMs
	if !sameOutput {
		if err := r.s.repo.CreateDramaTake(&model.DramaTake{ID: newID(), ProjectID: r.project.ID, OwnerID: job.ShotID, Kind: "video", ResourceID: resourceID, TaskID: task.ID, Prompt: task.Prompt, DurationMs: durationMs, ContentDurationMs: payload.ContentDurationMs, CreatedAt: time.Now()}); err != nil {
			return err
		}
	}
	if !current {
		// A paid task can finish after the user edits this segment. Keep the result
		// visible when the newer revision has no video yet, while marking it stale
		// so it cannot be used as the current continuity source.
		return r.markStaleSegmentVideo(segment, resourceID, payload, seconds)
	}
	if !sameOutput {
		// Persist the paid output before local post-processing. Retrying only reopens this task's result.
		// 换成新视频时清掉旧尾帧，旧尾帧不能当作新视频的最后一帧。
		applied, err := r.s.repo.UpdateDramaSegmentRevision(segment.ID, payload.Revision, map[string]any{"video_resource_id": resourceID, "video_seconds": seconds, "video_content_duration_ms": payload.ContentDurationMs, "tail_frame_resource_id": ""})
		if err != nil {
			return err
		}
		if !applied {
			// 读完本段之后、写回之前用户改了本段：CAS 落空不能当成功，否则已付费视频只留在版本记录里。
			// 重读后走与过期结果相同的分支：新修订还没有视频时把视频标为 stale 留在段上。
			segment, err = r.s.repo.DramaSegment(r.project.ID, job.ShotID)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			if segment.Revision == payload.Revision {
				return &dramaSyncDeferred{err: errors.New("剧情段视频回写未生效，稍后重试")}
			}
			return r.markStaleSegmentVideo(segment, resourceID, payload, seconds)
		}
		segment.VideoResourceID, segment.VideoContentDurationMs, segment.TailFrameResourceID = resourceID, payload.ContentDurationMs, ""
	}
	if segment.TailFrameResourceID == "" {
		tailKey := dramaTailSourceKey(resourceID, payload.ContentDurationMs)
		if err := r.s.takeDramaTailFailure(tailKey); err != nil {
			return r.handleDramaTailFailure(job, payload, err)
		}
		s, userID, source := r.s, r.project.UserID, *segment
		expectedSec := payload.Seconds
		allowQCRetry := payload.QCRetries == 0
		s.startDramaTail(tailKey, func() error {
			tail, qcIssue, err := s.extractDramaTailFrameWithQC(userID, resourceID, payload.ContentDurationMs, expectedSec, allowQCRetry)
			if err != nil {
				return err
			}
			if qcIssue != "" {
				return &dramaVideoQCIssue{message: qcIssue}
			}
			_, err = s.repo.UpdateDramaSegmentTail(source, map[string]any{"tail_frame_resource_id": tail})
			return err
		})
		// 后台执行器可能已同步跑完（测试），或上一轮已抽好：重读一次，抽完就在本轮收尾。
		if segment, err = r.s.repo.DramaSegment(r.project.ID, job.ShotID); errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		if segment.Revision != payload.Revision || segment.VideoResourceID != resourceID || segment.VideoContentDurationMs != payload.ContentDurationMs {
			return nil
		}
		if segment.TailFrameResourceID == "" {
			if err := r.s.takeDramaTailFailure(tailKey); err != nil {
				return r.handleDramaTailFailure(job, payload, err)
			}
			return &dramaSyncDeferred{err: &dramaPendingTail{resourceID: resourceID}}
		}
	}
	_, err = r.s.repo.UpdateDramaSegmentRevision(segment.ID, payload.Revision, map[string]any{"video_status": model.DramaMediaReady, "video_error": ""})
	return err
}

func (r *dramaRun) handleDramaTailFailure(job *model.DramaJob, payload dramaRevisionPayload, err error) error {
	var qcErr *dramaVideoQCIssue
	if !errors.As(err, &qcErr) || payload.QCRetries != 0 {
		return &dramaResultIssue{message: err.Error()}
	}
	if payload.ReplayOnly {
		return &dramaResultIssue{message: "原视频质检未通过（" + qcErr.message + "），请确认后手动重新生成"}
	}
	payload.QCRetries++
	recordDramaAttempt(job, "", "auto_qc_retry", "成片质检未通过（"+qcErr.message+"），已排队重新生成", 0)
	return r.requeueMediaAfterPrep(job, payload)
}

// markStaleSegmentVideo 把已付费的过期视频留在段上：只有新修订还没有视频时才写入并标为 stale，
// 这样它可见但不会成为当前尾帧来源。
func (r *dramaRun) markStaleSegmentVideo(segment *model.DramaSegment, resourceID string, payload dramaRevisionPayload, seconds int) error {
	if segment.VideoResourceID != "" || (segment.VideoStatus != "" && segment.VideoStatus != model.DramaMediaStale) {
		return nil
	}
	applied, err := r.s.repo.UpdateDramaSegmentRevision(segment.ID, segment.Revision, map[string]any{
		"video_resource_id": resourceID, "video_seconds": seconds,
		"video_content_duration_ms": payload.ContentDurationMs, "video_status": model.DramaMediaStale,
		"video_error": "", "tail_frame_resource_id": "",
	})
	if err != nil {
		return err
	}
	if !applied {
		return &dramaSyncDeferred{err: errors.New("剧情段视频回写未生效，稍后重试")}
	}
	return nil
}

// dramaVideoJobReplayable 表示段视频作业的生成任务已成功，只是结果回写（如抽尾帧）失败；
// 重新处理会重放同一任务结果，不再提交模型。
func dramaVideoJobReplayable(job model.DramaJob) bool {
	if job.Kind != model.DramaJobSegmentVideo || job.Status != model.DramaJobFailed || job.TaskID == "" {
		return false
	}
	var attempts []DramaJobAttempt
	_ = json.Unmarshal([]byte(job.AttemptsJSON), &attempts)
	for _, attempt := range attempts {
		if attempt.TaskID == job.TaskID && attempt.Status == string(model.TaskStatusSucceeded) {
			return true
		}
	}
	return false
}

// ReprocessDramaSegmentVideo 重新处理一段已生成、但后处理失败的视频：只重放原任务结果，不重新生成、不重复扣费。
func (s *Service) ReprocessDramaSegmentVideo(userID, projectID, episodeID string, index int) (map[string]any, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	episode, err := s.repo.DramaEpisode(project.ID, episodeID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.DramaSegments(episode.ID)
	if err != nil {
		return nil, err
	}
	var segment *model.DramaSegment
	for i := range rows {
		if rows[i].SegmentIndex == index {
			segment = &rows[i]
			break
		}
	}
	if segment == nil {
		return nil, BadAuthRequest("剧情段不存在")
	}
	if segment.VideoStatus != model.DramaMediaFailed || segment.VideoResourceID == "" {
		return nil, BadAuthRequest("本段没有需要重新处理的视频")
	}
	jobs, err := s.repo.RecentDramaSegmentJobs(project.ID, episode.ID)
	if err != nil {
		return nil, err
	}
	for _, job := range jobs {
		if job.Kind != model.DramaJobSegmentVideo || job.ShotID != segment.ID {
			continue
		}
		// 只看最近一次视频作业：更早的结果已被后续生成取代，不能拿来重放。
		if !dramaVideoJobReplayable(job) {
			break
		}
		err := s.repo.Transaction(func(tx *repository.Repository) error {
			task, err := tx.TaskForUser(userID, job.TaskID)
			if err != nil {
				return err
			}
			if task.Status != model.TaskStatusSucceeded || !dramaMediaTaskMatchesJob(task, &job) {
				return repository.ErrDramaJobChanged
			}
			return resumeDramaMediaJob(tx, &job, false)
		})
		if errors.Is(err, repository.ErrDramaJobChanged) {
			break
		}
		if err != nil {
			return nil, err
		}
		s.wakeDramaScheduler()
		return map[string]any{"reprocessing": true}, nil
	}
	return nil, BadAuthRequest("找不到可重新处理的视频结果，请重新生成本段视频")
}

// dramaTailDownloadTimeout 是抽尾帧前读取段视频的上限；超时转为可重新处理的失败，而不是一直“生成中”。
const dramaTailDownloadTimeout = 3 * time.Minute

func dramaTailSourceKey(resourceID string, contentDurationMs int64) string {
	if contentDurationMs > 0 {
		return resourceID + ":cut:" + strconv.FormatInt(contentDurationMs, 10)
	}
	return resourceID
}

type dramaVideoQCIssue struct{ message string }

func (e *dramaVideoQCIssue) Error() string { return e.message }

func (s *Service) extractDramaTailFrameWithQC(userID, resourceID string, contentDurationMs int64, expectedSeconds int, runQC bool) (string, string, error) {
	if s.dramaTailFrameHook != nil {
		tail, err := s.dramaTailFrameHook(userID, resourceID, contentDurationMs)
		return tail, "", err
	}
	var tail, qcIssue string
	err := s.withDramaVideoFile(userID, resourceID, func(resource *model.Resource, input string) error {
		if runQC {
			if ffmpegBin, binErr := renderFfmpegBinary(); binErr == nil {
				if issue := inspectDramaVideoQC(ffmpegBin, input, expectedSeconds); issue != "" {
					qcIssue = issue
					return nil
				}
			}
		}
		var saveErr error
		tail, saveErr = s.saveDramaTailFrame(userID, resource, input, contentDurationMs)
		return saveErr
	})
	return tail, qcIssue, err
}

func (s *Service) extractDramaTailFrame(userID, resourceID string, contentDurationMs int64) (string, error) {
	tail, _, err := s.extractDramaTailFrameWithQC(userID, resourceID, contentDurationMs, 0, false)
	return tail, err
}

// dramaVideoFacts 是对一段视频的本地探测结果：尾帧资源、实际时长与是否含音轨（探测不到时为 nil）。
type dramaVideoFacts struct {
	TailResourceID string
	DurationMs     int64
	HasAudio       *bool
}

// inspectDramaVideo 下载一次视频，抽取尾帧并探测时长与音轨；用于把画布上的视频采用为剧情段。
func (s *Service) inspectDramaVideo(userID string, resource *model.Resource, contentDurationMs int64) (dramaVideoFacts, error) {
	facts := dramaVideoFacts{DurationMs: resource.DurationMs}
	if s.dramaTailFrameHook != nil {
		tail, err := s.dramaTailFrameHook(userID, resource.ID, contentDurationMs)
		facts.TailResourceID = tail
		return facts, err
	}
	err := s.withDramaVideoFile(userID, resource.ID, func(opened *model.Resource, input string) error {
		tail, err := s.saveDramaTailFrame(userID, opened, input, contentDurationMs)
		if err != nil {
			return err
		}
		facts.TailResourceID = tail
		if probed := probeMediaDurationMs(input); probed > 0 {
			facts.DurationMs = probed
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if hasAudio, probeErr := probeHasAudioStream(ctx, input); probeErr == nil {
			facts.HasAudio = &hasAudio
		}
		return nil
	})
	return facts, err
}

// withDramaVideoFile 把视频资源下载到临时文件后交给 fn；读取对象存储有超时保护。
func (s *Service) withDramaVideoFile(userID, resourceID string, fn func(resource *model.Resource, input string) error) error {
	resource, body, err := s.OpenResource(userID, resourceID)
	if err != nil {
		return err
	}
	defer body.Close()
	// 读取对象存储可能卡住：超时后关闭读取流让 io.Copy 返回，避免一段视频阻塞整个调度循环。
	var stalled atomic.Bool
	watchdog := time.AfterFunc(dramaTailDownloadTimeout, func() {
		stalled.Store(true)
		_ = body.Close()
	})
	defer watchdog.Stop()
	if !strings.HasPrefix(resource.MimeType, "video/") {
		return errors.New("尾帧来源不是视频")
	}
	dir, err := os.MkdirTemp("", "yingce-drama-tail-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	input := filepath.Join(dir, "input.mp4")
	file, err := os.Create(input)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, body)
	watchdog.Stop()
	closeErr := file.Close()
	if copyErr != nil {
		if stalled.Load() {
			return fmt.Errorf("读取段视频超时（%d 秒），可稍后点“重新处理”", int(dramaTailDownloadTimeout.Seconds()))
		}
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return fn(resource, input)
}

func (s *Service) saveDramaTailFrame(userID string, resource *model.Resource, input string, contentDurationMs int64) (string, error) {
	ffmpegBin, err := renderFfmpegBinary()
	if err != nil {
		return "", fmt.Errorf("抽取尾帧失败：%w", err)
	}
	dir, err := os.MkdirTemp("", "yingce-drama-tail-out-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	output, err := pickBestDramaTailFrame(ctx, ffmpegBin, input, dir, contentDurationMs)
	if err != nil {
		return "", err
	}
	image, err := os.Open(output)
	if err != nil {
		return "", err
	}
	defer image.Close()
	info, err := image.Stat()
	if err != nil {
		return "", err
	}
	saved, err := s.UploadGeneratedResourceFile(userID, "tail.png", info.Size(), "image", resource.Width, resource.Height, 0, image, "drama-tail:"+dramaTailSourceKey(resource.ID, contentDurationMs))
	if err != nil {
		return "", err
	}
	return saved.ID, nil
}

// submitSegmentKeyframe 为“关键帧先行（首帧图 → I2V）”模式提交单段起幅关键帧图片任务。
func (r *dramaRun) submitSegmentKeyframe(job *model.DramaJob, payload *dramaRevisionPayload, draft dramaSegmentDraft, casts map[string]model.DramaCast) (*model.Task, error) {
	if len(draft.shots) == 0 {
		return nil, dramaReject(errors.New("段内缺少镜头"))
	}
	firstShot := draft.shots[0]
	var refs []any
	var refLines []string
	for _, ref := range draft.view.Request.References {
		if len(refs) >= 4 || ref.CastID == "" {
			continue
		}
		cast, ok := casts[ref.CastID]
		if !ok || cast.ImageStatus != model.DramaMediaReady || cast.ImageResourceID == "" {
			continue
		}
		item, err := r.s.dramaResourceReference(r.project.UserID, cast.ImageResourceID, fmt.Sprintf("参考图%d", len(refs)+1), "reference_image")
		if err != nil {
			return nil, err
		}
		refs = append(refs, item)
		refLines = append(refLines, fmt.Sprintf("参考图%d：%s", len(refs), cast.Name))
	}
	prompt := production.KeyframeImagePrompt(r.settings.StylePrompt, r.meta.VisualRules, r.settings.worldDirection(r.meta), firstShot.Scene, firstShot.ShotSize, firstShot.Action, firstShot.ImagePrompt, refLines)
	choice := r.settings.Models.imageFor("scene")
	if fallback, switched := r.resolveDramaFallbackModel("image", choice, payload.UseFallbackModel); switched {
		choice = fallback
	}
	request := r.s.dramaImageRequestFor(choice, r.settings.AspectRatio, r.settings.Assets.ResolutionFor("scene"))
	if request.Issue != "" {
		return nil, dramaReject(errors.New(request.Issue))
	}
	operation := "text_to_image"
	if len(refs) > 0 {
		operation = "image_to_image"
	}
	config := map[string]any{"count": "1"}
	request.apply(config)
	metadata := r.metadata(job)
	metadata["dramaKeyframe"] = true
	input := map[string]any{"config": config, "metadata": metadata}
	if len(refs) > 0 {
		input["referenceImages"] = refs
	}
	previousPayload := job.PayloadJSON
	payload.KeyframePending = true
	encoded, _ := json.Marshal(payload)
	job.PayloadJSON = string(encoded)
	task, err := r.createTaskWith(job, choice, "image", operation, prompt, input)
	if err != nil {
		payload.KeyframePending = false
		job.PayloadJSON = previousPayload
		return nil, err
	}
	return task, nil
}
