package kernel

// 业务信封 code：成功为 0；失败默认等于 HTTP 状态。需要区分同一状态的不同原因时，用 status*100+n。
// 不使用与 HTTP 无关的 1001/2001 号段，避免和现有 42901 以及前端按 status/code 判断重试打架。
const (
	CodeOK = 0

	CodeInvalidArgument = 400
	CodeUnauthorized    = 401
	CodeForbidden       = 403
	CodeNotFound        = 404
	CodeConflict        = 409
	CodeTooManyRequests = 429
	CodeInternal        = 500
	CodeBadGateway      = 502
	CodeUnavailable     = 503
	CodeTimeout         = 504

	CodeQuotaExceeded            = 40301
	CodeStorageReadOnly          = 40302
	CodeIdempotencyConflict      = 40901
	CodeCanvasResourcesMissing   = 40902
	CodeRateLimited              = 42901
	CodePlanPurchaseLimitReached = 40303
	CodePlanMigrationRequired    = 40903
	CodeAccountNotRegistered     = 40401
)

// ErrorReason 是稳定机器可读原因，前端应判断 reason 而不是解析 msg。
type ErrorReason string

const (
	ReasonInvalidArgument              ErrorReason = "invalid_argument"
	ReasonUnauthorized                 ErrorReason = "unauthorized"
	ReasonForbidden                    ErrorReason = "forbidden"
	ReasonNotFound                     ErrorReason = "not_found"
	ReasonConflict                     ErrorReason = "conflict"
	ReasonProjectNameConflict          ErrorReason = "project_name_conflict"
	ReasonSkillVersionConflict         ErrorReason = "skill_version_conflict"
	ReasonCanvasResourcesMissing       ErrorReason = "canvas_history_resources_missing"
	ReasonFailedPrecondition           ErrorReason = "failed_precondition"
	ReasonQuotaExceeded                ErrorReason = "quota_exceeded"
	ReasonAgentHistoryCapacityExceeded ErrorReason = "agent_history_capacity_exceeded"
	// 账号文件容量不足：前端据此展示扩容入口，与每日上传量等其它额度区分。
	ReasonStorageCapacityExceeded ErrorReason = "storage_capacity_exceeded"
	// 账号超出文件容量且宽限期已过：只允许读取、删除和购买扩容。
	ReasonStorageReadOnly ErrorReason = "storage_read_only"
	// 短剧作品预算已用完（含关联画布上的精修花费）：画布生成任务也被拒绝，提高预算后可继续。
	ReasonDramaBudgetExhausted ErrorReason = "drama_budget_exhausted"
	// 采用到剧情段时段版本已变（调度或其他页面刚改过），客户端需刷新后重新确认。
	ReasonDramaSegmentChanged ErrorReason = "drama_segment_changed"
	// 删除的集生成过视频：客户端需让用户输入“第 N 集”，带 confirm 重新提交。
	ReasonDramaEpisodeConfirmRequired ErrorReason = "drama_episode_confirm_required"
	// 插话时本轮已经结束：客户端把这条留在本机队列，作为下一轮发送。
	ReasonAgentInterjectionRunFinished ErrorReason = "agent_interjection_run_finished"
	// 撤回时插话已送达模型或已结束，不能再撤回。
	ReasonAgentInterjectionDelivered ErrorReason = "agent_interjection_already_delivered"
	// Agent 运行状态被并发写入，多次重读重试仍冲突；可稍后原样重试。
	ReasonAgentRunStateBusy        ErrorReason = "agent_run_state_busy"
	ReasonRateLimited              ErrorReason = "rate_limited"
	ReasonUnavailable              ErrorReason = "unavailable"
	ReasonTimeout                  ErrorReason = "timeout"
	ReasonInternal                 ErrorReason = "internal"
	ReasonBadGateway               ErrorReason = "bad_gateway"
	ReasonUpstreamDNSFailed        ErrorReason = "upstream_dns_failed"
	ReasonModelEarlyAccess         ErrorReason = "model_early_access"
	ReasonPlanMigrationRequired    ErrorReason = "plan_migration_required"
	ReasonPlanPurchaseLimitReached ErrorReason = "plan_purchase_limit_reached"
	ReasonPlanNotPurchasable       ErrorReason = "plan_not_purchasable"
	ReasonAccountNotRegistered     ErrorReason = "account_not_registered"
)

func ReasonForStatus(status int) ErrorReason {
	switch status {
	case CodeInvalidArgument:
		return ReasonInvalidArgument
	case CodeUnauthorized:
		return ReasonUnauthorized
	case CodeForbidden:
		return ReasonForbidden
	case CodeNotFound:
		return ReasonNotFound
	case CodeConflict:
		return ReasonConflict
	case CodeTooManyRequests:
		return ReasonRateLimited
	case CodeBadGateway:
		return ReasonBadGateway
	case CodeUnavailable:
		return ReasonUnavailable
	case CodeTimeout:
		return ReasonTimeout
	default:
		if status >= 500 {
			return ReasonInternal
		}
		return ReasonInvalidArgument
	}
}

func PlanMigrationRequired(message string) *AppError {
	return &AppError{Status: CodeConflict, Code: CodePlanMigrationRequired, Reason: ReasonPlanMigrationRequired, Message: message}
}

func PlanPurchaseLimitReached(message string) *AppError {
	return &AppError{Status: CodeForbidden, Code: CodePlanPurchaseLimitReached, Reason: ReasonPlanPurchaseLimitReached, Message: message}
}

func PlanNotPurchasable(message string) *AppError {
	return &AppError{Status: CodeInvalidArgument, Code: CodeInvalidArgument, Reason: ReasonPlanNotPurchasable, Message: message}
}
