package meter

import (
	"math"
	"testing"
	"time"
)

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// The N2024 refreshes its counters every 2.1 s or so. Steady traffic must read steady at any interval.
func TestSteadyTrafficReadsSteady(t *testing.T) {
	const bytesPerSecond = 1_000_000
	for _, every := range []int{2, 3} {
		var m Meter
		seen := 0
		for s := 0; s < 600; s += every {
			counter := uint64(math.Floor(float64(s)/2.12) * 2.12 * bytesPerSecond)
			rx, tx, ok := m.Add(start.Add(time.Duration(s)*time.Second), counter, 2*counter, 10*time.Second)
			if !ok {
				continue
			}
			seen++
			if math.Abs(rx/8e6-1) > 0.2 || math.Abs(tx/16e6-1) > 0.2 {
				t.Fatalf("every %d s, at %d s: rx %.0f tx %.0f", every, s, rx, tx)
			}
		}
		if seen < 30 {
			t.Fatalf("every %d s: only %d speeds", every, seen)
		}
	}
}

func TestStartsAgain(t *testing.T) {
	cases := map[string]struct {
		after   time.Duration
		counter uint64
	}{
		"counter went back": {3 * time.Second, 10},
		"long pause":        {60 * time.Second, 9_000_000},
	}
	for name, c := range cases {
		var m Meter
		at := start
		for i := range 5 {
			at = start.Add(time.Duration(i*3) * time.Second)
			m.Add(at, uint64(i)*1_000_000, 0, 10*time.Second)
		}
		if _, _, ok := m.Add(at.Add(c.after), c.counter, 0, 10*time.Second); ok {
			t.Errorf("%s: gave a speed", name)
		}
	}
}
