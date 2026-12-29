// Package meter turns byte counters into speeds.
package meter

import "time"

// Window is how far back a speed looks, or three readings if they are slower.
const Window = 6 * time.Second

func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

type sample struct {
	at      time.Time
	in, out uint64
}

// Meter follows the counters of one port.
//
// The N2024 refreshes the counters of each port every 2.1 s, out of step with the readings. The time of a reading can
// be two seconds away from the time of its numbers: enough to make steady traffic jump by 30 %. So the meter keeps its
// own time, which advances one refresh whenever the numbers change, and leans slowly towards the real one.
// This needs readings at least as frequent as the refreshes.
type Meter struct {
	Interval time.Duration // between readings

	samples []sample
	period  float64 // seconds between refreshes, as learned
	held    bool    // the last reading brought nothing new
	rx, tx  float64
	ok      bool
}

// Reset forgets the numbers, but not the rhythm.
func (m *Meter) Reset() { m.samples, m.held, m.ok = m.samples[:0], false, false }

// Add takes a reading and returns the bits per second. ok is false until there is a full window.
// A counter that goes back starts again: a gap is better than a false peak.
func (m *Meter) Add(at time.Time, in, out uint64) (rx, tx float64, ok bool) {
	every := m.Interval.Seconds()
	if m.period == 0 {
		m.period = every
	}
	n := len(m.samples)
	if n > 0 && (in < m.samples[n-1].in || out < m.samples[n-1].out) {
		m.Reset()
		n = 0
	}
	if n > 0 {
		last := m.samples[n-1]
		if in != last.in || out != last.out {
			m.held = false
			expected := last.at.Add(seconds(m.period))
			late := at.Sub(expected).Seconds()
			at = expected.Add(seconds(0.1 * late))
			m.period = min(max(m.period+0.005*late, 0.9*every), 1.25*every)
		} else if !m.held {
			m.held = true // most likely not refreshed yet: the speed stays
			return m.rx, m.tx, m.ok
		} else if !at.After(last.at) { // twice the same: the port is quiet
			return m.rx, m.tx, m.ok
		}
	}
	m.samples = append(m.samples, sample{at, in, out})

	// The times are never exact: half a second less still counts as a full window.
	limit := at.Add(500*time.Millisecond - max(Window, 3*m.Interval))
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
	m.rx, m.tx, m.ok = float64(in-first.in)*8/secs, float64(out-first.out)*8/secs, true
	return m.rx, m.tx, m.ok
}
