//go:build windows

package dramagon

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// platformHasProcessGroup：Windows 没有进程组，PGID 记录的是进程树根 PID，
// 只能当参考值，不能参与身份比较（见 sameProcess）。
const platformHasProcessGroup = false

const (
	processQueryAccess    = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE
	createNewProcessGroup = 0x00000200
	maxTreeHops           = 64
	// filetimeEpochDiff 是 1601-01-01 到 1970-01-01 之间的 100ns 间隔数。
	filetimeEpochDiff = 116444736000000000
	// systemTimeOfDayInfoLen 是 SYSTEM_TIME_OF_DAY_INFORMATION 的字节数
	// （BootTime + CurrentTime + TimeZoneBias + TimeZoneId + Reserved +
	// BootTimeBias + SleepTimeBias）。
	systemTimeOfDayInfoLen = 48
)

func platformConfigureCmd(cmd *exec.Cmd) {
	// 独立进程组：父进程收到 Ctrl+C 时不会连带把被托管进程带走，终止只由
	// 优雅阶梯决定。
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup}
}

// platformBootID 读 SystemTimeOfDayInformation.BootTime：它只在重启时变化。
// 不用 GetTickCount64 反推，因为那要拿「现在」减 tick，两次调用会抖动，
// 抖出两个 BootID 就等于把活着的进程判成旧身份。
//
// 缓冲区必须正好是结构体长度：实测传 56 字节以上会直接拿到
// STATUS_INFO_LENGTH_MISMATCH（不是「太小」，是「长度不匹配」）。
func platformBootID() (string, error) {
	var buf [systemTimeOfDayInfoLen]byte
	var retLen uint32
	infoClass := int32(windows.SystemTimeOfDayInformation)
	err := windows.NtQuerySystemInformation(infoClass, unsafe.Pointer(&buf[0]), uint32(len(buf)), &retLen)
	if err != nil {
		return "", fmt.Errorf("NtQuerySystemInformation(SystemTimeOfDayInformation): %w", err)
	}
	if retLen < 8 {
		return "", fmt.Errorf("SystemTimeOfDayInformation too short: %d bytes", retLen)
	}
	boot := int64(binary.LittleEndian.Uint64(buf[:8]))
	return "windows-boottime:" + strconv.FormatInt(filetimeToUnixMillis(boot), 10), nil
}

func platformProbe(pid int) (procProbe, error) {
	handle, err := windows.OpenProcess(processQueryAccess, false, uint32(pid))
	if err != nil {
		// ERROR_INVALID_PARAMETER 是 Windows 的 ESRCH：PID 不可解析。
		// 其它错误（ACCESS_DENIED 等）是「存在但读不到」，不能当死。
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return procProbe{exists: false}, nil
		}
		return procProbe{exists: true, unreadable: true}, nil
	}
	defer windows.CloseHandle(handle)

	var creation, exitTime, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exitTime, &kernel, &user); err != nil {
		return procProbe{exists: true, unreadable: true}, nil
	}
	return procProbe{
		exists:    true,
		exited:    processSignaled(handle),
		startTime: filetimeToUnixMillis(filetimeTicks(creation)),
		// 单位：毫秒。CreationTime 的原生粒度是 100ns，取整到毫秒后容差 1ms。
		resolution: 1,
		pgid:       processTreeRoot(pid),
	}, nil
}

// platformSilent 是「静默」判据：进程已不存在或已退出（句柄已 signaled）。
// 读不到时返回错误，调用方不得据此判静默。
func platformSilent(pid int) (bool, error) {
	handle, err := windows.OpenProcess(processQueryAccess, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return true, nil
		}
		return false, err
	}
	defer windows.CloseHandle(handle)
	return processSignaled(handle), nil
}

// platformOwnerExited 用进程句柄等待 owner 退出：句柄一旦 signaled 就说明
// owner 已死，不需要轮询。
func platformOwnerExited(ownerPID int, timeout time.Duration) (bool, error) {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(ownerPID))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return true, nil
		}
		// 读不到 owner：保守处理，不因此终止子进程；睡满 timeout 避免热循环。
		time.Sleep(timeout)
		return false, nil
	}
	defer windows.CloseHandle(handle)

	wait := timeout.Milliseconds()
	if wait < 1 {
		wait = 1
	}
	status, waitErr := windows.WaitForSingleObject(handle, uint32(wait))
	if waitErr != nil {
		return false, waitErr
	}
	return status == windows.WAIT_OBJECT_0, nil
}

// platformSignalTree 在 Windows 上没有信号可发：优雅档用不带 /f 的 taskkill
// （给进程机会自己收尾），强制档用 /f。
func platformSignalTree(pid, pgid int, force bool) error {
	args := []string{"/t", "/pid", strconv.Itoa(pid)}
	if force {
		args = append([]string{"/f"}, args...)
	}
	return runTaskkill(args)
}

func platformKillTree(pid, pgid int) error {
	return platformSignalTree(pid, pgid, true)
}

func runTaskkill(args []string) error {
	cmd := exec.Command("taskkill", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("taskkill %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func processSignaled(handle windows.Handle) bool {
	status, err := windows.WaitForSingleObject(handle, 0)
	return err == nil && status == windows.WAIT_OBJECT_0
}

func filetimeTicks(ft windows.Filetime) int64 {
	return int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
}

func filetimeToUnixMillis(ticks int64) int64 {
	return (ticks - filetimeEpochDiff) / 10000
}

// processTreeRoot 沿 ParentProcessID 向上走到进程树根，仅用于填充 PGID 字段。
// 祖先已退出（快照里查不到）或出现自环时停止。
func processTreeRoot(pid int) int {
	parents, err := snapshotParents()
	if err != nil {
		return 0
	}
	root := pid
	for hop := 0; hop < maxTreeHops; hop++ {
		parent, ok := parents[root]
		if !ok || parent <= 0 || parent == root {
			break
		}
		root = parent
	}
	return root
}

func snapshotParents() (map[int]int, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)

	parents := make(map[int]int, 256)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return nil, err
	}
	for {
		parents[int(entry.ProcessID)] = int(entry.ParentProcessID)
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			break
		}
	}
	return parents, nil
}
