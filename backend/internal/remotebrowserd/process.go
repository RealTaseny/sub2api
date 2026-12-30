package remotebrowserd

import (
	"os/exec"
	"sync"
)

type managedProcess struct {
	cmd  *exec.Cmd
	done chan struct{}
	once sync.Once
}

func startProcess(cmd *exec.Cmd) (*managedProcess, error) {
	configureProcess(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	process := &managedProcess{cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(process.done)
	}()
	return process, nil
}

func (p *managedProcess) stop() {
	p.once.Do(func() { stopProcess(p) })
}
