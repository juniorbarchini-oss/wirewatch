// Package demo is a switch that does not exist, to try the program and to take screenshots.
package demo

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
	"github.com/juniorbarchini-oss/wirewatch/internal/router"
	"github.com/juniorbarchini-oss/wirewatch/internal/store"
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
		p := monitor.Port{ID: id, Name: portName(id), Kind: "rj45", Number: id, AdminUp: id != 22}
		if id > 24 {
			p.Kind, p.Number = "sfp", id-24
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
		d.Ports = append(d.Ports, monitor.Port{ID: 426 + i, Name: portName(426 + i), Alias: alias, Kind: "lag", Number: i + 1, AdminUp: true, Speed: 2000})
	}
	d.MACs = map[int][]string{}
	for i, h := range devices {
		d.MACs[h.port] = append(d.MACs[h.port], mac(i))
	}
	return d, nil
}

var devices = []struct {
	port           int
	name, ip, mine string
}{
	{1, "desktop", "192.0.2.21", "Desktop"}, {2, "printer", "192.0.2.22", ""}, {4, "tv-living", "192.0.2.23", "TV"},
	{5, "", "192.0.2.24", "Camera"}, {426, "", "", "Server A"}, {426, "", "", "Files VM"}, {426, "", "", "Media VM"},
	{426, "", "", "DNS"}, {426, "", "", ""}, {427, "", "", "Storage"}, {18, "laptop", "192.0.2.31", ""},
	{24, "", "192.0.2.1", "Router"}, {24, "phone-1", "192.0.2.41", ""}, {24, "phone-2", "192.0.2.42", ""},
	{24, "tablet", "192.0.2.43", ""}, {24, "", "192.0.2.44", ""}, {25, "", "", "Server B"},
}

func mac(i int) string { return fmt.Sprintf("02:00:00:00:00:%02X", i+1) }

// Hosts is what the router of the simulated home would say.
func Hosts() map[string]router.Host {
	hosts := map[string]router.Host{}
	for i, d := range devices {
		if d.ip != "" {
			hosts[mac(i)] = router.Host{Name: d.name, IP: d.ip}
		}
	}
	return hosts
}

// Fill makes up a past for the simulated switch, and gives names to some devices.
func Fill(db *store.Store) error {
	s := New()
	now := time.Now()
	var names []string
	load := map[string][2]float64{}
	for id, l := range s.links {
		name := portName(id)
		names = append(names, name)
		load[name] = [2]float64{l.rx, l.tx}
		if l.lag != 0 {
			group := portName(l.lag)
			if _, found := load[group]; !found {
				names = append(names, group)
			}
			load[group] = [2]float64{load[group][0] + l.rx, load[group][1] + l.tx}
		}
	}
	err := db.Fill(now, names, func(port string, t int64) (rx, tx float64) {
		at := time.Unix(t, 0)
		day := 0.55 + 0.45*math.Sin(float64(at.Hour()-9)/24*2*math.Pi)
		if at.Weekday() == time.Sunday {
			day *= 0.5
		}
		noise := 0.6 + 0.8*rand.Float64()
		return load[port][0] * 1e6 * day * noise, load[port][1] * 1e6 * day * noise
	})
	if err != nil {
		return err
	}
	d, _ := s.Details(context.Background())
	byPort := map[string][]string{}
	for id, macs := range d.MACs {
		byPort[portName(id)] = macs
	}
	if err := db.See(now, byPort); err != nil {
		return err
	}
	if err := db.AddLogs(now, lines(now), 1843); err != nil {
		return err
	}
	for i, h := range devices {
		if _, err := db.Name(mac(i), h.mine); err != nil {
			return err
		}
	}
	return nil
}

// lines is what the simulated switch wrote in the last two days.
func lines(now time.Time) []store.Log {
	var list []store.Log
	add := func(ago time.Duration, severity, count int, source, text string) {
		t := now.Add(-ago).Unix()
		list = append(list, store.Log{First: t, Last: t + int64(count-1)*20, Count: count, Severity: severity, Source: source, Text: text})
	}
	for h := 48; h > 0; h-- {
		ago := time.Duration(h) * time.Hour
		add(ago, 6, 1, "CLI_WEB", "[CLI:backup:192.0.2.21] User has successfully logged in")
		switch h % 12 {
		case 3:
			add(ago-10*time.Minute, 5, 1, "TRAPMGR", "Link Down: Gi1/0/18")
			add(ago-11*time.Minute, 5, 1, "TRAPMGR", "Link Up: Gi1/0/18")
		case 7:
			add(ago-20*time.Minute, 4, 9, "DRIVER", "Gi1/0/5: frames with errors")
		case 9:
			add(ago-30*time.Minute, 3, 1, "ENVMON", "Fan 1 is slower than it should")
		}
	}
	return list
}

func portName(id int) string {
	switch {
	case id > 400:
		return fmt.Sprintf("Po%d", id-425)
	case id > 24:
		return fmt.Sprintf("Te1/0/%d", id-24)
	}
	return fmt.Sprintf("Gi1/0/%d", id)
}
