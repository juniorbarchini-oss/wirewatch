package meter

import (
	"math"
	"testing"
	"time"
)

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Steady traffic must read steady, whatever the rhythm at which the switch refreshes its counters.
func TestSteadyTrafficReadsSteady(t *testing.T) {
	const every = 2 * time.Second
	for _, refresh := range []float64{0.001, 2, 2.05, 2.12, 2.3} {
		m := Meter{Interval: every}
		seen := 0
		for s := 2.0; s < 1200; s += every.Seconds() {
			counter := uint64(math.Floor(s/refresh) * refresh * 1e6)
			rx, tx, ok := m.Add(start.Add(seconds(s)), counter, 2*counter)
			if !ok || s < 60 {
				continue
			}
			seen++
			if math.Abs(rx/8e6-1) > 0.08 || math.Abs(tx/16e6-1) > 0.08 {
				t.Fatalf("refresh %.2f s, at %.0f s: rx %.0f tx %.0f", refresh, s, rx, tx)
			}
		}
		if seen < 400 {
			t.Fatalf("refresh %.2f s: only %d speeds", refresh, seen)
		}
	}
}

func TestCounterThatGoesBack(t *testing.T) {
	m := Meter{Interval: 2 * time.Second}
	for i := range 5 {
		m.Add(start.Add(time.Duration(i)*2*time.Second), uint64(i)*1_000_000, 0)
	}
	if _, _, ok := m.Add(start.Add(10*time.Second), 10, 0); ok {
		t.Fatal("gave a speed")
	}
}

// A copy that ends goes down to zero, and one that starts after a long silence shows at once.
func TestQuietAndBack(t *testing.T) {
	m := Meter{Interval: 2 * time.Second}
	var counter uint64
	add := func(s int, more uint64) float64 {
		counter += more
		rx, _, ok := m.Add(start.Add(time.Duration(s)*time.Second), counter, 0)
		if !ok && s > 6 {
			t.Fatalf("no speed at %d s", s)
		}
		return rx
	}
	s := 0
	for ; s < 60; s += 2 {
		add(s, 2_000_000)
	}
	for end := s + 10; s < end; s += 2 {
		add(s, 0)
	}
	if rx := add(s, 0); rx != 0 {
		t.Fatalf("%.0f after 12 quiet seconds", rx)
	}
	for end := s + 100; s < end; s += 2 {
		add(s, 0)
	}
	s += 2
	if rx := add(s, 2_000_000); rx < 1e6 || rx > 8e6 {
		t.Fatalf("%.0f in the first reading of a new copy", rx)
	}
}
