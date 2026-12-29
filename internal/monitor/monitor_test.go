package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"
)

type fake struct {
	traffic Traffic
	details Details
	err     error
	broken  error // only the details
}

func (f *fake) Traffic(context.Context) (Traffic, error) { return f.traffic, f.err }
func (f *fake) Details(context.Context) (Details, error) {
	if f.broken != nil {
		return Details{}, f.broken
	}
	return f.details, f.err
}

func setup() (*fake, *Monitor, func(in uint64)) {
	f := &fake{details: Details{Name: "lab", Ports: []Port{
		{ID: 1, Name: "Gi1/0/1", Kind: "rj45", Number: 1, Speed: 1000, LAG: 50, Errors: 5},
		{ID: 50, Name: "Po1", Kind: "lag", Number: 1, Speed: 1000},
	}}}
	m := New(f, 3*time.Second, "test", false)
	at := time.Now()
	return f, m, func(in uint64) {
		at = at.Add(3 * time.Second)
		f.traffic = Traffic{At: at, Uptime: f.traffic.Uptime + 3*time.Second, Ports: map[int]Counters{1: {in, 0, true}, 50: {in, 0, true}}}
		m.Cycle(context.Background())
	}
}

func TestSpeedAndGroup(t *testing.T) {
	_, m, step := setup()
	for i := range 5 {
		step(uint64(i) * 3_000_000)
	}
	s := m.State()
	if !s.OK || !m.Healthy() || len(s.Ports) != 2 {
		t.Fatalf("%+v", s)
	}
	if p := s.Ports[0]; p.RX == nil || math.Abs(*p.RX-8e6) > 1 || p.Speed != 1000 {
		t.Fatalf("%+v", p)
	}
	if g := s.Ports[1]; len(g.Members) != 1 || g.Members[0] != 1 {
		t.Fatalf("%+v", g)
	}
}

func TestFailureLeavesAGap(t *testing.T) {
	f, m, step := setup()
	for i := range 5 {
		step(uint64(i) * 1000)
	}
	good := m.State().At
	f.err = errors.New("no answer")
	m.Cycle(context.Background())
	s := m.State()
	if s.OK || s.Error != "no answer" || s.At != good || s.Ports[0].RX != nil {
		t.Fatalf("%+v", s)
	}
	h, _ := m.History(1)
	if h.RX[len(h.RX)-1] != nil {
		t.Fatal("the failure is not in the graph")
	}
}

func TestSwitchRestart(t *testing.T) {
	f, m, step := setup()
	for i := range 5 {
		step(uint64(i) * 1000)
	}
	f.traffic.Uptime = 0
	step(50_000_000) // higher than before: only the uptime tells
	if m.State().Ports[0].RX != nil {
		t.Fatal("gave a speed across a restart")
	}
}

func TestMissingReadingLeavesAGap(t *testing.T) {
	f, m, step := setup()
	for i := range 5 {
		step(uint64(i) * 1000)
	}
	late := f.traffic
	late.At, late.Uptime = late.At.Add(9*time.Second), late.Uptime+9*time.Second
	late.Ports = map[int]Counters{1: {90_000_000, 0, true}}
	f.traffic = late
	m.Cycle(context.Background())
	if m.State().Ports[0].RX != nil {
		t.Fatal("gave a speed across a missing reading")
	}
}

func TestDetailsFailureKeepsTheTraffic(t *testing.T) {
	f, m, step := setup()
	for i := range 5 {
		step(uint64(i) * 1000)
	}
	f.broken = errors.New("no answer")
	m.asked = time.Time{}
	step(5000)
	step(6000)
	s := m.State()
	if !s.OK || s.Ports[0].RX == nil || s.Ports[0].Name != "Gi1/0/1" {
		t.Fatalf("%+v", s)
	}
	if time.Since(m.asked) > time.Second {
		t.Fatal("the details were not asked for")
	}
}

func TestLinkDown(t *testing.T) {
	f, m, step := setup()
	for i := range 5 {
		step(uint64(i) * 1000)
	}
	at := f.traffic.At.Add(3 * time.Second)
	f.traffic = Traffic{At: at, Uptime: f.traffic.Uptime + 3*time.Second, Ports: map[int]Counters{1: {4000, 0, false}}}
	m.Cycle(context.Background())
	s := m.State()
	if p := s.Ports[0]; p.Up || p.RX == nil || *p.RX != 0 {
		t.Fatalf("without link: %+v", p)
	}
	if p := s.Ports[1]; p.RX != nil {
		t.Fatalf("missing in the answer: %+v", p)
	}
}

func TestGroupThatGoesAway(t *testing.T) {
	f, m, step := setup()
	step(0)
	f.details.Ports = f.details.Ports[:1]
	m.asked = time.Time{}
	step(0)
	if _, found := m.History(50); found {
		t.Fatal("still there")
	}
}

func TestQuietSwitch(t *testing.T) {
	_, m, step := setup()
	for i := range 5 {
		step(uint64(i) * 1000)
	}
	step(4000) // not refreshed yet: the speed stays
	if p := m.State().Ports[0]; p.RX == nil || *p.RX == 0 {
		t.Fatalf("%+v", p)
	}
	for range 4 {
		step(4000)
	}
	if p := m.State().Ports[0]; p.RX == nil || *p.RX != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestErrorsOfTheLastHour(t *testing.T) {
	f, m, step := setup()
	step(0)
	f.details.Ports[0].Errors = 12
	m.asked = time.Time{}
	step(0)
	step(0)
	if p := m.State().Ports[0]; p.Errors != 12 || p.ErrorsHour != 7 {
		t.Fatalf("%+v", p)
	}
}

func TestSlowPageGetsTheNewest(t *testing.T) {
	_, m, step := setup()
	ch, stop := m.Subscribe()
	defer stop()
	for i := range 3 {
		step(uint64(i))
	}
	var s State
	if err := json.Unmarshal(<-ch, &s); err != nil || s.At != m.State().At {
		t.Fatalf("%v %d", err, s.At)
	}
}

func TestLinkChangeAsksForTheDetails(t *testing.T) {
	_, m, step := setup()
	step(0)
	now := time.Now()
	m.asked, m.changed = now.Add(-6*time.Second), now
	if !m.due(now) {
		t.Fatal("not at once")
	}
	m.asked = now
	if m.due(now.Add(6 * time.Second)) {
		t.Fatal("too often")
	}
	if !m.due(now.Add(settleAfter)) {
		t.Fatal("not again when settled")
	}
	m.changed = now.Add(-settleAfter)
	if err := m.readDetails(context.Background()); err != nil || !m.changed.IsZero() {
		t.Fatal("it keeps asking")
	}
}

func TestLinkChangeIsNoticed(t *testing.T) {
	f, m, step := setup()
	step(0)
	step(0)
	if !m.changed.IsZero() {
		t.Fatal("nothing changed")
	}
	at := f.traffic.At.Add(3 * time.Second)
	f.traffic = Traffic{At: at, Uptime: f.traffic.Uptime + 3*time.Second, Ports: map[int]Counters{1: {0, 0, false}, 50: {0, 0, true}}}
	m.Cycle(context.Background())
	if m.changed.IsZero() {
		t.Fatal("not noticed")
	}
}

func TestUnstableLinkDoesNotLoadTheSwitch(t *testing.T) {
	_, m, step := setup()
	step(0)
	start, reads := time.Now(), 0
	m.asked = start
	for at := start; at.Before(start.Add(5 * time.Minute)); at = at.Add(2 * time.Second) {
		m.changed = at
		if m.due(at) {
			m.asked = at
			reads++
		}
	}
	if reads > 10+maxEarly {
		t.Fatalf("%d readings of the details in 5 minutes", reads)
	}
}

func TestLinkThatComesBackHasNoOldDetails(t *testing.T) {
	f, m, step := setup()
	f.details.Ports[0].AdminUp = false
	step(0)
	m.last.Ports[1] = Counters{}
	f.broken = errors.New("no answer")
	step(0)
	step(0)
	if p := m.State().Ports[0]; !p.Up || !p.AdminUp || p.Speed != 0 {
		t.Fatalf("%+v", p)
	}
	f.broken, m.asked = nil, time.Time{}
	step(0)
	step(0)
	if p := m.State().Ports[0]; p.Speed != 1000 {
		t.Fatalf("%+v", p)
	}
}
