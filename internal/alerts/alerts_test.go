package alerts

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
)

type lab struct {
	*Alerts
	now   time.Time
	state monitor.State
	sent  []string
	fail  error
}

func newLab(t *testing.T) *lab {
	l := &lab{now: time.Date(2026, 1, 2, 14, 0, 0, 0, time.UTC)}
	l.Alerts = New(Config{Ports: map[string]Port{
		"Po2":      {Name: "Storage", Host: "nas", Down: true},
		"Gi1/0/24": {Name: "Router", Down: true},
		"Gi1/0/3":  {Name: "Quiet one"},
	}}, filepath.Join(t.TempDir(), "alerts.json"), time.UTC, l.now)
	l.state = monitor.State{OK: true, Ports: []monitor.PortS{
		{ID: 3, Name: "Gi1/0/3", Kind: "rj45", AdminUp: true, Up: true, Speed: 1000},
		{ID: 17, Name: "Gi1/0/17", Kind: "rj45", AdminUp: true, Up: true, Speed: 1000},
		{ID: 19, Name: "Gi1/0/19", Kind: "rj45", AdminUp: true, Up: true, Speed: 1000},
		{ID: 24, Name: "Gi1/0/24", Kind: "rj45", AdminUp: true, Up: true, Speed: 1000},
		{ID: 427, Name: "Po2", Kind: "lag", AdminUp: true, Up: true, Speed: 2000, Members: []int{17, 19}},
	}}
	l.pass(settle)
	return l
}

func (l *lab) port(id int) *monitor.PortS {
	for i := range l.state.Ports {
		if l.state.Ports[i].ID == id {
			return &l.state.Ports[i]
		}
	}
	return nil
}

func (l *lab) pass(d time.Duration) {
	for end := l.now.Add(d); l.now.Before(end); {
		l.now = l.now.Add(5 * time.Second)
		l.Check(l.now, l.state)
		l.Send(func(text string) error {
			if l.fail == nil {
				l.sent = append(l.sent, text)
			}
			return l.fail
		})
	}
}

func (l *lab) expect(t *testing.T, parts ...string) {
	t.Helper()
	if len(l.sent) != len(parts) {
		t.Fatalf("%d messages, not %d: %q", len(l.sent), len(parts), l.sent)
	}
	for i, p := range parts {
		if !strings.Contains(l.sent[i], p) {
			t.Fatalf("%q does not say %q", l.sent[i], p)
		}
	}
	l.sent = nil
}

func TestOneLinkOfAGroup(t *testing.T) {
	l := newLab(t)
	l.port(19).Up = false
	l.pass(time.Minute)
	l.expect(t)
	l.pass(time.Hour)
	l.expect(t, "🔴 **Storage (Po2)**: only 1 of 2 links, Gi1/0/19 has no link, since 14:10")
	l.port(19).Up = true
	l.pass(time.Hour)
	l.expect(t, "Gi1/0/19 has no link, 14:10 to 15:11 (1 h 1 min)")
}

func TestShortCutIsNotTold(t *testing.T) {
	l := newLab(t)
	for range 5 {
		l.port(24).Up = false
		l.pass(time.Minute)
		l.port(24).Up = true
		l.pass(time.Minute)
	}
	l.expect(t)
}

func TestFlappingIsOneAlert(t *testing.T) {
	l := newLab(t)
	l.port(24).Up = false
	l.pass(3 * time.Minute)
	for range 10 {
		l.port(24).Up = !l.port(24).Up
		l.pass(time.Minute)
	}
	l.expect(t, "no link")
}

func TestWithoutInternetOneMessageSaysItAll(t *testing.T) {
	l := newLab(t)
	l.fail = errors.New("no internet")
	l.port(24).Up = false
	l.pass(18 * time.Minute)
	l.port(24).Up = true
	l.pass(5 * time.Minute)
	l.fail = nil
	l.pass(time.Minute)
	l.expect(t, "🟢 **Router (Gi1/0/24)**: fine again. It was: no link, 14:10 to 14:28 (18 min)")
}

func TestSpeedAndErrors(t *testing.T) {
	l := newLab(t)
	l.port(3).Speed = 0 // not known yet
	l.pass(5 * time.Minute)
	l.expect(t)
	l.port(3).Speed = 100
	l.pass(5 * time.Minute)
	l.expect(t, "slow link, Gi1/0/3 at 100 Mbit/s")
	l.port(3).ErrorsHour = 9
	l.pass(5 * time.Minute)
	l.expect(t)
	l.port(3).ErrorsHour = 10
	l.pass(5 * time.Minute)
	l.expect(t, "errors are growing")
}

func TestDownOnlyWhereAsked(t *testing.T) {
	l := newLab(t)
	l.port(3).Up = false
	l.pass(time.Hour)
	l.expect(t)
}

func TestPowerCut(t *testing.T) {
	l := newLab(t)
	for _, id := range []int{17, 19, 427} {
		l.port(id).Up = false
	}
	for range 60 {
		l.Quiet(l.now, []string{"NAS"})
		l.pass(time.Minute)
	}
	l.expect(t)
	l.pass(9 * time.Minute) // time to start
	l.expect(t)
	l.pass(5 * time.Minute) // but it did not
	l.expect(t, "**Storage (Po2)**: no link")
}

func TestStartGivesTime(t *testing.T) {
	l := newLab(t)
	l.started = l.now
	l.port(24).Up = false
	l.pass(settle - time.Minute)
	l.expect(t)
}

func TestRestartRemembers(t *testing.T) {
	l := newLab(t)
	l.port(24).Up = false
	l.pass(5 * time.Minute)
	l.expect(t, "no link")
	l.Alerts = New(l.c, l.path, time.UTC, l.now)
	l.pass(time.Hour)
	l.expect(t)
	l.port(24).Up = true
	l.pass(5 * time.Minute)
	l.expect(t, "fine again")
}

func TestUnreadableSwitchSaysNothing(t *testing.T) {
	l := newLab(t)
	l.port(24).Up = false
	l.state.OK = false
	l.pass(time.Hour)
	l.expect(t)
}

func TestErrorsHideTheWebhook(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	address := s.URL + "/secret"
	if err := post(context.Background(), address, "x"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal(err)
	}
	s.Close()
	for _, bad := range []string{address, "http://bad host/secret", "://secret"} {
		if err := post(context.Background(), bad, "x"); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(err)
		}
	}
}

func TestWeb(t *testing.T) {
	var got string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte(`{"hosts":["nas"]}`))
			return
		}
		b := make([]byte, 500)
		n, _ := r.Body.Read(b)
		got = string(b[:n])
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	if hosts, err := quiet(context.Background(), s.URL); err != nil || len(hosts) != 1 || hosts[0] != "nas" {
		t.Fatal(hosts, err)
	}
	if err := post(context.Background(), s.URL, "hello"); err != nil || !strings.Contains(got, `"content":"hello"`) {
		t.Fatal(got, err)
	}
}

func TestGroupThatFallsWholeIsNotFixed(t *testing.T) {
	l := newLab(t)
	l.port(19).Up = false
	l.pass(5 * time.Minute)
	l.expect(t, "only 1 of 2")
	l.port(17).Up, l.port(427).Up = false, false
	l.pass(5 * time.Minute)
	l.expect(t, "no link")
}
