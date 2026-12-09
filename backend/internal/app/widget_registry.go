package app

import "yingce/backend/internal/platform"

// WidgetKey 是挂件的稳定标识：前端据此查显隐，后端据此投影。
// 挂件可用性是 feature_availability 的投影（D-10 同源），不是第二套开关。
type WidgetKey string

const (
	WidgetCreditsBalance WidgetKey = "credits-balance" // 积分余额（top-bar）
	WidgetTasksEntry     WidgetKey = "tasks-entry"     // 任务中心入口（sidebar）
	WidgetInspirations   WidgetKey = "inspirations"    // 灵感入口（sidebar）
	WidgetAnnouncements  WidgetKey = "announcements"   // 公告横幅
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
