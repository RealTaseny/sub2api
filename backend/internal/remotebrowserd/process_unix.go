//go:build linux || darwin

package remotebrowserd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func stopProcess(p *managedProcess) {
	group := -p.cmd.Process.Pid
	if syscall.Kill(group, syscall.SIGTERM) == nil {
		deadline := time.Now().Add(2 * time.Second)
		for syscall.Kill(group, 0) == nil {
			if time.Now().After(deadline) {
				_ = syscall.Kill(group, syscall.SIGKILL)
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	<-p.done
}

func prepareProfileRoot() (string, func() error, error) {
	root := filepath.Join(os.TempDir(), fmt.Sprintf("sub2api-remote-browserd-%d", os.Getuid()))
	if err := os.Mkdir(root, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", nil, errors.New("unable to create Chromium profile root")
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", nil, errors.New("unable to inspect Chromium profile root")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode().Perm() != 0700 || stat.Uid != uint32(os.Getuid()) {
		return "", nil, errors.New("Chromium profile root must be private and owned by the Sidecar user")
	}

	fd, err := unix.Open(filepath.Join(root, ".lock"), unix.O_CREAT|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_RDWR, 0600)
	if err != nil {
		return "", nil, errors.New("unable to open Chromium profile lock")
	}
	unlock := func() error { return unix.Close(fd) }
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = unlock()
		return "", nil, errors.New("Chromium profile root is already in use")
	}

	entries, err := os.ReadDir(root)
	if err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "sub2api-rb-") {
				if err = os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
					break
				}
			}
		}
	}
	if err != nil {
		_ = unlock()
		return "", nil, errors.New("unable to clean stale Chromium profiles")
	}
	return root, unlock, nil
}
