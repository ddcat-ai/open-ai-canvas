package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

type taskRouteExecutionPortStub struct {
	processCalls   []string
	dispatchCalls  []string
	finished       []string
	logs           []string
	nextAttempts   map[string]*model.RouteAttempt
	nextErrors     map[string]error
	processResults map[string]taskRouteExecutionStubResult
	refreshErrors  map[string]error
	refreshCalls   []string
}

type taskRouteExecutionStubResult struct {
	result    map[string]interface{}
	canvasOps []map[string]interface{}
	err       error
}

func (p *taskRouteExecutionPortStub) markRouteAttemptDispatching(attempt *model.RouteAttempt) error {
	p.dispatchCalls = append(p.dispatchCalls, attempt.RouteID)
	return nil
}

func (p *taskRouteExecutionPortStub) processTask(_ context.Context, task model.Task) (map[string]interface{}, []map[string]interface{}, error) {
	routeID := task.RouteID
	p.processCalls = append(p.processCalls, routeID)
	result := p.processResults[routeID]
	return result.result, result.canvasOps, result.err
}

func (p *taskRouteExecutionPortStub) refreshTaskProviderState(task *model.Task) error {
	p.refreshCalls = append(p.refreshCalls, task.ID)
	return p.refreshErrors[task.ID]
}

func (p *taskRouteExecutionPortStub) finishTaskRouteAttempt(attempt *model.RouteAttempt, _ *model.Task, taskErr error) {
	if taskErr == nil {
		p.finished = append(p.finished, attempt.RouteID+":succeeded")
		return
	}
	p.finished = append(p.finished, attempt.RouteID+":failed")
}

func (p *taskRouteExecutionPortStub) nextRouteAttemptAfterFailure(_ *model.Task, attempt *model.RouteAttempt, _ error) (*model.RouteAttempt, error) {
	if err := p.nextErrors[attempt.RouteID]; err != nil {
		return nil, err
	}
	return p.nextAttempts[attempt.RouteID], nil
}

func (p *taskRouteExecutionPortStub) log(_ string, _ string, _ string, message string, payload string) error {
	p.logs = append(p.logs, message+":"+payload)
	return nil
}

func TestTaskRouteExecutorSwitchesOnlyWhenNextRouteIsAvailable(t *testing.T) {
	first := &model.RouteAttempt{RouteID: "route-a"}
	second := &model.RouteAttempt{RouteID: "route-b"}
	p := &taskRouteExecutionPortStub{
		nextAttempts: map[string]*model.RouteAttempt{"route-a": second},
		nextErrors:   map[string]error{},
		processResults: map[string]taskRouteExecutionStubResult{
			"route-a": {err: errors.New("rejected before job")},
			"route-b": {result: map[string]interface{}{"ok": true}, canvasOps: []map[string]interface{}{{"type": "add_node"}}},
		},
	}
	task := &model.Task{ID: "task-1", UserID: "user-1", RouteID: "route-a"}

	result, err := (&taskRouteExecutor{port: p}).execute(context.Background(), task, first)
	if err != nil {
		t.Fatalf("execute() error = %v", err)
	}
	if !result.providerSucceeded || result.err != nil {
		t.Fatalf("unexpected execution result: %+v", result)
	}
	if len(p.processCalls) != 2 || p.processCalls[0] != "route-a" || p.processCalls[1] != "route-b" {
		t.Fatalf("process calls = %v, want route-a then route-b", p.processCalls)
	}
	if len(p.finished) != 2 || p.finished[0] != "route-a:failed" || p.finished[1] != "route-b:succeeded" {
		t.Fatalf("finished attempts = %v", p.finished)
	}
	if len(p.logs) != 1 || p.logs[0] != "上游未创建任务，切换备用能力路由:route-b" {
		t.Fatalf("route switch logs = %v", p.logs)
	}
}

func TestTaskRouteExecutorStopsWhenRouteSwitchFails(t *testing.T) {
	first := &model.RouteAttempt{RouteID: "route-a"}
	routeError := errors.New("no usable fallback")
	p := &taskRouteExecutionPortStub{
		nextAttempts: map[string]*model.RouteAttempt{},
		nextErrors:   map[string]error{"route-a": routeError},
		processResults: map[string]taskRouteExecutionStubResult{
			"route-a": {err: errors.New("rejected before job")},
		},
	}
	task := &model.Task{ID: "task-1", UserID: "user-1", RouteID: "route-a"}

	result, err := (&taskRouteExecutor{port: p}).execute(context.Background(), task, first)
	if err != nil {
		t.Fatalf("execute() error = %v", err)
	}
	if result.providerSucceeded || !errors.Is(result.err, p.processResults["route-a"].err) {
		t.Fatalf("unexpected execution result: %+v", result)
	}
	if len(p.processCalls) != 1 || len(p.finished) != 1 || len(p.logs) != 1 {
		t.Fatalf("expected one failed route and one warning, calls=%v finished=%v logs=%v", p.processCalls, p.finished, p.logs)
	}
}

func TestTaskRouteExecutorKeepsProviderResultWhenStateRefreshFails(t *testing.T) {
	first := &model.RouteAttempt{RouteID: "route-a"}
	refreshErr := errors.New("读取任务状态失败：database is locked")
	p := &taskRouteExecutionPortStub{
		nextAttempts:   map[string]*model.RouteAttempt{"route-a": {RouteID: "route-b"}},
		nextErrors:     map[string]error{},
		refreshErrors:  map[string]error{"task-1": refreshErr},
		processResults: map[string]taskRouteExecutionStubResult{"route-a": {result: map[string]interface{}{"text": "ok"}, canvasOps: []map[string]interface{}{{"type": "add_node"}}}},
	}
	task := &model.Task{ID: "task-1", UserID: "user-1", RouteID: "route-a"}

	result, err := (&taskRouteExecutor{port: p}).execute(context.Background(), task, first)
	if err != nil {
		t.Fatalf("execute() error = %v", err)
	}
	if len(p.processCalls) != 1 {
		t.Fatalf("processTask calls = %v, want exactly one (no re-dispatch after refresh failure)", p.processCalls)
	}
	if len(p.refreshCalls) != 1 || len(p.dispatchCalls) != 1 {
		t.Fatalf("refresh calls = %v, dispatch calls = %v", p.refreshCalls, p.dispatchCalls)
	}
	if result.err != nil || !result.providerSucceeded {
		t.Fatalf("result must stay successful: %+v", result)
	}
	if got := result.result["text"]; got != "ok" {
		t.Fatalf("result lost = %v", result.result)
	}
	if len(result.canvasOps) != 1 || result.canvasOps[0]["type"] != "add_node" {
		t.Fatalf("canvasOps lost = %v", result.canvasOps)
	}
	if len(p.finished) != 1 || p.finished[0] != "route-a:succeeded" {
		t.Fatalf("finished attempts = %v, want succeeded", p.finished)
	}
	if len(p.logs) != 1 || !strings.Contains(p.logs[0], "刷新任务上游状态失败，继续保存生成结果") || !strings.Contains(p.logs[0], refreshErr.Error()) {
		t.Fatalf("warning logs = %v", p.logs)
	}
}
