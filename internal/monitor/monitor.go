// Package monitor reads the switch on a schedule and keeps what the web shows.
package monitor

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/meter"
	"github.com/juniorbarchini-oss/wirewatch/internal/store"
)

const (
	detailsEvery = 30 * time.Second
	keep         = time.Hour

	// When a link changes, its speed and whether it is disabled are asked for at once, and again when it has settled.
	detailsGap  = 5 * time.Second
	settleAfter = 10 * time.Second
	// But a link that comes and goes must not load the switch.
	maxEarly    = 4
	earlyWindow = 5 * time.Minute
)

// State is the whole picture sent to the browser in every cycle.
type State struct {
	Version  string  `json:"version"`
	Demo     bool    `json:"demo"`
	Interval int     `json:"interval"`
	OK       bool    `json:"ok"`
	Error    string  `json:"error"`
	Warning  string  `json:"warning"` // something is wrong, but the readings are good
	At       int64   `json:"at"`      // last good reading, Unix milliseconds, 0 if none
	Device   Device  `json:"device"`
	Ports    []PortS `json:"ports"`
}

type Device struct {
	Name   string `json:"name"`
	Model  string `json:"model"`
	Uptime int64  `json:"uptime_s"`
	Health
}

type PortS struct {
	ID           int      `json:"id"`
	Name         string   `json:"name"`
	Alias        string   `json:"alias"`
	Kind         string   `json:"kind"`
	Number       int      `json:"number"`
	AdminUp      bool     `json:"admin_up"`
	Up           bool     `json:"up"`
	Speed        int      `json:"speed_mbps"`
	RX           *float64 `json:"rx_bps"`
	TX           *float64 `json:"tx_bps"`
	Errors       uint64   `json:"errors"`
	ErrorsHour   uint64   `json:"errors_hour"`
	Discards     uint64   `json:"discards"`
	DiscardsHour uint64   `json:"discards_hour"`
	LAG          int      `json:"lag"`
	Members      []int    `json:"members"`
}

// History is one port in columns. A null is a moment without a reading.
type History struct {
	T  []int64    `json:"t"` // Unix seconds
	RX []*float64 `json:"rx"`
	TX []*float64 `json:"tx"`
}

type point struct {
	at     int64
	rx, tx *float64
}

type faults struct {
	at               time.Time
	errors, discards uint64
}

type Monitor struct {
	src      Source
	interval time.Duration
	keeper   Keeper

	mu      sync.Mutex
	state   State
	details Details
	asked   time.Time // last time the details were asked for
	changed time.Time // last time a link changed, zero when nothing is left to ask about it
	early   []time.Time
	stale   map[int]bool // ports whose link changed after the details were read
	meters  map[int]*meter.Meter
	last    Traffic // the reading before this one
	history map[int][]point
	faults  map[int][]faults
	subs    map[chan []byte]bool
}

func New(src Source, interval time.Duration, version string, demo bool) *Monitor {
	return &Monitor{
		src: src, interval: interval,
		state:   State{Version: version, Demo: demo, Interval: int(interval / time.Second), Error: "Waiting for the first reading", Ports: []PortS{}},
		meters:  map[int]*meter.Meter{},
		history: map[int][]point{},
		faults:  map[int][]faults{},
		subs:    map[chan []byte]bool{},
		stale:   map[int]bool{},
	}
}

// Keep stores every reading from now on. Call it before Run.
func (m *Monitor) Keep(k Keeper) { m.keeper = k }

// Warn shows a problem that does not stop the readings, or takes it away with "".
func (m *Monitor) Warn(message string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if message != "" && message != m.state.Warning {
		log.Print(message)
	}
	m.state.Warning = message
}

func (m *Monitor) kept(err error) {
	if err != nil {
		m.Warn("The history is not being saved: " + err.Error())
	} else {
		m.Warn("")
	}
}

// Fail leaves a fixed message instead of readings, such as a switch not configured yet.
func (m *Monitor) Fail(message string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.OK, m.state.Error = false, message
}

// Run reads until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	tick := time.NewTicker(m.interval)
	defer tick.Stop()
	for {
		m.Cycle(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Cycle does one reading and tells every open page.
func (m *Monitor) Cycle(ctx context.Context) {
	err := m.read(ctx)
	if ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		if m.state.OK || m.state.Error != err.Error() {
			log.Printf("reading failed: %v", err)
		}
		m.state.OK, m.state.Error = false, err.Error()
		m.lose(time.Now())
	} else {
		if !m.state.OK {
			log.Printf("reading %s", m.state.Device.Name)
		}
		m.state.OK, m.state.Error = true, ""
	}
	data, _ := json.Marshal(m.state)
	for ch := range m.subs {
		// A page that is behind only needs the newest picture.
		select {
		case <-ch:
		default:
		}
		ch <- data
	}
}

func (m *Monitor) read(ctx context.Context) error {
	if len(m.details.Ports) == 0 {
		if err := m.readDetails(ctx); err != nil {
			return err
		}
	}
	t, err := m.src.Traffic(ctx)
	if err != nil {
		return err
	}
	m.applyTraffic(t)
	m.store(t)
	if m.due(time.Now()) {
		// The traffic is good, so a failure here only leaves the names from before and no health.
		if err := m.readDetails(ctx); err != nil && ctx.Err() == nil {
			log.Printf("reading the details failed: %v", err)
			m.mu.Lock()
			m.details.Health = Health{}
			m.mu.Unlock()
		}
	}
	return nil
}

// due tells if it is time to read the details.
func (m *Monitor) due(now time.Time) bool {
	since := now.Sub(m.asked)
	if since >= detailsEvery {
		return true
	}
	if m.changed.IsZero() || since < detailsGap {
		return false
	}
	for len(m.early) > 0 && now.Sub(m.early[0]) > earlyWindow {
		m.early = m.early[1:]
	}
	if len(m.early) >= maxEarly || !m.asked.Before(m.changed) && now.Sub(m.changed) < settleAfter {
		return false
	}
	m.early = append(m.early, now)
	return true
}

func (m *Monitor) readDetails(ctx context.Context) error {
	m.asked = time.Now()
	if m.asked.Sub(m.changed) >= settleAfter {
		m.changed = time.Time{}
	}
	d, err := m.src.Details(ctx)
	if err != nil {
		return err
	}
	if m.keeper != nil {
		byPort := map[string][]string{}
		for _, p := range d.Ports {
			byPort[p.Name] = d.MACs[p.ID]
		}
		if err := m.keeper.See(time.Now(), byPort); err != nil {
			log.Printf("saving the devices failed: %v", err)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.details = d
	clear(m.stale)
	present := map[int]bool{}
	for _, p := range d.Ports {
		present[p.ID] = true
		list := m.faults[p.ID]
		if n := len(list); n > 0 && (p.Errors < list[n-1].errors || p.Discards < list[n-1].discards) {
			list = nil // the switch started its counters again
		}
		list = append(list, faults{now, p.Errors, p.Discards})
		for len(list) > 1 && now.Sub(list[0].at) > keep {
			list = list[1:]
		}
		m.faults[p.ID] = list
	}
	for id := range m.history {
		if !present[id] { // a group that no longer exists
			delete(m.history, id)
			delete(m.meters, id)
			delete(m.faults, id)
		}
	}
	return nil
}

func (m *Monitor) applyTraffic(t Traffic) {
	m.mu.Lock()
	defer m.mu.Unlock()
	restarted := t.Uptime < m.last.Uptime
	if restarted {
		log.Print("the switch restarted")
		m.asked = time.Time{} // names, speeds and groups may be others now
		clear(m.faults)
	}
	// After a restart or a missing reading there is no telling how many refreshes went by: start again.
	if restarted || t.At.Sub(m.last.At) > m.interval*3/2 {
		m.restart()
	}
	for id, c := range t.Ports {
		if before, found := m.last.Ports[id]; found && before.Up != c.Up {
			m.changed = time.Now()
			m.stale[id] = true
		}
	}
	m.last = t

	members := map[int][]int{}
	for _, p := range m.details.Ports {
		if p.LAG != 0 {
			members[p.LAG] = append(members[p.LAG], p.ID)
		}
	}
	ports := make([]PortS, 0, len(m.details.Ports))
	for _, p := range m.details.Ports {
		s := PortS{ID: p.ID, Name: p.Name, Alias: p.Alias, Kind: p.Kind, Number: p.Number, AdminUp: p.AdminUp,
			Errors: p.Errors, Discards: p.Discards, LAG: p.LAG, Members: members[p.ID]}
		if s.Members == nil {
			s.Members = []int{}
		}
		if f := m.faults[p.ID]; len(f) > 0 {
			s.ErrorsHour, s.DiscardsHour = p.Errors-f[0].errors, p.Discards-f[0].discards
		}
		x := m.meters[p.ID]
		if x == nil {
			x = &meter.Meter{Interval: m.interval}
			m.meters[p.ID] = x
		}
		c, found := t.Ports[p.ID]
		switch {
		case !found: // unknown, and what comes next cannot be compared with what came before
			x.Reset()
		case !c.Up: // no link, no traffic
			x.Reset()
			s.RX, s.TX = new(float64), new(float64)
		default:
			s.Up, s.AdminUp = true, true // it has link, so it is not disabled
			if !m.stale[p.ID] {
				s.Speed = p.Speed
			}
			if rx, tx, ok := x.Add(t.At, c.In, c.Out); ok {
				s.RX, s.TX = &rx, &tx
			}
		}
		m.remember(p.ID, point{t.At.Unix(), s.RX, s.TX})
		ports = append(ports, s)
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].ID < ports[j].ID })
	m.state.Ports = ports
	m.state.At = t.At.UnixMilli()
	m.state.Device = Device{m.details.Name, m.details.Model, int64(t.Uptime / time.Second), m.details.Health}
}

func (m *Monitor) store(t Traffic) {
	if m.keeper == nil {
		return
	}
	var list []store.Reading
	for _, p := range m.State().Ports {
		if c, found := t.Ports[p.ID]; found {
			list = append(list, store.Reading{Port: p.Name, In: c.In, Out: c.Out, RX: p.RX, TX: p.TX})
		}
	}
	m.kept(m.keeper.Add(t.At, t.Uptime, list))
}

func (m *Monitor) restart() {
	for _, x := range m.meters {
		x.Reset()
	}
	for i := range m.state.Ports {
		m.state.Ports[i].RX, m.state.Ports[i].TX = nil, nil
	}
}

// lose marks a moment without a reading: no speeds, and a gap in the graphs.
func (m *Monitor) lose(at time.Time) {
	ports := make([]PortS, len(m.state.Ports))
	copy(ports, m.state.Ports)
	for i := range ports {
		ports[i].RX, ports[i].TX = nil, nil
		m.remember(ports[i].ID, point{at: at.Unix()})
	}
	m.state.Ports = ports
}

func (m *Monitor) remember(id int, p point) {
	list := append(m.history[id], p)
	for len(list) > 0 && p.at-list[0].at > int64(keep/time.Second) {
		list = list[1:]
	}
	m.history[id] = list
}

func (m *Monitor) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state
	s.Ports = slices.Clone(s.Ports)
	return s
}

// History returns the last hour of a port, and false if there is no such port.
func (m *Monitor) History(id int) (History, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list, found := m.history[id]
	h := History{make([]int64, len(list)), make([]*float64, len(list)), make([]*float64, len(list))}
	for i, p := range list {
		h.T[i], h.RX[i], h.TX[i] = p.at, p.rx, p.tx
	}
	return h, found
}

// Subscribe gives a channel with every new picture, already as JSON. Call stop when the page closes.
func (m *Monitor) Subscribe() (pictures <-chan []byte, stop func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch := make(chan []byte, 1)
	data, _ := json.Marshal(m.state)
	ch <- data
	m.subs[ch] = true
	return ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.subs, ch)
	}
}

// Healthy tells if there was a good reading in the last minute.
func (m *Monitor) Healthy() bool {
	return time.Since(time.UnixMilli(m.State().At)) < time.Minute
}
