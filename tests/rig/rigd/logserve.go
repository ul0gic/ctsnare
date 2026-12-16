// Does:  Serves a static log directory over HTTP and records every request, with options to compress data tiles and to answer the first requests with a 429.
// Holds: A file that begins with the gzip magic is sent as it is with Content-Encoding gzip, so a stored compression bomb reaches the client compressed.

package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
)

func runLogserve(args []string) {
	fs := flag.NewFlagSet("logserve", flag.ExitOnError)
	dir := fs.String("dir", "", "log directory to serve")
	listen := fs.String("listen", "127.0.0.1:80", "comma-separated listen addresses")
	logPath := fs.String("log", "", "access log file (default stdout)")
	gz := fs.Bool("gzip", false, "compress data tiles on the fly when the client accepts gzip")
	throttle := fs.String("throttle", "", "N:SECONDS answers the first N requests with 429 and Retry-After SECONDS")
	if err := fs.Parse(args); err != nil {
		fatal("logserve: %v", err)
	}
	if *dir == "" {
		fatal("logserve: -dir is required")
	}
	var throttleN int64
	var retryAfter string
	if *throttle != "" {
		n, secs, ok := strings.Cut(*throttle, ":")
		v, err := strconv.ParseInt(n, 10, 64)
		if !ok || err != nil {
			fatal("logserve: -throttle wants N:SECONDS")
		}
		throttleN, retryAfter = v, secs
	}
	rec := newRecorder(*logPath)
	var count atomic.Int64
	serve(*listen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var status, size int
		var err error
		if n := count.Add(1); n <= throttleN {
			status, size, err = throttled(w, retryAfter)
		} else {
			status, size, err = logHandle(w, r, *dir, *gz)
		}
		if err != nil {
			rec.failed("logserve", r.RemoteAddr, err)
		}
		rec.write(map[string]any{
			"kind": "access", "method": r.Method, "path": r.URL.Path, "status": status, "bytes": size,
			"user_agent": r.UserAgent(), "accept_encoding": r.Header.Get("Accept-Encoding"), "host": r.Host,
		})
	}))
}

func throttled(w http.ResponseWriter, retryAfter string) (status, size int, err error) {
	w.Header().Set("Retry-After", retryAfter)
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusTooManyRequests)
	body := "Please add an email address to your User-Agent.\n"
	_, err = w.Write([]byte(body))
	return http.StatusTooManyRequests, len(body), err
}

func logHandle(w http.ResponseWriter, r *http.Request, dir string, gz bool) (status, size int, err error) {
	rel, ok := servedPath(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return http.StatusNotFound, 0, nil
	}
	data, err := readIn(dir, rel)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return http.StatusNotFound, 0, nil
	}
	if err != nil {
		http.NotFound(w, r)
		return http.StatusNotFound, 0, err
	}
	h := w.Header()
	switch rel {
	case "checkpoint":
		h.Set("Content-Type", "text/plain; charset=utf-8")
		h.Set("Cache-Control", "no-store")
	default:
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Cache-Control", "public, max-age=604800, immutable")
	}
	compress := gz && strings.HasPrefix(rel, "tile/data/") && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
	if data, err = encodeBody(h, data, compress); err != nil {
		http.Error(w, "compress failed", http.StatusInternalServerError)
		return http.StatusInternalServerError, 0, err
	}
	h.Set("Content-Length", strconv.Itoa(len(data)))
	_, err = w.Write(data) //nolint:gosec // the body is a fixture file's bytes under a non-HTML content type; the request only chooses which file
	return http.StatusOK, len(data), err
}

// Holds: No segment of the result starts with a dot, so the generator's state file and temporary files are never served.
func servedPath(urlPath string) (string, bool) {
	rel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+urlPath)), "/")
	for _, seg := range strings.Split(rel, "/") {
		if strings.HasPrefix(seg, ".") {
			return "", false
		}
	}
	return rel, true
}

func readIn(dir, rel string) ([]byte, error) {
	// Why: Opened per request, so a log directory replaced while the server runs is the one read.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	data, err := root.ReadFile(filepath.FromSlash(rel))
	return data, errors.Join(err, root.Close())
}

// Does:  Sets Content-Encoding for a body already in gzip as stored, or compresses it when asked.
func encodeBody(h http.Header, data []byte, compress bool) ([]byte, error) {
	switch {
	case len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b:
		h.Set("Content-Encoding", "gzip")
		return data, nil
	case compress:
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if _, err := zw.Write(data); err != nil {
			return nil, err
		}
		if err := zw.Close(); err != nil {
			return nil, err
		}
		h.Set("Content-Encoding", "gzip")
		return buf.Bytes(), nil
	}
	return data, nil
}
