package app

// run 准入（G-01-13 收口）：预算归一化与执行路由判定都经操作台装配面（console.Console）
// 承载。本文件只做两件事——把请求投影成 console 的判定输入、把判定结果映射回 run 准入的
// 报错与持久化记录；判定算术在 console/budget.go 与 console/routing.go，app 不另留一份。

import (
	"errors"

	"yingce/backend/internal/agent/dramagon"
	"yingce/backend/internal/agent/dramagon/console"
)

// cloudAgentRunAdmissionRecord 是准入判定在 run 状态里的持久化形状：预算归一化结果
// （步数上限已夹到策略钳位）与执行路由判定（形态 + 标识），供观测与后续 REQ-14 第二执行体
// 扩展。零值 = 本接线之前的既有 run，读取侧按缺省链路处理，不回填判定。
type cloudAgentRunAdmissionRecord struct {
	Budget console.RequestBudget `json:"budget,omitempty"`
	Route  console.Route         `json:"route,omitempty"`
}

// resolveCloudAgentRunConfig 解析 run 创建请求里的任务级执行配置（原 cloudAgentRuntimeForRun
// 的解析与报错映射整体移入本文件：run 准入是它唯一的生产调用点，避免两份真相）。请求缺省
// （RunConfig 为 nil）返回零值配置，行为与今天完全一致；配置非法按 400 拒绝，绝不静默
// 回退到默认 runtime。
func (s *Service) resolveCloudAgentRunConfig(req CloudAgentRequest) (dramagon.RunConfig, error) {
	if req.RunConfig == nil {
		return dramagon.RunConfig{}, nil
	}
	config, err := s.ResolveRunConfig(*req.RunConfig)
	if err != nil {
		return dramagon.RunConfig{}, BadAuthRequest("任务执行配置无效：" + err.Error())
	}
	return config, nil
}

// admitCloudAgentRun 是 run 的准入口：任务级配置解析、预算归一化与执行路由判定全部经
// 操作台装配面承载（装配面在组合根装配一次，见 service.go）。判定结果不写回 req（幂等
// 指纹保持不变），由调用方把返回的记录落进 run 状态。
func (s *Service) admitCloudAgentRun(req CloudAgentRequest) (cloudAgentRunAdmissionRecord, error) {
	op := s.agentConsoleFacade()
	config, err := s.resolveCloudAgentRunConfig(req)
	if err != nil {
		return cloudAgentRunAdmissionRecord{}, err
	}
	budget, err := op.AdmitBudget(console.RequestBudget{
		MaxCredits:         req.Budget.MaxCredits,
		MaxGenerationTasks: req.Budget.MaxGenerationTasks,
		MaxVideoSeconds:    req.Budget.MaxVideoSeconds,
		MaxSteps:           req.Budget.MaxSteps,
	})
	if err != nil {
		switch {
		case errors.Is(err, console.ErrNegativeBudget):
			return cloudAgentRunAdmissionRecord{}, BadAuthRequest("生成任务、视频秒数和模型调用步数预算不能为负数")
		case errors.Is(err, console.ErrCreditCeiling):
			return cloudAgentRunAdmissionRecord{}, BadAuthRequest("本轮积分上限必须大于 0 且不超过 1000000")
		default:
			return cloudAgentRunAdmissionRecord{}, BadAuthRequest("本轮预算无效：" + err.Error())
		}
	}
	team := false
	if req.RunConfig != nil {
		team = len(req.RunConfig.Team) > 0
	}
	// 受管模型绑定齐备 = 逻辑模型，或渠道 + 渠道模型键成对出现（validateCloudAgentRequest
	// 保证二者必有其一，这里只投影事实，形态判定在 console/routing.go）。
	route, err := op.RouteRun(config, console.RunRouteInput{
		ManagedModelReady: req.LogicalModelID != "" || (req.ChannelID != "" && req.ChannelModelKey != ""),
		Team:              team,
	})
	if err != nil {
		return cloudAgentRunAdmissionRecord{}, BadAuthRequest("任务执行路由无效：" + err.Error())
	}
	return cloudAgentRunAdmissionRecord{Budget: budget, Route: route}, nil
}
