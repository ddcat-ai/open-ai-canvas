// Package dramagon 承载 Dramagon 运行时的 Go 侧宿主能力。S10 容器执行由本包的
// driver 契约 + Docker 实现提供；协议层与 adapter 仍在同目录的 .mjs 文件里。
//
// 边界（01-01 门禁）：本包不得 import internal/app 或 internal/service。
package dramagon

import (
	"context"
	"errors"
)

// ContainerDriver 是容器执行环境提供方的抽象（照 Orca EnvironmentProviderDriver）：
// 五个生命周期操作 + 能力标志位 + 封闭错误码 + 不透明 driverState。
//
// 幂等约定：Create 对同一 spec 重复调用返回同一个 driverState；Resume / Suspend
// 对已处于目标状态的容器是空操作；Destroy 对已不存在的容器返回 nil。
//
// driverState 对宿主是不透明字符串：宿主只保存并原样回传，从不解析；编码与解码
// 由 driver 自己负责（Docker 实现为 "docker:<容器名>"）。
type ContainerDriver interface {
	// Create 创建并启动容器，返回不透明 driverState。
	// 幂等：同名容器已存在且 spec 指纹一致时复用它（不重启），返回同一个 driverState；
	// 同名但指纹不同则返回 ErrCodeAlreadyExists，由宿主决定销毁重建还是改名。
	Create(ctx context.Context, spec ContainerSpec) (driverState string, err error)

	// Resume 恢复已停止的容器。driverState 记录容器名，resume 是 start 而不是新建，
	// 因此容器不能带 --rm（停止即销毁就无从 resume）。
	Resume(ctx context.Context, driverState string) error

	// Suspend 暂停容器并保留文件系统，供后续 Resume 使用。
	Suspend(ctx context.Context, driverState string) error

	// Destroy 销毁容器。幂等：容器已不存在也返回 nil。
	Destroy(ctx context.Context, driverState string) error

	// Status 查询容器状态；容器不存在返回 ErrCodeNotFound。
	Status(ctx context.Context, driverState string) (ContainerStatus, error)

	// Capabilities 声明本 driver 支持的能力标志，宿主据此决定调度策略。
	Capabilities() DriverCapabilities
}

// DriverCapabilities 是能力标志位（照 Orca）：宿主只读，不猜实现细节。
type DriverCapabilities struct {
	// MemoryPause 表示 driver 能否暂停并保留进程内存（pause 而非 stop）。
	MemoryPause bool
	// FSPersistOnStop 表示 stop 之后容器文件系统是否仍然保留。
	FSPersistOnStop bool
	// IdleStopMs 表示 driver 空闲多久后可自动 stop；0 表示不支持，由宿主自己判断。
	IdleStopMs int
}

// ContainerSpec 描述要创建的容器。除 Name / Image 外全部可选。
type ContainerSpec struct {
	// Name 是容器名，也是 driverState 的唯一来源；必须匹配 docker 的命名规则。
	Name string
	// Image 是镜像引用，不允许以 '-' 开头（会被 docker 当成 flag 解析）。
	Image string
	// Command 是镜像之后的入口参数，按位置原样传递。
	Command []string
	// Env 展开为 -e K=V。
	Env map[string]string
	// Labels 展开为 --label k=v。
	Labels map[string]string
	// WorkingDir 展开为 -w。
	WorkingDir string
	// Network 展开为 --network。
	Network string
	// Ports 逐项展开为 -p。
	Ports []string
	// Volumes 逐项展开为 -v。
	Volumes []string
	// Memory 展开为 --memory（如 "512m"）。
	Memory string
	// CPUs 展开为 --cpus（如 "1.5"）。
	CPUs string
	// User 展开为 --user。
	User string
	// StopTimeoutSeconds 展开为 --stop-timeout；0 表示用 docker 默认值。
	StopTimeoutSeconds int
}

// ContainerState 是宿主视角的容器状态闭集。
type ContainerState string

const (
	// ContainerStateRunning 表示主进程在跑（含 docker 的 restarting）。
	ContainerStateRunning ContainerState = "running"
	// ContainerStateStopped 表示进程已停且文件系统正在被拆除（docker 的 removing）。
	ContainerStateStopped ContainerState = "stopped"
	// ContainerStatePaused 表示进程被冻结（docker pause）。
	ContainerStatePaused ContainerState = "paused"
	// ContainerStateCreated 表示容器已创建但主进程尚未启动。
	ContainerStateCreated ContainerState = "created"
	// ContainerStateExited 表示主进程已退出（docker 的 exited / dead）。
	ContainerStateExited ContainerState = "exited"
	// ContainerStateUnknown 表示无法识别或无法解析的原始状态。
	ContainerStateUnknown ContainerState = "unknown"
)

// ContainerStatus 是 Status 的返回值。
type ContainerStatus struct {
	// State 是映射后的宿主状态。
	State ContainerState
	// ExitCode 是主进程退出码；仍在运行时为 0，无法解析时为 -1。
	ExitCode int
	// Reason 保留 docker 的原始状态文本，便于排查映射差异。
	Reason string
}

// DriverErrorCode 是 driver 错误码的封闭集合：只有这 8 个值，宿主可以穷举处理。
// 新增码属于破坏性变更，必须同步宿主 switch 与本文件的 AllDriverErrorCodes。
type DriverErrorCode string

const (
	// ErrCodeNotFound 表示容器（或被引用的对象）不存在。
	ErrCodeNotFound DriverErrorCode = "not_found"
	// ErrCodeAlreadyExists 表示容器名已被占用且 spec 指纹不一致。
	ErrCodeAlreadyExists DriverErrorCode = "already_exists"
	// ErrCodeImagePullFailed 表示镜像拉取失败（无权限、无 manifest、仓库不存在）。
	ErrCodeImagePullFailed DriverErrorCode = "image_pull_failed"
	// ErrCodeDaemonUnreachable 表示 docker CLI 不可用或守护进程不可达。
	ErrCodeDaemonUnreachable DriverErrorCode = "daemon_unreachable"
	// ErrCodeInvalidSpec 表示 spec / driverState 本身不合法，尚未触达 docker。
	ErrCodeInvalidSpec DriverErrorCode = "invalid_spec"
	// ErrCodeTimeout 表示操作超时（ctx 到期或 docker 报 deadline exceeded）。
	ErrCodeTimeout DriverErrorCode = "timeout"
	// ErrCodePermissionDenied 表示访问 docker socket 或镜像仓库被拒绝。
	ErrCodePermissionDenied DriverErrorCode = "permission_denied"
	// ErrCodeUnknown 是兜底码：未识别的失败，Detail 保留原始 stderr。
	ErrCodeUnknown DriverErrorCode = "unknown"
)

// AllDriverErrorCodes 返回封闭集合的全部错误码，顺序固定。
func AllDriverErrorCodes() []DriverErrorCode {
	return []DriverErrorCode{
		ErrCodeNotFound,
		ErrCodeAlreadyExists,
		ErrCodeImagePullFailed,
		ErrCodeDaemonUnreachable,
		ErrCodeInvalidSpec,
		ErrCodeTimeout,
		ErrCodePermissionDenied,
		ErrCodeUnknown,
	}
}

// Error 让错误码本身可作为 errors.Is 的 target 使用。
func (c DriverErrorCode) Error() string { return string(c) }

// DriverError 是 driver 的统一错误：Code 落在封闭集合内，Detail 保留原始 stderr，
// Err 保留可 unwrap 的底层错误（例如 context.DeadlineExceeded）。
type DriverError struct {
	// Code 是封闭集合中的错误码。
	Code DriverErrorCode
	// Op 是失败的操作名（create / resume / suspend / destroy / status）。
	Op string
	// Detail 是原始 stderr 或判定依据，不做改写，便于排查。
	Detail string
	// Err 是底层错误，可为 nil。
	Err error
}

// Error 返回可读错误信息：操作、错误码与原始细节都在里面。
func (e *DriverError) Error() string {
	if e == nil {
		return "<nil>"
	}
	msg := "container driver " + e.Op + " [" + string(e.Code) + "]"
	if e.Detail != "" {
		msg += ": " + e.Detail
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

// Unwrap 暴露底层错误，使 errors.Is(err, context.DeadlineExceeded) 之类成立。
func (e *DriverError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is 让 errors.Is(err, ErrCodeXxx) 成立：按错误码比较，不关心操作与细节。
func (e *DriverError) Is(target error) bool {
	if e == nil {
		return false
	}
	code, ok := target.(DriverErrorCode)
	return ok && e.Code == code
}

// CodeOf 提取错误链上的 driver 错误码；err 为 nil 时返回空串，无法识别时返回
// ErrCodeUnknown。宿主用它做穷举分支，避免解析错误文本。
func CodeOf(err error) DriverErrorCode {
	if err == nil {
		return ""
	}
	var driverErr *DriverError
	if errors.As(err, &driverErr) {
		return driverErr.Code
	}
	var code DriverErrorCode
	if errors.As(err, &code) {
		return code
	}
	return ErrCodeUnknown
}
