//go:build unix

package agent

import (
	"os/exec"
	"syscall"
	"time"
)

// setProcessGroup makes the child process the leader of a new process
// group (Unix). This enables group-wide kills that reach the grandchild
// processes of the sh -c path.
func setProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// killProcessGroup sends SIGTERM to the process group, waits up to 2
// seconds (polling), then finishes survivors off with SIGKILL.
func killProcessGroup(pgid int) {
	// A negative pgid addresses the group leader and every member.
	if err := syscall.Kill(-pgid, syscall.SIGTERM); err != nil {
		return // the group is already gone — nothing to kill
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processGroupAlive(pgid) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

// processGroupAlive checks whether the process group is alive by sending
// signal 0.
func processGroupAlive(pgid int) bool {
	err := syscall.Kill(-pgid, 0)
	return err == nil || err == syscall.EPERM
}

// processAlive checks whether a single process is alive by sending signal
// 0. It can still be true after exit and before Wait (zombie) — treat it
// as the wait-for-result window.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
