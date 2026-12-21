//go:build !windows

package probe

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func detectMemoryMB() int64 {
	// Works on macOS (sysctl hw.memsize); falls back to /proc/meminfo on Linux.
	if out, err := exec.Command("sysctl", "-n", "hw.memsize").Output(); err == nil {
		if b, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); err == nil && b > 0 {
			return b / (1024 * 1024)
		}
	}
	if out, err := exec.Command("awk", "/MemTotal/ {print $2}", "/proc/meminfo").Output(); err == nil {
		if kb, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); err == nil && kb > 0 {
			return kb / 1024
		}
	}
	return 0
}

func detectFreeDiskMB(dir string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize) / (1024 * 1024)
}
