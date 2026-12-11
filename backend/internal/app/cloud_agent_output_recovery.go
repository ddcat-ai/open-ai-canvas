package app

import (
	"fmt"
	"log"

	"yingce/backend/internal/agent/dramagon/console"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func cloudAgentOutputViolation(text string, callCount int) string {
	if len(text) > cloudAgentMaxOutputBytes {
		return fmt.Sprintf("正文 %d 字节，超过单步 %d 字节上限", len(text), cloudAgentMaxOutputBytes)
	}
	// 工具调用次数的记账与判超经操作台的预算账本（console.Budget）：上限沿用 app 既有预算
	// 面（单步工具调用上限），口径不另造。超限的终局语义不变——仍按既有的纠偏路径处理
	// （整批拒绝并让模型重发），账本只判超不执行。
	ledger, err := console.NewBudget(console.Limits{MaxToolCalls: cloudAgentMaxToolCalls})
	if err != nil {
		log.Printf("[Agent] budget ledger unavailable: %v", err)
		return ""
	}
	decision, err := ledger.Charge(console.Usage{ToolCalls: callCount})
	if err != nil {
		log.Printf("[Agent] budget charge rejected: %v", err)
		return ""
	}
	if decision.Terminal && decision.Dimension == console.DimensionToolCalls {
		return fmt.Sprintf("一次发起了 %d 个工具调用，超过单步 %d 个上限", callCount, cloudAgentMaxToolCalls)
	}
	return ""
}

func (s *Service) correctCloudAgentOutput(run *model.CloudAgentExecution, state *cloudAgentRuntime, violation string) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state.Canonical.Messages = append(state.Canonical.Messages, cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
			Kind: cloudAgentContextInvalidOutput, Detail: violation,
			MaxOutputBytes: cloudAgentMaxOutputBytes, MaxToolCalls: cloudAgentMaxToolCalls,
		}))
		state.ActiveTaskID = ""
		state.Calls = nil
		state.CallIndex = 0
		return cloudAgentSave(current, state)
	})
}

func cloudAgentTruncatedToolArguments(task *model.Task) bool {
	if task == nil {
		return false
	}
	return agentModelTaskReason(task) == agentModelFailureArguments
}

func cloudAgentTruncatedArgumentsContext(task *model.Task) cloudAgentRuntimeContext {
	context := cloudAgentRuntimeContext{Kind: cloudAgentContextTruncatedArguments}
	if diagnostic := taskExecutionDiagnostic(task); diagnostic != nil && diagnostic.AgentToolStream != nil && diagnostic.AgentToolStream.Failure == agentToolStreamOutputLimit {
		context.Detail = "上游报告已达到本步输出长度上限，工具调用批次未完成"
	}
	return context
}

func (s *Service) correctCloudAgentTruncatedCalls(run *model.CloudAgentExecution, state *cloudAgentRuntime, task *model.Task) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state.Canonical.Messages = append(state.Canonical.Messages, cloudAgentRuntimeMessage(cloudAgentTruncatedArgumentsContext(task)))
		state.ActiveTaskID = ""
		state.Calls = nil
		state.CallIndex = 0
		return cloudAgentSave(current, state)
	})
}
