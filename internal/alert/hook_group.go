// Does:  Starts a hook as the leader of its own process group on Linux and macOS.
// Holds: When the hook's time runs out the kill goes to its whole group, so a child it started and waits on ends with it.

//go:build linux || darwin

package alert

import (
	"os/exec"
	"syscall"
)

func configureKill(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Why: A negative pid signals every process in that group (POSIX kill(2)); with Setpgid the group id is the hook's pid.
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
