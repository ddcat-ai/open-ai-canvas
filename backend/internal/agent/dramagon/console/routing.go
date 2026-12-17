package console

import (
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/agent/dramagon"
)

// Route 是一次 run 的路由结果。
type Route struct {
	// Runtime 是 runtime 实现标识；空表示交给注册表解析默认实现。
	// 本层不按名字分支，也不把空值补成某个具体名字（D-16）。
	Runtime string `json:"runtime,omitempty"`
	// Adapter 是 adapter 标识；空表示由 runtime 自己的默认 adapter 处理。
	Adapter string `json:"adapter,omitempty"`
	// Model 是任务级模型覆盖；空表示沿用请求里的模型字段。
	Model string `json:"model,omitempty"`
	// Workspace 是工作空间标识；空表示不指定（走默认工作空间）。
	Workspace string `json:"workspace,omitempty"`
	// Form 是执行形态判定；由 RouteRun 准入判定填充。Resolve 只做注册表解析、
	// 不判形态，零值表示该路由结果没经过准入形态判定。
	Form ExecutionForm `json:"form,omitempty"`
}

// ExecutionForm 是 run 的执行形态闭集：桥形态经宿主受管模型中转执行，adapter 形态
// 由任务级 adapter 自带模型解析独立执行（REQ-14 第二执行体的扩展位）。
type ExecutionForm string

const (
	// FormBridge 桥形态：受管模型绑定齐备，run 经宿主渠道中转执行。今天唯一的生产形态；
	// 任务级 adapter 在桥进程内选择 adapter 注册表的实现，不改变形态。
	FormBridge ExecutionForm = "bridge"
	// FormAdapter adapter 形态：无受管模型绑定，由任务级 adapter 独立执行。
	FormAdapter ExecutionForm = "adapter"
)

// RunRouteInput 是准入路由判定的宿主输入：宿主只投影它有权威状态的事实，
// 形态判定与矛盾拒绝都在 routing.go 承载，调用方只调用。
type RunRouteInput struct {
	// ManagedModelReady 表示请求的受管模型绑定齐备（渠道 + 模型键，或逻辑模型）。
	ManagedModelReady bool
	// Team 表示请求携带团队编排：成员各自带 adapter 经 mailbox 协作。任务级 adapter
	// 绑定与它互斥——团队 run 的执行体是成员，任务级 adapter 会被团队路径静默丢弃。
	Team bool
}

// Router 经注册表解析 runtime 与 adapter。
type Router struct {
	roots         []string
	adapterLookup func(name string) bool
}

// NewRouter 构造路由器。adapterLookup 为 nil 时本层不判定 adapter 是否存在，
// 由 runtime 侧的 adapter 注册表解析。
func NewRouter(roots []string, adapterLookup func(name string) bool) *Router {
	return &Router{roots: append([]string(nil), roots...), adapterLookup: adapterLookup}
}

// Resolve 解析任务级配置。
//
// runtime 与 workspace 的校验复用 dramagon.RunConfig.Validate：runtime 经注册表解析
// （未知即报错，不静默回退），workspace 经白名单根解析。本层不另写一套注册表判定，
// 也不按 runtime 名字分支。
//
// adapter 与 model 只拒绝"显式给了空白"——空白不是缺省，缺省必须省略字段；否则会
// 出现「指定了 A 却跑了 B 且无人知道」的静默回退。adapter 的存在性由注册表判定：
// 宿主注入了 lookup 就在本层判定，没注入就交给 runtime 侧注册表。
func (r *Router) Resolve(config dramagon.RunConfig) (Route, error) {
	if err := config.Validate(r.roots); err != nil {
		return Route{}, err
	}
	// RunConfig 里 adapter 标识的字段名是 Agent（任务级 Agent = adapter 注册表的 key）。
	adapter, err := trimmedIdentifier("adapter", config.Agent)
	if err != nil {
		return Route{}, err
	}
	model, err := trimmedIdentifier("model", config.Model)
	if err != nil {
		return Route{}, err
	}
	if adapter != "" && r.adapterLookup != nil && !r.adapterLookup(adapter) {
		return Route{}, fmt.Errorf("console: unknown adapter %q", adapter)
	}
	return Route{
		Runtime:   strings.TrimSpace(config.Runtime),
		Adapter:   adapter,
		Model:     model,
		Workspace: strings.TrimSpace(config.Workspace),
	}, nil
}

// RouteRun 是 run 准入的路由判定：在 Resolve 的注册表解析之上叠加执行形态判定，并拒绝
// 两类矛盾输入——
//  1. 任务级 adapter 与团队编排同时声明：团队 run 的执行体是成员（各自带 adapter），
//     任务级 adapter 会被团队路径静默丢弃，属于"指定了 A 却跑 B 且无人知道"的静默回退；
//  2. 既无受管模型绑定又无任务级 adapter：run 没有任何执行体。
func (r *Router) RouteRun(config dramagon.RunConfig, input RunRouteInput) (Route, error) {
	route, err := r.Resolve(config)
	if err != nil {
		return Route{}, err
	}
	switch {
	case input.Team && route.Adapter != "":
		return Route{}, fmt.Errorf("console: run cannot bind task-level adapter %q and a team at the same time; team members carry their own adapters", route.Adapter)
	case input.ManagedModelReady:
		route.Form = FormBridge
	case route.Adapter != "":
		route.Form = FormAdapter
	default:
		return Route{}, errors.New("console: run has no execution body: managed model is not ready and no adapter is bound")
	}
	return route, nil
}

// trimmedIdentifier 归一化标识：空字段是缺省（合法），显式空白是错误。
func trimmedIdentifier(label, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("console: %s must not be blank; omit the field to keep the default", label)
	}
	return trimmed, nil
}
