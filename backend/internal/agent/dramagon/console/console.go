// Package console 是 Dramagon runtime 的操作台层（D-02 四层结构的第三层）。
//
// 操作台按 D-02 的六个职责落目录与装配面，每个职责各有一个可调用入口：
//
//   - 进程治理：dramagon.Supervisor（拉起、身份捕获、优雅阶梯终止）
//   - 工作空间：dramagon.RunConfig 的白名单根校验（task_config.go）
//   - 并发：dramagon.Mailbox 的共享批次队列与唤醒语义（mailbox.go）
//   - 路由：routing.go（经注册表解析 runtime 与 adapter，不按名字分支）
//   - 预算：budget.go（预算上限与超限终局）
//   - 团队编排：dramagon.Team（成员只经 mailbox 协作，成员之间不直连）
//
// 复用原则（D-14）：本包不搬包根既有文件，只做装配，另加本票新增的两项（预算、路由）。
// 本包不得 import internal/app / internal/service（架构门禁），也不 import policy——
// 策略层与操作台各自独立，两边的类型由宿主在装配点对上。
//
// 生产消费现状（G-01-13 收口 + S6-a）：
//   - run 准入（app 的 admitCloudAgentRun）经本装配面取预算判定（AdmitBudget）与路由
//     判定（RouteRun），判定算术分别由 budget.go / routing.go 承载；
//   - 任务级执行配置解析（app 的 buildEnhancedPiRequest）经 Route 取路由结果，宿主
//     不再自己解析一遍 runtime / adapter / model / workspace；
//   - run 的用量记账经 NewBudget 开账本，在宿主的既有计量点记用量（计量口径仍在宿主，
//     本层只承载算术与超限判定）；
//   - 团队编排（app 的 runCloudAgentTeamSession）经 Mailbox / Team 装配，成员之间仍
//     只经 mailbox 协作、不直连。
//
// 进程治理入口（Process / dramagon.Supervisor）刻意不接生产 spawn 路径：run 执行走 pi
// bridge 的既有 StartBridge 契约（app/cloud_agent_pi_bridge.go），把 Supervisor 换上去是
// 执行体结构变更不是接线——显式 deferred 到后续票（REQ-17「console 生产消费」的
// Supervisor 段），不在本票硬造。
//
// 工作空间降级（S6-a）：本包的 Workspace 只解析与校验，不建目录。建目录等于给宿主开
// 一个任意路径写入面（白名单根下的名字仍可能被抢先占用），目录由 runtime 的
// run-directory 机制在自己的临时目录里创建；宿主侧需要落盘目录时由后续票显式引入，
// 并同步更新 docs/content/docs/backend/agent-runtime.mdx。
package console

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"yingce/backend/internal/agent/dramagon"
)

var (
	// ErrNoWorkspaceRoots 表示没有配置任何工作空间白名单根：此时工作空间一律拒绝
	// （fail-closed，不退化成任意宿主路径）。
	ErrNoWorkspaceRoots = errors.New("console: no allowed workspace root is configured")
	// ErrWorkspaceRequired 表示调用方没给工作空间标识。缺省（不指定工作空间）由宿主
	// 直接走默认链路，不经过本入口，因此空标识在这里是错误而不是"默认工作空间"。
	ErrWorkspaceRequired = errors.New("console: workspace identifier is required")
)

// Options 是操作台的装配输入。
type Options struct {
	// WorkspaceRoots 是允许分配工作空间的白名单根（绝对路径）。为空即 fail-closed。
	WorkspaceRoots []string
	// Budget 是本操作台发出的每个预算账本的上限；零值表示不限制。
	Budget Limits
	// AdapterLookup 可选：宿主提供的 adapter 注册表查询。nil 表示本层不判定 adapter
	// 是否存在，交给 runtime 侧的 adapter 注册表解析（不按名字分支）。
	AdapterLookup func(name string) bool
	// BudgetPolicy 是宿主的准入预算策略（钳位常量由宿主持有，本层只承载算术）。
	BudgetPolicy BudgetPolicy
}

// Console 是操作台的装配面：六个职责各有一个可调用入口。
type Console struct {
	roots  []string
	limits Limits
	policy BudgetPolicy
	router *Router
}

// New 装配操作台。本函数不产生副作用：不建目录、不起进程、不申请名额。
func New(options Options) *Console {
	roots := make([]string, 0, len(options.WorkspaceRoots))
	for _, root := range options.WorkspaceRoots {
		if trimmed := strings.TrimSpace(root); trimmed != "" {
			roots = append(roots, trimmed)
		}
	}
	return &Console{roots: roots, limits: options.Budget, policy: options.BudgetPolicy, router: NewRouter(roots, options.AdapterLookup)}
}

// Roots 返回工作空间白名单根（副本）。
func (c *Console) Roots() []string { return append([]string(nil), c.roots...) }

// Limits 返回操作台默认预算上限。
func (c *Console) Limits() Limits { return c.limits }

// Process 是进程治理入口：按配置构造监督者。拉起由调用方显式 Start，本入口不启动进程。
func (c *Console) Process(config dramagon.Config) (*dramagon.Supervisor, error) {
	return dramagon.NewSupervisor(config)
}

// Workspace 是工作空间入口：把标识解析成白名单根下的绝对路径。
//
// 白名单与逃逸判定复用 task_config.go 的既有实现（dramagon.RunConfig.Validate），
// 本层不另写一套。
//
// 降级（S6-a）：本入口只解析不建目录。目录本身由 runtime 的 run-directory 机制创建，
// 本层不碰宿主文件系统——建目录等于给宿主开一个任意路径写入面。调用方拿到的路径可能
// 尚不存在，这是有意的：谁创建、创建在哪，由运行时的目录机制决定。
func (c *Console) Workspace(name string) (string, error) {
	if len(c.roots) == 0 {
		return "", ErrNoWorkspaceRoots
	}
	if name == "" {
		return "", ErrWorkspaceRequired
	}
	if err := (dramagon.RunConfig{Workspace: name}).Validate(c.roots); err != nil {
		return "", err
	}
	// 分配只落在第一个根下：Validate 是按根逐个查符号链接的，不保证通过的那个就是
	// 第一个根，所以交出去的路径再复核一次，避免把链接目录当工作空间交出去。
	dir := filepath.Join(c.roots[0], filepath.Clean(name))
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("console: workspace %q must be a real directory under an allowed root, not a symlink", name)
	}
	return dir, nil
}

// Mailbox 是并发入口：建一条消息总线（共享批次队列与唤醒语义见 mailbox.go）。
func (c *Console) Mailbox() *dramagon.Mailbox { return dramagon.NewMailbox() }

// Team 是团队编排入口：成员只经 mailbox 协作，成员之间不直连（team.go）。
func (c *Console) Team(mailbox *dramagon.Mailbox, members ...dramagon.Member) (*dramagon.Team, error) {
	return dramagon.NewTeam(mailbox, members...)
}

// Route 是路由入口：经注册表解析 runtime 与 adapter（见 routing.go）。
func (c *Console) Route(config dramagon.RunConfig) (Route, error) { return c.router.Resolve(config) }

// RouteRun 是路由入口的准入判定：注册表解析 + 执行形态判定 + 矛盾拒绝（见 routing.go）。
// run 准入必须走本入口，不得在宿主侧另写一套形态判定。
func (c *Console) RouteRun(config dramagon.RunConfig, input RunRouteInput) (Route, error) {
	return c.router.RouteRun(config, input)
}

// AdmitBudget 是预算入口的准入判定：校验并归一化一次 run 准入的请求预算，算术由
// budget.go 承载（负数预算与非合法积分上限拒绝，步数上限夹到宿主策略钳位）。
// run 准入必须走本入口拿归一化结果，不得在宿主侧另留一份钳位算术。
func (c *Console) AdmitBudget(budget RequestBudget) (RequestBudget, error) {
	if err := budget.ValidateNonNegative(); err != nil {
		return RequestBudget{}, err
	}
	if err := budget.ValidateCredits(c.policy.CreditCeiling); err != nil {
		return RequestBudget{}, err
	}
	budget.MaxSteps = budget.NormalizedStepLimit(c.policy.StepCeiling)
	return budget, nil
}

// NewBudget 是预算入口：按操作台默认上限开一个 run 的预算账本（见 budget.go）。
func (c *Console) NewBudget() (*Budget, error) { return NewBudget(c.limits) }
