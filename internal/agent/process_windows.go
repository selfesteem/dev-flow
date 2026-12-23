//go:build windows

package agent

import "os/exec"

// setProcessGroup is a no-op on Windows (process-group kill is
// Unix-only).
func setProcessGroup(cmd *exec.Cmd) {}

// killProcessGroup is a no-op on Windows. Callers use the process.Kill()
// fallback.
func killProcessGroup(pgid int) {}

// processGroupAlive always returns false on Windows.
func processGroupAlive(pgid int) bool { return false }

// processAlive always returns true on Windows — there is no way to check,
// so unknown is treated as alive.
func processAlive(pid int) bool { return true }
