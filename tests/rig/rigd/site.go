// Does:  Serves a one-page site with a chosen title and an optional favicon, and records every request by Host header.
// Holds: Only the paths /, /favicon.ico and /redirect answer; every request, answered or not, is on the access log.

package main

import (
	"flag"
	"fmt"
	"html"
	"net/http"
	"os"
)

func runSite(args []string) {
	fs := flag.NewFlagSet("site", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:80", "comma-separated listen addresses")
	logPath := fs.String("log", "", "access log file (default stdout)")
	title := fs.String("title", "Fixture Site", "page title, written escaped")
	rawTitle := fs.String("title-html", "", "page head markup written as it is, overriding -title")
	favicon := fs.String("favicon", "", "file served at /favicon.ico (404 when unset)")
	status := fs.Int("status", 200, "status of /")
	if err := fs.Parse(args); err != nil {
		fatal("site: %v", err)
	}
	var icon []byte
	if *favicon != "" {
		b, err := os.ReadFile(*favicon)
		if err != nil {
			fatal("site: %v", err)
		}
		icon = b
	}
	head := fmt.Sprintf("<title>%s</title>", html.EscapeString(*title))
	if *rawTitle != "" {
		head = *rawTitle
	}
	rec := newRecorder(*logPath)
	serve(*listen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code, err := siteAnswer(w, r, head, icon, *status)
		if err != nil {
			rec.failed("site", r.RemoteAddr, err)
		}
		rec.write(map[string]any{
			"kind": "site", "host": r.Host, "method": r.Method, "path": r.URL.RequestURI(), "status": code,
			"remote": r.RemoteAddr, "user_agent": r.UserAgent(),
		})
	}))
}

func siteAnswer(w http.ResponseWriter, r *http.Request, head string, icon []byte, status int) (int, error) {
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, err := fmt.Fprintf(w, "<!doctype html><html><head>%s</head><body>fixture</body></html>", head)
		return status, err
	case "/favicon.ico":
		if icon == nil {
			w.WriteHeader(http.StatusNotFound)
			return http.StatusNotFound, nil
		}
		w.Header().Set("Content-Type", "image/x-icon")
		_, err := w.Write(icon)
		return http.StatusOK, err
	case "/redirect":
		http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound) //nolint:gosec // the fixture exists to redirect to whatever target a proof names, private literals included
		return http.StatusFound, nil
	}
	w.WriteHeader(http.StatusNotFound)
	return http.StatusNotFound, nil
}
