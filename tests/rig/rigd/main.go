// Does:  Command rigd runs the local stand-ins the rig needs: a static-log server, a webhook recorder, a one-page site, a site that answers by visitor, and a dial probe.
// Holds: Every server appends one JSON line per request, and one more for an answer it failed to send, and answers only what its flags and script say; none reaches beyond its listen address.

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

type recorder struct {
	mu sync.Mutex
	f  *os.File
}

func newRecorder(path string) *recorder {
	if path == "" {
		return &recorder{f: os.Stdout}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // path is the log file the operator named with -log, not untrusted input
	if err != nil {
		fatal("log: %v", err)
	}
	return &recorder{f: f}
}

func (r *recorder) write(v map[string]any) {
	now := time.Now().UTC()
	v["time"] = now.Format(time.RFC3339Nano)
	v["unix_ms"] = now.UnixMilli()
	b, err := json.Marshal(v)
	if err != nil {
		fatal("log: %v", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.f.Write(append(b, '\n')); err != nil {
		fatal("log: %v", err)
	}
}

// Does:  Records an answer that could not be sent, so a client that saw a short or missing answer is never taken for one that saw it whole.
func (r *recorder) failed(server, remote string, err error) {
	r.write(map[string]any{"kind": "error", "server": server, "remote": remote, "error": err.Error()})
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "rigd: "+format+"\n", args...)
	os.Exit(1)
}

func listenAddrs(s string) []string {
	return strings.Split(s, ",")
}

func main() {
	if len(os.Args) < 2 {
		fatal("usage: rigd logserve|webhook|site|pages|dial [flags]")
	}
	args := os.Args[2:]
	switch os.Args[1] {
	case "logserve":
		runLogserve(args)
	case "webhook":
		runWebhook(args)
	case "site":
		runSite(args)
	case "pages":
		runPages(args)
	case "dial":
		runDial(args)
	default:
		fatal("unknown command %q", os.Args[1])
	}
}
