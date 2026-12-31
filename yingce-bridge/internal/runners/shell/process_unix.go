//go:build !windows

package shell

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
)

func buildShellCommand(ctx context.Context, preferred string, command string) (*exec.Cmd, error) {
	bin := strings.TrimSpace(preferred)
	if bin == "" {
		if _, err := exec.LookPath("zsh"); err == nil {
			bin = "zsh"
		} else {
			bin = "sh"
		}
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, path, "-c", command), nil
}

func startProcessTree(cmd *exec.Cmd) (func(), func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	killFn := func() {
		if cmd.Process != nil {
			// Kill the entire process group so background children (ffmpeg/python/node) cannot linger.
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
	return killFn, func() {}, nil
}
