// 团队模式宿主编排（票 01-13 T2）。
//
// run 带任务级团队配置（CloudAgentRunConfig.Team）时，宿主接管这一轮：建 mailbox 与
// dramagon.Team，为每个成员起独立执行（独立模型与独立工作空间），经 mailbox 把初始任务
// 派给 manager、收 worker 回报，任务板收敛后写 run 终态。
//
// D-05：成员之间不直连——成员只经 mailbox 取任务、经 Team.Report 回报，宿主只在成员
// 取到消息之后提供执行能力。
// D-16：本文件不按 runtime 名字分支；成员执行的 runtime 来自任务级配置，由注册表解析。
// D-17：成员执行复用既有 run 链路（CreateCloudAgentRun + startCloudAgentPi）与既有
// 唤醒信号，宿主只读持久状态等待终态，不新造调度。
//
// 成员 run 走平台级（无画布）对话：画布上的 cloud_agent run 是互斥的，成员执行与父 run
// 并存会撞上画布独占；团队协作本身不读写画布。

package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/dramagon"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	// cloudAgentTeamWaitTimeout 是成员每次 mailbox.Wait 的超时：必带超时，不许无限等。
	cloudAgentTeamWaitTimeout = 500 * time.Millisecond
	// cloudAgentTeamDeadline 是整轮协作的收敛上限。
	cloudAgentTeamDeadline = 15 * time.Minute
	// cloudAgentTeamPollInterval 是宿主等待成员 run 终态的轮询间隔（读持久状态，不是新调度）。
	cloudAgentTeamPollInterval = time.Second
	// cloudAgentTeamMemberMaxSteps 是成员执行的模型步数上限：成员只回结果，不需要长循环。
	cloudAgentTeamMemberMaxSteps = 4
	// cloudAgentTeamMemberPromptRunes 是成员提示词的正文上限。
	cloudAgentTeamMemberPromptRunes = 4000
	// cloudAgentTeamEventPageLimit 是读成员 run 事件的一页条数。
	cloudAgentTeamEventPageLimit = 500
)

// cloudAgentTeamMemberRunner 是成员执行的装配点：生产走既有 run 链路，测试替换成假实现
// （不调模型、不起进程）。签名里的 parentRunID 只用于派生成员 run 的幂等键与事件。
var cloudAgentTeamMemberRunner = func(s *Service, ctx context.Context, userID string, parent CloudAgentRequest, parentRunID string, member dramagon.Member, task dramagon.Task) (string, error) {
	return s.runCloudAgentTeamMember(ctx, userID, parent, parentRunID, member, task)
}

// cloudAgentTeamEvent 是一条待写入父 run 的团队事件。
type cloudAgentTeamEvent struct {
	kind    string
	payload map[string]any
}

// startCloudAgentTeamRun 是团队 run 的调度分叉（由 startCloudAgentPi 调用）。
//
// 返回 true 表示本轮由团队编排接管，调用方不得再起单会话；返回 false 表示这轮不带团队
// 配置（或处于终态收尾），调用方继续走今天的链路——缺省行为逐字不变。
func (s *Service) startCloudAgentTeamRun(userID, runID string) bool {
	if s == nil || s.repo == nil || userID == "" || runID == "" {
		return false
	}
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return false
	}
	// 终态（含待清理）仍交给既有收尾路径：团队编排不负责清理。
	if cloudAgentRunTerminal(run.Status) {
		return false
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return false
	}
	if state.Request.RunConfig == nil || len(state.Request.RunConfig.Team) == 0 {
		return false
	}
	members, err := s.ResolveTeamMembers(*state.Request.RunConfig)
	if err != nil || len(members) == 0 {
		// 团队配置非法不得静默退化成单会话：响亮失败。
		s.failCloudAgentTeamRun(userID, runID, "团队配置无效："+cloudAgentTeamErrorText(err))
		return true
	}

	// 同一 run 只编排一次：create / replay / recovery 可能重复进入。
	s.piRunnerMu.Lock()
	if s.piRunnersClosed {
		s.piRunnerMu.Unlock()
		return true
	}
	if _, exists := s.piRunners[runID]; exists {
		s.piRunnerMu.Unlock()
		return true
	}
	if s.piRunners == nil {
		s.piRunners = make(map[string]context.CancelFunc)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.piRunners[runID] = cancel
	s.piRunnerWg.Add(1)
	s.piRunnerMu.Unlock()

	go func() {
		defer func() {
			s.piRunnerMu.Lock()
			delete(s.piRunners, runID)
			s.piRunnerMu.Unlock()
			s.piRunnerWg.Done()
		}()
		if err := s.runCloudAgentTeamSession(ctx, userID, runID, members); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("[Agent] team run failed run=%s: %v", runID, err)
		}
	}()
	return true
}

// runCloudAgentTeamSession 跑一轮团队协作并把事实与终态写进父 run。
// 终态只在这里写（成功与失败都是），因此不会与单会话的收尾路径争写检查点。
func (s *Service) runCloudAgentTeamSession(ctx context.Context, userID, runID string, members []dramagon.Member) error {
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return fmt.Errorf("load run: %w", err)
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return fmt.Errorf("decode state: %w", err)
	}
	if err := s.RequireSkillAccess(userID); err != nil {
		return err
	}
	// 进程重启后的恢复会重新进入这里：已执行过的成员按幂等键复用既有 run（不重新起执行，
	// 因此不重复计费），未完成的成员继续等既有 run 收敛——续跑，不是「再跑一遍」。

	// mailbox 与 team 经操作台装配面取得：成员协作的入口只有这一处（成员之间不直连）。
	op := s.agentConsoleFacade()
	mailbox := op.Mailbox()
	defer mailbox.Close()
	team, err := op.Team(mailbox, members...)
	if err != nil {
		s.failCloudAgentTeamRun(userID, runID, "团队创建失败："+cloudAgentTeamErrorText(err))
		return err
	}
	rootTask := dramagon.Task{ID: cloudAgentTeamRootTaskID(runID), Title: "团队任务", Body: cloudAgentTeamSanitize(state.Request.Prompt)}
	if err := s.mutateCloudAgentTeamRun(userID, runID, "", "", []cloudAgentTeamEvent{{
		kind: "team_started",
		payload: map[string]any{
			"text":    "团队模式已启动：成员各自独立执行，协作只经宿主 mailbox",
			"members": cloudAgentTeamMemberPayloads(members),
			"taskId":  rootTask.ID,
		},
	}}); err != nil {
		return err
	}

	executor := cloudAgentTeamExecutor{s: s, userID: userID, parent: state.Request, parentRunID: runID}
	report, runErr := dramagon.RunTeam(ctx, team, executor, dramagon.TeamRunOptions{
		ManagerTask: rootTask,
		WaitTimeout: cloudAgentTeamWaitTimeout,
		Deadline:    cloudAgentTeamDeadline,
	})

	events := make([]cloudAgentTeamEvent, 0, len(reportDeliveries(report))+2)
	for _, delivery := range reportDeliveries(report) {
		events = append(events, cloudAgentTeamEvent{kind: "team_message", payload: map[string]any{
			"memberId": delivery.MemberID, "messageId": delivery.MessageID, "kind": delivery.Kind,
			"from": delivery.From, "to": delivery.To, "taskId": delivery.TaskID,
		}})
	}
	board := make([]map[string]any, 0, len(reportBoard(report)))
	failed := 0
	for _, task := range reportBoard(report) {
		if task.Status == dramagon.TaskFailed {
			failed++
		}
		board = append(board, map[string]any{
			"taskId": task.ID, "title": task.Title, "status": string(task.Status),
			"from": task.From, "assignee": task.Assignee, "result": task.Result, "error": task.Error,
		})
	}
	events = append(events, cloudAgentTeamEvent{kind: "team_completed", payload: map[string]any{
		"board":         board,
		"converged":     report != nil && report.Converged,
		"parkedWaiters": reportParkedWaiters(report),
		"duplicates":    cloudAgentTeamDuplicatePayloads(reportDuplicates(report)),
		"deliveries":    len(reportDeliveries(report)),
	}})

	if runErr != nil || report == nil || !report.Converged || failed > 0 {
		message := cloudAgentTeamFailureMessage(runErr, report, failed)
		events = append(events, cloudAgentTeamEvent{kind: "run_failed", payload: map[string]any{"text": message, "reason": "team_run_failed"}})
		if err := s.mutateCloudAgentTeamRun(userID, runID, "failed", message, events); err != nil {
			return err
		}
		if runErr != nil {
			return runErr
		}
		return errors.New(message)
	}
	events = append(events, cloudAgentTeamEvent{kind: "run_completed", payload: map[string]any{"text": "Agent 已完成", "timestamp": time.Now().Unix()}})
	return s.mutateCloudAgentTeamRun(userID, runID, "completed", "", events)
}

// cloudAgentTeamExecutor 是宿主侧的成员执行器：成员经 mailbox 取到任务后，宿主按成员
// 元数据起一次独立执行（独立模型与独立工作空间），并把成员 run 的终态与事实写进父 run。
type cloudAgentTeamExecutor struct {
	s           *Service
	userID      string
	parent      CloudAgentRequest
	parentRunID string
}

// Execute 实现 dramagon.MemberExecutor：只有成员循环在成员取到自己的消息之后才会调用它。
func (e cloudAgentTeamExecutor) Execute(ctx context.Context, member dramagon.Member, task dramagon.Task) (string, error) {
	// 已完成的同一成员任务：复用既有 run 的终态与回复文本，不重新起执行。
	// 进程重启后的续跑走这条——重新执行等于重复计费。
	memberRunID, text, reused, err := e.s.cloudAgentTeamMemberCompleted(e.userID, e.parentRunID, member, task)
	if err != nil {
		return "", err
	}
	if reused {
		if err := e.s.recordCloudAgentTeamMemberStarted(e.userID, e.parentRunID, member, task, memberRunID); err != nil {
			return "", err
		}
		e.s.recordCloudAgentTeamMemberFinished(e.userID, e.parentRunID, member, task, memberRunID, "completed", utf8.RuneCountInString(text), "")
		return text, nil
	}
	output, err := cloudAgentTeamMemberRunner(e.s, ctx, e.userID, e.parent, e.parentRunID, member, task)
	if err != nil {
		return "", err
	}
	return cloudAgentTeamSanitize(output), nil
}

// runCloudAgentTeamMember 是生产成员执行：复用既有 run 链路起一次真实执行，等它到终态，
// 再把成员的实际回复文本交回成员循环（由它经 Team.Report 回报）。
func (s *Service) runCloudAgentTeamMember(ctx context.Context, userID string, parent CloudAgentRequest, parentRunID string, member dramagon.Member, task dramagon.Task) (string, error) {
	req := cloudAgentTeamMemberRequest(parent, parentRunID, member, task)
	run, err := s.CreateCloudAgentRun(userID, req, "")
	if err != nil {
		return "", fmt.Errorf("成员 %s 起执行失败：%w", member.ID, err)
	}
	if err := s.recordCloudAgentTeamMemberStarted(userID, parentRunID, member, task, run.ID); err != nil {
		return "", err
	}
	if err := s.waitCloudAgentTeamMemberRun(ctx, userID, run.ID); err != nil {
		s.recordCloudAgentTeamMemberFinished(userID, parentRunID, member, task, run.ID, "failed", 0, err.Error())
		return "", err
	}
	text, err := s.cloudAgentTeamMemberText(userID, run.ID)
	if err != nil {
		s.recordCloudAgentTeamMemberFinished(userID, parentRunID, member, task, run.ID, "failed", 0, err.Error())
		return "", err
	}
	s.recordCloudAgentTeamMemberFinished(userID, parentRunID, member, task, run.ID, "completed", utf8.RuneCountInString(text), "")
	return text, nil
}

// cloudAgentTeamMemberCompleted 查同一成员同一任务的既有终态 run：已完成就直接取它的
// 回复文本。幂等键是确定性派生的，同一成员任务重入必命中同一条 run——复用因此不会
// 变成「再跑一遍」。
func (s *Service) cloudAgentTeamMemberCompleted(userID, parentRunID string, member dramagon.Member, task dramagon.Task) (string, string, bool, error) {
	runID := cloudAgentID(userID, cloudAgentTeamMemberIdempotencyKey(parentRunID, member.ID, task.ID))
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", false, nil
		}
		return "", "", false, err
	}
	if run.Status != "completed" {
		return "", "", false, nil
	}
	text, err := s.cloudAgentTeamMemberText(userID, runID)
	if err != nil {
		// 已完成但没有产出文本：不算可复用，交给正常路径如实报失败。
		return "", "", false, nil
	}
	return runID, text, true, nil
}

// recordCloudAgentTeamMemberStarted 把成员开工事实写进父 run（重启续跑时同一事实只写一次）。
func (s *Service) recordCloudAgentTeamMemberStarted(userID, parentRunID string, member dramagon.Member, task dramagon.Task, memberRunID string) error {
	return s.mutateCloudAgentTeamRun(userID, parentRunID, "", "", []cloudAgentTeamEvent{{
		kind: "team_member_started",
		payload: map[string]any{
			"memberId": member.ID, "role": string(member.Role), "adapter": member.Adapter,
			"model": member.Model, "workspace": member.Workspace, "taskId": task.ID, "runId": memberRunID,
		},
	}})
}

// recordCloudAgentTeamMemberFinished 把成员 run 的终态写进父 run（失败也写，便于诊断）。
func (s *Service) recordCloudAgentTeamMemberFinished(userID, parentRunID string, member dramagon.Member, task dramagon.Task, memberRunID, status string, outputRunes int, failure string) {
	payload := map[string]any{
		"memberId": member.ID, "role": string(member.Role), "model": member.Model,
		"taskId": task.ID, "runId": memberRunID, "status": status, "outputRunes": outputRunes,
	}
	if failure != "" {
		payload["failureMessage"] = truncateRunes(failure, 200)
	}
	if err := s.mutateCloudAgentTeamRun(userID, parentRunID, "", "", []cloudAgentTeamEvent{{kind: "team_member_finished", payload: payload}}); err != nil {
		log.Printf("[Agent] team member checkpoint unavailable run=%s member=%s: %v", parentRunID, member.ID, err)
	}
}

// cloudAgentTeamMemberRequest 由父请求派生成员执行请求：独立模型、独立工作空间、独立
// adapter，且不带团队配置（成员执行是单会话，不递归进团队编排）。
//
// 成员受委派使用父 run 的画布：画布绑定与画布上下文随父请求继承，委派标识由服务端从
// 父 run 推导（调用方自报无效）。页面上下文仍然清空——成员协作的是画布，不是页面。
func cloudAgentTeamMemberRequest(parent CloudAgentRequest, parentRunID string, member dramagon.Member, task dramagon.Task) CloudAgentRequest {
	req := parent
	req.CanvasID = parent.CanvasID
	req.teamDelegationParentID = parentRunID
	req.PageContext = nil
	req.FocusNodeIDs = nil
	req.FocusNodeOmittedCount = 0
	req.PinnedSkillIDs = nil
	req.ProfileRevision = ""
	req.LogicalModelID = ""
	req.ChannelModelKey = member.Model
	req.Model = member.Model
	req.Prompt = cloudAgentTeamMemberPrompt(member, task)
	req.IdempotencyKey = cloudAgentTeamMemberIdempotencyKey(parentRunID, member.ID, task.ID)
	req.RunConfig = &CloudAgentRunConfig{
		Runtime:   parentRuntimeName(parent),
		Agent:     member.Adapter,
		Model:     member.Model,
		Workspace: member.Workspace,
	}
	if req.PermissionMode == "read_only" {
		req.Budget.MaxGenerationTasks, req.Budget.MaxVideoSeconds = 0, 0
	}
	if req.Budget.MaxSteps == 0 || req.Budget.MaxSteps > cloudAgentTeamMemberMaxSteps {
		req.Budget.MaxSteps = cloudAgentTeamMemberMaxSteps
	}
	return req
}

// verifyCloudAgentTeamDelegation 核对团队委派身份：父 run 必须存在、属于当前用户、
// 是一轮团队协作，且画布与成员 run 一致。委派标识由服务端从父 run 推导，调用方
// 无法自报——自报到不了这里（未导出字段），越权面因此不存在。
func (s *Service) verifyCloudAgentTeamDelegation(userID string, req CloudAgentRequest) error {
	parent, err := s.repo.CloudAgent(userID, req.teamDelegationParentID)
	if err != nil {
		return kernel.NotFound("团队委派的父运行不存在或不属于当前用户")
	}
	state, err := cloudAgentDecode(parent)
	if err != nil {
		return WrapAppError(409, "团队父运行状态不可用，无法派生成员执行", err)
	}
	if state.Request.RunConfig == nil || len(state.Request.RunConfig.Team) == 0 {
		return BadAuthRequest("团队委派只能来自团队协作的父运行")
	}
	if state.Request.CanvasID != req.CanvasID {
		return BadAuthRequest("团队成员不能使用父运行之外的画布")
	}
	return nil
}

// parentRuntimeName 取父请求的任务级 runtime 标识（缺省即注册表默认实现）。
func parentRuntimeName(parent CloudAgentRequest) string {
	if parent.RunConfig == nil {
		return ""
	}
	return strings.TrimSpace(parent.RunConfig.Runtime)
}

// cloudAgentTeamMemberPrompt 是成员执行的用户提示词：只回结果，不调用工具。
func cloudAgentTeamMemberPrompt(member dramagon.Member, task dramagon.Task) string {
	body := cloudAgentTeamSanitize(task.Body)
	title := cloudAgentTeamSanitize(task.Title)
	return fmt.Sprintf("你是团队成员 %s（角色 %s）。\n任务：%s\n任务说明：%s\n只回复最终结果本身（一句话即可），不要调用任何工具，不要复述任务。",
		member.ID, string(member.Role), title, body)
}

// cloudAgentTeamRootTaskID 是宿主派给 manager 的初始任务 ID（确定性、可断言）。
func cloudAgentTeamRootTaskID(runID string) string { return "root-" + runID }

// cloudAgentTeamMemberIdempotencyKey 由父 run、成员与任务派生确定性幂等键（同一成员任务
// 重入时复用同一 run，不会重复执行）。
func cloudAgentTeamMemberIdempotencyKey(runID, memberID, taskID string) string {
	sum := sha256.Sum256([]byte(runID + "\x00" + memberID + "\x00" + taskID))
	return "team-" + hex.EncodeToString(sum[:16])
}

// cloudAgentTeamSanitize 去掉提示词不允许的控制字符并截断（成员正文来自模型输出）。
func cloudAgentTeamSanitize(value string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return -1
		}
		return r
	}, value)
	return truncateRunes(strings.TrimSpace(cleaned), cloudAgentTeamMemberPromptRunes)
}

// waitCloudAgentTeamMemberRun 读持久状态等成员 run 到终态（不新造调度）。
func (s *Service) waitCloudAgentTeamMemberRun(ctx context.Context, userID, runID string) error {
	ticker := time.NewTicker(cloudAgentTeamPollInterval)
	defer ticker.Stop()
	for {
		run, err := s.repo.CloudAgent(userID, runID)
		if err != nil {
			return err
		}
		if cloudAgentRunTerminal(run.Status) {
			if run.Status != "completed" {
				message := strings.TrimSpace(run.FailureMessage)
				if message == "" {
					message = run.Status
				}
				return fmt.Errorf("成员运行 %s 未成功：%s", runID, truncateRunes(message, 200))
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// cloudAgentTeamMemberText 读成员 run 的助手回复文本（事件按页读完）。
func (s *Service) cloudAgentTeamMemberText(userID, runID string) (string, error) {
	text := ""
	lastSeq := 0
	for {
		options := CloudAgentRunViewOptions{EventLimit: cloudAgentTeamEventPageLimit}
		if lastSeq == 0 {
			options.FromStart = true
		} else {
			options.SinceSeq = lastSeq
		}
		view, err := s.CloudAgentRun(userID, runID, options)
		if err != nil {
			return "", err
		}
		for _, event := range view.Events {
			if event.Type != "assistant_message" && event.Type != "assistant_delta" {
				continue
			}
			if value := strings.TrimSpace(stringValue(event.Payload["text"])); value != "" {
				text = value
			}
		}
		if len(view.Events) == 0 {
			break
		}
		pageLast := view.Events[len(view.Events)-1].Seq
		if pageLast <= lastSeq || pageLast >= view.LatestSeq {
			break
		}
		lastSeq = pageLast
	}
	if text == "" {
		return "", fmt.Errorf("成员运行 %s 没有产出助手文本", runID)
	}
	return text, nil
}

// cloudAgentTeamEventRecorded 判断这条团队事件是不是已经写过：重启续跑时同一件编排事实
// 只写一次（team_started、成员开工与收尾都带成员与任务身份）。
func cloudAgentTeamEventRecorded(events []CloudAgentEvent, event cloudAgentTeamEvent) bool {
	identity := cloudAgentTeamEventIdentity(event.kind, event.payload)
	for _, existing := range events {
		if existing.Type != event.kind {
			continue
		}
		if cloudAgentTeamEventIdentity(existing.Type, existing.Payload) == identity {
			return true
		}
	}
	return false
}

// cloudAgentTeamEventIdentity 取团队事件的身份：同一 kind 下区分「同一件事」与「另一件事」。
// 消息类事件按 mailbox 的消息 ID 识别（mailbox 是每一轮协作的会话面）；编排事实类事件
// 按成员与任务识别，因此跨进程重启仍然稳定。
func cloudAgentTeamEventIdentity(kind string, payload map[string]any) string {
	switch kind {
	case "team_member_started", "team_member_finished":
		return kind + "|" + stringValue(payload["memberId"]) + "|" + stringValue(payload["taskId"])
	case "team_message":
		return kind + "|" + stringValue(payload["messageId"])
	default:
		return kind
	}
}

// mutateCloudAgentTeamRun 把团队事件与（可选）终态写进父 run；版本冲突时重试。
func (s *Service) mutateCloudAgentTeamRun(userID, runID, terminalStatus, failureMessage string, events []cloudAgentTeamEvent) error {
	for attempt := 0; attempt < 4; attempt++ {
		run, err := s.repo.CloudAgent(userID, runID)
		if err != nil {
			return err
		}
		err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			if cloudAgentRunTerminal(current.Status) {
				// 终态不再改写：与既有收尾路径不争写。
				return nil
			}
			state, decodeErr := cloudAgentDecode(current)
			if decodeErr != nil {
				return decodeErr
			}
			for _, event := range events {
				if cloudAgentTeamEventRecorded(state.Events, event) {
					// 同一件编排事实已经写过（进程重启后续跑）：不重复写。
					continue
				}
				state.event(runID, event.kind, event.payload)
			}
			if terminalStatus != "" {
				current.Status = terminalStatus
				if failureMessage != "" {
					current.FailureMessage = failureMessage
				}
				// 团队终态也要有验收结论：父 run 的终态由团队编排写，结论同样随终态落盘。
				// 团队完成 = 成员产出齐备（收尾事件带 settled 语义）；团队失败 = 拒绝。
				if !cloudAgentHasVerdictEvent(&state) {
					s.cloudAgentRecordVerdict(runID, &state, terminalStatus == "completed", failureMessage)
				}
			}
			return cloudAgentSave(current, &state)
		})
		if !errors.Is(err, repository.ErrCreationConflict) {
			return err
		}
	}
	return repository.ErrCreationConflict
}

// failCloudAgentTeamRun 把父 run 写成失败终态（团队编排自己的失败面，不走单会话清理）。
func (s *Service) failCloudAgentTeamRun(userID, runID, message string) {
	events := []cloudAgentTeamEvent{{kind: "run_failed", payload: map[string]any{"text": message, "reason": "team_run_failed"}}}
	if err := s.mutateCloudAgentTeamRun(userID, runID, "failed", message, events); err != nil {
		log.Printf("[Agent] team failure checkpoint unavailable run=%s: %v", runID, err)
	}
}

// cloudAgentTeamMemberPayloads 把成员清单写进事件载荷。
func cloudAgentTeamMemberPayloads(members []dramagon.Member) []map[string]any {
	out := make([]map[string]any, 0, len(members))
	for _, member := range members {
		out = append(out, map[string]any{
			"id": member.ID, "role": string(member.Role), "adapter": member.Adapter,
			"model": member.Model, "workspace": member.Workspace,
		})
	}
	return out
}

// cloudAgentTeamDuplicatePayloads 把重复投递写进事件载荷（正常为空数组）。
func cloudAgentTeamDuplicatePayloads(duplicates []dramagon.Delivery) []map[string]any {
	out := make([]map[string]any, 0, len(duplicates))
	for _, delivery := range duplicates {
		out = append(out, map[string]any{"memberId": delivery.MemberID, "messageId": delivery.MessageID, "kind": delivery.Kind})
	}
	return out
}

// cloudAgentTeamFailureMessage 组装团队失败的对外文案（不暴露上游细节）。
func cloudAgentTeamFailureMessage(runErr error, report *dramagon.TeamRunReport, failedTasks int) string {
	switch {
	case runErr != nil:
		return "团队协作未完成：" + cloudAgentTeamErrorText(runErr)
	case failedTasks > 0:
		return fmt.Sprintf("团队协作未完成：任务板上有 %d 条任务失败", failedTasks)
	case report == nil || !report.Converged:
		return "团队协作未在上限内收敛"
	default:
		return "团队协作未完成"
	}
}

// cloudAgentTeamErrorText 取可读错误文本（长度受限，不带上游地址或密钥）。
func cloudAgentTeamErrorText(err error) string {
	if err == nil {
		return "未知错误"
	}
	return truncateRunes(strings.TrimSpace(err.Error()), 200)
}

// 报告可能为 nil（RunTeam 在参数校验失败时直接返回错误），下面四个访问器统一兜底。
func reportDeliveries(report *dramagon.TeamRunReport) []dramagon.Delivery {
	if report == nil {
		return nil
	}
	return report.Deliveries
}

func reportBoard(report *dramagon.TeamRunReport) []dramagon.Task {
	if report == nil {
		return nil
	}
	return report.Board
}

func reportDuplicates(report *dramagon.TeamRunReport) []dramagon.Delivery {
	if report == nil {
		return nil
	}
	return report.Duplicates
}

func reportParkedWaiters(report *dramagon.TeamRunReport) int {
	if report == nil {
		return 0
	}
	return report.ParkedWaiters
}
