// Does:  Runs one command hook with the event's JSON on standard input and reduces its end to delivered or a fixed failure word.
// Holds: The configured argv runs as written with no shell and the process environment unchanged; nothing from the event reaches argv or the environment.

package alert

import (
	"bytes"
	"context"
	"os/exec"
	"strconv"
)

type hook struct {
	argv []string
}

func (h *hook) deliver(ctx context.Context, msg message) outcome {
	ctx, cancel := context.WithTimeout(ctx, HookTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, h.argv[0], h.argv[1:]...) //nolint:gosec // argv is the operator's own configured program with an absolute path, run as written by design
	cmd.Stdin = bytes.NewReader(msg.json)
	cmd.WaitDelay = HookWaitDelay
	configureKill(cmd)

	if err := cmd.Start(); err != nil {
		return outcome{failure: "start failed"}
	}
	// Why: Wait returns the context's error for a hook that exited 0 as its timer fired, and ErrWaitDelay for one whose child kept a pipe open (os/exec Cmd.Wait), so the exit code alone decides.
	_ = cmd.Wait() //nolint:errcheck // the exit code read next is the result; the wait error may name the context for an exit of 0
	code := cmd.ProcessState.ExitCode()
	return outcome{failure: hookFailure(code, ctx.Err() != nil)}
}

func hookFailure(code int, timedOut bool) string {
	switch {
	case code == 0:
		return ""
	case timedOut:
		return "hook timeout"
	default:
		return "exit " + strconv.Itoa(code)
	}
}
