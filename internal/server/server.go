// Package server gives the web page and its data. Everything is read-only.
package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
)

func New(m *monitor.Monitor, files fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if !m.Healthy() {
			http.Error(w, "no reading of the switch in the last minute", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, _ *http.Request) { send(w, m.State()) })
	mux.HandleFunc("GET /api/history", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.URL.Query().Get("port"))
		if err != nil {
			http.Error(w, "port must be a number", http.StatusBadRequest)
			return
		}
		h, found := m.History(id)
		if !found {
			http.Error(w, "no such port", http.StatusNotFound)
			return
		}
		send(w, h)
	})
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) { events(w, r, m) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		mux.ServeHTTP(w, r)
	})
}

func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// events keeps the page up to date: one "data:" line with the whole state in every cycle.
func events(w http.ResponseWriter, r *http.Request, m *monitor.Monitor) {
	out := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	pictures, stop := m.Subscribe()
	defer stop()
	// Without news the last picture is sent again, so that the page can tell a quiet server from a broken connection.
	quiet := time.NewTicker(15 * time.Second)
	defer quiet.Stop()
	var data []byte
	for {
		select {
		case <-r.Context().Done():
			return
		case data = <-pictures:
			quiet.Reset(15 * time.Second)
		case <-quiet.C:
		}
		// A browser that went away without saying so must not hold this forever.
		out.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return
		}
		if out.Flush() != nil {
			return
		}
	}
}
