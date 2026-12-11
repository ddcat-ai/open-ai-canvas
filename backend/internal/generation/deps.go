package generation

import (
	"context"

	"yingce/backend/internal/protocol"
)

// MediaResolver 水合参考媒体（资源 URL / data URL），由组合根注入，避免 generation → service 回环。
type MediaResolver interface {
	HydrateGenerationMedia(userID string, input *Input, preferURL bool) error
}

// TaskProgress 写入任务进度/日志。
type TaskProgress interface {
	SyncProviderTaskProgress(taskID string, responseBody []byte)
	Log(userID, taskID, level, message, payload string) error
}

// ChannelLimiter 渠道并发槽与熔断结果。
type ChannelLimiter interface {
	AcquireChannelSlot(ctx context.Context, channelID string) (release func(), err error)
	RecordChannelResult(channelID string, success bool)
}

// MediaPersister 持久化生成结果与资源 URL。
type MediaPersister interface {
	PersistGeneratedMediaResult(ctx context.Context, userID, taskID string, result map[string]interface{}) (map[string]interface{}, error)
}

// 计费终态钩子不在本包声明：统一走 internal/billing 的切面（billing.Aspect），
// 由组合根装配。历史上这里曾有一套按 taskID 的 BillingHooks，已删除——
// 第二套钩子形态会让「关掉计费」需要改两处（违反 D-15 切面统一）。
//
// Deps 是 Engine 的外部端口集合；禁止持有组合根或回环到 service。
type Deps struct {
	Media    MediaResolver
	Progress TaskProgress
	Channel  ChannelLimiter
	Persist  MediaPersister
	// Registry 可选；为空时 Engine 使用官方插件包回退表。
	Registry *protocol.Registry
}
