//go:build !windows

package storage

import (
	"os/exec"
	"sync"
	"syscall"
)

func hideWindow(*exec.Cmd) {}

// newGroup starts the helper in a process group of its own, which kill ends with everything the helper started.
func newGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	parentDeath(cmd.SysProcAttr)
}

type procTree struct {
	mu     sync.Mutex
	pid    int   // 0 once the helper was waited for: the group's id may be reused
	failed error // always nil
}

func adoptTree(cmd *exec.Cmd) *procTree { return &procTree{pid: cmd.Process.Pid} }

func (t *procTree) kill() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pid > 0 {
		_ = syscall.Kill(-t.pid, syscall.SIGKILL)
	}
}

func (t *procTree) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pid = 0
}
