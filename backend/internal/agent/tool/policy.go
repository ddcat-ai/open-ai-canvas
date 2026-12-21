// Package tool 是云端 Agent 工具元数据的唯一注册表。
//
// 工具是否为写入、只读、可缓存、媒体生成、是否可沉淀经验，全部由这里的 Policy
// 推导；业务代码禁止再用工具名字面量做 OR 链或 switch 判断类别。新增工具时只需
// 在 registry 表中登记一行，漏登记会让 TestRegistryCoversPlatformTools 失败。
package tool

import (
	"slices"
	"sort"
)

// Kind 描述工具对画布和计费的影响面。
type Kind int

const (
	// KindControl 是会话控制类工具（计划、提问、记忆、偏好），不读写画布。
	KindControl Kind = iota
	// KindRead 只读取事实，不产生副作用。
	KindRead
	// KindWrite 修改画布或结构化内容，但不提交收费任务。
	KindWrite
	// KindMedia 创建草稿并提交收费生成任务，总是走独立审批。
	KindMedia
	// KindPrepare 生成临时资源或请求，不修改画布也不收费（如标注图、白模预览）。
	KindPrepare
)

// CacheScope 说明只读结果的缓存键需要绑定哪种外部版本。
type CacheScope int

const (
	CacheNone CacheScope = iota
	// CacheCanvasRevision 结果随画布 revision 失效。
	CacheCanvasRevision
	// CacheSkillVersion 结果随技能版本失效。
	CacheSkillVersion
)

// Policy 是一个工具的全部运行时分类。
type Policy struct {
	Name string
	Kind Kind
	// Cacheable 表示同参同版本的读取可复用结果。
	Cacheable bool
	// CacheScope 仅对可读工具有效，用于构造版本绑定的缓存键。
	CacheScope CacheScope
	// OffsetDefaults 列出省略时等价于 0 的分页字段，缓存键归一化使用。
	OffsetDefaults []string
	// Vision 表示工具把图片交给模型，读循环收敛时与只读工具一起收起。
	Vision bool
	// RequiresCanvas / RequiresSkills / RequiresWriteMode / RequiresDrama are visibility gates,
	// not grants of business authorization. Execution still validates ownership.
	RequiresCanvas    bool
	RequiresSkills    bool
	RequiresWriteMode bool
	// RequiresMemory 只在用户没有关闭长期记忆时暴露。
	RequiresMemory bool
	// RequiresDrama 只在画布关联了当前用户的短剧作品时暴露。
	RequiresDrama bool
	// RequiresDramaPageContext 只在当前 Agent 请求冻结了短剧页面对象身份时暴露。
	RequiresDramaPageContext bool
	RequiresWorkspace        bool
	// RequiresWorkspacePage 只在指定工作区页面暴露。页面身份来自服务端冻结的请求上下文，不能由模型声明。
	RequiresWorkspacePage string
	// RequiresWorkspacePageContext 只在浏览器当前绑定了一个真实页面时暴露控件操作。
	// 画布对话仍可导航和读取工作区，但不会携带无效的页面控件工具 schema。
	RequiresWorkspacePageContext bool
	RequiresWorkspaceAdmin       bool
	// RequiresBridge 只在管理员开启本地连接且当前用户至少有一台已绑定设备时暴露。
	RequiresBridge bool
	// AlwaysApprove 让写入在 auto 模式下也先审批：写入会改变画布以外的业务对象（如短剧版本）。
	AlwaysApprove bool
	// OutsideTransaction performs storage IO before the checkpoint transaction.
	OutsideTransaction bool
}

// Scope contains server-derived capabilities for this run, never model claims.
type Scope struct {
	Canvas         bool
	Skills         bool
	Vision         bool
	ReadOnly       bool
	IncludeProfile bool
	// Drama 表示本轮画布关联了当前用户的短剧作品，由服务端建 run 时推导。
	Drama bool
	// DramaPageContext 表示本轮请求带有服务端校验所需的短剧页面身份。
	DramaPageContext     bool
	Workspace            bool
	WorkspacePageID      string
	WorkspacePageContext bool
	WorkspaceAdmin       bool
	// Memory 表示本轮长期记忆处于开启状态（自动生效或需确认），由服务端建 run 时冻结。
	Memory bool
	// Bridge 表示本轮启用了本地 Bridge 节点工具，由服务端建 run 时推导。
	Bridge bool
}

func (p Policy) Allowed(scope Scope) bool {
	if p.Name == "" || (p.Name == AgentProfileRead && !scope.IncludeProfile) {
		return false
	}
	if !p.contextAllowed(scope) || !p.workspaceAllowed(scope) {
		return false
	}
	if (p.Vision && !scope.Vision) || ((p.Write() || p.RequiresWriteMode) && scope.ReadOnly) {
		return false
	}
	return true
}

func (p Policy) contextAllowed(scope Scope) bool {
	return (!p.RequiresCanvas || scope.Canvas) &&
		(!p.RequiresSkills || scope.Skills) &&
		(!p.RequiresMemory || scope.Memory) &&
		(!p.RequiresBridge || scope.Bridge) &&
		(!p.RequiresDrama || scope.Drama) &&
		(!p.RequiresDramaPageContext || scope.DramaPageContext)
}

func (p Policy) workspaceAllowed(scope Scope) bool {
	return (!p.RequiresWorkspace || scope.Workspace) &&
		(p.RequiresWorkspacePage == "" || (scope.Workspace && scope.WorkspacePageID == p.RequiresWorkspacePage)) &&
		(!p.RequiresWorkspacePageContext || scope.WorkspacePageContext) &&
		(!p.RequiresWorkspaceAdmin || (scope.Workspace && scope.WorkspaceAdmin))
}

// Write 表示该工具会产生画布写入或收费任务。
func (p Policy) Write() bool { return p.Kind == KindWrite || p.Kind == KindMedia }

// ReadOnly 表示该工具计入只读循环预算。
func (p Policy) ReadOnly() bool { return p.Kind == KindRead }

// Media 表示该工具提交收费媒体任务。
func (p Policy) Media() bool { return p.Kind == KindMedia }

func (p Policy) ApprovalRequired(permissionMode string) bool {
	return p.Media() || (p.Write() && (p.AlwaysApprove || permissionMode == "request_approval"))
}

// 工具名常量。业务包引用这些常量而不是字符串字面量。
const (
	AgentProfileRead       = "agent_profile_read"
	PlanUpdate             = "plan_update"
	AskUser                = "ask_user"
	PrevisSceneRead        = "previs_scene_read"
	PrevisPreview          = "previs_preview"
	PrevisSceneCreate      = "previs_scene_create"
	PrevisApplyPatch       = "previs_apply_patch"
	CanvasListNodeTypes    = "canvas_list_node_types"
	CanvasGetState         = "canvas_get_state"
	CanvasReadText         = "canvas_read_text"
	CanvasReadBatchTable   = "canvas_read_batch_table"
	CanvasReadStoryboard   = "canvas_read_storyboard"
	ImageTextDetect        = "image_text_detect"
	ImageAnnotationRender  = "image_annotation_render"
	SkillReadFile          = "skill_read_file"
	SkillSearch            = "skill_search"
	SkillMarketSearch      = "skill_market_search"
	SkillRecommend         = "skill_recommend"
	TaskGet                = "task_get"
	CanvasInspectImage     = "canvas_inspect_image"
	MemoryUpdate           = "memory_update"
	MemorySearch           = "memory_search"
	MCPListTools           = "mcp_list_tools"
	MCPCallTool            = "mcp_call_tool"
	BridgeListDevices      = "bridge_list_devices"
	BridgeListCapabilities = "bridge_list_capabilities"
	BridgeSubmitJob        = "bridge_submit_job"
	BridgeGetJob           = "bridge_get_job"
	BridgeCancelJob        = "bridge_cancel_job"
	ImageLayerSplit        = "image_layer_split"
	ModelList              = "model_list"
	CanvasCreateStoryboard = "canvas_create_storyboard"
	CanvasEditStoryboard   = "canvas_edit_storyboard"
	CanvasCreateCharacter  = "canvas_create_character"
	CanvasEditBatchTable   = "canvas_edit_batch_table"
	CanvasApplyOps         = "canvas_apply_ops"
	CanvasArrangeNodes     = "canvas_arrange_nodes"
	GenerateMedia          = "generate_media"
	GenerateMediaBatch     = "generate_media_batch"
	MediaBatchControl      = "media_batch_control"
	CanvasBuildBoard       = "canvas_build_board"
	CanvasPreflight        = "canvas_preflight"
	DramaGetContext        = "drama_get_context"
	DramaAdoptCanvasMedia  = "drama_adopt_canvas_media"
	DramaShotRead          = "drama_shot_read"
	DramaShotUpdate        = "drama_shot_update"
	DramaStudioRead        = "drama_studio_read"
	DramaSettingsUpdate    = "drama_settings_update"
	DramaOpenView          = "drama_open_view"
	DramaModelList         = "drama_model_list"
	DramaProjectCreate     = "drama_project_create"
	DramaEpisodeCreate     = "drama_episode_create"
	DramaChapterRead       = "drama_chapter_read"
	DramaChapterUpdate     = "drama_chapter_update"
	WorkspaceRead          = "workspace_read"
	WorkspaceOpen          = "workspace_open"
	WorkspaceControl       = "workspace_page_control"
	WorkspaceFormAction    = "workspace_form_action"
	WorkspaceCanvasCreate  = "workspace_canvas_create"
	AdminChannelRead       = "admin_channel_read"
	AdminChannelUpdate     = "admin_channel_update"
)

var offsets = []string{"offset", "connectionOffset", "storyboardOffset"}

var registry = map[string]Policy{}

func register(p Policy) {
	if _, exists := registry[p.Name]; exists {
		panic("agent tool registered twice: " + p.Name)
	}
	registry[p.Name] = p
}

func init() {
	for _, p := range policies() {
		register(p)
	}
}

func policies() []Policy {
	return []Policy{
		{Name: AgentProfileRead, Kind: KindRead, Cacheable: true},
		{Name: MemorySearch, Kind: KindRead, RequiresMemory: true, OutsideTransaction: true},
		{Name: MCPListTools, Kind: KindRead, OutsideTransaction: true},
		{Name: MCPCallTool, Kind: KindWrite, AlwaysApprove: true, OutsideTransaction: true},
		{Name: BridgeListDevices, Kind: KindRead, RequiresBridge: true, OutsideTransaction: true},
		{Name: BridgeListCapabilities, Kind: KindRead, RequiresBridge: true, OutsideTransaction: true},
		{Name: BridgeSubmitJob, Kind: KindWrite, RequiresBridge: true, AlwaysApprove: true, OutsideTransaction: true},
		{Name: BridgeGetJob, Kind: KindRead, RequiresBridge: true, OutsideTransaction: true},
		{Name: BridgeCancelJob, Kind: KindWrite, RequiresBridge: true, AlwaysApprove: true, OutsideTransaction: true},
		{Name: PlanUpdate, Kind: KindControl},
		{Name: AskUser, Kind: KindControl},
		{Name: PrevisSceneRead, Kind: KindRead, Cacheable: true, CacheScope: CacheCanvasRevision, RequiresCanvas: true},
		{Name: PrevisPreview, Kind: KindPrepare, RequiresCanvas: true, RequiresWriteMode: true},
		{Name: PrevisSceneCreate, Kind: KindWrite, RequiresCanvas: true},
		{Name: PrevisApplyPatch, Kind: KindWrite, RequiresCanvas: true},
		{Name: CanvasListNodeTypes, Kind: KindRead, RequiresCanvas: true},
		{Name: CanvasGetState, Kind: KindRead, Cacheable: true, CacheScope: CacheCanvasRevision, OffsetDefaults: offsets, RequiresCanvas: true},
		{Name: CanvasReadText, Kind: KindRead, CacheScope: CacheCanvasRevision, OffsetDefaults: offsets, RequiresCanvas: true, OutsideTransaction: true},
		{Name: CanvasReadBatchTable, Kind: KindRead, OffsetDefaults: offsets, RequiresCanvas: true},
		{Name: CanvasReadStoryboard, Kind: KindRead, Cacheable: true, CacheScope: CacheCanvasRevision, OffsetDefaults: offsets, RequiresCanvas: true},
		{Name: ImageTextDetect, Kind: KindPrepare, RequiresCanvas: true},
		{Name: ImageAnnotationRender, Kind: KindPrepare, RequiresCanvas: true, OutsideTransaction: true},
		{Name: SkillReadFile, Kind: KindRead, Cacheable: true, CacheScope: CacheSkillVersion, OffsetDefaults: offsets, RequiresSkills: true, OutsideTransaction: true},
		{Name: SkillSearch, Kind: KindRead, RequiresSkills: true, OutsideTransaction: true},
		{Name: SkillMarketSearch, Kind: KindRead, OutsideTransaction: true},
		{Name: SkillRecommend, Kind: KindControl},
		{Name: TaskGet, Kind: KindRead},
		{Name: CanvasInspectImage, Kind: KindPrepare, Vision: true, RequiresCanvas: true},
		{Name: MemoryUpdate, Kind: KindControl, RequiresWriteMode: true, RequiresMemory: true, OutsideTransaction: true},
		{Name: ImageLayerSplit, Kind: KindMedia, RequiresCanvas: true},
		{Name: ModelList, Kind: KindRead, Cacheable: true, RequiresCanvas: true, RequiresWriteMode: true, OutsideTransaction: true},
		{Name: CanvasCreateStoryboard, Kind: KindWrite, RequiresCanvas: true},
		{Name: CanvasEditStoryboard, Kind: KindWrite, RequiresCanvas: true},
		{Name: CanvasCreateCharacter, Kind: KindWrite, RequiresCanvas: true},
		{Name: CanvasEditBatchTable, Kind: KindWrite, RequiresCanvas: true},
		{Name: CanvasApplyOps, Kind: KindWrite, RequiresCanvas: true},
		{Name: CanvasArrangeNodes, Kind: KindWrite, RequiresCanvas: true},
		{Name: GenerateMedia, Kind: KindMedia, RequiresCanvas: true},
		// 批量生成一次审批覆盖多条收费任务；批准后的放行、重试与取消由 media_batch_control
		// 在已批准的明细和额度内执行，本身不再产生新的收费授权，因此归为会话控制类。
		{Name: GenerateMediaBatch, Kind: KindMedia, RequiresCanvas: true},
		{Name: MediaBatchControl, Kind: KindControl, RequiresCanvas: true, RequiresWriteMode: true},
		{Name: CanvasBuildBoard, Kind: KindWrite, RequiresCanvas: true},
		{Name: CanvasPreflight, Kind: KindRead, RequiresCanvas: true, RequiresWriteMode: true, OutsideTransaction: true},
		{Name: DramaGetContext, Kind: KindRead, RequiresCanvas: true, RequiresDrama: true, OutsideTransaction: true},
		{Name: DramaAdoptCanvasMedia, Kind: KindWrite, RequiresCanvas: true, RequiresDrama: true, AlwaysApprove: true},
		{Name: DramaShotRead, Kind: KindRead, RequiresDramaPageContext: true},
		{Name: DramaShotUpdate, Kind: KindWrite, RequiresDramaPageContext: true, AlwaysApprove: true},
		{Name: DramaStudioRead, Kind: KindRead, RequiresDramaPageContext: true},
		{Name: DramaSettingsUpdate, Kind: KindWrite, RequiresDramaPageContext: true, AlwaysApprove: true},
		{Name: DramaOpenView, Kind: KindControl, RequiresDramaPageContext: true},
		{Name: DramaModelList, Kind: KindRead, Cacheable: true, RequiresDramaPageContext: true},
		{Name: DramaProjectCreate, Kind: KindWrite, RequiresWorkspace: true, AlwaysApprove: true},
		{Name: DramaEpisodeCreate, Kind: KindWrite, RequiresDramaPageContext: true, AlwaysApprove: true},
		{Name: DramaChapterRead, Kind: KindRead, RequiresDramaPageContext: true},
		{Name: DramaChapterUpdate, Kind: KindWrite, RequiresDramaPageContext: true, AlwaysApprove: true},
		{Name: WorkspaceRead, Kind: KindRead, RequiresWorkspace: true},
		{Name: WorkspaceOpen, Kind: KindControl, RequiresWorkspace: true},
		{Name: WorkspaceControl, Kind: KindControl, RequiresWorkspace: true, RequiresWorkspacePageContext: true},
		{Name: WorkspaceFormAction, Kind: KindWrite, RequiresWorkspace: true, RequiresWorkspacePageContext: true, AlwaysApprove: true},
		{Name: WorkspaceCanvasCreate, Kind: KindWrite, RequiresWorkspace: true, AlwaysApprove: true},
		{Name: AdminChannelRead, Kind: KindRead, Cacheable: true, RequiresWorkspaceAdmin: true},
		{Name: AdminChannelUpdate, Kind: KindWrite, RequiresWorkspaceAdmin: true, AlwaysApprove: true},
	}
}

// Get 返回工具策略；未登记的工具名返回 false，调用方必须按未知工具处理。
func Get(name string) (Policy, bool) {
	p, ok := registry[name]
	p.OffsetDefaults = slices.Clone(p.OffsetDefaults)
	return p, ok
}

// Of 返回工具策略的副本，未知工具按不可写、不可缓存处理。
func Of(name string) Policy {
	p, _ := Get(name)
	return p
}

// Names 返回全部登记工具名（字典序），用于覆盖性测试。
func Names() []string {
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
