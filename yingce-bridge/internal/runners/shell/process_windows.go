//go:build windows

package shell

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const createNoWindow = 0x08000000

func buildShellCommand(ctx context.Context, preferred string, command string) (*exec.Cmd, error) {
	bin := strings.ToLower(strings.TrimSpace(preferred))
	switch bin {
	case "cmd", "cmd.exe":
		path, err := exec.LookPath("cmd.exe")
		if err != nil {
			return nil, err
		}
		return exec.CommandContext(ctx, path, "/d", "/s", "/c", command), nil
	case "powershell", "powershell.exe":
		path, err := exec.LookPath("powershell.exe")
		if err != nil {
			return nil, err
		}
		utf8Cmd := "[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new(); " + command
		return exec.CommandContext(ctx, path, "-NoProfile", "-NonInteractive", "-Command", utf8Cmd), nil
	default:
		// Prefer PowerShell 7 (pwsh.exe), fall back to Windows PowerShell 5.1 with forced UTF-8 output.
		if path, err := exec.LookPath("pwsh.exe"); err == nil {
			utf8Cmd := "[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new(); " + command
			return exec.CommandContext(ctx, path, "-NoProfile", "-NonInteractive", "-Command", utf8Cmd), nil
		}
		path, err := exec.LookPath("powershell.exe")
		if err != nil {
			return nil, err
		}
		utf8Cmd := "[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new(); " + command
		return exec.CommandContext(ctx, path, "-NoProfile", "-NonInteractive", "-Command", utf8Cmd), nil
	}
}

func startProcessTree(cmd *exec.Cmd) (func(), func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow | windows.CREATE_SUSPENDED,
		HideWindow:    true,
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	job, jerr := windows.CreateJobObject(nil, nil)
	if jerr == nil {
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		_, _ = windows.SetInformationJobObject(
			job,
			windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)),
			uint32(unsafe.Sizeof(info)),
		)
		if ph, perr := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); perr == nil {
			_ = windows.AssignProcessToJobObject(job, ph)
			_ = windows.CloseHandle(ph)
		}
	}
	// Resume primary thread after Job Object assignment so early child spawns belong to the job.
	snap, serr := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if serr == nil {
		var te windows.ThreadEntry32
		te.Size = uint32(unsafe.Sizeof(te))
		for err := windows.Thread32First(snap, &te); err == nil; err = windows.Thread32Next(snap, &te) {
			if te.OwnerProcessID == uint32(cmd.Process.Pid) {
				if th, terr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID); terr == nil {
					_, _ = windows.ResumeThread(th)
					_ = windows.CloseHandle(th)
				}
			}
		}
		_ = windows.CloseHandle(snap)
	}
	killFn := func() {
		if job != 0 {
			_ = windows.TerminateJobObject(job, 1)
			return
		}
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	cleanupFn := func() {
		if job != 0 {
			_ = windows.CloseHandle(job)
			job = 0
		}
	}
	return killFn, cleanupFn, nil
}
