//go:build !windows && !linux && !darwin

package dramagon

import (
	"os/exec"
	"time"
)

// 本文件是其它 GOOS 的 fail-closed 兜底：没有实现身份读取，就一律拒绝终止，
// 绝不退化成「只看 PID 就杀」。要支持新平台，在这里补齐平台原语即可。

const platformHasProcessGroup = false

func platformConfigureCmd(*exec.Cmd) {}

func platformBootID() (string, error) { return "", ErrUnsupportedPlatform }

func platformProbe(int) (procProbe, error) { return procProbe{}, ErrUnsupportedPlatform }

func platformSilent(int) (bool, error) { return false, ErrUnsupportedPlatform }

func platformOwnerExited(int, time.Duration) (bool, error) { return false, ErrUnsupportedPlatform }

func platformSignalTree(int, int, bool) error { return ErrUnsupportedPlatform }

func platformKillTree(int, int) error { return ErrUnsupportedPlatform }
