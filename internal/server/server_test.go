package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/demo"
	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
)

func TestRoutes(t *testing.T) {
	m := monitor.New(demo.New(), 3*time.Second, "test", true)
	s := httptest.NewServer(New(m, fstest.MapFS{"index.html": {Data: []byte("page")}}))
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
	for path, want := range map[string]int{"/": 200, "/healthz": 200, "/api/state": 200, "/api/history?port=1": 200, "/api/history?port=999": 404, "/api/history?port=x": 400, "/none": 404} {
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
