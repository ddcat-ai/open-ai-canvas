package app

import (
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// DramaModelChoice 是一条可在服务端独立执行的模型选择：逻辑模型或系统渠道模型二选一。
// 自定义渠道的密钥只存在浏览器，无法驱动无人值守的流水线，因此不在这里出现。
type DramaModelChoice struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`
	ChannelID      string `json:"channelId,omitempty"`
	ModelKey       string `json:"modelKey,omitempty"`
	Label          string `json:"label,omitempty"`
	PriceLabel     string `json:"priceLabel,omitempty"`
}

func (c DramaModelChoice) Empty() bool {
	return strings.TrimSpace(c.LogicalModelID) == "" && (strings.TrimSpace(c.ChannelID) == "" || strings.TrimSpace(c.ModelKey) == "")
}

// DramaModels 是制作用到的三类模型：文本（改编、分镜、视频提示词）、图片（角色/道具/场景参考图）、
// 视频（按剧情段生成带对白与音效的视频）。文字步骤与参考图类型可以单独指定模型，为空沿用同能力的默认模型。
type DramaModels struct {
	Text  DramaModelChoice `json:"text"`
	Image DramaModelChoice `json:"image"`
	Video DramaModelChoice `json:"video"`

	BibleText      DramaModelChoice `json:"bibleText"`
	ScriptText     DramaModelChoice `json:"scriptText"`
	PromptText     DramaModelChoice `json:"promptText"`
	CharacterImage DramaModelChoice `json:"characterImage"`
	PropImage      DramaModelChoice `json:"propImage"`
	SceneImage     DramaModelChoice `json:"sceneImage"`
}

// 文字步骤：bible 资产提取（作品圣经），script 分镜拆分（每集剧本与镜头表），prompt 剧情段视频提示词。
// 分集规划沿用默认文本模型。
const (
	DramaStepBible  = "bible"
	DramaStepPlan   = "plan"
	DramaStepScript = "script"
	DramaStepPrompt = "prompt"
)

type DramaTextThinking struct {
	Bible  string `json:"bible,omitempty"`
	Plan   string `json:"plan,omitempty"`
	Script string `json:"script,omitempty"`
	Prompt string `json:"prompt,omitempty"`
}

func (t DramaTextThinking) levelFor(step string) string {
	var level string
	switch step {
	case DramaStepBible:
		level = t.Bible
	case DramaStepPlan:
		level = t.Plan
	case DramaStepScript:
		level = t.Script
	case DramaStepPrompt:
		level = t.Prompt
	}
	if strings.TrimSpace(level) == "" {
		return ThinkingIntentAuto
	}
	return strings.TrimSpace(level)
}

func (t DramaTextThinking) validate() error {
	for step, level := range map[string]string{
		DramaStepBible: t.Bible, DramaStepPlan: t.Plan, DramaStepScript: t.Script, DramaStepPrompt: t.Prompt,
	} {
		if err := ValidateThinkingLevelRequest(level); err != nil {
			return BadAuthRequest("短剧" + step + "步骤的思考等级无效")
		}
	}
	return nil
}

// textFor 是文字步骤实际使用的文本模型。
func (m DramaModels) textFor(step string) DramaModelChoice {
	var override DramaModelChoice
	switch step {
	case DramaStepBible:
		override = m.BibleText
	case DramaStepScript:
		override = m.ScriptText
	case DramaStepPrompt:
		override = m.PromptText
	}
	if !override.Empty() {
		return override
	}
	return m.Text
}

// imageFor 是某类参考图（character / prop / scene）实际使用的图片模型。
func (m DramaModels) imageFor(kind string) DramaModelChoice {
	var override DramaModelChoice
	switch kind {
	case "character":
		override = m.CharacterImage
	case "prop":
		override = m.PropImage
	case "scene":
		override = m.SceneImage
	}
	if !override.Empty() {
		return override
	}
	return m.Image
}

func (m DramaModels) choice(capability string) DramaModelChoice {
	switch capability {
	case "text":
		return m.Text
	case "image":
		return m.Image
	case "video":
		return m.Video
	}
	return DramaModelChoice{}
}

// 生成节奏：manual 先只跑文本（作品圣经、分集、剧本、分镜与视频提示词），用户确认后再生成参考图与视频；
// auto 一路跑到成片。
const (
	DramaMediaManual = "manual"
	DramaMediaAuto   = "auto"
)

// 审阅方式：sample 先完整做出第 1 集样片，确认后其余集才生成视频；every 每集生成视频前确认视频提示词；auto 不打断。
const (
	DramaReviewSample = "sample"
	DramaReviewEvery  = "every"
	DramaReviewAuto   = "auto"
)

// DramaSkillRef 指向用户技能库里的一个技能文件，用作文字步骤（资产提取、分镜拆分、视频提示词）的写作方法。
type DramaSkillRef struct {
	SkillID   string `json:"skillId"`
	SkillName string `json:"skillName"`
	Path      string `json:"path"`
}

func (ref *DramaSkillRef) UnmarshalJSON(data []byte) error {
	type fileRef DramaSkillRef
	var replacement fileRef
	if err := json.Unmarshal(data, &replacement); err != nil {
		return err
	}
	*ref = DramaSkillRef(replacement)
	return nil
}

// normalizedDramaSkillRef 截断字段长度；没有技能 ID 时视为未选择。
func normalizedDramaSkillRef(value *DramaSkillRef) *DramaSkillRef {
	if value == nil {
		return nil
	}
	ref := DramaSkillRef{SkillID: truncateRunes(strings.TrimSpace(value.SkillID), 64), SkillName: truncateRunes(strings.TrimSpace(value.SkillName), 120), Path: truncateRunes(strings.TrimSpace(value.Path), 300)}
	if ref.SkillID == "" {
		return nil
	}
	if ref.Path == "" {
		ref.Path = "SKILL.md"
	}
	return &ref
}

type DramaSettings struct {
	production.Settings
	// PromptSkill 为空时按内置格式撰写段视频提示词。
	PromptSkill *DramaSkillRef `json:"promptSkill,omitempty"`
	// BibleSkill / ScriptSkill 是资产提取与分镜拆分的写作技能，为空按内置规则；输出结构始终由系统固定。
	BibleSkill       *DramaSkillRef    `json:"bibleSkill,omitempty"`
	PlanSkill        *DramaSkillRef    `json:"planSkill,omitempty"`
	ScriptSkill      *DramaSkillRef    `json:"scriptSkill,omitempty"`
	ReviewMode       string            `json:"reviewMode"`
	MediaMode        string            `json:"mediaMode"`
	Concurrency      int               `json:"concurrency"`
	ImageConcurrency int               `json:"imageConcurrency,omitempty"`
	VideoConcurrency int               `json:"videoConcurrency,omitempty"`
	MediaRetries     int               `json:"mediaRetries,omitempty"`
	ConfirmBatch     bool              `json:"confirmBatch,omitempty"`
	ConfirmDelete    bool              `json:"confirmDelete,omitempty"`
	Passthrough      bool              `json:"passthrough,omitempty"`
	Models           DramaModels       `json:"models"`
	TextThinking     DramaTextThinking `json:"textThinking,omitempty"`
	// ReferenceLimit 是每段实际随请求发送的张数，0 表示按视频模型上限。
	ReferenceLimit int `json:"referenceLimit"`
	// EpisodeMode 是小说的分集方式：chapter 按章节固定分组（每 ChaptersPerEpisode 章一集），auto 由文本模型规划。
	// 空串是早于该设置创建的作品（分集方式没有记录）；分集完成后不能再修改。剧本与分镜总是每章一集。
	EpisodeMode        string `json:"episodeMode,omitempty"`
	ChaptersPerEpisode int    `json:"chaptersPerEpisode,omitempty"`
	// VideoContinuity 是剧情段视频的衔接方式，见 DramaContinuityTailFrame / DramaContinuityParallel。
	VideoContinuity string `json:"videoContinuity"`
	// VideoResolution 是剧情段视频的分辨率档位（取自视频模型声明的分辨率，如 720p、1080p）；空串按模型默认。
	VideoResolution      string              `json:"videoResolution,omitempty"`
	SoundMode            string              `json:"soundMode,omitempty"`
	WorldNotes           string              `json:"worldNotes,omitempty"`
	AutoFallbackModel    bool                `json:"autoFallbackModel,omitempty"`
	AutoSafeRewrite      bool                `json:"autoSafeRewrite,omitempty"`
	StrictCastReferences bool                `json:"strictCastReferences,omitempty"`
	KeyframeFirst        bool                `json:"keyframeFirst,omitempty"`
	FallbackModels       DramaFallbackModels `json:"fallbackModels,omitempty"`
}

// DramaFallbackModels 是按能力指定的显式备用模型；为空时在 AutoFallbackModel 开启下按健康目录自动挑选。
type DramaFallbackModels struct {
	Text  DramaModelChoice `json:"text,omitempty"`
	Image DramaModelChoice `json:"image,omitempty"`
	Video DramaModelChoice `json:"video,omitempty"`
}

func (f DramaFallbackModels) forCapability(capability string) DramaModelChoice {
	switch capability {
	case "text":
		return f.Text
	case "image":
		return f.Image
	case "video":
		return f.Video
	}
	return DramaModelChoice{}
}

// 剧情段视频衔接方式：tail_frame 第 2 段起用上一段视频的最后一帧做首帧，同集各段按顺序生成；
// parallel 每段只按角色/场景参考图独立生成，同集各段同时提交，适合按班次批量出片的渠道。
const (
	DramaContinuityTailFrame = "tail_frame"
	DramaContinuityScene     = "scene_tail"
	DramaContinuityParallel  = "parallel"
)

// parallelVideo 表示剧情段视频互不依赖：不等上一段、不带首帧，同集各段可同时生成。
func (s DramaSettings) parallelVideo() bool {
	return s.VideoContinuity == DramaContinuityParallel
}

func (s DramaSettings) worldDirection(meta dramaBibleMeta) string {
	if notes := strings.TrimSpace(s.WorldNotes); notes != "" {
		return notes
	}
	return meta.WorldAnchor.Direction()
}

func (s DramaSettings) generateAudio(supported bool) bool {
	return supported && s.SoundMode != production.SoundSilent
}

// dramaMaxChaptersPerEpisode 是按章分集时每集最多合并的章数；dramaEpisodeSourceRunes 是合并后单集原文上限，
// 超过会让剧本提示词过长、改编时丢情节。
const (
	dramaMaxChaptersPerEpisode = 12
	dramaEpisodeSourceRunes    = 40000
)

// dramaMaxReferenceLimit 是每段参考图张数设置的上限。
const dramaMaxReferenceLimit = 20

const dramaMaxLinkedAssets = 30

func (s DramaSettings) validateBatchOptions() error {
	if s.MediaRetries < 0 || s.MediaRetries > 5 {
		return BadAuthRequest("自动重试次数须为 1 至 5 次，默认 3 次")
	}
	if s.ImageConcurrency < 0 || s.ImageConcurrency > 16 || s.VideoConcurrency < 0 || s.VideoConcurrency > 16 {
		return BadAuthRequest("参考图和视频并发须为 1 至 16，0 表示沿用作品并发")
	}
	if s.ReferenceLimit < 0 || s.ReferenceLimit > dramaMaxReferenceLimit {
		return BadAuthRequest("每段附图上限须为 0 至 20，0 表示使用模型上限")
	}
	return nil
}

func (s DramaSettings) normalized() DramaSettings {
	s.Settings = s.Settings.Normalized()
	switch s.ReviewMode {
	case DramaReviewSample, DramaReviewEvery, DramaReviewAuto:
	default:
		s.ReviewMode = DramaReviewEvery
	}
	if s.MediaMode != DramaMediaManual {
		// 早于该设置创建的作品一直是全自动，保持原行为；新建作品由 CreateDrama 默认 manual。
		s.MediaMode = DramaMediaAuto
	}
	s.PromptSkill = normalizedDramaSkillRef(s.PromptSkill)
	s.BibleSkill = normalizedDramaSkillRef(s.BibleSkill)
	s.PlanSkill = normalizedDramaSkillRef(s.PlanSkill)
	s.ScriptSkill = normalizedDramaSkillRef(s.ScriptSkill)
	if s.Concurrency <= 0 {
		s.Concurrency = 4
	}
	if s.Concurrency > 16 {
		s.Concurrency = 16
	}
	s.ReferenceLimit = max(0, min(dramaMaxReferenceLimit, s.ReferenceLimit))
	if s.MediaRetries == 0 {
		s.MediaRetries = 3
	}
	s.MediaRetries = max(1, min(5, s.MediaRetries))
	s.ImageConcurrency = max(0, min(16, s.ImageConcurrency))
	s.VideoConcurrency = max(0, min(16, s.VideoConcurrency))
	s.VideoResolution = truncateRunes(strings.TrimSpace(s.VideoResolution), 32)
	if isAutomaticVideoResolution(s.VideoResolution) {
		s.VideoResolution = ""
	}
	if s.VideoContinuity != DramaContinuityParallel && s.VideoContinuity != DramaContinuityScene {
		// 早于该设置创建的作品一直按尾帧续接，保持原行为。
		s.VideoContinuity = DramaContinuityTailFrame
	}
	switch s.EpisodeMode {
	case DramaEpisodeModeChapter, DramaEpisodeModeAuto, "":
	default:
		s.EpisodeMode = DramaEpisodeModeAuto
	}
	if s.EpisodeMode == DramaEpisodeModeChapter {
		s.ChaptersPerEpisode = max(1, min(dramaMaxChaptersPerEpisode, s.ChaptersPerEpisode))
	} else {
		s.ChaptersPerEpisode = 0
	}
	return s
}

// parseDramaSettingsStrict 与 parseDramaSettings 使用同一套默认值与归一化，但把 JSON 解析失败返回给调用方。
// 调度与计费路径读取已存设置时须用它：损坏的设置不能按零值归一成自动生图，要跳过本轮并告警。
func parseDramaSettingsStrict(raw string) (DramaSettings, error) {
	var settings DramaSettings
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return DramaSettings{}, err
	}
	return defaultDramaSettings(settings), nil
}

func parseDramaSettings(raw string) DramaSettings {
	settings, err := parseDramaSettingsStrict(raw)
	if err != nil {
		// 已存设置读不出来时不能按零值归一成自动生图（会绕过手动放行直接计费）；
		// 保守地按未放行处理，调用方应改用 parseDramaSettingsStrict 跳过本轮并告警。
		return defaultDramaSettings(DramaSettings{MediaMode: DramaMediaManual})
	}
	return settings
}

func defaultDramaSettings(settings DramaSettings) DramaSettings {
	if settings.SoundMode == "" {
		settings.SoundMode = production.SoundAsWritten
	}
	if settings.Storyboard.Pacing == "" {
		settings.Storyboard.Pacing = production.PacingRapid
	}
	if settings.Storyboard.SegmentMode == "" {
		settings.Storyboard.SegmentMode = production.SegmentFixed
	}
	if settings.Storyboard.Dialogue == "" {
		settings.Storyboard.Dialogue = production.DialogueDense
	}
	if settings.Storyboard.CameraMotion == 0 {
		settings.Storyboard.CameraMotion = 3
	}
	return settings.normalized()
}

func encodeDramaSettings(settings DramaSettings) string {
	encoded, _ := json.Marshal(settings.normalized())
	return string(encoded)
}

type dramaBibleMeta struct {
	production.WorldAnchor
	Logline     string `json:"logline"`
	Tone        string `json:"tone"`
	VisualRules string `json:"visualRules"`
}

func parseDramaBibleMeta(raw string) dramaBibleMeta {
	var meta dramaBibleMeta
	_ = json.Unmarshal([]byte(raw), &meta)
	return meta
}

type DramaChapterInput struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// 分集方式：auto 由文本模型把小说章节规划成集；chapter 每章就是一集，不经过分集规划，适合逐集制作。
const (
	DramaEpisodeModeAuto    = "auto"
	DramaEpisodeModeChapter = "chapter"
)

type CreateDramaRequest struct {
	Name               string              `json:"name"`
	Chapters           []DramaChapterInput `json:"chapters"`
	Settings           DramaSettings       `json:"settings"`
	BudgetMicrocredits int64               `json:"budgetMicrocredits"`
	Start              bool                `json:"start"`
	// SourceFormat 是素材类型：novel 小说、script 剧本、storyboard 分镜；剧本与分镜总是每章一集。
	SourceFormat string `json:"sourceFormat"`
	EpisodeMode  string `json:"episodeMode"`
	// SelectedChapters 是先加入制作的章节下标（从 0 起，对应 Chapters）；为空表示全部章节。
	// 没选中的章节原文照常保存为预留章节，不参与资产提取、分集与改编，之后可在制作台加入。
	SelectedChapters []int `json:"selectedChapters"`
	// Draft 是 start=false 时随草稿保存的创建页表单，回到创建页时原样回填；开工时不保存。
	Draft *DramaDraftForm `json:"draft,omitempty"`
}

// DramaDraftForm 是创建页里设置之外、回填所需的表单内容：导入的原始正文（按当前分集方式重新拆章）和画风 ID。
type DramaDraftForm struct {
	SourceText string `json:"sourceText"`
	StyleID    string `json:"styleId,omitempty"`
}

// DramaDraftView 是草稿回填创建页所需的全部内容；SelectedChapters 是加入制作的章节下标（从 0 起）。
type DramaDraftView struct {
	ProjectID          string         `json:"projectId"`
	Name               string         `json:"name"`
	SourceFormat       string         `json:"sourceFormat"`
	Settings           DramaSettings  `json:"settings"`
	BudgetMicrocredits int64          `json:"budgetMicrocredits"`
	SelectedChapters   []int          `json:"selectedChapters"`
	ChapterCount       int            `json:"chapterCount"`
	Form               DramaDraftForm `json:"form"`
}

// ProduceDramaChaptersRequest 把预留的原著章节加入制作：按章节顺序每 ChaptersPerEpisode 章建成一集（不连续的章节不合并），
// 追加在现有分集之后。ChaptersPerEpisode 为 0 时沿用作品的按章分集设置，没有设置按每章一集。
type ProduceDramaChaptersRequest struct {
	ChapterIDs         []string `json:"chapterIds"`
	ChaptersPerEpisode int      `json:"chaptersPerEpisode"`
}

// ProduceDramaChaptersResult 是加入制作后新建的集，按集号排列。
type ProduceDramaChaptersResult struct {
	EpisodeIDs []string `json:"episodeIds"`
}

// AddDramaEpisodeRequest 新增一集：原文直接成为这一集，不经过分集规划。AnchorEpisodeID 为空时追加到末尾；
// 否则按 Position（before / after）插到这一集之前或之后，后续集号顺延。
type AddDramaEpisodeRequest struct {
	Passthrough     *bool  `json:"passthrough,omitempty"`
	Title           string `json:"title"`
	Text            string `json:"text"`
	SourceFormat    string `json:"sourceFormat"`
	AnchorEpisodeID string `json:"anchorEpisodeId"`
	Position        string `json:"position"`
}

// UpdateDramaChapterRequest 修改原文；已写好的剧本不会自动重写，需要用户点重新改编。
type UpdateDramaChapterRequest struct {
	Title             *string    `json:"title"`
	Text              *string    `json:"text"`
	ExpectedUpdatedAt *time.Time `json:"expectedUpdatedAt,omitempty"`
}

type UpdateDramaEpisodeRequest struct {
	Title        *string `json:"title"`
	SourceFormat *string `json:"sourceFormat"`
}

// InsertDramaShotRequest 在指定镜头前或后插入一个空镜头，归入同一剧情段。
type InsertDramaShotRequest struct {
	Position string `json:"position"`
}

// SetDramaCastImageRequest 用用户上传或画布采用的图片替换参考图并锁定，之后不会被重新生成覆盖。
type SetDramaCastImageRequest struct {
	ResourceID      string `json:"resourceId"`
	RestyleSegments bool   `json:"restyleSegments"`
	// Source 为 canvas 表示从精修画布采用，版本记录标为“来自画布”；空串或 upload 为直接上传。
	Source string `json:"source"`
	// TaskID 是产出这张图的画布生成任务，只用于版本来源与提示词回看；与资源对不上时忽略。
	TaskID string `json:"taskId"`
}

// AdoptDramaSegmentVideoRequest 把画布上的视频采用为剧情段当前视频。
type AdoptDramaSegmentVideoRequest struct {
	ResourceID string `json:"resourceId"`
	TaskID     string `json:"taskId"`
	// Cascade=true 时后续已生成过视频的段重新排队生成（首帧换成新视频的尾帧，保证衔接）；默认只换本段。
	// 并行出片的作品段与段互不依赖，忽略该选项。
	Cascade bool `json:"cascade"`
	// ExpectedRevision 是客户端看到的剧情段版本；版本已变时拒绝，避免覆盖刚发生的修改。
	ExpectedRevision *int64 `json:"expectedRevision"`
}

// RestoreDramaSegmentTakeRequest 把本段已有的视频版本设为当前播放版本；不新建版本记录，也不级联后续段。
type RestoreDramaSegmentTakeRequest struct {
	TakeID string `json:"takeId"`
	// ExpectedRevision 是客户端看到的剧情段版本；版本已变时拒绝，避免覆盖刚发生的修改。
	ExpectedRevision *int64 `json:"expectedRevision"`
}

// DramaCanvasAssetsRequest 为投送到画布的短剧媒体登记素材记录：画布媒体节点必须由当前用户的素材引用资源。
type DramaCanvasAssetsRequest struct {
	Resources []DramaCanvasAssetInput `json:"resources"`
}

type DramaCanvasAssetInput struct {
	ResourceID string `json:"resourceId"`
	Title      string `json:"title"`
	Category   string `json:"category"`
}

// DramaTakeView 是一个产物版本；Source 区分流水线生成（pipeline）、直接上传（upload）与画布采用（canvas）。
type DramaTakeView struct {
	ID                string `json:"id"`
	OwnerID           string `json:"ownerId"`
	Kind              string `json:"kind"`
	Version           int    `json:"version"`
	ResourceID        string `json:"resourceId"`
	TaskID            string `json:"taskId,omitempty"`
	Prompt            string `json:"prompt"`
	DurationMs        int64  `json:"durationMs,omitempty"`
	ContentDurationMs int64  `json:"contentDurationMs,omitempty"`
	Source            string `json:"source"`
	Current           bool   `json:"current"`
	CreatedAt         string `json:"createdAt"`
	// Model 是产出该版本的任务模型标识（若能关联到任务）；仅用于展示。
	Model string `json:"model,omitempty"`
}

// DramaDialogueCheck 给出按顺序和说话人核对的结果，最多展示 30 句未匹配台词。
type DramaDialogueCheck struct {
	Mode         string   `json:"mode"`
	Issue        string   `json:"issue,omitempty"`
	SourceLines  int      `json:"sourceLines"`
	MissingCount int      `json:"missingCount"`
	Missing      []string `json:"missing"`
}

type UpdateDramaSettingsRequest struct {
	ExpectedRevision   *int64         `json:"expectedRevision,omitempty"`
	Settings           *DramaSettings `json:"settings"`
	BudgetMicrocredits *int64         `json:"budgetMicrocredits"`
}

type DramaProductionView struct {
	Revision           int64           `json:"revision"`
	Status             string          `json:"status"`
	Stage              string          `json:"stage"`
	PauseReason        string          `json:"pauseReason"`
	NextAction         DramaNextAction `json:"nextAction"`
	Settings           DramaSettings   `json:"settings"`
	BudgetMicrocredits int64           `json:"budgetMicrocredits"`
	// SpentMicrocredits 是作品已实际扣费的总额：流水线任务加关联画布上的精修任务，按订单结算实收计（退回不计）。
	// CanvasSpentMicrocredits 是其中画布精修的部分；HeldMicrocredits 是尚未结算订单的冻结额（冻结中）。
	// 预算按 SpentMicrocredits + HeldMicrocredits 保守判断。
	SpentMicrocredits       int64 `json:"spentMicrocredits"`
	CanvasSpentMicrocredits int64 `json:"canvasSpentMicrocredits"`
	HeldMicrocredits        int64 `json:"heldMicrocredits"`
	PlanDone                bool  `json:"planDone"`
	PlanCursor              int   `json:"planCursor"`
	// HasDraftForm 同 DramaListItem.HasDraftForm。
	HasDraftForm   bool   `json:"hasDraftForm,omitempty"`
	SampleApproved bool   `json:"sampleApproved"`
	AssetsReleased bool   `json:"assetsReleased"`
	Logline        string `json:"logline"`
	Tone           string `json:"tone"`
	ExtractedWorld string `json:"extractedWorld,omitempty"`
	// ChapterCount / WordCount 只统计已加入制作的章节；Reserved* 是导入时未选中、尚未加入制作的原著章节。
	ChapterCount         int `json:"chapterCount"`
	WordCount            int `json:"wordCount"`
	ReservedChapterCount int `json:"reservedChapterCount"`
	ReservedWordCount    int `json:"reservedWordCount"`
}

// DramaNextAction 是作品级制作入口展示的下一步。动作只引用已有服务端能力，
// 页面不再根据集状态自行拼出互相冲突的主按钮。
type DramaNextAction struct {
	Action               string `json:"action"`
	Reason               string `json:"reason"`
	NextEpisodeID        string `json:"nextEpisodeId,omitempty"`
	NextEpisodeNumber    int    `json:"nextEpisodeNumber,omitempty"`
	NextSegmentIndex     *int   `json:"nextSegmentIndex,omitempty"`
	RequiresConfirmation bool   `json:"requiresConfirmation"`
	RecoverableCount     int    `json:"recoverableCount"`
	FailedCount          int    `json:"failedCount"`
	AwaitingMediaCount   int    `json:"awaitingMediaCount"`
}

// DramaWorkflowStep 是项目总览里的固定工序状态。状态由服务端按当前作品数据计算，
// 前端只负责把它呈现成导航和可点击的进度表。
type DramaWorkflowStep struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	State  string `json:"state"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
	Detail string `json:"detail"`
}

// DramaWorkflowSnapshot 是项目级工作流读模型。它把“现在进行到哪、系统在做什么、
// 用户是否需要介入”收敛成一个响应，避免每个页面自己拼状态。
type DramaWorkflowSnapshot struct {
	Phase              string              `json:"phase"`
	PhaseLabel         string              `json:"phaseLabel"`
	Outcome            string              `json:"outcome"`
	Progress           int                 `json:"progress"`
	CompletedEpisodes  int                 `json:"completedEpisodes"`
	TotalEpisodes      int                 `json:"totalEpisodes"`
	RunningJobs        int64               `json:"runningJobs"`
	QueuedJobs         int64               `json:"queuedJobs"`
	FailedItems        int                 `json:"failedItems"`
	WarningItems       int                 `json:"warningItems"`
	ReviewItems        int                 `json:"reviewItems"`
	AwaitingMediaCount int                 `json:"awaitingMediaCount"`
	Steps              []DramaWorkflowStep `json:"steps"`
	PrimaryAction      DramaNextAction     `json:"primaryAction"`
}

// DramaEpisodeStats 按剧情段统计进度：视频提示词写好几段、视频生成几段、失败几段。
// VideoGenerated 是当前持有视频的段数（含已过期的旧视频），删除本集前据此要求输入确认。
type DramaEpisodeStats struct {
	Segments       int64 `json:"segments"`
	PromptReady    int64 `json:"promptReady"`
	VideoReady     int64 `json:"videoReady"`
	VideoGenerated int64 `json:"videoGenerated"`
	Failed         int64 `json:"failed"`
}

type DramaEpisodeRow struct {
	Passthrough           bool              `json:"passthrough,omitempty"`
	ID                    string            `json:"id"`
	Number                int               `json:"number"`
	Title                 string            `json:"title"`
	Synopsis              string            `json:"synopsis"`
	Stage                 string            `json:"stage"`
	SourceFormat          string            `json:"sourceFormat"`
	Error                 string            `json:"error"`
	Warning               string            `json:"warning,omitempty"`
	ShotCount             int               `json:"shotCount"`
	DurationMs            int64             `json:"durationMs"`
	Approved              bool              `json:"approved"`
	MediaReleased         bool              `json:"mediaReleased"`
	RewriteReviewRequired bool              `json:"rewriteReviewRequired"`
	AwaitingMedia         bool              `json:"awaitingMedia"`
	FinalResourceID       string            `json:"finalResourceId,omitempty"`
	FinalStale            bool              `json:"finalStale"`
	Stats                 DramaEpisodeStats `json:"stats"`
	// Revision / UpdatedAt 是集记录的版本与最后更新时间（RFC3339），用于判断读到的状态是否最新。
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updatedAt"`
}

type DramaInboxItem struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Severity  string `json:"severity"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	EpisodeID string `json:"episodeId,omitempty"`
	CastID    string `json:"castId,omitempty"`
	// 以下字段供前端把同类问题折叠成组：角色/道具/场景、所在集、段号与失败环节（prompt 提示词 / video 视频）。
	CastKind      string `json:"castKind,omitempty"`
	EpisodeNumber int    `json:"episodeNumber,omitempty"`
	SegmentIndex  int    `json:"segmentIndex"`
	Media         string `json:"media,omitempty"`
}

type DramaJobView struct {
	AutoRetry        int        `json:"autoRetry,omitempty"`
	RetryLimit       int        `json:"retryLimit,omitempty"`
	NextRetryAt      *time.Time `json:"nextRetryAt,omitempty"`
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Status           string     `json:"status"`
	Label            string     `json:"label"`
	Error            string     `json:"error,omitempty"`
	EpisodeID        string     `json:"episodeId,omitempty"`
	ShotID           string     `json:"shotId,omitempty"`
	TaskID           string     `json:"taskId,omitempty"`
	CostMicrocredits int64      `json:"costMicrocredits"`
	Attempt          int        `json:"attempt"`
	Cancelable       bool       `json:"cancelable,omitempty"`
	RunWhilePaused   bool       `json:"runWhilePaused,omitempty"`
	CreatedAt        string     `json:"createdAt"`
	StartedAt        string     `json:"startedAt,omitempty"`
	FinishedAt       string     `json:"finishedAt,omitempty"`
	UpdatedAt        string     `json:"updatedAt"`
	// ProviderStage 是生成中任务的上游进度文案（如“候车 · 前面 3 条”），只在上游已接收任务时给出。
	ProviderStage string `json:"providerStage,omitempty"`
	// TaskStage 是任务当前阶段；TextChars 是流式文字任务已经输出的字符数。
	TaskStage string `json:"taskStage,omitempty"`
	Progress  int    `json:"progress,omitempty"`
	TextChars int    `json:"textChars,omitempty"`
	// Wait 是排队作业还没提交的原因（作品暂停、账号同时任务已满、本池同时生成数已满）；下一轮就会提交时为空。
	Wait string `json:"wait,omitempty"`
}

// DramaJobAttempt 是工作的一次提交记录；status 为任务状态，或 rejected（提交时被准入拒绝）。
type DramaJobAttempt struct {
	TaskID           string `json:"taskId,omitempty"`
	Status           string `json:"status"`
	Error            string `json:"error,omitempty"`
	CostMicrocredits int64  `json:"costMicrocredits"`
	At               string `json:"at"`
}

// DramaJobTaskView 是队列详情里展示的任务快照：只暴露请求参数白名单，不回显渠道配置。
type DramaJobTaskView struct {
	ID          string            `json:"id"`
	Status      string            `json:"status"`
	Stage       string            `json:"stage,omitempty"`
	Operation   string            `json:"operation,omitempty"`
	Model       string            `json:"model"`
	ModelLabel  string            `json:"modelLabel"`
	Prompt      string            `json:"prompt"`
	Params      map[string]string `json:"params"`
	Error       string            `json:"error,omitempty"`
	MediaStage  string            `json:"mediaStage,omitempty"`
	Progress    int               `json:"progress,omitempty"`
	TextChars   int               `json:"textChars,omitempty"`
	CreatedAt   string            `json:"createdAt"`
	StartedAt   string            `json:"startedAt,omitempty"`
	CompletedAt string            `json:"completedAt,omitempty"`
	ResultMode  string            `json:"resultMode,omitempty"`
	ResultText  string            `json:"resultText,omitempty"`
	ResourceIDs []string          `json:"resourceIds,omitempty"`
}

type DramaJobAttemptView struct {
	DramaJobAttempt
	Task *DramaJobTaskView `json:"task,omitempty"`
}

type DramaJobDetail struct {
	Job      DramaJobView          `json:"job"`
	Target   string                `json:"target"`
	Attempts []DramaJobAttemptView `json:"attempts"`
}

type DramaInboxRetryCounts struct {
	Images int `json:"images"`
	Videos int `json:"videos"`
}

type DramaSummary struct {
	Project    model.Project         `json:"project"`
	Production DramaProductionView   `json:"production"`
	Workflow   DramaWorkflowSnapshot `json:"workflow"`
	Episodes   []DramaEpisodeRow     `json:"episodes"`
	JobCounts  map[string]int64      `json:"jobCounts"`
	Inbox      []DramaInboxItem      `json:"inbox"`
	// InboxCount 是待处理条目的真实总数（含未列入列表的失败剧情段）；InboxFailureCount 是其中的失败项总数。
	InboxCount        int                   `json:"inboxCount"`
	InboxFailureCount int                   `json:"inboxFailureCount"`
	InboxRetryCounts  DramaInboxRetryCounts `json:"inboxRetryCounts"`
	CastCount         int                   `json:"castCount"`
}

type DramaChapterRef struct {
	SourceExcerpt *string `json:"sourceExcerpt,omitempty"`
	RevisitReason string  `json:"revisitReason,omitempty"`
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Position      int     `json:"position"`
	WordCount     int     `json:"wordCount"`
	// Reserved 表示原著章节尚未加入制作；EpisodeNumber 是使用这一章的第一集（未分到集时为 0）。只在章节目录里给出。
	Reserved      bool `json:"reserved,omitempty"`
	EpisodeNumber int  `json:"episodeNumber,omitempty"`
}

type DramaEpisodeDetail struct {
	SourceIssue     string             `json:"sourceIssue,omitempty"`
	FinalDurationMs int64              `json:"finalDurationMs,omitempty"`
	Episode         model.DramaEpisode `json:"episode"`
	Shots           []model.DramaShot  `json:"shots"`
	Segments        []DramaSegmentView `json:"segments"`
	Chapters        []DramaChapterRef  `json:"chapters"`
	Jobs            []DramaJobView     `json:"jobs"`
	// ScriptJob 是本集最近一次改编剧本的调度工作，可查看改编提示词与模型返回。
	ScriptJob  *DramaJobView `json:"scriptJob,omitempty"`
	ComposeJob *DramaJobView `json:"composeJob,omitempty"`
	// DialogueCheck 只在本集有镜头、且原文章节不与其他集共用时给出（共用时无法判断哪些台词属于本集）。
	DialogueCheck *DramaDialogueCheck `json:"dialogueCheck,omitempty"`
}

// DramaSegmentView 是一个剧情段：视频提示词、参考图、生成方式与视频结果。
type DramaSegmentView struct {
	ID string `json:"id"`
	// Revision 用于画布采用时的乐观并发校验；UpdatedAt 是段记录最后更新时间（RFC3339），段还没有记录时为空。
	Revision   int64    `json:"revision"`
	UpdatedAt  string   `json:"updatedAt,omitempty"`
	Index      int      `json:"index"`
	Title      string   `json:"title"`
	ShotIDs    []string `json:"shotIds"`
	DurationMs int64    `json:"durationMs"`
	// VideoPrompt 为生效内容：手动改写优先，其次是模型撰写的 Generated。
	VideoPrompt string `json:"videoPrompt"`
	Generated   string `json:"generated"`
	Custom      bool   `json:"custom"`
	// PromptStatus：none 无记录、queued 待撰写、running 撰写中、ready 完成、stale 过期、failed 失败、conflict 待核对、review AI 新稿待采用。
	PromptStatus string `json:"promptStatus"`
	PromptError  string `json:"promptError,omitempty"`
	// VideoStatus：空串待生成、running、ready、stale（提示词或上一段已变）、failed。
	VideoStatus            string `json:"videoStatus"`
	VideoResourceID        string `json:"videoResourceId,omitempty"`
	VideoDurationMs        int64  `json:"videoDurationMs,omitempty"`
	VideoContentDurationMs int64  `json:"videoContentDurationMs,omitempty"`
	TailFrameResourceID    string `json:"tailFrameResourceId,omitempty"`
	// VideoSeconds 优先取素材时长的向上取整秒数，生成结果缺少实长时取请求秒数。
	VideoSeconds int    `json:"videoSeconds,omitempty"`
	VideoError   string `json:"videoError,omitempty"`
	// VideoReprocessable：视频已生成并入库，只是结果回写（如抽尾帧）失败；可重新处理已有视频，不重新生成。
	VideoReprocessable bool             `json:"videoReprocessable,omitempty"`
	VideoModel         DramaModelChoice `json:"videoModel"`
	// ReferenceMode：auto 按本段镜头自动取参考图；custom 为用户指定的参考图。
	ReferenceMode      string `json:"referenceMode"`
	AudioReferenceMode string `json:"audioReferenceMode"`
	// Request 是生成本段视频时实际会发送的内容：生成方式、首帧、参考图、秒数与追加在提示词前的参考图说明。
	Request   DramaSegmentRequest `json:"request"`
	PromptJob *DramaJobView       `json:"promptJob,omitempty"`
	VideoJob  *DramaJobView       `json:"videoJob,omitempty"`
	// VideoWait 只在视频已请求（queued）但尚未提交时出现：调度实际卡住的原因，例如等待上一段或参考图。
	VideoWait string `json:"videoWait,omitempty"`
}

// DramaSegmentRequest 是一段视频请求的预演，与提交时同一函数计算。
type DramaSegmentRequest struct {
	// Operation 是实际使用的生成模式。续接使用图生视频或协议声明的参考图模式。
	Operation       string `json:"operation"`
	Seconds         int    `json:"seconds"`
	MaxVideoSeconds int    `json:"maxVideoSeconds"`
	// AspectRatio 是作品画幅；Size / Resolution 是实际发送的画面参数：声明比例参数的模型发 Size，
	// 用完整分辨率标签表达横竖的模型发 Resolution（例如 768p竖）。
	AspectRatio string `json:"aspectRatio"`
	Size        string `json:"size,omitempty"`
	Resolution  string `json:"resolution,omitempty"`
	// PromptMaxChars 是视频模型的提示词字符上限（含开头的参考图说明）；0 表示未声明。
	PromptMaxChars int `json:"promptMaxChars,omitempty"`
	// GenerateAudio 表示视频模型同步生成对白与音效；为 false 时本段视频没有声音。
	GenerateAudio bool `json:"generateAudio"`
	// FirstFrame 是上一段视频的最后一帧；第一段为空。FirstFramePending 表示上一段还没生成，生成后才能提交本段。
	FirstFrameResourceID     string                  `json:"firstFrameResourceId,omitempty"`
	FirstFramePending        bool                    `json:"firstFramePending"`
	TailFrameAsReference     bool                    `json:"tailFrameAsReference,omitempty"`
	References               []DramaSegmentReference `json:"references"`
	ReferenceAttachmentsOnly bool                    `json:"referenceAttachmentsOnly,omitempty"`
	// ReferenceCapacity 扣除首帧并受每段上限约束，ModelMaxImages 是所选模型、工作流和生成方式共同允许的图片上限。
	ReferenceCapacity int `json:"referenceCapacity"`
	ModelMaxImages    int `json:"modelMaxImages"`
	// ReferenceLimited 表示有参考图因“每段最多参考图”设置而未发送（而不是模型上限）。
	ReferenceLimited bool `json:"referenceLimited,omitempty"`
	// Header 是提交时放在提示词最前面的参考图对应说明，让模型知道每张图是谁。
	Header string `json:"header"`
	// Warning 说明请求的限制，例如模型不支持参考图、参考图超出模型上限。
	Warning     string   `json:"warning,omitempty"`
	ReviewNotes []string `json:"reviewNotes,omitempty"`
	// UnknownReferences 是提示词正文里不属于本段的“参考图N”（编号超出本段参考图数量），存在时不能提交视频。
	UnknownReferences []string `json:"unknownReferences,omitempty"`
	// AudioReferences 为按对白自动选择或用户手动指定的角色；Sent 的作为“参考音频N”随请求发送。
	// ModelMaxAudios 是视频模型声明的参考音频上限，0 表示不支持参考音频。
	AudioReferences []DramaSegmentAudioReference `json:"audioReferences"`
	ModelMaxAudios  int                          `json:"modelMaxAudios,omitempty"`
}

// DramaSegmentAudioReference 是一个说话角色的声音样本；没有随请求发送时 Note 说明原因，本段按声线描述生成该角色的对白。
type DramaSegmentAudioReference struct {
	CastID     string `json:"castId"`
	Name       string `json:"name"`
	Label      string `json:"label,omitempty"`
	ResourceID string `json:"resourceId"`
	Sent       bool   `json:"sent"`
	Note       string `json:"note,omitempty"`
}

type DramaSegmentReference struct {
	ResourceID string `json:"resourceId,omitempty"`
	CastID     string `json:"castId"`
	Label      string `json:"label"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	// Sent 表示这张参考图会随请求发送；未生成或超过模型参考图上限时为 false。
	Sent bool `json:"sent"`
}

type UpdateDramaSegmentRequest struct {
	PrioritizeReference string  `json:"prioritizeReference,omitempty"`
	MentionReference    string  `json:"mentionReference,omitempty"`
	ReferencePrompt     *string `json:"referencePrompt,omitempty"`
	ExpectedRevision    *int64  `json:"expectedRevision,omitempty"`
	// VideoPromptOverride 传空串表示恢复模型撰写的版本。
	VideoPromptOverride *string `json:"videoPromptOverride"`
	// ReferenceCastIDs 指定本段参考图（顺序即编号，可为空数组表示不发参考图）；AutoReferences=true 恢复按镜头自动取。
	ReferenceCastIDs    *[]string                    `json:"referenceCastIds"`
	AutoReferences      bool                         `json:"autoReferences"`
	ReferenceImages     *[]model.DramaReferenceImage `json:"referenceImages"`
	AudioCastIDs        *[]string                    `json:"audioCastIds"`
	AutoAudioReferences bool                         `json:"autoAudioReferences"`
}

// UpdateDramaShotRequest 修改镜头的剧本内容；镜头只是撰写视频提示词的素材，修改后本段提示词标记过期。
type UpdateDramaShotRequest struct {
	Speaker     *string `json:"speaker"`
	Dialogue    *string `json:"dialogue"`
	Action      *string `json:"action"`
	ShotSize    *string `json:"shotSize"`
	Camera      *string `json:"camera"`
	ImagePrompt *string `json:"imagePrompt"`
	VideoPrompt *string `json:"videoPrompt"`
	// Transition 是进入本镜头的转场；DurationSeconds 手动设置镜头时长。
	Transition      *string  `json:"transition"`
	DurationSeconds *float64 `json:"durationSeconds"`
}

// SetDramaCastVoiceRequest 为角色指定声音：VoiceProfileID 从声音库选，SampleResourceID 是刚上传或录制的样本音频
// （按 VoiceName 登记到声音库，同一样本重复使用同一条）。RestyleSegments 让引用该角色的剧情段视频重新生成。
type SetDramaCastVoiceRequest struct {
	VoiceProfileID   string `json:"voiceProfileId"`
	SampleResourceID string `json:"sampleResourceId"`
	VoiceName        string `json:"voiceName"`
	RestyleSegments  bool   `json:"restyleSegments"`
}

// DramaCastLookRequest 新增或修改一套角色造型：LookName 造型名，Appearance 这套造型的外观，
// FromChapter / ToChapter 默认适用的原著章节号（从 1 起，0 或 nil 表示该端不限）。
type DramaCastLookRequest struct {
	LookName         string  `json:"lookName"`
	Appearance       string  `json:"appearance"`
	ImagePrompt      *string `json:"imagePrompt"`
	ImageStyleID     *string `json:"imageStyleId"`
	ImageStyleName   *string `json:"imageStyleName"`
	ImageStylePrompt *string `json:"imageStylePrompt"`
	FromChapter      *int    `json:"fromChapter"`
	ToChapter        *int    `json:"toChapter"`
	RestyleSegments  bool    `json:"restyleSegments"`
}

type UpdateDramaCastRequest struct {
	Category          *string   `json:"category"`
	Name              *string   `json:"name"`
	Aliases           *[]string `json:"aliases"`
	Appearance        *string   `json:"appearance"`
	ImagePrompt       *string   `json:"imagePrompt"`
	ImageStyleID      *string   `json:"imageStyleId"`
	ImageStyleName    *string   `json:"imageStyleName"`
	ImageStylePrompt  *string   `json:"imageStylePrompt"`
	Description       *string   `json:"description"`
	VoiceInstructions *string   `json:"voiceInstructions"`
	Locked            *bool     `json:"locked"`
}

type CreateDramaCastRequest struct {
	Kind             string `json:"kind"`
	Category         string `json:"category"`
	Name             string `json:"name"`
	Appearance       string `json:"appearance"`
	Description      string `json:"description"`
	ImagePrompt      string `json:"imagePrompt"`
	ImageStyleID     string `json:"imageStyleId"`
	ImageStyleName   string `json:"imageStyleName"`
	ImageStylePrompt string `json:"imageStylePrompt"`
}

// 只编排当前表单的提示词，不调用模型、不保存，也不嵌入已有自定义提示词。
type DramaCastImagePromptRequest struct {
	Appearance       *string `json:"appearance"`
	ImageStyleID     *string `json:"imageStyleId"`
	ImageStyleName   *string `json:"imageStyleName"`
	ImageStylePrompt *string `json:"imageStylePrompt"`
}

type ImportDramaCastRequest struct {
	SourceProjectID string   `json:"sourceProjectId"`
	CastIDs         []string `json:"castIds"`
	MatchByName     bool     `json:"matchByName"`
	ReplaceExisting bool     `json:"replaceExisting"`
}

type ImportDramaCastResult struct {
	Imported int               `json:"imported"`
	Skipped  int               `json:"skipped"`
	Cast     []model.DramaCast `json:"cast"`
}

type DramaListItem struct {
	Project         model.Project `json:"project"`
	Status          string        `json:"status"`
	Stage           string        `json:"stage"`
	PauseReason     string        `json:"pauseReason"`
	EpisodeCount    int64         `json:"episodeCount"`
	DoneCount       int64         `json:"doneCount"`
	CoverResourceID string        `json:"coverResourceId,omitempty"`
	// CoverResourceIDs 是前几张角色参考图，卡片拼成封面；CoverResourceID 保留第一张。
	CoverResourceIDs  []string `json:"coverResourceIds,omitempty"`
	AspectRatio       string   `json:"aspectRatio"`
	StyleName         string   `json:"styleName,omitempty"`
	SpentMicrocredits int64    `json:"spentMicrocredits"`
	// HeldMicrocredits 是尚未结算订单的冻结额，口径同 DramaProductionView。
	HeldMicrocredits int64  `json:"heldMicrocredits"`
	UpdatedAt        string `json:"updatedAt"`
	// HasDraftForm 表示草稿保存了创建页表单，打开时回到创建页继续编辑。
	HasDraftForm bool `json:"hasDraftForm,omitempty"`
}

type DramaModelOption struct {
	Choice     DramaModelChoice `json:"choice"`
	Capability string           `json:"capability"`
	Label      string           `json:"label"`
	Icon       string           `json:"icon,omitempty"`
	PriceLabel string           `json:"priceLabel"`
	// MaxVideoSeconds 仅视频模型：单次最长生成秒数，0 表示未声明。
	MaxVideoSeconds int                  `json:"maxVideoSeconds,omitempty"`
	VideoDuration   *VideoDurationConfig `json:"videoDuration,omitempty"`
	MaxAudios       int                  `json:"maxAudios"`
	// MinReferenceImages 仅视频模型：模型要求的最少参考图数（含首帧），0 表示不强制参考图。
	MinReferenceImages int `json:"minReferenceImages,omitempty"`
	// TailFrameChain 是模型是否可使用上一段尾帧续接。
	TailFrameChain bool `json:"tailFrameChain,omitempty"`
	// VideoRatios 仅视频模型：能准确给出的作品画幅；不含作品画幅的模型不能用于该作品。
	VideoRatios []string `json:"videoRatios,omitempty"`
	// GenerateAudio 仅视频模型：是否同步生成对白与音效；false 时段视频没有声音。
	GenerateAudio *bool `json:"generateAudio,omitempty"`
	// VideoResolutions 仅视频模型：作品可指定的分辨率档位（如 720p、1080p）与模型默认档位；为空表示模型不提供可选分辨率。
	VideoResolutions       []string `json:"videoResolutions,omitempty"`
	DefaultVideoResolution string   `json:"defaultVideoResolution,omitempty"`
	// 以下仅图片模型：可指定的参考图分辨率档位、默认档位，以及能按默认档位准确出图的参考图画幅。
	ImageResolutions       []string `json:"imageResolutions,omitempty"`
	DefaultImageResolution string   `json:"defaultImageResolution,omitempty"`
	ImageRatios            []string `json:"imageRatios,omitempty"`
}

// DramaModelUnavailable 是平台目录里有、但短剧流水线无法使用的模型及原因，前端置灰展示而不是隐藏。
type DramaModelUnavailable struct {
	Choice DramaModelChoice `json:"choice"`
	Reason string           `json:"reason"`
}

type DramaModelCatalog struct {
	Defaults    DramaModels                        `json:"defaults"`
	Options     map[string][]DramaModelOption      `json:"options"`
	Unavailable map[string][]DramaModelUnavailable `json:"unavailable"`
}

type DramaEstimateRequest struct {
	ChapterCount int           `json:"chapterCount"`
	WordCount    int           `json:"wordCount"`
	Settings     DramaSettings `json:"settings"`
	// EpisodeMode 为 chapter 时每章一集，集数等于章节数。
	EpisodeMode string `json:"episodeMode"`
}

// DramaEstimate 的 Videos 是剧情段数（一段一次视频调用），Images 是参考图数。
type DramaEstimate struct {
	Episodes          int    `json:"episodes"`
	Shots             int    `json:"shots"`
	Images            int    `json:"images"`
	Videos            int    `json:"videos"`
	TextCalls         int    `json:"textCalls"`
	MinMicrocredits   int64  `json:"minMicrocredits"`
	MaxMicrocredits   int64  `json:"maxMicrocredits"`
	SampleMicrocredit int64  `json:"sampleMicrocredits"`
	Priced            bool   `json:"priced"`
	Note              string `json:"note"`
	DurationMinutes   int    `json:"durationMinutes"`
}

// ReleaseDramaMediaRequest 在手动模式下放行生成：assets 只放行参考图，episodes 放行指定集，all 放行全部。
type ReleaseDramaMediaRequest struct {
	Target     string   `json:"target"`
	EpisodeIDs []string `json:"episodeIds"`
}
