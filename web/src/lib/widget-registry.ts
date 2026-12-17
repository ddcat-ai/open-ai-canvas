// 挂件显隐单一事实源：前端 WidgetKey 与后端 /features 的 widgets 投影同源
// （backend/internal/app/widget_registry.go），不是第二套开关。
// 前四个由 feature flag 派生（ProjectWidgets）；agent-launcher 由执行体配置派生（WithAgentLauncher）。
export type WidgetKey = "credits-balance" | "tasks-entry" | "inspirations" | "announcements" | "agent-launcher";

export type WidgetAvailability = Record<WidgetKey, boolean>;

export const defaultWidgetAvailability: WidgetAvailability = {
    "credits-balance": true,
    "tasks-entry": true,
    inspirations: true,
    announcements: true,
    "agent-launcher": true,
};

/** 旧后端没有 widgets 字段时的部分投影：store 层合并默认值实现降级。 */
export type PartialWidgetAvailability = Partial<Record<WidgetKey, boolean>>;
