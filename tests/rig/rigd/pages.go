// Does:  Serves a folder of page files by Host header, answering a browser User-Agent with its own file when the host has one.
// Holds: Every request, answered or not, is one JSON line on the log; a host the routes do not name gets a bare 404.

package main

import (
	"encoding/json"
	"flag"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type pageRoute struct {
	Host    string `json:"host"`
	Tool    string `json:"tool"`
	Browser string `json:"browser"`
}

func loadRoutes(path string) map[string]pageRoute {
	raw, err := os.ReadFile(path) //nolint:gosec // the path is the operator's own flag
	if err != nil {
		fatal("pages: %v", err)
	}
	var routes []pageRoute
	if err := json.Unmarshal(raw, &routes); err != nil {
		fatal("pages: %v", err)
	}
	byHost := map[string]pageRoute{}
	for _, r := range routes {
		byHost[r.Host] = r
	}
	return byHost
}

// Does:  Names the file a request is answered with, or "" when the host or path is not routed.
func fileFor(byHost map[string]pageRoute, host string, r *http.Request) string {
	rt, ok := byHost[host]
	if !ok || r.URL.Path != "/" {
		return ""
	}
	// Why: A tool's User-Agent is the product's own name and a browser's begins with Mozilla, so the first token tells the two reads apart.
	if rt.Browser != "" && strings.HasPrefix(r.UserAgent(), "Mozilla/") {
		return rt.Browser
	}
	return rt.Tool
}

func runPages(args []string) {
	fs := flag.NewFlagSet("pages", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:80", "comma-separated listen addresses")
	logPath := fs.String("log", "", "request log file (default stdout)")
	dir := fs.String("dir", "", "folder holding the page files")
	routesPath := fs.String("routes", "", "JSON array of {host, tool, browser}: file names under -dir; browser is optional")
	if err := fs.Parse(args); err != nil {
		fatal("pages: %v", err)
	}
	byHost := loadRoutes(*routesPath)
	rec := newRecorder(*logPath)
	serve(*listen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		status := http.StatusNotFound
		var body []byte
		if file := fileFor(byHost, host, r); file != "" {
			if b, err := os.ReadFile(filepath.Join(*dir, filepath.Base(file))); err == nil {
				status, body = http.StatusOK, b
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			if _, err := w.Write(body); err != nil {
				status = 0
			}
		}
		rec.write(map[string]any{"kind": "pages", "host": host, "method": r.Method, "path": r.URL.RequestURI(), "status": status, "user_agent": r.UserAgent(), "remote": r.RemoteAddr})
	}))
}
