//go:build linux || darwin

package dramagon

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

// platformHasProcessGroup：POSIX 的 PGID 是真正的进程组 ID，KillTree 用
// kill(-pgid) 整组终止，身份比较也会比对它。
const platformHasProcessGroup = true

// ownerPollStep 是 owner 轮询的步长：owner 死亡检测在 POSIX 上只能轮询
// （Go 的 os/exec 无法在子进程里 prctl(PR_SET_PDEATHSIG)，而且 PDEATHSIG 绑的是
// 创建它的 OS 线程，线程被 runtime 回收时会误杀健康的子进程）。
const ownerPollStep = 20 * time.Millisecond

func platformConfigureCmd(cmd *exec.Cmd) {
	// 让子进程成为自己的进程组组长：之后 kill(-pgid) 才能连孙进程一起带走。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// platformSignalTree 给整棵进程组发信号。ESRCH 视为成功：目标已经不在了，
// 终止是幂等的。
func platformSignalTree(pid, pgid int, force bool) error {
	target := pgid
	if target <= 0 {
		target = pid
	}
	signal := syscall.SIGTERM
	if force {
		signal = syscall.SIGKILL
	}
	if err := syscall.Kill(-target, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("kill(-%d, %v): %w", target, signal, err)
	}
	return nil
}

func platformKillTree(pid, pgid int) error {
	return platformSignalTree(pid, pgid, true)
}

// platformOwnerExited 轮询 owner 是否还在。EPERM 说明进程存在（只是我们无权
// 发信号），其它读错误同样按「还在」处理：owner 死亡检测宁可漏判也不误杀
// 被托管的进程树。
func platformOwnerExited(ownerPID int, timeout time.Duration) (bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		if errors.Is(syscall.Kill(ownerPID, 0), syscall.ESRCH) {
			return true, nil
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		step := ownerPollStep
		if remaining := time.Until(deadline); remaining < step {
			step = remaining
		}
		time.Sleep(step)
	}
}
