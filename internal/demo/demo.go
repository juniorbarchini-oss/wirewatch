// Package demo is a switch that does not exist, to try the program and to take screenshots.
package demo

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
)

type link struct {
	alias   string
	speed   int
	rx, tx  float64 // typical load, Mbit/s
	lag     int
	errors  uint64
	in, out uint64
}

type Switch struct {
	start, last time.Time
	links       map[int]*link
}

func New() *Switch {
	return &Switch{start: time.Now().Add(-53 * time.Hour), last: time.Now(), links: map[int]*link{
		1:  {alias: "Desktop", speed: 1000, rx: 4, tx: 45},
		2:  {alias: "Printer", speed: 100, rx: 0.01, tx: 0.02},
		4:  {alias: "TV", speed: 1000, rx: 0.3, tx: 24},
		5:  {alias: "Camera", speed: 100, rx: 6, tx: 0.1, errors: 14},
		9:  {alias: "Server A 1", speed: 1000, rx: 210, tx: 90, lag: 426},
		11: {alias: "Server A 2", speed: 1000, rx: 160, tx: 75, lag: 426},
		13: {alias: "Storage 1", speed: 1000, rx: 80, tx: 240, lag: 427},
		15: {alias: "Storage 2", speed: 1000, rx: 60, tx: 190, lag: 427},
		18: {alias: "Laptop", speed: 1000, rx: 1, tx: 3},
		24: {alias: "Router", speed: 1000, rx: 70, tx: 9},
		25: {alias: "Server B", speed: 10000, rx: 900, tx: 1400},
	}}
}

func (s *Switch) Traffic(context.Context) (monitor.Traffic, error) {
	now := time.Now()
	secs := now.Sub(s.last).Seconds()
	s.last = now
	t := monitor.Traffic{At: now, Uptime: now.Sub(s.start), Ports: map[int]monitor.Counters{}}
	for id := 1; id <= 26; id++ {
		l := s.links[id]
		if l == nil {
			t.Ports[id] = monitor.Counters{}
			continue
		}
		wave := 1 + 0.6*math.Sin(float64(now.Unix())/40+float64(id))
		limit := float64(l.speed) * 0.97
		l.in += uint64(min(l.rx*wave*(0.7+0.6*rand.Float64()), limit) * 125_000 * secs)
		l.out += uint64(min(l.tx*wave*(0.7+0.6*rand.Float64()), limit) * 125_000 * secs)
		t.Ports[id] = monitor.Counters{In: l.in, Out: l.out, Up: true}
		if l.lag != 0 {
			g := t.Ports[l.lag]
			t.Ports[l.lag] = monitor.Counters{In: g.In + l.in, Out: g.Out + l.out, Up: true}
		}
	}
	return t, nil
}

func (s *Switch) Details(context.Context) (monitor.Details, error) {
	cpu, mem, temp, fan := 7+3*rand.Float64(), 81.0, 42.0, 5000
	d := monitor.Details{Name: "demo-switch", Model: "Simulated switch", Health: monitor.Health{CPU: &cpu, Memory: &mem, Temp: &temp, Fan: &fan}}
	for id := 1; id <= 26; id++ {
		p := monitor.Port{ID: id, Name: fmt.Sprintf("Gi1/0/%d", id), Kind: "rj45", Number: id, AdminUp: id != 22}
		if id > 24 {
			p.Name, p.Kind, p.Number = fmt.Sprintf("Te1/0/%d", id-24), "sfp", id-24
		}
		if l := s.links[id]; l != nil {
			if l.errors > 0 && rand.IntN(3) == 0 {
				l.errors++
			}
			p.Alias, p.Speed, p.LAG, p.Errors = l.alias, l.speed, l.lag, l.errors
		}
		d.Ports = append(d.Ports, p)
	}
	for i, alias := range []string{"Server A", "Storage"} {
		d.Ports = append(d.Ports, monitor.Port{ID: 426 + i, Name: fmt.Sprintf("Po%d", i+1), Alias: alias, Kind: "lag", Number: i + 1, AdminUp: true, Speed: 2000})
	}
	return d, nil
}
