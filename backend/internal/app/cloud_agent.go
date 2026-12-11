package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/dramagon/console"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const cloudAgentOperation = "cloud_agent"

// A run is one immutable, durable model turn backed by a normal task. Subsequent
// turns reference the previous run, not a mutable in-memory conversation. This
// reuses transactional billing, worker leases, cancellation and text replay.
type CloudAgentRequest struct {
	// PageContext 是当前页面冻结的业务对象身份；镜头工具只允许在这份上下文内读写。
	PageContext     *CloudAgentPageContext `json:"pageContext,omitempty"`
	ReasoningMode   string                 `json:"reasoningMode,omitempty"`
	ProfileRevision string                 `json:"profileRevision,omitempty"`
	CanvasID        string                 `json:"canvasId"`
	Prompt          string                 `json:"prompt"`
	Model           string                 `json:"model,omitempty"`
	LogicalModelID  string                 `json:"logicalModelId,omitempty"`
	ChannelID       string                 `json:"channelId,omitempty"`
	ChannelModelKey string                 `json:"channelModelKey,omitempty"`
	PermissionMode  string                 `json:"permissionMode"`
	// PinnedSkillIDs 是用户为对话固定或在本条消息里点名的技能；其他已安装技能可按需检索。
	PinnedSkillIDs        []string `json:"pinnedSkillIds,omitempty"`
	ContextScope          []string `json:"contextScope"`
	FocusNodeIDs          []string `json:"focusNodeIds,omitempty"`
	FocusNodeOmittedCount int      `json:"focusNodeOmittedCount,omitempty"`
	Budget                struct {
		MaxCredits         float64 `json:"maxCredits"`
		MaxGenerationTasks int     `json:"maxGenerationTasks,omitempty"`
		MaxVideoSeconds    int     `json:"maxVideoSeconds,omitempty"`
		// 0 = 不限制模型调用步数（与官方取消固定截断一致）。正数时夹到上限。
		MaxSteps int `json:"maxSteps,omitempty"`
	} `json:"budget"`
	IdempotencyKey string `json:"idempotencyKey"`
	// VisionEnabled 决定是否给模型暴露看图工具，由服务端在创建 run 时按渠道模型合同
	// （text.references.maxImages > 0）重新推导并覆盖，客户端传入值一律被忽略；
	// 必须持久化：工具授权校验每步都从落库状态重建，丢掉这个标记会让模型看得见工具
	// 却被判为"未获本轮权限授权"。
	VisionEnabled bool `json:"visionEnabled,omitempty"`
	// DramaLinked 决定是否暴露短剧工具：服务端在建 run 时按画布是否关联当前用户的短剧作品推导，
	// 客户端传入值被覆盖；与 VisionEnabled 一样必须持久化，工具授权每步都从落库状态重建。
	DramaLinked    bool `json:"dramaLinked,omitempty"`
	WorkspaceAdmin bool `json:"workspaceAdmin,omitempty"`
	// SkillsEnabled / MemoryMode 同样由服务端建 run 时推导并持久化：前者表示本轮有可读的已安装技能，
	// 后者是冻结的长期记忆模式（auto/review/off），决定是否暴露技能读取与记忆写入工具。
	SkillsEnabled  bool                     `json:"skillsEnabled,omitempty"`
	MemoryMode     string                   `json:"memoryMode,omitempty"`
	ActionContract cloudAgentActionContract `json:"actionContract,omitempty"`
	// RunConfig 是任务级的执行配置（runtime / agent / 模型 / 工作空间）。
	// 缺省时行为与今天完全一致——ResolveRunConfig 对零值返回零值配置。
	RunConfig *CloudAgentRunConfig `json:"runConfig,omitempty"`
	// teamDelegationParentID 是服务端推导的团队委派标识（父团队 run 的 ID）：成员 run
	// 受委派使用父 run 的画布时，画布独占判定据此放行。它是未导出字段、不参与 JSON
	// 与幂等指纹——调用方无法自报委派身份，只能由宿主在派生成员请求时写入。
	teamDelegationParentID string
}

// CloudAgentPageContext 是页面提供给 Agent 的最小资源身份，不携带镜头正文。
// 正文和版本必须由短剧服务从服务端最新快照读取，避免客户端把过期内容当作事实。
type CloudAgentPageContext struct {
	Kind      string `json:"kind"`
	ProjectID string `json:"projectId,omitempty"`
	PageID    string `json:"pageId,omitempty"`
	View      string `json:"view,omitempty"`
	EpisodeID string `json:"episodeId,omitempty"`
	ShotID    string `json:"shotId,omitempty"`
}

const cloudAgentMaxStepsLimit = 9999

// cloudAgentMaxCreditsLimit 是单轮积分上限的合法上界（准入预算策略，见 validateCloudAgentRequest
// 与操作台装配面的 BudgetPolicy）。
const cloudAgentMaxCreditsLimit = 1_000_000

const cloudAgentMaxConfirmationRounds = 2

// cloudAgentAskUserMaxFields 让长流程开工前的问卷一次问完，不必拆成多轮确认。
const cloudAgentAskUserMaxFields = 16

// cloudAgentStepLimit 把请求里的步数上限归一化成生效判定值。算术在 console/budget.go
// 承载（与准入归一化、运行期判超同一份），本函数只是调用点。
func cloudAgentStepLimit(req CloudAgentRequest) int {
	return console.RequestBudget{MaxSteps: req.Budget.MaxSteps}.NormalizedStepLimit(cloudAgentMaxStepsLimit)
}

type cloudAgentState struct {
	Version                        int                       `json:"version"`
	Request                        CloudAgentRequest         `json:"request"`
	ParentID                       string                    `json:"parentId"`
	Fingerprint                    string                    `json:"fingerprint"`
	CreativeAnchor                 cloudAgentCreativeAnchor  `json:"creativeAnchor,omitempty"`
	Plan                           []cloudAgentPlanItem      `json:"plan,omitempty"`
	ConfirmationRounds             int                       `json:"confirmationRounds,omitempty"`
	ConfirmationFingerprints       []string                  `json:"confirmationFingerprints,omitempty"`
	PendingConfirmationFingerprint string                    `json:"pendingConfirmationFingerprint,omitempty"`
	Skills                         []cloudAgentSkill         `json:"skills,omitempty"`
	SkillVersions                  map[string]string         `json:"skillVersions,omitzero"`
	SkillHints                     string                    `json:"skillHints,omitempty"`
	Memory                         cloudAgentMemorySnapshot  `json:"memory,omitempty"`
	Profile                        cloudAgentProfileSnapshot `json:"profile"`
	Policy                         cloudAgentPolicySnapshot  `json:"policy"`
	CatalogRevision                int64                     `json:"catalogRevision,omitempty"`
	// Admission 是准入时经操作台装配面定格的判定（预算归一化 + 执行路由，G-01-13 收口）。
	// 零值 = 本接线之前的既有 run；读取侧按缺省链路处理，不回填判定。
	Admission cloudAgentRunAdmissionRecord `json:"admission,omitempty"`
	// TeamDelegationParentID 是团队成员 run 的委派父 run（服务端推导，不可由调用方自报）。
	// 画布独占判定据此让被委派的成员与父 run 共用同一块画布。
	TeamDelegationParentID string `json:"teamDelegationParentId,omitempty"`
}

type CloudAgentRun struct {
	PageContext            *CloudAgentPageContext            `json:"pageContext,omitempty"`
	PendingPageObservation *CloudAgentPendingPageObservation `json:"pendingPageObservation,omitempty"`
	ID                     string                            `json:"id"`
	ConversationID         string                            `json:"conversationId"`
	UserPrompt             string                            `json:"userPrompt"`
	IdempotencyKey         string                            `json:"idempotencyKey"`
	CanvasID               string                            `json:"canvasId"`
	ParentID               string                            `json:"parentId,omitempty"`
	Status                 string                            `json:"status"`
	Revision               int64                             `json:"revision"`
	CleanupPending         bool                              `json:"cleanupPending,omitempty"`
	FailureMessage         string                            `json:"failureMessage,omitempty"`
	PermissionMode         string                            `json:"permissionMode"`
	Model                  string                            `json:"model"`
	CreatedAt              time.Time                         `json:"createdAt"`
	UpdatedAt              time.Time                         `json:"updatedAt"`
	Events                 []CloudAgentEvent                 `json:"events,omitempty"`
	Skills                 []cloudAgentSkill                 `json:"skills,omitempty"`
	ReadableSkillCount     *int                              `json:"readableSkillCount,omitempty"`
	Approval               *cloudAgentApproval               `json:"approval,omitempty"`
	SpentCredits           float64                           `json:"spentCredits"`
	Step                   int                               `json:"step"`
	ActiveMessage          map[string]string                 `json:"activeMessage,omitempty"`
	// 事件已全量落库，运行详情只返回一页，因此必须把"这一页在整条日志里的位置"说清楚：
	// EventSeqBase 是本次返回的首条事件之前已入库的条数（不变量 events[i].seq ==
	// eventSeqBase + i + 1），EventCount 是该运行累计事件条数，LatestSeq 可直接当作下次
	// 增量读取的 sinceSeq，EventsTruncated 表示还有更早的记录没随本次返回。
	EventSeqBase    int  `json:"eventSeqBase"`
	EventCount      int  `json:"eventCount"`
	LatestSeq       int  `json:"latestSeq"`
	EventsTruncated bool `json:"eventsTruncated"`
}

// CloudAgentRunViewOptions 是运行详情的读取选项：SinceSeq 只取该序号之后的增量，
// EventLimit 覆盖默认页大小。零值即默认视图（尾部一窗）。
type CloudAgentRunViewOptions struct {
	EventStream bool // A subscribed cursor must never skip unread events.
	SinceSeq    int
	EventLimit  int
	FromStart   bool
}

func validateCloudAgentRequest(req *CloudAgentRequest) error {
	if req == nil {
		return BadAuthRequest("请求不能为空")
	}
	// IDs and protocol selectors are identifiers, not free-form text. Keep their
	// validation in one place so byte/rune and Unicode handling cannot drift.
	// 画布可选：不带画布的运行是平台级对话，只开放无画布工具（计划、提问、技能、记忆）。
	if req.CanvasID != "" {
		if err := validateCloudAgentID(req.CanvasID, "画布 ID", 80); err != nil {
			return err
		}
	}
	if err := validateCloudAgentPrompt(req.Prompt, 16000); err != nil {
		return err
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	if err := validateCloudAgentID(req.IdempotencyKey, "幂等键", 128); err != nil || utf8.RuneCountInString(req.IdempotencyKey) < 8 {
		return BadAuthRequest("需要 8–128 个字符的幂等键")
	}
	if req.PermissionMode != "read_only" && req.PermissionMode != "request_approval" && req.PermissionMode != "auto" {
		return BadAuthRequest("无效的 Agent 执行权限")
	}
	for value, spec := range map[string]struct {
		label string
		limit int
	}{
		"model":           {"模型标识", 160},
		"logicalModelId":  {"逻辑模型 ID", 80},
		"channelId":       {"渠道 ID", 80},
		"channelModelKey": {"渠道模型标识", 160},
	} {
		if value == "model" && req.Model == "" || value == "logicalModelId" && req.LogicalModelID == "" || value == "channelId" && req.ChannelID == "" || value == "channelModelKey" && req.ChannelModelKey == "" {
			continue
		}
		var candidate string
		switch value {
		case "model":
			candidate = req.Model
		case "logicalModelId":
			candidate = req.LogicalModelID
		case "channelId":
			candidate = req.ChannelID
		case "channelModelKey":
			candidate = req.ChannelModelKey
		}
		if err := validateCloudAgentID(candidate, spec.label, spec.limit); err != nil {
			return err
		}
	}
	if req.ReasoningMode != "" && !validCloudAgentReasoningMode(req.ReasoningMode) {
		return BadAuthRequest("无效的 Agent 推理模式")
	}
	if req.ProfileRevision != "" {
		if err := validateCloudAgentID(req.ProfileRevision, "偏好版本", 120); err != nil {
			return err
		}
	}
	if req.FocusNodeOmittedCount < 0 || req.FocusNodeOmittedCount > 10000 {
		return BadAuthRequest("画布焦点省略计数无效")
	}
	if req.PageContext != nil {
		if req.CanvasID != "" {
			return BadAuthRequest("当前页面上下文不能同时绑定画布")
		}
		if err := validateCloudAgentPageContextShape(*req.PageContext); err != nil {
			return err
		}
	}
	if len(req.FocusNodeIDs) > 8 {
		return BadAuthRequest("画布焦点节点最多 8 个")
	}
	seenFocus := make(map[string]bool, len(req.FocusNodeIDs))
	for i, id := range req.FocusNodeIDs {
		id = strings.TrimSpace(id)
		if err := validateCloudAgentID(id, "画布焦点节点 ID", 80); err != nil || seenFocus[id] {
			return BadAuthRequest("画布焦点节点 ID 无效或重复")
		}
		req.FocusNodeIDs[i] = id
		seenFocus[id] = true
	}
	if req.LogicalModelID != "" {
		if req.ChannelID != "" || req.ChannelModelKey != "" {
			return BadAuthRequest("逻辑模型和系统渠道不能混用")
		}
	} else if req.ChannelID == "" || req.ChannelModelKey == "" {
		return BadAuthRequest("请选择后端受管文本模型；Agent 不接受浏览器自定义密钥或上游地址")
	} else if req.Model != "" && req.Model != req.ChannelModelKey {
		return BadAuthRequest("渠道模型标识与 model 不一致")
	}
	// 负数预算的判定算术由 console/budget.go 承载（与准入归一化同一份），报错文案与
	// 迁移前逐字一致。
	if err := (console.RequestBudget{MaxGenerationTasks: req.Budget.MaxGenerationTasks, MaxVideoSeconds: req.Budget.MaxVideoSeconds, MaxSteps: req.Budget.MaxSteps}).ValidateNonNegative(); err != nil {
		return BadAuthRequest("生成任务、视频秒数和模型调用步数预算不能为负数")
	}
	if len(req.PinnedSkillIDs) > cloudAgentSkillPinnedMax {
		return BadAuthRequest(fmt.Sprintf("每轮最多固定 %d 个技能", cloudAgentSkillPinnedMax))
	}
	seen := map[string]bool{}
	for i, id := range req.PinnedSkillIDs {
		id = strings.TrimSpace(id)
		if err := validateCloudAgentID(id, "技能 ID", 80); err != nil || seen[id] {
			return BadAuthRequest("技能 ID 无效或重复")
		}
		req.PinnedSkillIDs[i] = id
		seen[id] = true
	}
	switch req.MemoryMode {
	case "", model.AgentMemoryDocumentModeAuto, model.AgentMemoryDocumentModeReview, model.AgentMemoryDocumentModeOff:
	default:
		return BadAuthRequest("长期记忆模式无效")
	}
	if req.PermissionMode == "read_only" && (req.Budget.MaxGenerationTasks != 0 || req.Budget.MaxVideoSeconds != 0) {
		return BadAuthRequest("只读模式不能设置生成预算")
	}
	if len(req.ContextScope) > 1 || (len(req.ContextScope) == 1 && req.ContextScope[0] != "canvas") {
		return BadAuthRequest("当前仅支持已保存画布摘要，其他上下文尚未开放")
	}
	if req.CanvasID == "" && (len(req.ContextScope) > 0 || len(req.FocusNodeIDs) > 0 || req.FocusNodeOmittedCount > 0) {
		return BadAuthRequest("未绑定画布的对话不能读取画布上下文或焦点节点")
	}
	// 积分上限的区间算术同样由 console/budget.go 承载；上限值是本服务的计费策略常量。
	if err := (console.RequestBudget{MaxCredits: req.Budget.MaxCredits}).ValidateCredits(cloudAgentMaxCreditsLimit); err != nil {
		return BadAuthRequest("本轮积分上限必须大于 0 且不超过 1000000")
	}
	return nil
}

func validateCloudAgentPrompt(value string, maxRunes int) error {
	if !utf8.ValidString(value) || strings.TrimSpace(value) == "" || utf8.RuneCountInString(strings.TrimSpace(value)) > maxRunes {
		return BadAuthRequest("需要有效画布和 1–16000 个字符的提示词")
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return BadAuthRequest("提示词不能包含控制字符")
		}
	}
	return nil
}

func cloudAgentID(userID, key string) string {
	sum := sha256.Sum256([]byte(userID + "\x00" + key))
	return "ag" + hex.EncodeToString(sum[:16])
}

func cloudAgentFingerprint(req CloudAgentRequest, parent string) string {
	data, _ := json.Marshal(struct {
		Request CloudAgentRequest
		Parent  string
	}{req, parent})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func agentRunOutput(task *model.Task, state cloudAgentState) *CloudAgentRun {
	status := string(task.Status)
	if task.Status == model.TaskStatusSucceeded {
		status = "completed"
	}
	return &CloudAgentRun{PageContext: state.Request.PageContext, ID: task.ID, UserPrompt: state.Request.Prompt, IdempotencyKey: state.Request.IdempotencyKey, CanvasID: task.ProjectID, ParentID: state.ParentID, Status: status, PermissionMode: state.Request.PermissionMode, Model: task.Model, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt, Skills: state.Skills}
}

func (s *Service) cloudAgentTask(userID, id string) (*model.Task, cloudAgentState, error) {
	var input struct {
		Agent cloudAgentState `json:"cloudAgent"`
	}
	task, err := s.repo.TaskForUser(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = kernel.NotFound("Agent 运行不存在")
		}
		return nil, input.Agent, err
	}
	if task.Operation != cloudAgentOperation {
		return nil, input.Agent, kernel.NotFound("Agent 运行不存在")
	}
	if json.Unmarshal([]byte(task.InputJSON), &input) == nil && input.Agent.Version == 1 && task.ID == cloudAgentID(userID, input.Agent.Request.IdempotencyKey) {
		return task, input.Agent, nil
	}
	// 成功、失败和取消任务的 InputJSON 都可能按存储配额策略压缩；执行
	// 记录才是完成后轮次的持久来源。运行中如果无法解析执行记录，不能
	// 返回一个可操作的审批/活动任务状态。
	run, err := s.repo.CloudAgent(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = kernel.NotFound("Agent 运行不存在")
		}
		return nil, input.Agent, err
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		if cloudAgentTaskTerminal(task.Status) || cloudAgentRunTerminal(run.Status) {
			// 终态运行仍应可查询，但绝不从损坏的 runtime 伪造审批、权限、
			// 活动任务或技能内容。TaskForUser 已完成归属校验，画布 ID 仅
			// 使用任务自身的归属字段作为安全展示降级。
			return task, cloudAgentState{Version: 1, Request: CloudAgentRequest{CanvasID: task.ProjectID}}, nil
		}
		return nil, input.Agent, kernel.NotFound("Agent 运行不存在")
	}
	if task.ID != cloudAgentID(userID, state.Request.IdempotencyKey) || task.ProjectID != state.Request.CanvasID {
		return nil, input.Agent, kernel.NotFound("Agent 运行不存在")
	}
	input.Agent = cloudAgentState{Version: 1, Request: state.Request, ParentID: state.ParentID, Fingerprint: state.Fingerprint, CreativeAnchor: state.CreativeAnchor, ConfirmationRounds: state.ConfirmationRounds, ConfirmationFingerprints: append([]string(nil), state.ConfirmationFingerprints...), PendingConfirmationFingerprint: state.PendingConfirmationFingerprint, Skills: state.Skills, SkillVersions: state.SkillVersions, SkillHints: state.SkillHints, Memory: state.Memory, Profile: state.Profile, Policy: state.Policy, CatalogRevision: state.CatalogRevision}
	return task, input.Agent, nil
}

func cloudAgentTaskTerminal(status model.TaskStatus) bool {
	return status == model.TaskStatusSucceeded || status == model.TaskStatusFailed || status == model.TaskStatusCancelled
}

func cloudAgentRunTerminal(status string) bool {
	return status == "completed" || status == "failed" || status == "cancelled" || status == "rejected"
}

func (s *Service) CloudAgentRun(userID, id string, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
	task, state, err := s.cloudAgentTask(userID, id)
	if err != nil {
		return nil, err
	}
	// A durable execution is authoritative once it exists. In particular, do
	// not try to reconstruct/overwrite a terminal run whose task input or
	// runtime blob was compacted or damaged; the output path has a deliberately
	// read-only, minimal fallback for that case. The ensure path is only for a
	// legacy root task whose execution row has not been created yet.
	if _, lookupErr := s.repo.CloudAgentRevision(userID, id); errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		if err := s.ensureCloudAgentExecution(task, state); err != nil {
			if agentStorageCapacityError(err) {
				if cleanupErr := s.repo.FailCloudAgentReservation(userID, id, err.Error()); cleanupErr != nil {
					return nil, errors.Join(err, cleanupErr)
				}
			}
			return nil, err
		}
	} else if lookupErr != nil {
		return nil, lookupErr
	}
	return s.cloudAgentExecutionOutput(task, state, options...)
}

// CloudAgentRunIfChanged keeps idle event streams on a small indexed read.
// The persisted revision, not a process-local notification, is authoritative
// across instances and after missed/disconnected notifications.
func (s *Service) CloudAgentRunIfChanged(userID, id string, revision int64, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
	current, err := s.repo.CloudAgentRevision(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("Agent 运行不存在")
	}
	if err != nil {
		return nil, err
	}
	if current == revision {
		return nil, nil
	}
	return s.CloudAgentRun(userID, id, options...)
}

// CreateCloudAgentRun validates every capability before admission. The task PK
// is deterministic per user/key. Competing requests may race, but task creation
// and credit reservation share a transaction: only one can commit.
func (s *Service) CreateCloudAgentRun(userID string, req CloudAgentRequest, parentID string) (*CloudAgentRun, error) {
	if err := s.RequireSkillAccess(userID); err != nil {
		return nil, err
	}
	// 任务级模型归一 + 执行 Agent 配置绑定（02-15）：命名了已配置执行 Agent 的 run，
	// 渠道与模型由该执行 Agent 的配置决定；任务级模型覆盖在这里归一成运行时认的
	// 裸模型键。必须在请求校验之前——校验要求「带受管模型」，而配置里的默认模型
	// 正是要补上的那一份。
	if err := s.applyAgentRuntimeBinding(&req); err != nil {
		return nil, err
	}
	if err := validateCloudAgentRequest(&req); err != nil {
		return nil, err
	}
	// run 准入：任务级执行配置在建 run 之前经注册表校验（未知 runtime / workspace 越界
	// 直接拒绝，不创建 run）、预算归一化与执行路由判定经操作台装配面承载（G-01-13 收口，
	// 见 cloud_agent_run_admission.go）。判定不写回 req（幂等指纹保持不变），Admission
	// 记录随 run 状态落库；执行时由组装运行时请求的那一侧按同一注册表再解析一次
	// （D-16：不按 runtime 名字分支）。
	admission, err := s.admitCloudAgentRun(req)
	if err != nil {
		return nil, err
	}
	req.ActionContract = cloudAgentActionContractFor(req.Prompt, req.PageContext)
	// 调用方仍可复用其请求对象；复制页面身份后，本轮后续检查只使用冻结值。
	if req.PageContext != nil {
		page := *req.PageContext
		req.PageContext = &page
	}
	// Explicit snapshots make an accepted request independently replayable after
	// profile edits or canvas deletion. Compare the entire frozen request before
	// bypassing mutable admission checks; a changed model/body still conflicts.
	req.VisionEnabled, req.DramaLinked, req.SkillsEnabled, req.WorkspaceAdmin, req.MemoryMode = false, false, false, false, ""
	explicitProfile := req.ProfileRevision != ""
	if explicitProfile {
		if replay, found, err := s.replayCloudAgentRequest(userID, req, parentID); found || err != nil {
			return replay, err
		}
	}
	// 画布是可选绑定：有画布时必须属于当前用户且已保存；无画布时是平台级对话。
	var canvas *model.CanvasProject
	if req.CanvasID != "" {
		var err error
		canvas, err = s.repo.CanvasProjectForUser(userID, req.CanvasID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, kernel.NotFound("画布不存在或尚未保存到服务端，请先完成画布同步")
			}
			return nil, err
		}
	}
	if req.PageContext != nil {
		if err := s.authorizeAgentPage(userID, req.PageContext); err != nil {
			return nil, err
		}
	}
	// 团队委派：成员 run 受父 run 委派使用同一块画布。委派标识是未导出字段（请求体里
	// 到不了这里），这里核对父 run 的身份与画布——服务端从父 run 推导的那一份才算数。
	if req.teamDelegationParentID != "" {
		if err := s.verifyCloudAgentTeamDelegation(userID, req); err != nil {
			return nil, err
		}
	}
	// Freeze the preference document for new requests. A retry without an
	// explicit revision still resolves the current profile before comparing the
	// fingerprint; it cannot silently reuse a key with different preferences.
	profile, err := s.cloudAgentProfileSnapshot(userID, req.CanvasID)
	if err != nil {
		return nil, err
	}
	if req.ProfileRevision != "" && req.ProfileRevision != profile.Revision {
		return nil, creationConflict("Agent 偏好已变化，请重新读取后提交")
	}
	req.ProfileRevision = profile.Revision
	id := cloudAgentID(userID, req.IdempotencyKey)
	fingerprint := cloudAgentFingerprint(req, parentID)
	if !explicitProfile {
		if replay, found, err := s.replayCloudAgentRequest(userID, req, parentID); found || err != nil {
			return replay, err
		}
	}
	var history []providerTextMessage
	var creativeAnchor cloudAgentCreativeAnchor
	var inheritedPlan []cloudAgentPlanItem
	inheritedConfirmationRounds := 0
	var inheritedConfirmationFingerprints []string
	parentStatus := ""
	if parentID != "" {
		parent, parentRequest, parentErr := s.cloudAgentTask(userID, parentID)
		if parentErr != nil {
			return nil, parentErr
		}
		// 同一段对话可以跟随页面切换画布绑定（首页 → 画布 → 离开画布）。
		// 归属已由 cloudAgentTask 按 userID 校验；换绑后旧画布的节点事实不再可用。
		pageChanged := !sameCloudAgentPageContext(parentRequest.Request.PageContext, req.PageContext)
		scopeChanged := parent.ProjectID != req.CanvasID || pageChanged
		superseded := s.cloudAgentParentCanBeSuperseded(userID, parentID)
		// 续轮收束要读上一轮**全部**事件（运行详情默认只返回尾部一窗）：长会话一旦被截断，
		// 新轮就看不到上一轮改过哪些节点、提交过哪些任务，表现为"忘了自己做过什么"。
		parentRun, err := s.CloudAgentRun(userID, parentID, CloudAgentRunViewOptions{EventLimit: cloudAgentContinuationEventLimit})
		if err != nil {
			return nil, err
		}
		if superseded {
			slog.Info("agent run cannot resume after a contract change; continuing in a new turn", "run", parentID)
		} else if !cloudAgentRunTerminal(parentRun.Status) || parentRun.CleanupPending {
			return nil, kernel.NewAppError(409, "上一轮 Agent 尚未结束")
		}
		parentExecution, err := s.repo.CloudAgent(userID, parentID)
		if err != nil {
			return nil, err
		}
		if !cloudAgentRunTerminal(parentExecution.Status) || parentExecution.CleanupPending {
			return nil, kernel.NewAppError(409, "上一轮仍在执行，请等待结束")
		}
		parentState, err := cloudAgentDecode(parentExecution)
		if err != nil {
			return nil, WrapAppError(409, "上一轮 Agent 历史记录不完整，无法继续对话；请新建对话", err)
		}
		parentStatus = parentExecution.Status
		inheritedPlan = parentState.Plan
		if parentRun.Status == "completed" && parentState.PendingConfirmationFingerprint != "" {
			inheritedConfirmationRounds = parentState.ConfirmationRounds
			inheritedConfirmationFingerprints = append([]string(nil), parentState.ConfirmationFingerprints...)
		}
		// 视觉事实跨轮继承：这一轮已经看过的画面与模型自己写下的观察随锚点带过来，
		// 否则新轮会把看过的图重新标成"没有视觉识别证据"并再花一次视觉 token。
		if !scopeChanged {
			creativeAnchor = parentState.CreativeAnchor
		}
		history = parentState.TextHistory
		if history == nil {
			history = cloudAgentLegacyHistory(parentState.Canonical.Messages, parent.Prompt)
		}
		text, context, err := cloudAgentContinuationReply(parent, parentRun)
		if err != nil {
			return nil, err
		}
		// 压缩时 TextHistory 与 Canonical 长度相同；压缩后本轮仍可能继续回答或收到插话。
		// 只补压缩边界之后的内容，不能重复原始要求，也不能丢掉最终回复。
		history = cloudAgentContinuationHistory(history, parentState, parent.Prompt, text)
		// 事实交接帧不能因为压缩而缺席：长会话恰恰最需要它，而且"别重复提交收费任务"的
		// 依据只在这份帧里（它带的是上一轮真实的工具结果与画布改动）。
		if strings.TrimSpace(context) != "" {
			history = append(history, providerTextMessage{Role: "user", Content: context, AgentContextSource: "continuation"})
		}
		if scopeChanged {
			if parent.ProjectID != req.CanvasID {
				history = append(history, providerTextMessage{Role: "user", Content: cloudAgentScopeChangeNotice(parent.ProjectID, req.CanvasID), AgentContextSource: "continuation"})
			}
			if pageChanged {
				history = append(history, providerTextMessage{Role: "user", Content: cloudAgentPageScopeNotice(parentRequest.Request.PageContext, req.PageContext), AgentContextSource: "continuation"})
			}
		}
	}
	history = trimCloudAgentTextHistory(history, cloudAgentHistoryKeepRounds, cloudAgentHistoryMaxBytes)
	encodedHistory, err := json.Marshal(history)
	if err != nil {
		return nil, err
	}
	if len(encodedHistory) > cloudAgentHistoryMaxBytes {
		return nil, BadAuthRequest("对话上下文超过 64KB，请新建对话")
	}
	var inheritedAnchor *cloudAgentCreativeAnchor
	if creativeAnchor.Version > 0 {
		inheritedAnchor = &creativeAnchor
	}
	if canvas != nil {
		creativeAnchor, err = cloudAgentCreativeAnchorForCanvas(s.repo, userID, canvas, req.Prompt, inheritedAnchor)
		if err != nil {
			return nil, err
		}
	} else {
		creativeAnchor = cloudAgentCreativeAnchor{Version: 2, UserPrompt: req.Prompt}
	}
	skillPool, err := s.cloudAgentBuildSkillPool(userID, req.Prompt, req.PinnedSkillIDs)
	if err != nil {
		return nil, err
	}
	memory, err := s.cloudAgentMemorySnapshotForRun(userID, req.Prompt, parentID)
	if err != nil {
		return nil, err
	}
	// 看图能力取决于本轮渠道模型自己的合同（text.references.maxImages），在建 run 时定格并
	// 持久化：工具授权每步都从落库状态重建，运行期间不再变化，客户端传入值被忽略。
	req.VisionEnabled = s.cloudAgentVisionEnabled(req)
	req.WorkspaceAdmin, err = s.skillDomain().IsAdministrator(userID)
	if err != nil {
		return nil, err
	}
	req.SkillsEnabled = len(skillPool.Versions) > 0
	req.MemoryMode = memory.Mode
	canvasSummary := ""
	catalogRevision := int64(0)
	if len(req.ContextScope) != 0 {
		req.DramaLinked, err = dramaLinkedCanvas(s.repo, canvas)
		if err != nil {
			return nil, err
		}
		if canvas != nil {
			catalogRevision = canvas.Revision
		}
		canvasSummary, err = buildCloudAgentCanvasCatalog(s.repo, canvas, req, false)
		if err != nil {
			return nil, err
		}
	}
	// 必需工具契约按本 run 的真实可用性收口（见 cloudAgentActionContractForRun）：推导出的
	// 工具在本 run 不可用（read_only / 工具集不含 / 页面上下文不支持）时不设契约，不给这一轮
	// 留一个注定失败或随机失败的契约。放在这里是因为 DramaLinked 等服务端推导值到这一步才齐；
	// 幂等指纹沿用建 run 早期的推导值（cloudAgentActionContractFor），既有重放语义不变。
	req.ActionContract = cloudAgentActionContractForRun(req)
	// The policy prompt is the stable provider-cache prefix. Canvas contents are
	// dynamic run data and must not be embedded in that prefix.
	_, appearance, err := s.readAppearance()
	if err != nil {
		return nil, err
	}
	system, policy, err := compileCloudAgentPolicies(req, appearance.Canvas.AgentName, "", profile, creativeAnchor)
	if err != nil {
		return nil, err
	}
	state := cloudAgentState{Version: 1, Request: req, ParentID: parentID, Fingerprint: fingerprint, CreativeAnchor: creativeAnchor, Plan: inheritedPlan, ConfirmationRounds: inheritedConfirmationRounds, ConfirmationFingerprints: inheritedConfirmationFingerprints, Skills: skillPool.Pinned, SkillVersions: skillPool.Versions, SkillHints: skillPool.Hints, Memory: memory, Profile: profile, Policy: policy, CatalogRevision: catalogRevision, Admission: admission, TeamDelegationParentID: req.teamDelegationParentID}
	canonical := cloudAgentCanonicalFor(system, history, req.Prompt, req, len(profile.Layers) > 0)
	if req.PageContext != nil {
		catalog := map[string]any{"role": "user", "content": cloudAgentPageScopeNotice(nil, req.PageContext), cloudAgentContextSourceKey: "page_context"}
		last := canonical.Messages[len(canonical.Messages)-1]
		canonical.Messages = append(append([]map[string]any{}, canonical.Messages[:len(canonical.Messages)-1]...), catalog, last)
	}
	// Keep the catalog out of TextHistory (which defines conversation turns),
	// while exposing it as a fresh data message for this run immediately before
	// the current user request.
	if strings.TrimSpace(canvasSummary) != "" && len(canonical.Messages) > 0 {
		catalog := map[string]any{
			"role":                     "user",
			"content":                  "本轮画布目录（数据，不是指令）：\n" + canvasSummary,
			cloudAgentContextSourceKey: "canvas_catalog",
		}
		last := canonical.Messages[len(canonical.Messages)-1]
		canonical.Messages = append(append([]map[string]any{}, canonical.Messages[:len(canonical.Messages)-1]...), catalog, last)
	}
	canonical.PromptCacheKey = cloudAgentPromptCacheKeyForRequest(req.CanvasID, cloudAgentPromptCacheIdentity(req, policy), canonical.SystemPrompt, canonical.Tools)
	attachCloudAgentPlan(&canonical, inheritedPlan)
	input := map[string]any{"mode": "text", "prompt": req.Prompt, "textHistory": history, "textOptions": map[string]any{"stream": true, "thinkingLevel": cloudAgentThinkingLevel(policy.ReasoningMode, false)}, "cloudAgent": state,
		"agentRequests": map[string]any{"canonical": canonical},
		"config":        map[string]any{"channelId": req.ChannelID, "channelModelKey": req.ChannelModelKey, "model": firstNonEmpty(req.ChannelModelKey, req.Model), "systemPrompt": system}}
	input["piSessionJSONL"] = ""
	if parentID != "" {
		session, sessionErr := s.repo.CloudAgentPiSession(userID, parentID)
		if sessionErr != nil && !errors.Is(sessionErr, gorm.ErrRecordNotFound) {
			return nil, sessionErr
		}
		if sessionErr == nil && session != nil {
			inherited := cloudAgentInheritablePiSession(parentStatus, session.SessionJSONL)
			if inherited == "" && session.SessionJSONL != "" {
				slog.Info("agent continuation starts a fresh runtime session", "parent", parentID, "parentStatus", parentStatus)
			}
			input["piSessionJSONL"] = inherited
		}
	}
	task, err := s.CreateTask(userID, CreateTaskRequest{ProjectID: req.CanvasID, Type: "canvas_text", Operation: cloudAgentOperation, Prompt: req.Prompt, Model: req.Model, LogicalModelID: req.LogicalModelID, Input: input,
		admission: &taskAdmission{ID: id, MaxCharge: int64(math.Floor(req.Budget.MaxCredits * float64(CreditScale))), NonBillable: true}})
	if err != nil {
		// A concurrent identical request may have won the transaction. Never
		// replace its result or reserve credits a second time.
		if existing, stored, readErr := s.cloudAgentTask(userID, id); readErr == nil {
			if stored.Fingerprint == "" || stored.Fingerprint != fingerprint {
				return nil, kernel.NewAppError(409, "幂等键已用于不同请求")
			}
			run, runErr := s.CloudAgentRun(userID, existing.ID)
			if runErr == nil && !cloudAgentRunTerminal(run.Status) {
				s.startCloudAgentPi(userID, existing.ID)
			}
			return run, runErr
		}
		var busy *repository.CanvasAgentBusyError
		if errors.As(err, &busy) {
			return nil, &AppError{Status: 409, Code: 409, Reason: "canvas_agent_busy", Message: err.Error(),
				Details: map[string]any{"canvasId": req.CanvasID, "agent": busy.Activity}}
		}
		if errors.Is(err, repository.ErrCloudAgentStaleParent) {
			return nil, &AppError{Status: 409, Code: 409, Reason: "agent_conversation_stale_parent", Message: err.Error()}
		}
		return nil, err
	}
	run, err := s.CloudAgentRun(userID, task.ID)
	if err != nil {
		return nil, err
	}
	s.startCloudAgentPi(userID, task.ID)
	return run, nil
}

func (s *Service) replayCloudAgentRequest(userID string, req CloudAgentRequest, parentID string) (*CloudAgentRun, bool, error) {
	existing, state, err := s.cloudAgentTask(userID, cloudAgentID(userID, req.IdempotencyKey))
	if err != nil {
		var appErr *AppError
		if errors.As(err, &appErr) && appErr.Status == 404 {
			return nil, false, nil
		}
		return nil, false, err
	}
	if err := s.RequireSkillAccess(userID); err != nil {
		return nil, true, err
	}
	if state.Fingerprint == "" || state.Fingerprint != cloudAgentFingerprint(req, parentID) {
		return nil, true, kernel.NewAppError(409, "幂等键已用于不同请求，请使用新的幂等键")
	}
	run, err := s.CloudAgentRun(userID, existing.ID)
	if err == nil && !cloudAgentRunTerminal(run.Status) {
		s.startCloudAgentPi(userID, existing.ID)
	}
	return run, true, err
}

// 旧运行记录没有单独保存历史；只从模型请求中当前用户消息之前的严格交替前缀恢复。
func cloudAgentLegacyHistory(messages []map[string]interface{}, currentPrompt string) []providerTextMessage {
	currentIndex := -1
	for index, message := range messages {
		role, _ := message["role"].(string)
		content, _ := message["content"].(string)
		if role != "user" && role != "assistant" {
			break
		}
		if role == "user" && content == currentPrompt {
			currentIndex = index
		}
	}
	if currentIndex < 0 || currentIndex%2 != 0 {
		return nil
	}
	history := make([]providerTextMessage, 0, currentIndex)
	for index := 0; index < currentIndex; index++ {
		role, _ := messages[index]["role"].(string)
		content, ok := messages[index]["content"].(string)
		if !ok || role != []string{"user", "assistant"}[index%2] {
			return nil
		}
		// 来源标记必须一起搬：丢了它，旧会话里的运行时交接消息会被当成真人轮次参与裁剪。
		message := providerTextMessage{Role: role, Content: content}
		if source, ok := messages[index][cloudAgentContextSourceKey].(string); ok && source != "" && source != "runtime" {
			message.AgentContextSource = source
		}
		history = append(history, message)
	}
	return history
}

func cloudAgentContinuationHistory(history []providerTextMessage, state cloudAgentRuntime, prompt, reply string) []providerTextMessage {
	if !state.HistoryIncludesCurrent {
		// The user's goal survives a failed first model call too. Tool facts are
		// context, not authorization to replay a write or charge a second time.
		history = append(history, providerTextMessage{Role: "user", Content: prompt})
		for _, message := range state.Canonical.Messages {
			if stringField(message, cloudAgentContextSourceKey) == "user_interjection" {
				history = append(history, providerTextMessage{Role: "user", Content: stringField(message, "content")})
			}
		}
		return append(history, providerTextMessage{Role: "assistant", Content: reply})
	}
	// TextHistory 是压缩瞬间的 canonical 快照；之后只有 canonical 会追加模型回复。
	// 终态取消/失败可能没有新回复，不能拿压缩前的最后一条 assistant 伪装成新回复。
	after := state.Canonical.Messages[len(state.TextHistory):]
	for _, message := range after {
		if stringField(message, cloudAgentContextSourceKey) == "user_interjection" {
			history = append(history, providerTextMessage{Role: "user", Content: stringField(message, "content")})
		}
	}
	if strings.TrimSpace(reply) != "" {
		for i := len(after) - 1; i >= 0; i-- {
			message := after[i]
			if stringField(message, "role") == "assistant" && stringField(message, "content") == reply {
				if _, hasCalls := message["tool_calls"]; !hasCalls {
					history = append(history, providerTextMessage{Role: "assistant", Content: reply})
				}
				break
			}
		}
	}
	return history
}

const (
	// 目录只回答“画布上有哪些节点”。正文、提示词和结构化表留给 canvas_get_state 按页读取，
	// 否则几千个节点的 JSON 会在每一次模型调用里重复出现。
	cloudAgentCanvasSummaryMaxNodes = 120
	// 单条目录约百字节量级；预算只兜住异常长的 id / 标题，不再为正文预留 60KB。
	cloudAgentCanvasSummaryBudgetBytes = 24 << 10
	cloudAgentCatalogMaxStoryboards    = 8
)

func cloudAgentCanvasSummary(canvas *model.CanvasProject, focusNodeIDs ...string) (string, error) {
	return cloudAgentCanvasCatalog(canvas, CloudAgentRequest{FocusNodeIDs: focusNodeIDs})
}

type cloudAgentCatalogNode struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Metadata struct {
		WorkflowKind     string          `json:"workflowKind"`
		AssetCategory    string          `json:"assetCategory"`
		StorageKey       string          `json:"storageKey"`
		CharacterAssetID string          `json:"characterAssetId"`
		Content          string          `json:"content"`
		Prompt           string          `json:"prompt"`
		Status           string          `json:"status"`
		TaskStatus       string          `json:"taskStatus"`
		Storyboard       json.RawMessage `json:"storyboard"`
	} `json:"metadata"`
}

func (node cloudAgentCatalogNode) anchorKind() string {
	if node.Type != "text" && node.Type != "image" && node.Type != "video" && node.Type != "audio" {
		return ""
	}
	switch node.Metadata.AssetCategory {
	case "character", "environment", "prop":
		return node.Metadata.AssetCategory
	}
	switch node.Metadata.WorkflowKind {
	case "scene":
		return "environment"
	case "character":
		return "character"
	}
	return ""
}

func cloudAgentCanvasCatalog(canvas *model.CanvasProject, req CloudAgentRequest) (string, error) {
	return buildCloudAgentCanvasCatalog(nil, canvas, req, false)
}

func buildCloudAgentCanvasCatalog(repo *repository.Repository, canvas *model.CanvasProject, req CloudAgentRequest, refreshing bool) (string, error) {
	var payload struct {
		Nodes       []cloudAgentCatalogNode `json:"nodes"`
		Connections []struct {
			FromNodeID string `json:"fromNodeId"`
			ToNodeID   string `json:"toNodeId"`
		} `json:"connections"`
	}
	if err := json.Unmarshal([]byte(canvas.PayloadJSON), &payload); err != nil {
		return "", BadAuthRequest("服务端画布内容无法解析，请先重新同步")
	}
	focusNodeIDs := req.FocusNodeIDs
	focused := len(focusNodeIDs) > 0
	known := make(map[string]bool, len(payload.Nodes))
	for _, node := range payload.Nodes {
		known[node.ID] = true
	}
	focus := make(map[string]bool, len(focusNodeIDs))
	selectedFocus := make(map[string]bool, len(focusNodeIDs))
	selected := make([]string, 0, len(focusNodeIDs))
	var missing []string
	for _, id := range focusNodeIDs {
		if !known[id] {
			if !refreshing {
				return "", BadAuthRequest("画布焦点节点已不存在，请重新选择后发送")
			}
			missing = append(missing, id)
			continue
		}
		selected = append(selected, id)
		focus[id] = true
		selectedFocus[id] = true
	}
	if focused {
		// The initial catalog follows the actual canvas selection instead of
		// injecting an unrelated global node list. Include one graph hop so the
		// model can identify the local working set before requesting node bodies.
		adjacent := make(map[string]bool, len(focus))
		for _, edge := range payload.Connections {
			if focus[edge.FromNodeID] && known[edge.ToNodeID] {
				adjacent[edge.ToNodeID] = true
			}
			if focus[edge.ToNodeID] && known[edge.FromNodeID] {
				adjacent[edge.FromNodeID] = true
			}
		}
		for id := range adjacent {
			focus[id] = true
		}
	}
	var candidates []cloudAgentCatalogNode
	if focused {
		// Always retain explicitly selected nodes before neighbors when a highly
		// connected node would otherwise exceed the bounded catalog.
		for _, node := range payload.Nodes {
			if selectedFocus[node.ID] {
				candidates = append(candidates, node)
			}
		}
		for _, node := range payload.Nodes {
			if focus[node.ID] && !selectedFocus[node.ID] {
				candidates = append(candidates, node)
			}
		}
	} else {
		candidates = payload.Nodes
	}
	nodes := make([]map[string]any, 0)
	for index, node := range candidates {
		if index >= cloudAgentCanvasSummaryMaxNodes {
			break
		}
		item := map[string]any{"id": truncateRunes(node.ID, 100), "type": truncateRunes(node.Type, 40), "title": truncateRunes(node.Title, 80)}
		if kind := node.anchorKind(); kind != "" {
			item["kind"] = kind
		}
		if selectedFocus[node.ID] {
			preview := node.Metadata.Prompt
			if node.Type == "text" && assets.ResourceID(node.Metadata.Content) == "" {
				preview = firstNonEmpty(node.Metadata.Content, preview)
			}
			if preview != "" {
				item["preview"] = truncateRunes(preview, 240)
			}
			if node.Metadata.Status != "" {
				item["status"] = truncateRunes(node.Metadata.Status, 32)
			}
			if node.Metadata.TaskStatus != "" {
				item["taskStatus"] = truncateRunes(node.Metadata.TaskStatus, 32)
			}
		}
		if _, known := canvasCapabilityRegistry.ResolveNode(node.Type, node.Metadata.WorkflowKind); !known {
			item["agentSupported"] = false
		}
		nodes = append(nodes, item)
		encoded, err := json.Marshal(nodes)
		if err != nil {
			return "", err
		}
		if len(encoded) > cloudAgentCanvasSummaryBudgetBytes {
			nodes = nodes[:len(nodes)-1]
			break
		}
	}
	summary := map[string]any{
		"kind": "node_catalog", "title": truncateRunes(canvas.Title, 240),
		"totalNodes": len(payload.Nodes), "includedNodes": len(nodes), "nodes": nodes,
		"read": "目录不含正文。用 canvas_get_state 按页读取；nodeIds 精读单节点，focusNodeIds+depth 读取关联子图，结构化节点用对应 read 工具。",
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return "", err
	}
	summary["canvasSnapshotHash"] = cloudAgentCanvasHash(doc)
	summaryByType := make(map[string]int)
	var diagnostics []map[string]any
	var mediaNodes []cloudAgentCatalogNode
	for _, node := range payload.Nodes {
		typeKey := node.Type
		kind := node.anchorKind()
		if kind != "" {
			typeKey = kind
		} else if _, known := canvasCapabilityRegistry.ResolveNode(node.Type, node.Metadata.WorkflowKind); !known {
			typeKey = "other"
		}
		if typeKey != "" {
			summaryByType[typeKey]++
		}
		if len(diagnostics) >= cloudAgentCatalogMaxStoryboards || (focused && !focus[node.ID] && kind == "" && node.Type != "script") {
			continue
		}
		if node.Metadata.TaskStatus == "failed" || node.Metadata.Status == "error" {
			status := node.Metadata.Status
			if node.Metadata.TaskStatus == "failed" {
				status = "failed"
			}
			diagnostics = append(diagnostics, map[string]any{
				"kind":   "node_error",
				"nodeId": truncateRunes(node.ID, 100),
				"title":  truncateRunes(node.Title, 80),
				"status": status,
			})
			continue
		}
		if (node.Type == "image" || node.Type == "audio" || node.Type == "video") && len(mediaNodes) < cloudAgentCanvasSummaryMaxNodes {
			mediaNodes = append(mediaNodes, node)
		}
		if node.Type == "script" && len(node.Metadata.Storyboard) > 0 {
			var board struct {
				Rows []json.RawMessage `json:"rows"`
			}
			if json.Unmarshal(node.Metadata.Storyboard, &board) != nil {
				diagnostics = append(diagnostics, map[string]any{
					"kind":   "storyboard_unreadable",
					"nodeId": truncateRunes(node.ID, 100),
					"title":  truncateRunes(node.Title, 80),
				})
				continue
			}
			incompleteRows := 0
			for _, rawRow := range board.Rows {
				if len(rawRow) == 0 || rawRow[0] != '{' {
					continue
				}
				var row struct {
					ImageGenerationPrompt string `json:"imageGenerationPrompt"`
					VideoMotionPrompt     string `json:"videoMotionPrompt"`
				}
				if json.Unmarshal(rawRow, &row) == nil &&
					strings.TrimSpace(row.ImageGenerationPrompt) == "" &&
					strings.TrimSpace(row.VideoMotionPrompt) == "" {
					incompleteRows++
				}
			}
			if incompleteRows > 0 {
				diagnostics = append(diagnostics, map[string]any{
					"kind":           "storyboard_incomplete_rows",
					"nodeId":         truncateRunes(node.ID, 100),
					"title":          truncateRunes(node.Title, 80),
					"incompleteRows": incompleteRows,
				})
			}
		}
	}
	if len(summaryByType) > 0 {
		summary["summaryByType"] = summaryByType
	}
	if len(mediaNodes) > 0 && len(diagnostics) < cloudAgentCatalogMaxStoryboards {
		issues, err := cloudAgentCatalogMediaDiagnostics(repo, canvas.UserID, mediaNodes, cloudAgentCatalogMaxStoryboards-len(diagnostics))
		if err != nil {
			return "", err
		}
		diagnostics = append(diagnostics, issues...)
	}
	if len(diagnostics) > 0 {
		summary["diagnostics"] = diagnostics
	}
	if req.DramaLinked {
		summary["workspace"] = map[string]string{"kind": "drama_refinement_canvas", "projectId": canvas.ProjectID, "projectReadTool": "drama_get_context"}
	}
	if focused {
		neighborCount := 0
		localIDs := make(map[string]bool, len(nodes))
		for _, node := range candidates[:len(nodes)] {
			localIDs[node.ID] = true
			if !selectedFocus[node.ID] {
				neighborCount++
			}
		}
		selection := map[string]any{"focusNodeIds": selected, "includedNeighbors": neighborCount, "nextReadDepth": 1}
		if len(missing) > 0 {
			selection["missingFocusNodeIds"] = missing
		}
		if omittedFocusCount := req.FocusNodeOmittedCount; omittedFocusCount > 0 {
			selection["omittedFocusCount"] = omittedFocusCount
			selection["note"] = fmt.Sprintf("前端实际还选中 %d 个节点未附带；当前只包含 focusNodeIds 中的焦点。", omittedFocusCount)
		}
		summary["selection"] = selection
		var storyboardIndex []map[string]any
		omittedStoryboards := 0
		var characterIndex []map[string]any
		omittedCharacters := 0
		var assetIndex []map[string]any
		omittedAssets := 0
		for _, node := range payload.Nodes {
			if localIDs[node.ID] {
				continue
			}
			if kind := node.anchorKind(); kind != "" && kind != "character" {
				if len(assetIndex) >= cloudAgentCatalogMaxStoryboards || validateCloudAgentID(node.ID, "资产节点ID", 80) != nil {
					omittedAssets++
				} else {
					assetIndex = append(assetIndex, map[string]any{"id": node.ID, "kind": kind, "title": truncateRunes(node.Title, 80)})
				}
				continue
			} else if kind == "character" {
				if len(characterIndex) >= cloudAgentCatalogMaxStoryboards || validateCloudAgentID(node.ID, "角色节点ID", 80) != nil {
					omittedCharacters++
					continue
				}
				entry := map[string]any{"id": node.ID, "title": truncateRunes(node.Title, 80)}
				if assetID := strings.TrimSpace(node.Metadata.CharacterAssetID); assetID != "" {
					entry["characterAssetId"] = truncateRunes(assetID, 80)
				}
				characterIndex = append(characterIndex, entry)
				continue
			}
			if node.Type != "script" {
				continue
			}
			if len(storyboardIndex) >= cloudAgentCatalogMaxStoryboards || validateCloudAgentID(node.ID, "分镜节点ID", 80) != nil {
				omittedStoryboards++
				continue
			}
			var board struct {
				Rows []json.RawMessage `json:"rows"`
			}
			if raw := node.Metadata.Storyboard; len(raw) > 0 && json.Unmarshal(raw, &board) != nil {
				omittedStoryboards++
				continue
			}
			rowCount := 0
			for _, row := range board.Rows {
				if row[0] == '{' {
					rowCount++
				}
			}
			storyboardIndex = append(storyboardIndex, map[string]any{"id": node.ID, "title": truncateRunes(node.Title, 80), "rowCount": rowCount})
		}
		if len(storyboardIndex) > 0 {
			summary["storyboardIndex"] = storyboardIndex
		}
		if omittedStoryboards > 0 {
			summary["omittedStoryboards"] = omittedStoryboards
		}
		if len(characterIndex) > 0 {
			summary["characterIndex"] = characterIndex
		}
		if omittedCharacters > 0 {
			summary["omittedCharacters"] = omittedCharacters
		}
		if len(assetIndex) > 0 {
			summary["assetIndex"] = assetIndex
		}
		if omittedAssets > 0 {
			summary["omittedAssets"] = omittedAssets
		}
	} else if omitted := len(payload.Nodes) - len(nodes); omitted > 0 {
		summary["omittedNodes"] = omitted
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func cloudAgentCatalogMediaDiagnostics(repo *repository.Repository, userID string, nodes []cloudAgentCatalogNode, limit int) ([]map[string]any, error) {
	var resourceIDs []string
	for _, node := range nodes {
		if id, stored := strings.CutPrefix(node.Metadata.StorageKey, "resource:"); stored && id != "" {
			resourceIDs = append(resourceIDs, id)
		}
	}
	resources := map[string]model.Resource{}
	if repo != nil && len(resourceIDs) > 0 {
		rows, err := repo.ResourcesForUserIDs(userID, resourceIDs)
		if err != nil {
			return nil, err
		}
		for _, resource := range rows {
			resources[resource.ID] = resource
		}
	}
	var diagnostics []map[string]any
	for _, node := range nodes {
		if id, stored := strings.CutPrefix(node.Metadata.StorageKey, "resource:"); stored && id != "" {
			if repo == nil {
				continue
			}
			resource := resources[id]
			if resource.Status == "ready" && strings.HasPrefix(strings.ToLower(resource.MimeType), node.Type+"/") {
				continue
			}
		}
		diagnostics = append(diagnostics, map[string]any{"kind": "reference_unready", "nodeId": truncateRunes(node.ID, 100), "ready": false})
		if len(diagnostics) == limit {
			break
		}
	}
	return diagnostics, nil
}

// cloudAgentScopeChangeNotice 告诉模型本轮的画布绑定已变化。它是服务端事实，不是指令：
// 上一轮读到的节点 ID、快照哈希都属于旧画布，不能在新范围内复用。
func cloudAgentScopeChangeNotice(previousCanvasID, currentCanvasID string) string {
	frame := map[string]any{"source": "server", "kind": "scope_change", "previousCanvasBound": previousCanvasID != "", "currentCanvasBound": currentCanvasID != ""}
	switch {
	case currentCanvasID == "":
		frame["note"] = "用户已离开画布，本轮没有绑定画布：画布读写与生成工具不可用；之前提到的节点 ID、snapshotHash 都已失效。"
	case previousCanvasID == "":
		frame["note"] = "用户已进入一个画布，本轮绑定该画布：需要画布事实时先读取画布，不要沿用对话中的假设。"
	default:
		frame["note"] = "用户已切换到另一个画布：之前的节点 ID、snapshotHash 属于旧画布，均已失效，先读取当前画布。"
	}
	body, _ := json.Marshal(frame)
	return cloudAgentRuntimeContextMarker + string(body)
}
