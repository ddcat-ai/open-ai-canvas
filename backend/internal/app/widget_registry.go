package app

import "yingce/backend/internal/platform"

// WidgetKey 是挂件的稳定标识：前端据此查显隐，后端据此投影。
// 挂件可用性是既有配置的投影（D-10 同源），不是第二套开关：
// 前四个从 feature_availability 派生，Agent 启动器从执行体配置派生（见 WithAgentLauncher）。
type WidgetKey string

const (
	WidgetCreditsBalance WidgetKey = "credits-balance" // 积分余额（top-bar）
	WidgetTasksEntry     WidgetKey = "tasks-entry"     // 任务中心入口（sidebar）
	WidgetInspirations   WidgetKey = "inspirations"    // 灵感入口（sidebar）
	WidgetAnnouncements  WidgetKey = "announcements"   // 公告横幅
	WidgetAgentLauncher  WidgetKey = "agent-launcher"  // Agent 启动器（全局挂件）
)

// WidgetAvailability 是挂件显隐投影：key → 是否可见。
type WidgetAvailability map[WidgetKey]bool

// ProjectWidgets 从 feature_availability 派生挂件显隐。
// 派生关系（唯一事实源就是 feature flag 本身）：
//
//	credits-balance ← CreditsEnabled
//	tasks-entry     ← TaskCenterEnabled
//	inspirations    ← InspirationSourcesVisible
//	announcements   ← WelcomeEnabled
func ProjectWidgets(features platform.FeatureAvailability) WidgetAvailability {
	return WidgetAvailability{
		WidgetCreditsBalance: features.CreditsEnabled,
		WidgetTasksEntry:     features.TaskCenterEnabled,
		WidgetInspirations:   features.InspirationSourcesVisible,
		WidgetAnnouncements:  features.WelcomeEnabled,
	}
}

// WithAgentLauncher 在 flag 派生的投影上补上 Agent 启动器。
//
// agent-launcher 不从 feature flag 派生（feature_availability 里没有 Agent 这一项），
// 从执行体配置派生（见 Service.AgentLauncherAvailable）；走同一个投影通道下发，
// 不为它另开接口。ProjectWidgets 本身保持只依赖 feature flag。
func WithAgentLauncher(widgets WidgetAvailability, available bool) WidgetAvailability {
	widgets[WidgetAgentLauncher] = available
	return widgets
}
