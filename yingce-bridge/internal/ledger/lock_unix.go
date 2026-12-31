//go:build !windows

package ledger

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type SingletonLock struct {
	file *os.File
}

func AcquireSingletonLock(dir string) (*SingletonLock, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "bridge.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, errors.New("另一个 yingpix-bridge 实例正在运行（检测到单实例锁占用）")
	}
	return &SingletonLock{file: f}, nil
}

func (s *SingletonLock) Release() {
	if s == nil || s.file == nil {
		return
	}
	_ = unix.Flock(int(s.file.Fd()), unix.LOCK_UN)
	_ = s.file.Close()
}
