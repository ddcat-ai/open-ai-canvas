package app

import (
	"context"
	"fmt"

	"yingce/backend/internal/hooks"
	"yingce/backend/internal/model"
)

// 本文件是核心→域反向钩子的装配适配层：hooks 包只声明接口（不 import app），
// 四个非叶子域（短剧 / 方舟 / 电商 / 团队）与站点流量叶子域的真实实现在这里包一层后
// 注册进 hooks.Registry。适配器只做参数与返回值的直转，不承载业务判断。

// dramaAfterTaskHook 把短剧唤醒接到核心的 AfterTask 钩子。
type dramaAfterTaskHook struct{ svc *Service }

func (h dramaAfterTaskHook) AfterTask(taskID string, inputJSON string) {
	h.svc.wakeDramaAfterTask(taskID, inputJSON)
}

// arkPortraitHook 把方舟素材校验接到 PortraitReferenceValidator。
// 断言失败 fail-closed：类型不符说明调用方传错，必须报错而不是放行，
// 静默放行等于绕过方舟素材授权校验。
type arkPortraitHook struct{ svc *Service }

func (h arkPortraitHook) ValidatePortraitReferences(userID string, input any) error {
	typed, ok := input.(*canvasGenerationInput)
	if !ok {
		return fmt.Errorf("方舟素材校验收到非预期输入类型 %T", input)
	}
	return h.svc.validateArkPortraitReferences(userID, typed)
}

// ecommerceWorkbenchHook 把电商工作台提示词准备接到 WorkbenchTaskPreparer。
type ecommerceWorkbenchHook struct{ svc *Service }

func (h ecommerceWorkbenchHook) PrepareWorkbenchTask(userID string, input map[string]any, prompt string) (string, error) {
	return h.svc.prepareEcommerceWorkbenchTask(userID, input, prompt)
}

// teamAuthorizerHook 把团队排队任务授权接到 TeamAuthorizer。
type teamAuthorizerHook struct{ svc *Service }

func (h teamAuthorizerHook) AuthorizeQueuedTask(task *model.Task, teamID string) error {
	return h.svc.authorizeQueuedTeamTask(task, teamID)
}

// siteTrafficCleanerHook 把站点流量清理循环接到 SiteTrafficCleaner（叶子域，关闭时不注册）。
type siteTrafficCleanerHook struct{ svc *Service }

func (h siteTrafficCleanerHook) StartCleanup(ctx context.Context) {
	h.svc.startSiteTrafficCleanup(ctx)
}

// 编译期断言：五个适配器都满足 hooks 契约，契约改动会在这里直接报错。
var (
	_ hooks.AfterTaskHook              = dramaAfterTaskHook{}
	_ hooks.PortraitReferenceValidator = arkPortraitHook{}
	_ hooks.WorkbenchTaskPreparer      = ecommerceWorkbenchHook{}
	_ hooks.TeamAuthorizer             = teamAuthorizerHook{}
	_ hooks.SiteTrafficCleaner         = siteTrafficCleanerHook{}
)
