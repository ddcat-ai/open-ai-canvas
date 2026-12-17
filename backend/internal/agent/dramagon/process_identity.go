// Package dramagon 是 dramagon 运行时的进程治理层：进程身份、有界输出和进程
// 监督者（supervisor）。
//
// 三条不变量，每一条都有机器判据：
//
//  1. PID 不是身份。PID 会被复用，所以终止前必须比对四元组
//     （PID + StartTime + Resolution + PGID）和 BootID；任何不确定都返回
//     ErrRefusedToKill —— 宁可 refused 也不误杀。判据：verifyBeforeKill。
//  2. 读失败 ≠ 进程不存在。只有「PID 无法解析」（POSIX ESRCH / Windows
//     ERROR_INVALID_PARAMETER）和「进程对象已退出」才判死；EACCES/EPERM/
//     临时 IO 错误一律按活着处理。判据：verifyIdentity 的 identityUnreadable。
//  3. 杀前确认身份。KillTree 和优雅阶梯的每一步都先过 verifyBeforeKill。
//
// 平台原语按 GOOS 拆到 process_identity_<goos>.go，本文件只放平台无关的判定。
package dramagon

import (
	"errors"
	"fmt"
)

// 进程身份的不变量哨兵。调用方必须用 errors.Is 判断，不要比较字符串。
var (
	// ErrRefusedToKill 表示终止被拒绝：身份无法确认（四元组不匹配、读不到、
	// 已退出或 BootID 已变）。拒绝时不发出任何信号。
	ErrRefusedToKill = errors.New("dramagon: refused to kill process")
	// ErrStaleIdentity 表示身份已过期：进程已不存在、已退出，或来自上一次开机。
	ErrStaleIdentity = errors.New("dramagon: process identity is stale")
	// ErrProcessNotFound 表示 CaptureIdentity 找不到该 PID。
	ErrProcessNotFound = errors.New("dramagon: process not found")
	// ErrUnsupportedPlatform 表示当前 GOOS 没有实现所需的进程原语。
	ErrUnsupportedPlatform = errors.New("dramagon: process primitive unsupported on this platform")
)

// ProcessIdentity 是进程的四元组身份：PID 不是身份（PID 可复用）。
//
// StartTime 与 Resolution 同单位，单位由平台决定，同一台机器上两次 Capture 必须可比：
//
//	Linux   /proc/<pid>/stat 的 starttime，单位 clock tick
//	macOS   ps -o lstart= 解析出的 Unix 秒
//	Windows GetProcessTimes 的 CreationTime 换算成 Unix 毫秒
//
// Resolution 是该时间戳的粒度，VerifyIdentity 用它做容差，避免把同一粒度内的
// 两次读数差误判成 PID 复用。BootID 是机器启动标识，重启后旧身份全部作废。
// PGID 在 POSIX 是进程组 ID，在 Windows 是进程树根 PID（只作记录，见 sameProcess）。
type ProcessIdentity struct {
	PID        int    `json:"pid"`
	StartTime  int64  `json:"startTime"`
	Resolution int64  `json:"resolution"`
	PGID       int    `json:"pgid"`
	BootID     string `json:"bootId"`
}

// identityState 是身份核对的内部判定。公开 API 只暴露 bool，判定细节留在这里，
// 让拒绝 kill 时能说清原因，而不必重新探测一次。
type identityState int

const (
	identityAlive      identityState = iota // 活着且四元组 + BootID 全部匹配
	identityGone                            // PID 无法解析（ESRCH / ERROR_INVALID_PARAMETER）
	identityExited                          // 进程对象已退出（zombie / 句柄已 signaled）
	identityReused                          // PID 被复用：四元组不匹配
	identityStaleBoot                       // BootID 不匹配：重启后旧身份全废
	identityUnreadable                      // 存在但读不到（EACCES/EPERM/临时 IO）
)

// procProbe 是平台原语返回的探测结果，不含期望身份。
type procProbe struct {
	exists     bool
	exited     bool
	unreadable bool
	startTime  int64
	resolution int64
	pgid       int
}

type identityVerdict struct {
	state  identityState
	actual ProcessIdentity
}

// CaptureIdentity 读取 pid 当前的身份。
func CaptureIdentity(pid int) (ProcessIdentity, error) {
	if pid <= 0 {
		return ProcessIdentity{}, fmt.Errorf("%w: invalid pid %d", ErrProcessNotFound, pid)
	}
	bootID, err := platformBootID()
	if err != nil {
		return ProcessIdentity{}, fmt.Errorf("dramagon: read boot id: %w", err)
	}
	probe, err := platformProbe(pid)
	if err != nil {
		return ProcessIdentity{}, fmt.Errorf("dramagon: probe pid %d: %w", pid, err)
	}
	if !probe.exists {
		return ProcessIdentity{}, fmt.Errorf("%w: pid %d", ErrProcessNotFound, pid)
	}
	if probe.unreadable {
		return ProcessIdentity{}, fmt.Errorf("dramagon: pid %d exists but its identity is unreadable", pid)
	}
	return ProcessIdentity{
		PID:        pid,
		StartTime:  probe.startTime,
		Resolution: probe.resolution,
		PGID:       probe.pgid,
		BootID:     bootID,
	}, nil
}

// VerifyIdentity 判断 expected 指向的进程是否还是同一个进程。
//
// 只有「PID 无法解析」和「进程对象已退出」才判死；读失败一律 alive=true。
// 身份字段不匹配（PID 被复用）或 BootID 不匹配时返回 alive=false，调用方必须
// 据此拒绝 kill。
func VerifyIdentity(expected ProcessIdentity) (alive bool, err error) {
	switch verifyIdentity(expected).state {
	case identityAlive, identityUnreadable:
		return true, nil
	default:
		return false, nil
	}
}

// KillTree 终止 identity 指向的进程组整树。
//
// 杀前必须确认身份匹配；任何不确定都返回 ErrRefusedToKill，且不发出任何信号。
func KillTree(identity ProcessIdentity) error {
	if err := verifyBeforeKill(identity); err != nil {
		return err
	}
	if err := platformKillTree(identity.PID, identity.PGID); err != nil {
		return fmt.Errorf("dramagon: kill tree pid %d: %w", identity.PID, err)
	}
	return nil
}

// verifyBeforeKill 是不变量 3（杀前确认身份）的唯一机器判据：KillTree 与优雅
// 阶梯的每一步都必须先过这里。
func verifyBeforeKill(identity ProcessIdentity) error {
	state := verifyIdentity(identity).state
	if state == identityAlive {
		return nil
	}
	return refusalError(state, identity.PID)
}

func refusalError(state identityState, pid int) error {
	switch state {
	case identityGone, identityExited, identityStaleBoot:
		return fmt.Errorf("%w: %w: pid %d", ErrRefusedToKill, ErrStaleIdentity, pid)
	case identityReused:
		return fmt.Errorf("%w: pid %d identity mismatch (pid reuse)", ErrRefusedToKill, pid)
	default:
		return fmt.Errorf("%w: pid %d identity unreadable", ErrRefusedToKill, pid)
	}
}

func verifyIdentity(expected ProcessIdentity) identityVerdict {
	if expected.PID <= 0 {
		return identityVerdict{state: identityGone}
	}
	bootID, err := platformBootID()
	if err != nil {
		// 读不到 BootID 同样是读失败：不能当死，也因此无法确认身份。
		return identityVerdict{state: identityUnreadable}
	}
	probe, err := platformProbe(expected.PID)
	if err != nil || probe.unreadable {
		return identityVerdict{state: identityUnreadable}
	}
	if !probe.exists {
		return identityVerdict{state: identityGone}
	}
	actual := ProcessIdentity{
		PID:        expected.PID,
		StartTime:  probe.startTime,
		Resolution: probe.resolution,
		PGID:       probe.pgid,
		BootID:     bootID,
	}
	if probe.exited {
		return identityVerdict{state: identityExited, actual: actual}
	}
	if expected.BootID == "" || expected.BootID != bootID {
		return identityVerdict{state: identityStaleBoot, actual: actual}
	}
	if !sameProcess(expected, actual) {
		return identityVerdict{state: identityReused, actual: actual}
	}
	return identityVerdict{state: identityAlive, actual: actual}
}

func sameProcess(expected, actual ProcessIdentity) bool {
	if !startTimeMatches(expected, actual) {
		return false
	}
	// 只有真正的进程组（POSIX）才比较 PGID：Windows 记录的是进程树根，祖先
	// 一退出就会变，拿它比较会把「被 reparent」误判成 PID 复用，结果是拒绝
	// kill 而留下孤儿。
	if !platformHasProcessGroup {
		return true
	}
	if expected.PGID <= 0 || actual.PGID <= 0 {
		return true
	}
	return expected.PGID == actual.PGID
}

func startTimeMatches(expected, actual ProcessIdentity) bool {
	tolerance := expected.Resolution
	if actual.Resolution > tolerance {
		tolerance = actual.Resolution
	}
	if tolerance < 0 {
		tolerance = 0
	}
	diff := expected.StartTime - actual.StartTime
	if diff < 0 {
		diff = -diff
	}
	return diff <= tolerance
}
