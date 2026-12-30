// Package server gives the web page and its data. The only thing it can change is the name of a device.
package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/logs"
	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
	"github.com/juniorbarchini-oss/wirewatch/internal/router"
	"github.com/juniorbarchini-oss/wirewatch/internal/store"
)

type site struct {
	monitor *monitor.Monitor
	store   *store.Store // nil if the database could not be opened
	hosts   func() map[string]router.Host
	logs    *logs.Receiver // nil if they are not wanted
}

func New(m *monitor.Monitor, db *store.Store, hosts func() map[string]router.Host, received *logs.Receiver, files fs.FS) http.Handler {
	s := &site{m, db, hosts, received}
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
		s.history(w, id, r.URL.Query().Get("range"))
	})
	stored := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if db == nil {
				http.Error(w, "there is no database", http.StatusServiceUnavailable)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("GET /api/devices", stored(s.devices))
	mux.HandleFunc("PUT /api/devices/{mac}", stored(s.rename))
	mux.HandleFunc("GET /api/usage", stored(s.usage))
	mux.HandleFunc("GET /api/logs", stored(s.lines))
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) { events(w, r, m) })
	// A page of another site must not rename anything from the browser of somebody at home.
	guarded := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		guarded.ServeHTTP(w, r)
	})
}

// history gives the last hour from memory, reading by reading, and the rest from the database.
func (s *site) history(w http.ResponseWriter, id int, span string) {
	live, found := s.monitor.History(id)
	if !found {
		http.Error(w, "no such port", http.StatusNotFound)
		return
	}
	if span == "" {
		span = "1h"
	}
	if _, known := store.Ranges[span]; !known {
		http.Error(w, "range must be 1h, 24h, 7d, 30d or 1y", http.StatusBadRequest)
		return
	}
	if s.store == nil {
		if span != "1h" {
			http.Error(w, "there is no database", http.StatusServiceUnavailable)
			return
		}
		send(w, live)
		return
	}
	var name string
	for _, p := range s.monitor.State().Ports {
		if p.ID == id {
			name = p.Name
		}
	}
	old, err := s.store.History(name, span, time.Now())
	if err != nil && span != "1h" {
		fail(w, err)
		return
	}
	if span != "1h" {
		send(w, old)
		return
	}
	// The program may have started a moment ago: what came before is in the database, by the minute.
	before := monitor.History{} // or stays empty if the database failed
	for i, t := range old.T {
		if len(live.T) == 0 || t+60 <= live.T[0] {
			before.T, before.RX, before.TX = append(before.T, t), append(before.RX, old.RX[i]), append(before.TX, old.TX[i])
		}
	}
	send(w, monitor.History{T: append(before.T, live.T...), RX: append(before.RX, live.RX...), TX: append(before.TX, live.TX...)})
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
