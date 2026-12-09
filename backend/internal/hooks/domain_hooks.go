// Package hooks 定义核心→域的反向钩子：核心只依赖接口，域实现在装配时注册。
// 形态照 auth.Host（Host 由组合根注入，避免 auth → service 回环）；本包不 import app。
package hooks

import (
	"context"

	"yingce/backend/internal/model"
)

// AfterTaskHook 在任务进入终态后唤醒域调度（短剧编排用）。
type AfterTaskHook interface {
	AfterTask(taskID string, inputJSON string)
}

// PortraitReferenceValidator 校验生成任务引用的方舟素材 ID。
//
// input 用 any 承载：宿主侧是 app 私有类型 canvasGenerationInput，本包不能引用。
// 宿主适配器必须做类型断言，断言失败要返回错误（fail-closed），
// 绝不能静默放行——静默放行等于绕过方舟素材授权校验。
type PortraitReferenceValidator interface {
	ValidatePortraitReferences(userID string, input any) error
}

// WorkbenchTaskPreparer 准备电商工作台任务的提示词。
type WorkbenchTaskPreparer interface {
	PrepareWorkbenchTask(userID string, input map[string]any, prompt string) (string, error)
}

// TeamAuthorizer 授权排队中的团队任务。
type TeamAuthorizer interface {
	AuthorizeQueuedTask(task *model.Task, teamID string) error
}

// SiteTrafficCleaner 启动站点流量清理（叶子域，关闭时不启动）。
type SiteTrafficCleaner interface {
	StartCleanup(ctx context.Context)
}

// Registry 是宿主持有的钩子注册表：字段为 nil 表示对应域未注册（= 关闭态，走 Noop）。
type Registry struct {
	AfterTask   AfterTaskHook
	Portrait    PortraitReferenceValidator
	Workbench   WorkbenchTaskPreparer
	Team        TeamAuthorizer
	SiteTraffic SiteTrafficCleaner
}

// AfterTaskFor 返回注册的 AfterTask 实现；未注册或 Registry 为 nil 时返回 Noop。
func (r *Registry) AfterTaskFor() AfterTaskHook {
	if r == nil || r.AfterTask == nil {
		return noopAfterTask{}
	}
	return r.AfterTask
}

// PortraitFor 返回注册的 PortraitReferenceValidator 实现；未注册或 Registry 为 nil 时返回 Noop。
func (r *Registry) PortraitFor() PortraitReferenceValidator {
	if r == nil || r.Portrait == nil {
		return noopPortrait{}
	}
	return r.Portrait
}

// WorkbenchFor 返回注册的 WorkbenchTaskPreparer 实现；未注册或 Registry 为 nil 时返回 Noop。
func (r *Registry) WorkbenchFor() WorkbenchTaskPreparer {
	if r == nil || r.Workbench == nil {
		return noopWorkbench{}
	}
	return r.Workbench
}

// TeamFor 返回注册的 TeamAuthorizer 实现；未注册或 Registry 为 nil 时返回 Noop。
func (r *Registry) TeamFor() TeamAuthorizer {
	if r == nil || r.Team == nil {
		return noopTeam{}
	}
	return r.Team
}

// SiteTrafficFor 返回注册的 SiteTrafficCleaner 实现；未注册或 Registry 为 nil 时返回 Noop。
func (r *Registry) SiteTrafficFor() SiteTrafficCleaner {
	if r == nil || r.SiteTraffic == nil {
		return noopSiteTraffic{}
	}
	return r.SiteTraffic
}

// noopAfterTask 是 AfterTaskHook 的关闭态实现：没有短剧域时不唤醒任何调度。
type noopAfterTask struct{}

func (noopAfterTask) AfterTask(string, string) {}

// noopPortrait 是 PortraitReferenceValidator 的关闭态实现：没有方舟域时不校验素材引用。
type noopPortrait struct{}

func (noopPortrait) ValidatePortraitReferences(string, any) error { return nil }

// noopWorkbench 是 WorkbenchTaskPreparer 的关闭态实现：没有电商域时不改写提示词，
// 因此原样回传调用方传入的 prompt。
//
// 这里刻意不返回空串：宿主调用点（app 的任务准入）把空提示词当作
// "prompt is required" 拒绝，返回空串会让所有任务在无电商域时装配下直接创建失败。
// 原样回传才是"不改写提示词"的语义，也与改造前 prepareEcommerceWorkbenchTask
// 对非电商任务的返回值一致。
type noopWorkbench struct{}

func (noopWorkbench) PrepareWorkbenchTask(_ string, _ map[string]any, prompt string) (string, error) {
	return prompt, nil
}

// noopTeam 是 TeamAuthorizer 的关闭态实现：没有团队域时不拦截排队任务。
type noopTeam struct{}

func (noopTeam) AuthorizeQueuedTask(*model.Task, string) error { return nil }

// noopSiteTraffic 是 SiteTrafficCleaner 的关闭态实现：没有站点流量域时不启动清理循环。
type noopSiteTraffic struct{}

func (noopSiteTraffic) StartCleanup(context.Context) {}
