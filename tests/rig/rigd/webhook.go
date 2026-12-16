// Does:  Records every request a webhook sender makes, headers and body, and answers each one from a script of status tokens.
// Holds: The record is written before the answer, so a request that is answered with a hang or a reset is still on the log.

package main

import (
	"encoding/base64"
	"errors"
	"flag"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

func runWebhook(args []string) {
	fs := flag.NewFlagSet("webhook", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:8080", "comma-separated listen addresses")
	logPath := fs.String("log", "", "request log file (default stdout)")
	script := fs.String("script", "200", "comma-separated answers by request number, the last repeats: a status code, 429:SECONDS, redirect, hang or reset")
	secure := fs.Bool("tls", false, "serve https with a fresh self-signed certificate no client trusts")
	if err := fs.Parse(args); err != nil {
		fatal("webhook: %v", err)
	}
	answers := strings.Split(*script, ",")
	rec := newRecorder(*logPath)
	var seq atomic.Int64
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := seq.Add(1)
		token := answers[min(int(n), len(answers))-1]
		if t, ok := strings.CutPrefix(r.URL.Path, "/t/"); ok {
			token = t
		}
		body := readCapped(r)
		headers := map[string]string{}
		for k, v := range r.Header {
			headers[strings.ToLower(k)] = strings.Join(v, ",")
		}
		entry := map[string]any{
			"kind": "webhook", "seq": n, "method": r.Method, "path": r.URL.RequestURI(), "headers": headers,
			"body_b64": base64.StdEncoding.EncodeToString(body), "remote": r.RemoteAddr, "answer": token,
		}
		if utf8.Valid(body) {
			entry["body"] = string(body)
		}
		rec.write(entry)
		if err := answer(w, r, token); err != nil {
			rec.failed("webhook", r.RemoteAddr, err)
		}
	})
	if *secure {
		serveTLS(*listen, handler)
	}
	serve(*listen, handler)
}

func readCapped(r *http.Request) []byte {
	buf := make([]byte, 1<<20)
	n := 0
	for n < len(buf) {
		m, err := r.Body.Read(buf[n:])
		n += m
		if err != nil {
			break
		}
	}
	return buf[:n]
}

func answer(w http.ResponseWriter, r *http.Request, token string) error {
	switch {
	case token == "hang":
		select {
		case <-r.Context().Done():
		case <-time.After(60 * time.Second):
		}
	case token == "reset":
		return reset(w)
	case token == "redirect":
		http.Redirect(w, r, "/redirected", http.StatusFound)
	case strings.HasPrefix(token, "429:"):
		w.Header().Set("Retry-After", strings.TrimPrefix(token, "429:"))
		w.WriteHeader(http.StatusTooManyRequests)
	default:
		code, err := strconv.Atoi(token)
		if err != nil {
			code = http.StatusTeapot
		}
		w.WriteHeader(code)
		_, err = w.Write([]byte("ok"))
		return err
	}
	return nil
}

// Does:  Takes the connection from the HTTP server and closes it with no reply, as a reset where the transport allows one.
func reset(w http.ResponseWriter) error {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return errors.New("reset: the connection cannot be taken over")
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		return err
	}
	var lingerErr error
	if tc, ok := conn.(interface{ SetLinger(int) error }); ok {
		lingerErr = tc.SetLinger(0)
	}
	return errors.Join(lingerErr, conn.Close())
}
