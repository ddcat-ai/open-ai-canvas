//go:build darwin

package dramagon

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// macOS 侧身份来源：ps -o lstart=（秒粒度）、ps -o pgid=、ps -o stat=，
// 以及 sysctl kern.boottime。本文件在本机（Windows）无法运行验证。

const darwinStartLayout = "Mon Jan _2 15:04:05 2006"

func platformBootID() (string, error) {
	out, err := exec.Command("sysctl", "-n", "kern.boottime").Output()
	if err != nil {
		return "", fmt.Errorf("sysctl kern.boottime: %w", err)
	}
	seconds, err := parseSysctlBoottime(string(out))
	if err != nil {
		return "", err
	}
	return "darwin-boottime:" + strconv.FormatInt(seconds, 10), nil
}

func parseSysctlBoottime(body string) (int64, error) {
	const marker = "sec = "
	idx := strings.Index(body, marker)
	if idx < 0 {
		return 0, fmt.Errorf("kern.boottime has no sec field: %q", body)
	}
	rest := body[idx+len(marker):]
	end := strings.IndexAny(rest, ",}")
	if end < 0 {
		end = len(rest)
	}
	seconds, err := strconv.ParseInt(strings.TrimSpace(rest[:end]), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("kern.boottime sec: %w", err)
	}
	return seconds, nil
}

func platformProbe(pid int) (procProbe, error) {
	// 先用 signal 0 判定存在性：只有 ESRCH 才算不存在，EPERM 是「存在但无权」。
	switch err := syscall.Kill(pid, 0); {
	case errors.Is(err, syscall.ESRCH):
		return procProbe{exists: false}, nil
	case err != nil && !errors.Is(err, syscall.EPERM) && !errors.Is(err, syscall.EACCES):
		return procProbe{exists: true, unreadable: true}, nil
	}
	start, err := psField(pid, "lstart=")
	if err != nil {
		return procProbe{exists: true, unreadable: true}, nil
	}
	if start == "" {
		// signal 0 说存在但 ps 查不到：进程在两次探测之间退出了。
		return procProbe{exists: false}, nil
	}
	started, err := time.Parse(darwinStartLayout, start)
	if err != nil {
		return procProbe{exists: true, unreadable: true}, nil
	}
	pgidText, err := psField(pid, "pgid=")
	if err != nil {
		return procProbe{exists: true, unreadable: true}, nil
	}
	pgid, err := strconv.Atoi(pgidText)
	if err != nil {
		return procProbe{exists: true, unreadable: true}, nil
	}
	state, err := psField(pid, "stat=")
	if err != nil {
		return procProbe{exists: true, unreadable: true}, nil
	}
	return procProbe{
		exists:    true,
		exited:    strings.HasPrefix(state, "Z"),
		startTime: started.Unix(),
		// 单位：秒，与 lstart 的粒度一致。
		resolution: 1,
		pgid:       pgid,
	}, nil
}

// platformSilent：ps 查不到（已不存在）或 stat 以 Z 开头（zombie）才算静默。
func platformSilent(pid int) (bool, error) {
	state, err := psField(pid, "stat=")
	if err != nil {
		return false, err
	}
	if state == "" {
		return true, nil
	}
	return strings.HasPrefix(state, "Z"), nil
}

// psField 跑一次 ps 取单列输出。ps 跑起来但没有输出 = 进程不存在；ps 本身起不来
// 才算读失败。
func psField(pid int, field string) (string, error) {
	out, err := exec.Command("ps", "-o", field, "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(out) == 0 {
			return "", nil
		}
		return "", fmt.Errorf("ps -o %s -p %d: %w", field, pid, err)
	}
	return strings.TrimSpace(string(out)), nil
}
