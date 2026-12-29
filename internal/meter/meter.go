// Package meter turns byte counters into speeds.
package meter

import "time"

// Window is how far back a speed looks. Switches refresh their counters every couple of seconds, and not in step
// with the readings: two close readings can hold two refreshes or three, which looks like a jump of 30 %.
const Window = 9 * time.Second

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
	rx, tx = slope(m.samples)
	return rx, tx, true
}

// slope is the line that best fits the readings (least squares). Unlike comparing the first with the last,
// one late refresh moves it little.
func slope(list []sample) (rx, tx float64) {
	first := list[0]
	var sumT, sumIn, sumOut float64
	for _, s := range list {
		sumT += s.at.Sub(first.at).Seconds()
		sumIn += float64(s.in - first.in)
		sumOut += float64(s.out - first.out)
	}
	n := float64(len(list))
	var spread float64
	for _, s := range list {
		dt := s.at.Sub(first.at).Seconds() - sumT/n
		spread += dt * dt
		rx += dt * (float64(s.in-first.in) - sumIn/n)
		tx += dt * (float64(s.out-first.out) - sumOut/n)
	}
	return max(0, rx*8/spread), max(0, tx*8/spread)
}
