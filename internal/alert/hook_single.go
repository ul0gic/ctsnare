// Does:  Starts a hook with the platform's defaults where no process group is killed, Windows among them.
// Holds: Only the hook's own process is killed when its time runs out; a child it started outlives it.

//go:build !linux && !darwin

package alert

import "os/exec"

func configureKill(*exec.Cmd) {}
