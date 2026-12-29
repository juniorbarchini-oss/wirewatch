package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/demo"
	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
	"github.com/juniorbarchini-oss/wirewatch/internal/store"
)

func TestRoutes(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := monitor.New(demo.New(), 3*time.Second, "test", true)
	m.Keep(db)
	s := httptest.NewServer(New(m, db, demo.Hosts, fstest.MapFS{"index.html": {Data: []byte("page")}}))
	defer s.Close()
	status := func(path string) int {
		r, err := http.Get(s.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	if got := status("/healthz"); got != 503 {
		t.Fatalf("healthy before any reading: %d", got)
	}
	m.Cycle(context.Background())
	for path, want := range map[string]int{"/": 200, "/healthz": 200, "/api/state": 200, "/api/history?port=1": 200, "/api/history?port=999": 404, "/api/history?port=x": 400, "/api/history?port=1&range=7d": 200, "/api/history?port=1&range=9y": 400, "/api/usage": 200, "/api/devices": 200, "/none": 404} {
		if got := status(path); got != want {
			t.Errorf("%s: %d, not %d", path, got, want)
		}
	}
	r, err := http.Post(s.URL+"/api/state", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != 405 {
		t.Errorf("POST: %d", r.StatusCode)
	}
	r, err = http.Get(s.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	line, _ := bufio.NewReader(r.Body).ReadString('\n')
	if !strings.HasPrefix(line, `data: {"version":"test"`) {
		t.Errorf("event: %.60s", line)
	}
}

func TestRename(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := monitor.New(demo.New(), 3*time.Second, "test", true)
	m.Keep(db)
	m.Cycle(context.Background())
	h := New(m, db, demo.Hosts, fstest.MapFS{})
	const mac = "02:00:00:00:00:01"
	put := func(address, body, site string) int {
		r := httptest.NewRequest("PUT", "/api/devices/"+address, strings.NewReader(body))
		r.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for name, c := range map[string]struct {
		address, body, site string
		want                int
	}{
		"good":           {mac, `{"name":" My desk "}`, "same-origin", 204},
		"other site":     {mac, `{"name":"x"}`, "cross-site", 403},
		"unknown":        {"02:00:00:00:00:FF", `{"name":"x"}`, "same-origin", 404},
		"not an address": {"x", `{"name":"x"}`, "same-origin", 400},
		"no name":        {mac, `{}`, "same-origin", 400},
		"not JSON":       {mac, `x`, "same-origin", 400},
		"too long":       {mac, `{"name":"` + strings.Repeat("a", 41) + `"}`, "same-origin", 400},
		"control":        {mac, `{"name":"a\u0000b"}`, "same-origin", 400},
	} {
		if got := put(c.address, c.body, c.site); got != c.want {
			t.Errorf("%s: %d, not %d", name, got, c.want)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/devices", nil))
	var got struct{ Devices []Device }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, d := range got.Devices {
		if d.MAC == mac && (d.Name != "My desk" || !d.Online || d.Port == 0) {
			t.Errorf("%+v", d)
		}
	}
}
