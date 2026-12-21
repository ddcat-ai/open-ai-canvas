package shell

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"yingce/bridge/internal/ledger"
	"yingce/bridge/internal/protocol"
)

type ExecArgs struct {
	WorkspaceAlias string `json:"workspaceAlias"`
	Shell          string `json:"shell,omitempty"`
	Command        string `json:"command"`
}

type PresetArgs struct {
	PresetID string   `json:"presetId"`
	Args     []string `json:"args,omitempty"`
}

type Result struct {
	ExitCode   int    `json:"exitCode"`
	OutputTail string `json:"outputTail"`
	Truncated  bool   `json:"truncated"`
}

// RingBuffer keeps the last N bytes safely across concurrent stdout/stderr writes.
type RingBuffer struct {
	mu        sync.Mutex
	buf       []byte
	max       int
	truncated bool
}

func NewRingBuffer(maxBytes int) *RingBuffer {
	if maxBytes <= 0 {
		maxBytes = protocol.MaxOutputTailBytes
	}
	return &RingBuffer{max: maxBytes}
}

func (r *RingBuffer) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
	if len(r.buf) > r.max {
		r.buf = append([]byte(nil), r.buf[len(r.buf)-r.max:]...)
		r.truncated = true
	}
	return len(p), nil
}

func (r *RingBuffer) Tail() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, t := protocol.TruncateUTF8Tail(string(bytes.ToValidUTF8(r.buf, []byte("?"))), r.max)
	return s, r.truncated || t
}

func FilterEnv(grant ledger.ShellGrant) []string {
	allowed := make(map[string]struct{}, len(grant.AllowedEnvKeys))
	for _, k := range grant.AllowedEnvKeys {
		allowed[strings.ToUpper(strings.TrimSpace(k))] = struct{}{}
	}
	var out []string
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		k := strings.ToUpper(kv[:eq])
		if matchesAnyPattern(k, grant.DeniedEnvPatterns) {
			continue
		}
		if len(allowed) > 0 {
			if _, ok := allowed[k]; !ok {
				continue
			}
		}
		out = append(out, kv)
	}
	return out
}

func matchesAnyPattern(key string, patterns []string) bool {
	for _, p := range patterns {
		up := strings.ToUpper(strings.TrimSpace(p))
		if up == "" {
			continue
		}
		if matched, _ := filepath.Match(up, key); matched {
			return true
		}
	}
	return false
}

func RunExec(ctx context.Context, grant ledger.ShellGrant, cwd string, shellName string, command string, timeout time.Duration, onProgress func(tail string, truncated bool)) (Result, error) {
	if strings.TrimSpace(command) == "" {
		return Result{}, errors.New("shell command is empty")
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd, err := buildShellCommand(cctx, shellName, command)
	if err != nil {
		return Result{}, err
	}
	cmd.Dir = cwd
	cmd.Env = FilterEnv(grant)
	return executeTracked(cctx, cmd, grant.MaxOutputBytes, onProgress)
}

func RunPreset(ctx context.Context, grant ledger.ShellGrant, preset ledger.ShellPreset, cwd string, extraArgs []string, timeout time.Duration, onProgress func(tail string, truncated bool)) (Result, error) {
	if strings.TrimSpace(preset.Executable) == "" {
		return Result{}, errors.New("preset executable is empty")
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	argv := append(append([]string(nil), preset.Args...), extraArgs...)
	// Direct exec.Command without a shell eliminates string interpolation injection.
	cmd := exec.CommandContext(cctx, preset.Executable, argv...)
	cmd.Dir = cwd
	cmd.Env = FilterEnv(grant)
	return executeTracked(cctx, cmd, grant.MaxOutputBytes, onProgress)
}

func executeTracked(ctx context.Context, cmd *exec.Cmd, maxBytes int, onProgress func(tail string, truncated bool)) (Result, error) {
	ring := NewRingBuffer(maxBytes)
	cmd.Stdout = ring
	cmd.Stderr = ring
	killTree, cleanup, err := startProcessTree(cmd)
	if err != nil {
		return Result{}, err
	}
	defer cleanup()

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	var waitErr error
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
loop:
	for {
		select {
		case waitErr = <-done:
			break loop
		case <-ctx.Done():
			killTree()
			waitErr = <-done
			if waitErr == nil {
				waitErr = ctx.Err()
			}
			break loop
		case <-ticker.C:
			if onProgress != nil {
				tail, trunc := ring.Tail()
				onProgress(tail, trunc)
			}
		}
	}
	tail, trunc := ring.Tail()
	tail, t2 := protocol.TruncateUTF8Tail(tail, protocol.MaxOutputTailBytes)
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	if waitErr != nil && code == 0 {
		code = -1
	}
	return Result{ExitCode: code, OutputTail: tail, Truncated: trunc || t2}, waitErr
}
