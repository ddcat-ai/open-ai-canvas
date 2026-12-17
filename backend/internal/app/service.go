package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/agent/dramagon/console"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/hooks"
	"yingce/backend/internal/inspirations"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/poselibrary"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/providercatalog"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/sms"
	"yingce/backend/internal/tools"
	"yingce/backend/internal/workbench"
)

type Service struct {
	repo                     *repository.Repository
	dataDir                  string
	cancelMu                 sync.Mutex
	registrationMu           sync.Mutex
	emailCodeMu              sync.Mutex
	redeemBatchMu            sync.Mutex
	billingAutoRefund        billingAutoRefundScan
	storageMu                sync.Mutex
	storageTestMu            sync.Mutex
	workerRuntimeMu          sync.Mutex
	agentSchedulerMu         sync.Mutex
	agentSchedulerWake       chan struct{}
	taskDispatcherWake       chan struct{}
	geminiCacheLockMu        sync.Mutex
	agentSchedulerCursor     string
	agentConflictStreak      map[string]int
	activeStorageTests       map[string]bool
	characterTaskMu          sync.Mutex
	activeCancels            map[string]context.CancelFunc
	pendingStorage           map[string]int64
	storageStatusMu          sync.Mutex
	storageStatusCache       map[string]storageStatusEntry
	coordinator              *platform.Coordinator
	platform                 *platform.Service
	taskBillingCoordinator   *taskBillingCoordinator
	billingAspect            billing.Aspect // 计费切面的装配点（组合根决定用哪个实现）
	taskTerminalCoordinator  *taskTerminalCoordinator
	taskRouteExecutor        *taskRouteExecutor
	taskWorkerCoordinator    *taskWorkerCoordinator
	taskLifecycleCoordinator *taskLifecycleCoordinator
	// agentConsole 是操作台装配面（D-02 console 层，G-01-13 收口）：run 准入的预算与
	// 路由判定经它承载；组合根装配一次，访问走 agentConsoleFacade()。
	agentConsole             *console.Console
	runtimeErr               error
	pluginRuntime            *pluginRuntime
	pluginRuntimeErr         error
	paymentRegistry          *payment.Registry
	workerID                 string
	routeCatalogMu           sync.RWMutex
	routeCatalogRefreshMu    sync.Mutex
	routeCatalog             *routeCatalogSnapshot
	routeCatalogTTL          time.Duration
	routeCatalogMaxStale     time.Duration
	routeCatalogVersion      int64
	routeHealthMu            sync.Mutex
	routeHealthBlocked       map[string]time.Time
	workers                  *platform.Worker
	resourceThumbnails       resourceThumbnailWorker
	updateManager            UpdateManager
	readCachesOnce           sync.Once
	concurrencyReadCache     *platform.BoundedReadCache[string, platform.RuntimeTaskPolicy]
	textReplayReadCache      *platform.BoundedReadCache[textReplayCacheKey, *TextReplayResult]
	routeVersionReadCache    *platform.BoundedReadCache[string, int64]
	geminiCacheLocks         map[string]*geminiCacheKeyLock
	routeCatalogRetryAt      time.Time
	routeCatalogRefreshError error
	skills                   *skills.Service
	tools                    *tools.Service
	prompts                  *prompts.Service
	auth                     *auth.Service
	// authProvider 是认证切面的装配点：默认委托 authDomain()，可整体替换注入。
	authProvider AuthProvider
	// authHost 是鉴权切面（auth.Host）的显式装配点：nil 时按 authHostFor() 的开关选择实现。
	authHost auth.Host
	// notifyAspect / rateLimitAspect 是通知与限流切面的显式装配点：nil 时按切面开关选择实现。
	notifyAspect    NotifyAspect
	rateLimitAspect RateLimitAspect
	sms             *sms.Service
	canvas          *canvas.Service
	canvasRealtime  *canvas.RealtimeHub
	workbench       *workbench.Service
	// 叶子域按部署档位装配：false 时对应字段保持 nil，所有消费点按 nil 短路
	// （档位关的是「装不装」，不是「有没有」——域实现留在编译树内，见《影策插件化原则》P2）。
	poseLibrary     *poselibrary.Service
	inspirationFeed *inspirations.Service
	piRunnerMu      sync.Mutex
	piRunnerWg      sync.WaitGroup
	piRunners       map[string]context.CancelFunc
	// piRunnerRestarts 记录审批恢复时旧会话仍在收尾的运行，旧会话退出后再启动一次。
	piRunnerRestarts map[string]struct{}
	piRunnersClosed  bool
	disablePiRuntime bool
	// legacyCloudAgentRootTask is enabled only by tests that exercise the pre-Pi
	// model-worker path. Runtime availability must not change root task semantics.
	legacyCloudAgentRootTask bool
	// cloudAgentModelRetryBase 是模型步骤重试的指数退避基数；零值为 1 秒，只有测试会调小。
	cloudAgentModelRetryBase time.Duration
	approvedMediaMu          sync.Mutex
	approvedMediaWg          sync.WaitGroup
	approvedMediaWaiters     map[string]context.CancelFunc
	approvedMediaClosed      bool
	approvalFollowUpMu       sync.Mutex
	approvalFollowUpWg       sync.WaitGroup
	approvalFollowUps        map[string]struct{} // 正在执行批准后收尾的审批（runID:approvalID），见 cloud_agent_approval_followup.go
	approvalFollowUpClosed   bool
	providerCatalogOnce      sync.Once
	providerCatalog          *providercatalog.Source
	userGroups               userGroupState
	modelAvailabilityMu      sync.RWMutex
	modelAvailabilityCache   map[publicModelAvailabilityKey]*PublicModelAvailability
	modelAvailabilityAt      time.Time
	adminModelHealthMu       sync.Mutex
	adminModelHealthCache    *AdminChannelModelHealthReport
	// dramaTaskHook 只在测试中替换短剧调度的任务提交，生产路径始终走 CreateTask 准入。
	dramaTailFrameHook func(userID, resourceID string, contentDurationMs int64) (string, error)
	dramaTaskHook      func(userID string, req CreateTaskRequest, timeline *renderProject) (*model.Task, error)
	// dramaTails 跟踪调度循环之外的尾帧抽取；dramaBackgroundRunner 为空时用后台 worker，测试替换为同步执行。
	dramaTails            dramaTailWorker
	dramaBackgroundRunner func(fn func()) bool
	// hooks 是核心→域反向钩子的注册表，语义边界如下：
	//   - nil（部分单元测试直接构造 Service 字面量）→ 经 hooksRegistry() 惰性装配全域默认实现，
	//     与改造前直接调用域方法的行为一致，不是"关闭态"；
	//   - 显式装配（newService 或后续装配点赋非 nil 值）→ 以显式值为准，
	//     字段留 nil 即表示该域关闭（走 hooks 包的 Noop），叶子域开关靠这条路径表达。
	hooks *hooks.Registry
}

const taskWorkerConcurrency = 3
const taskLogPayloadLimit = 4000

// aspectsOff 是存储 / 鉴权 / 通知 / 限流四个切面共用的唯一开关来源：
// 环境变量 CANVAS_ASPECTS_OFF（逗号分隔的切面名，如 storage,auth,notify,ratelimit）。
//
// 复用仓库既有的 env 开关机制（ENABLE_PROVIDER_PLUGINS / CANVAS_REGISTRATION_ENABLED 同源），
// 不新增配置表、接口或第二套机制；四个切面共用这一个来源。
var aspectsOff = parseAspectsOff(os.Getenv("CANVAS_ASPECTS_OFF"))

// authHostMode 是鉴权切面的实现选择：CANVAS_AUTH_HOST=direct 装配 auth.Direct（第二个实现），
// 缺省装配宿主适配器 authHost（现状行为）。
var authHostMode = strings.ToLower(strings.TrimSpace(os.Getenv("CANVAS_AUTH_HOST")))

func parseAspectsOff(raw string) map[string]bool {
	off := map[string]bool{}
	for _, item := range strings.Split(raw, ",") {
		if name := strings.ToLower(strings.TrimSpace(item)); name != "" {
			off[name] = true
		}
	}
	return off
}

// aspectEnabled 报告某个切面是否处于装配态（未被 CANVAS_ASPECTS_OFF 关掉）。
func aspectEnabled(name string) bool { return !aspectsOff[name] }

type CreateTaskRequest struct {
	creationPrepare *creationTaskPreparation
	admission       *taskAdmission
	workbenchKind   string
	// callerHoldsStorageMu 只给已经持有 Service.storageMu 的内部调用设置。
	// 文件容量检查不能再锁一次，否则审批改参数会自锁。
	callerHoldsStorageMu  bool
	ProjectID             string         `json:"projectId"`
	Type                  string         `json:"type"`
	Operation             string         `json:"operation"`
	Prompt                string         `json:"prompt"`
	Provider              string         `json:"provider"`
	Model                 string         `json:"model"`
	LogicalModelID        string         `json:"logicalModelId"`
	MaxChargeMicrocredits *int64         `json:"maxChargeMicrocredits,omitempty"`
	IdempotencyKey        string         `json:"idempotencyKey,omitempty"`
	Input                 map[string]any `json:"input"`
	TraceID               string         `json:"-"`
	RequestID             string         `json:"-"`
}

type TaskListOptions struct {
	Limit         int
	ProjectID     string
	ActiveOnly    bool
	WorkbenchKind string
}

func New(repo *repository.Repository, dataDir string) *Service {
	return newService(repo, dataDir)
}

func newService(repo *repository.Repository, dataDir string) *Service {
	coordinator, err := platform.NewCoordinator(repo.Dialect())
	canvasRealtime := canvas.NewRealtimeHub(coordinator.Redis())
	repo = repo.WithCanvasChangeNotifier(canvasRealtime.Changed)
	pluginRuntime, pluginRuntimeErr := newPluginRuntime(dataDir)
	paymentRegistry, _ := payment.NewRegistry()
	if pluginRuntime != nil {
		if dynamic := pluginRuntime.paymentRegistrySnapshot(); dynamic != nil {
			paymentRegistry = dynamic
		}
	}
	service := &Service{repo: repo, dataDir: dataDir, activeStorageTests: make(map[string]bool), activeCancels: make(map[string]context.CancelFunc), agentConflictStreak: make(map[string]int), agentSchedulerWake: make(chan struct{}, 1), taskDispatcherWake: make(chan struct{}, 1), piRunners: make(map[string]context.CancelFunc), coordinator: coordinator, runtimeErr: err, pluginRuntime: pluginRuntime, pluginRuntimeErr: pluginRuntimeErr, paymentRegistry: paymentRegistry, workerID: newID(), routeCatalogTTL: 30 * time.Second, routeCatalogMaxStale: 5 * time.Minute, routeHealthBlocked: make(map[string]time.Time), geminiCacheLocks: make(map[string]*geminiCacheKeyLock)}
	// 计费切面：真实实现装配在组合根；按是否存在计费订单逐次选实现。
	service.billingAspect = billing.NewCredit(service.repo, providerErrorJudge{})
	service.taskBillingCoordinator = newTaskBillingCoordinatorWithAspect(service.repo, service.billingAspect)
	// 操作台装配面（D-02 console 层）：run 准入的预算归一化与执行路由判定经它承载
	// （G-01-13 收口）。纯装配、无副作用；进程治理（Supervisor）不在此接 spawn 路径，
	// 显式 deferred 到 phase 2（REQ-17），依据见 console 包头注释。
	service.agentConsole = console.New(console.Options{
		WorkspaceRoots: service.agentWorkspaceRoots(),
		BudgetPolicy:   console.BudgetPolicy{StepCeiling: cloudAgentMaxStepsLimit, CreditCeiling: cloudAgentMaxCreditsLimit},
	})
	service.taskTerminalCoordinator = newTaskTerminalCoordinator(service)
	service.taskRouteExecutor = newTaskRouteExecutor(service)
	service.taskWorkerCoordinator = newTaskWorkerCoordinator(service)
	service.taskLifecycleCoordinator = newTaskLifecycleCoordinator(service)
	service.skills = skills.New(service.repo, service.dataDir, service.runWorkerLoop)
	service.tools = tools.New(service.repo)
	service.prompts = prompts.New(service.repo, promptAdminGate{svc: service})
	service.auth = auth.New(service.repo, service.authHostFor(), nil)
	service.sms = service.newSMSDomain()
	// 通知切面：把实现装进 auth 既有的两个投递 seam（邮件 / 短信）。
	service.applyNotifyAspect(service.auth)
	// 认证切面：默认实现委托既有 authDomain()；替换注入时 handler 调用面零改动。
	// authProvider 不在此处显式赋值，保持惰性——首次调用经 authProviderFor() 回退到默认实现。
	service.canvas = canvas.New(service.repo, canvasHost{svc: service})
	service.canvasRealtime = canvasRealtime
	service.workbench = workbench.New(service.repo, workbenchAdminGate{svc: service}, workbenchAdminGate{svc: service})
	service.platform = platform.New(service.repo, coordinator, platformHost{svc: service})
	// 叶子域装配：按部署档位决定。档位关闭 = 该域不装配（路由不注册 / worker 不启动 /
	// 前端不装载），域实现仍在编译树内 —— 档位关的是「装不装」，不是「有没有」。
	service.assembleLeafDomains()
	// 反向钩子装配：短剧 / 方舟 / 电商 / 团队四个非叶子域经 hooks 接口被核心调用，
	// 核心不再硬引用域实现；适配器见 domain_hook_adapters.go。
	service.hooks = service.defaultHooks()
	return service
}

// assembleLeafDomains 按部署档位装配两个叶子域（姿势库 / 灵感 feed）。
//
// 档位关闭时对应字段保持 nil，两个 bridge 的委托方法按 nil 短路 ——
// 域实现留在编译树内，关档只是「不装配」（《影策插件化原则》P2）。
func (s *Service) assembleLeafDomains() {
	if ModuleEnabled("poselib") {
		s.poseLibrary = poselibrary.New(s.repo, s.dataDir, poseLibraryAdminGate{svc: s})
	}
	if ModuleEnabled("inspiration") {
		s.inspirationFeed = inspirations.New(s.repo, inspirationFeedAdminGate{svc: s}, s.inspirationFeedLock, s.runWorkerLoop)
	}
}

// authProviderFor 返回认证切面实现：未注入时惰性回退到默认实现（委托 authDomain()）。
func (s *Service) authProviderFor() AuthProvider {
	if s.authProvider != nil {
		return s.authProvider
	}
	return defaultAuthProvider{s}
}

// hooksRegistry 返回钩子注册表：未显式装配（部分单元测试直接构造 Service 字面量）时
// 惰性创建默认注册表并注册四个域实现，保持既有行为；显式装配时用显式值
// （叶子域开关靠显式装配表达：Registry 里对应字段留 nil 即该域关闭、走 Noop）。
//
// 注意与 hooks.Registry 的 nil 安全契约的分工：Registry 的 For 方法对 nil Registry 和
// nil 字段仍返回 Noop（契约不变），只是 app 侧不再把 nil Registry 直接传给它们。
func (s *Service) hooksRegistry() *hooks.Registry {
	if s.hooks != nil {
		return s.hooks
	}
	return s.defaultHooks()
}

// defaultHooks 装配非叶子域（短剧 / 方舟 / 电商 / 团队）与站点流量叶子域的钩子实现。
//
// 每个域按部署档位门控（REQ-11：档位关闭 = 不装配）：关闭域的字段保持 nil，
// Registry 的 For 方法对其返回 Noop——钩子体不执行，站点流量的常驻清理循环不启动。
// 当前仓库签入的档位是 full（八域全开），full 构建下行为与逐域判断之前完全一致；
// personal 构建下被关域的钩子不再注册。
func (s *Service) defaultHooks() *hooks.Registry {
	registry := &hooks.Registry{}
	if ModuleEnabled("drama") {
		registry.AfterTask = dramaAfterTaskHook{svc: s}
	}
	if ModuleEnabled("ark") {
		registry.Portrait = arkPortraitHook{svc: s}
	}
	if ModuleEnabled("ecommerce") {
		registry.Workbench = ecommerceWorkbenchHook{svc: s}
	}
	if ModuleEnabled("teams") {
		registry.Team = teamAuthorizerHook{svc: s}
	}
	if ModuleEnabled("traffic") {
		registry.SiteTraffic = siteTrafficCleanerHook{svc: s}
	}
	return registry
}

// SetAuthProvider 供测试与受控嵌入方整体替换认证实现。
func (s *Service) SetAuthProvider(provider AuthProvider) { s.authProvider = provider }

func (s *Service) taskBilling() *taskBillingCoordinator {
	if s.taskBillingCoordinator != nil {
		return s.taskBillingCoordinator
	}
	// 部分单元测试直接构造 Service 字面量；延迟创建保持这些测试和内部工具兼容。
	return newTaskBillingCoordinator(s.repo)
}

// agentConsoleFacade 返回操作台装配面：组合根显式装配（newService）的实例优先；直接构造
// Service 字面量的单元测试按宿主惯例（照 taskBilling）惰性回退到默认装配，行为与显式
// 装配一致（同一份策略常量与工作空间白名单根）。本函数不缓存回退实例：console.New 是
// 纯构造，重复构造无副作用，也避免在 Service 上引入并发写。
func (s *Service) agentConsoleFacade() *console.Console {
	if s.agentConsole != nil {
		return s.agentConsole
	}
	return console.New(console.Options{
		WorkspaceRoots: s.agentWorkspaceRoots(),
		BudgetPolicy:   console.BudgetPolicy{StepCeiling: cloudAgentMaxStepsLimit, CreditCeiling: cloudAgentMaxCreditsLimit},
	})
}

// billingAspectFor 返回本次计费动作应使用的切面实现：
// 有计费订单 → 真实实现；没有订单 → Noop（走正常业务流程）。
func (s *Service) billingAspectFor(orderID string) billing.Aspect {
	return s.taskBilling().aspectFor(orderID)
}

func (s *Service) StartWorker() {
	runtime := s.backgroundWorkers()
	ctx, started := runtime.Start()
	if !started {
		return
	}
	s.taskWorker().start(ctx)
	s.startResourceDeletionWorker(ctx)
	s.startResourceOffloadWorker()
	s.startResourceThumbnailWorker()
	s.startSkillSyncWorker(ctx)
	// 域 worker 按部署档位装配：档位关闭时该域的 worker 不启动（关档是不装配，不是启动后空转）。
	if ModuleEnabled("ecommerce") {
		s.startEcommerceSkillSyncWorker(ctx)
	}
	s.startPaymentWorker(ctx)
	s.startBillingAutoRefundWorker()
	if ModuleEnabled("ark") {
		s.startArkPortraitWorker()
	}
	if ModuleEnabled("drama") {
		s.startDramaScheduler()
	}
	// 灵感 feed 的定时同步 worker 随档位启动：关档时域没装配，worker 也不能空转。
	if ModuleEnabled("inspiration") {
		s.startInspirationFeedWorker()
	}
	s.startConsumptionReportWorker()
	s.startFeishuFeedbackWorker()
	s.startDatabaseBackupWorker()
	go s.syncAgentSessionLimit()
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			s.recoverCloudAgentPiRunners()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

func (s *Service) syncAgentSessionLimit() {
	policy, err := s.RuntimePolicy()
	if err != nil {
		slog.Warn("agent session limit load failed", "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.applyAgentSessionLimit(ctx, policy.Task.AgentMaxSessions); err != nil {
		slog.Warn("agent session limit apply failed", "error", err)
	}
}

func (s *Service) BeginDrain() { s.backgroundWorkers().BeginDrain() }

func (s *Service) StopWorker(ctx context.Context) error { return s.backgroundWorkers().Stop(ctx) }

func (s *Service) IsDraining() bool { return s.backgroundWorkers().IsDraining() }

func (s *Service) ActiveWorkerTasks() int64 { return s.backgroundWorkers().ActiveTaskCount() }

func (s *Service) backgroundWorkers() *platform.Worker {
	s.workerRuntimeMu.Lock()
	defer s.workerRuntimeMu.Unlock()
	if s.workers == nil {
		s.workers = &platform.Worker{}
	}
	return s.workers
}

func (s *Service) runWorkerLoop(fn func(context.Context)) bool {
	return s.backgroundWorkers().GoLoop(fn)
}

func (s *Service) runWorkerTask(fn func()) bool {
	return s.backgroundWorkers().GoTask(fn)
}

func channelModelNames(channel model.ModelChannel) []string {
	models := []string{}
	_ = json.Unmarshal([]byte(channel.ModelsJSON), &models)
	return uniqueNonEmpty(models)
}

func (s *Service) Tasks(userID string, limit int) ([]TaskSummary, error) {
	return s.TasksWithOptions(userID, TaskListOptions{Limit: limit})
}

func (s *Service) TasksWithOptions(userID string, options TaskListOptions) ([]TaskSummary, error) {
	tasks, err := s.repo.TasksWithWorkbenchKind(userID, options.Limit, options.ProjectID, options.ActiveOnly, options.WorkbenchKind)
	if err != nil {
		return nil, err
	}
	orders, err := s.repo.BillingOrdersByTaskIDs(userID, taskBillingTaskIDs(tasks))
	if err != nil {
		return nil, err
	}
	// Active task lists are the primary source for the canvas cancel affordance.
	// The worker may have already logged an upstream request while the task row
	// is waiting for its next lease update, so hydrate the list read model from
	// the API log in one query instead of briefly exposing a stale cancel button.
	taskIDs := make([]string, 0, len(tasks))
	for _, task := range tasks {
		taskIDs = append(taskIDs, task.ID)
	}
	providerRequestIDs, err := s.repo.LatestProviderRequestIDsForTasks(taskIDs)
	if err != nil {
		return nil, err
	}
	for index := range tasks {
		if strings.TrimSpace(tasks[index].ProviderRequestID) != "" {
			continue
		}
		if order, ok := orders[tasks[index].ID]; ok && strings.TrimSpace(order.ProviderRequestID) != "" {
			tasks[index].ProviderRequestID = strings.TrimSpace(order.ProviderRequestID)
			continue
		}
		tasks[index].ProviderRequestID = providerRequestIDs[tasks[index].ID]
	}
	return taskSummariesForOutputWithBilling(tasks, orders), nil
}

func (s *Service) Task(userID string, id string) (*model.Task, error) {
	task, err := s.repo.TaskForUser(userID, id)
	if err != nil {
		return nil, err
	}
	s.hydrateTaskProviderRequestID(task)
	return taskForOutput(*task), nil
}

func (s *Service) hydrateTaskProviderRequestID(task *model.Task) {
	if task == nil || task.ProviderRequestID != "" {
		return
	}
	if task.BillingOrderID != "" {
		if order, err := s.repo.BillingOrder(task.BillingOrderID); err == nil {
			task.ProviderRequestID = strings.TrimSpace(order.ProviderRequestID)
		}
	}
	if task.ProviderRequestID == "" {
		if providerRequestID, err := s.repo.LatestProviderRequestIDForTask(task.ID); err == nil {
			task.ProviderRequestID = providerRequestID
		}
	}
}

// 上游请求日志会在任务执行期间更新 provider 状态，终态保存前必须重新合并，避免旧任务对象覆盖可恢复 ID。
func (s *Service) refreshTaskProviderState(task *model.Task) error {
	if task == nil || task.ID == "" {
		return errors.New("任务状态无效")
	}
	latest, err := s.repo.Task(task.ID)
	if err != nil {
		return fmt.Errorf("刷新任务上游状态失败：%w", err)
	}
	if latest.ProviderRequestID != "" {
		task.ProviderRequestID = latest.ProviderRequestID
	}
	task.PollStage = latest.PollStage
	task.NextPollAt = latest.NextPollAt
	task.ProviderCancelStatus = latest.ProviderCancelStatus
	task.ProviderCancelError = latest.ProviderCancelError
	task.ProviderCancelAttempts = latest.ProviderCancelAttempts
	task.ProviderCancelRequestedAt = latest.ProviderCancelRequestedAt
	task.ProviderCancelledAt = latest.ProviderCancelledAt
	task.ProviderCancelNextCheckAt = latest.ProviderCancelNextCheckAt
	return nil
}

func (s *Service) RetryTask(userID string, id string) (*model.Task, error) {
	return s.taskLifecycle().retryTask(userID, id)
}

func (s *Service) CancelTask(ctx context.Context, userID string, id string) (*model.Task, error) {
	return s.taskLifecycle().cancelTask(ctx, userID, id)
}

func (s *Service) TaskLogs(userID string, id string) ([]model.TaskLog, error) {
	return s.repo.TaskLogs(userID, id)
}

func (s *Service) ProcessNextTask() error {
	return s.taskWorker().processNextTask()
}

func shotIDs(prefix string, count int) []string {
	ids := make([]string, 0, count)
	for index := 0; index < count; index++ {
		ids = append(ids, fmt.Sprintf("%s-shot-%d", prefix, index+1))
	}
	return ids
}

func stringSlice(value any) []string {
	items, ok := value.([]interface{})
	if !ok {
		text := stringValue(value)
		if text == "" {
			return nil
		}
		return []string{text}
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
			result = append(result, text)
		}
	}
	return result
}

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func (s *Service) log(userID string, taskID string, level string, message string, payload string) error {
	traceID := ""
	requestID := ""
	if taskID != "" {
		if task, err := s.repo.Task(taskID); err == nil {
			traceID = task.TraceID
			requestID = task.RequestID
		}
	}
	return s.repo.Create(&model.TaskLog{ID: newID(), UserID: userID, TaskID: taskID, TraceID: traceID, RequestID: requestID, Level: level, Message: message, Payload: truncateTaskLogPayload(payload)})
}

func truncateTaskLogPayload(payload string) string {
	if len(payload) <= taskLogPayloadLimit {
		return payload
	}
	end := taskLogPayloadLimit
	for end > 0 && !utf8.ValidString(payload[:end]) {
		end--
	}
	return payload[:end] + fmt.Sprintf("\n...（日志内容已截断，原始长度 %d 字符）", len(payload))
}

func (s *Service) registerActiveTask(id string, cancel context.CancelFunc) {
	s.cancelMu.Lock()
	defer s.cancelMu.Unlock()
	s.activeCancels[id] = cancel
}

func (s *Service) unregisterActiveTask(id string) {
	s.cancelMu.Lock()
	defer s.cancelMu.Unlock()
	delete(s.activeCancels, id)
}

func (s *Service) cancelActiveTask(id string) {
	s.cancelMu.Lock()
	cancel := s.activeCancels[id]
	s.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func nodeOp(id string, nodeType string, title string, x int, y int, workflowKind string, content string) map[string]any {
	return nodeOpWithMetadata(id, nodeType, title, x, y, map[string]any{"content": content, "workflowKind": workflowKind, "status": "idle"})
}

func nodeOpWithMetadata(id string, nodeType string, title string, x int, y int, metadata map[string]any) map[string]any {
	return map[string]any{
		"type":     "add_node",
		"id":       id,
		"nodeType": nodeType,
		"title":    title,
		"position": map[string]int{"x": x, "y": y},
		"metadata": metadata,
	}
}

func connectOp(from string, to string) map[string]any {
	return map[string]any{"type": "connect_nodes", "fromNodeId": from, "toNodeId": to}
}

func ptr[T any](value T) *T {
	return kernel.Ptr(value)
}

func shortTitle(value string, max int) string {
	title := strings.TrimSpace(value)
	if title == "" {
		title = "影视分镜"
	}
	if len([]rune(title)) > max {
		return string([]rune(title)[:max]) + "..."
	}
	return title
}

func defaultString(value string, fallback string) string {
	return kernel.DefaultString(value, fallback)
}

func newID() string {
	return kernel.NewID()
}
