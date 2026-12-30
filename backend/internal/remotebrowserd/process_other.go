//go:build !linux && !darwin

package remotebrowserd

import (
	"os"
	"os/exec"
)

func configureProcess(_ *exec.Cmd) {}

func stopProcess(p *managedProcess) {
	_ = p.cmd.Process.Kill()
	<-p.done
}

func prepareProfileRoot() (string, func() error, error) {
	root, err := os.MkdirTemp("", "sub2api-remote-browserd-*")
	if err != nil {
		return "", nil, err
	}
	return root, func() error { return os.RemoveAll(root) }, nil
}
