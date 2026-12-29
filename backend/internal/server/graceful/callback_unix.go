//go:build linux || darwin || freebsd || netbsd || openbsd

package graceful

import (
	"fmt"
	"net"
	"os"
)

const callbackEnv = "SUB2API_SIWC_CALLBACK_LISTENER"

// Each live worker holds one reference. This lets the retiring and replacement
// generations share the exact same kernel socket without enabling SO_REUSEPORT.
type callbackListeners map[int]net.Listener

func (c callbackListeners) acquire(port int) (net.Listener, error) {
	if port == 0 {
		return nil, nil
	}
	address := fmt.Sprintf("127.0.0.1:%d", port)
	for _, ln := range c {
		if ln.Addr().String() == address {
			return ln, nil
		}
	}
	return net.Listen("tcp4", address)
}

func (c callbackListeners) releaseUnused(ln net.Listener) {
	if ln == nil {
		return
	}
	for _, active := range c {
		if active == ln {
			return
		}
	}
	_ = ln.Close()
}

func (c callbackListeners) release(pid int) {
	ln := c[pid]
	delete(c, pid)
	c.releaseUnused(ln)
}

func (c callbackListeners) close() {
	for pid := range c {
		c.release(pid)
	}
}

// ListenSIWCCallback reconstructs the supervisor's optional FD 6. Reject a
// different bind address even if the worker environment is misconfigured.
func ListenSIWCCallback(port int) (net.Listener, error) {
	host := fmt.Sprintf("127.0.0.1:%d", port)
	if os.Getenv(WorkerEnv) != "1" || os.Getenv(callbackEnv) == "" {
		return net.Listen("tcp4", host)
	}
	f := os.NewFile(uintptr(inheritedCallbackFD), "sub2api-siwc-callback")
	if f == nil {
		return nil, fmt.Errorf("invalid SIWC callback descriptor")
	}
	ln, err := net.FileListener(f)
	_ = f.Close()
	if err != nil {
		return nil, fmt.Errorf("reconstruct SIWC callback listener: %w", err)
	}
	if _, ok := ln.(*net.TCPListener); !ok || ln.Addr().String() != host || os.Getenv(callbackEnv) != host {
		_ = ln.Close()
		return nil, fmt.Errorf("SIWC callback listener must be bound to %s", host)
	}
	return ln, nil
}
