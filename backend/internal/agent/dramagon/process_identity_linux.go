//go:build linux

package dramagon

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// Linux 侧身份来源：/proc/<pid>/stat（starttime 第 22 字段、pgrp 第 5 字段、
// state 第 3 字段）与 /proc/sys/kernel/random/boot_id。

type linuxProcStat struct {
	state     string
	ppid      int
	pgrp      int
	startTime int64
}

func platformBootID() (string, error) {
	body, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", err
	}
	bootID := strings.TrimSpace(string(body))
	if bootID == "" {
		return "", errors.New("boot_id is empty")
	}
	return "linux-boot-id:" + bootID, nil
}

// platformProbe 先读 /proc：它是权威身份来源且全局可读。只有 /proc 读不到时
// 才退回 signal 0 判定存在性，避免把「无权发信号」误当成「读不到身份」。
func platformProbe(pid int) (procProbe, error) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err == nil {
		fields, parseErr := parseLinuxProcStat(string(stat))
		if parseErr != nil {
			return procProbe{exists: true, unreadable: true}, nil
		}
		return procProbe{
			exists:    true,
			exited:    fields.state == "Z",
			startTime: fields.startTime,
			// 单位：clock tick，与 starttime 同单位。
			resolution: 1,
			pgid:       fields.pgrp,
		}, nil
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		return procProbe{exists: false}, nil
	}
	if errors.Is(err, os.ErrPermission) {
		return procProbe{exists: true, unreadable: true}, nil
	}
	return probeBySignal(pid)
}

func probeBySignal(pid int) (procProbe, error) {
	err := syscall.Kill(pid, 0)
	switch {
	case err == nil, errors.Is(err, syscall.EPERM), errors.Is(err, syscall.EACCES):
		// 存在但 /proc 读不到：读失败 ≠ 死。
		return procProbe{exists: true, unreadable: true}, nil
	case errors.Is(err, syscall.ESRCH):
		return procProbe{exists: false}, nil
	default:
		return procProbe{exists: true, unreadable: true}, nil
	}
}

// platformSilent：/proc 里查不到（已不存在）或 state 为 Z（zombie）才算静默。
func platformSilent(pid int) (bool, error) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			return true, nil
		}
		return false, err
	}
	fields, parseErr := parseLinuxProcStat(string(stat))
	if parseErr != nil {
		return false, parseErr
	}
	return fields.state == "Z", nil
}

// parseLinuxProcStat 解析 /proc/<pid>/stat。comm 字段可能含空格和括号，所以从
// 最后一个 ')' 之后开始切分；此后 rest[0]=state、rest[1]=ppid、rest[2]=pgrp、
// rest[19]=starttime（整体第 22 字段）。
func parseLinuxProcStat(body string) (linuxProcStat, error) {
	close := strings.LastIndex(body, ")")
	if close < 0 || close+2 >= len(body) {
		return linuxProcStat{}, fmt.Errorf("malformed /proc stat: %q", body)
	}
	rest := strings.Fields(body[close+2:])
	if len(rest) < 20 {
		return linuxProcStat{}, fmt.Errorf("short /proc stat: %d fields", len(rest))
	}
	ppid, err := strconv.Atoi(rest[1])
	if err != nil {
		return linuxProcStat{}, fmt.Errorf("ppid: %w", err)
	}
	pgrp, err := strconv.Atoi(rest[2])
	if err != nil {
		return linuxProcStat{}, fmt.Errorf("pgrp: %w", err)
	}
	startTime, err := strconv.ParseInt(rest[19], 10, 64)
	if err != nil {
		return linuxProcStat{}, fmt.Errorf("starttime: %w", err)
	}
	return linuxProcStat{state: rest[0], ppid: ppid, pgrp: pgrp, startTime: startTime}, nil
}
