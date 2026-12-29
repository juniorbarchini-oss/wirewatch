// Package meter turns byte counters into speeds.
package meter

import "time"

// Window is how far back a speed looks. Switches refresh their counters every couple of seconds, so the
// difference between two close readings jumps up and down even when the traffic is steady.
const Window = 6 * time.Second

type sample struct {
	at      time.Time
	in, out uint64
}

// Meter follows the counters of one port.
type Meter struct {
	samples []sample
}

func (m *Meter) Reset() { m.samples = m.samples[:0] }

// Add takes a reading and returns bits per second. ok is false while there is not a full window to look at.
// A counter that goes back, or a pause longer than maxGap, starts again: a gap is better than a false peak.
func (m *Meter) Add(at time.Time, in, out uint64, maxGap time.Duration) (rx, tx float64, ok bool) {
	if n := len(m.samples); n > 0 {
		last := m.samples[n-1]
		if !at.After(last.at) {
			return 0, 0, false
		}
		if in < last.in || out < last.out || at.Sub(last.at) > maxGap {
			m.Reset()
		}
	}
	m.samples = append(m.samples, sample{at, in, out})
	// Readings never fall exactly on the second: half a second less still counts as a full window.
	limit := at.Add(-Window + 500*time.Millisecond)
	base := -1
	for i, s := range m.samples {
		if s.at.After(limit) {
			break
		}
		base = i
	}
	if base < 0 {
		return 0, 0, false
	}
	m.samples = append(m.samples[:0], m.samples[base:]...)
	first := m.samples[0]
	secs := at.Sub(first.at).Seconds()
	return float64(in-first.in) * 8 / secs, float64(out-first.out) * 8 / secs, true
}
