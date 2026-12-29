package monitor

import (
	"context"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/store"
)

// Counters is what is read of every port in each cycle.
type Counters struct {
	In, Out uint64
	Up      bool
}

// Traffic is one quick reading of all the ports, by port id.
type Traffic struct {
	At     time.Time
	Uptime time.Duration
	Ports  map[int]Counters
}

// Port is what changes little: read every Details cycle.
type Port struct {
	ID       int
	Name     string // as the switch calls it, such as Gi1/0/1
	Alias    string // the description written by its owner
	Kind     string // rj45, sfp or lag
	Number   int    // position in its kind, from 1
	AdminUp  bool
	Speed    int // Mbit/s, 0 without link
	LAG      int // id of the group it belongs to, 0 if none
	Errors   uint64
	Discards uint64
}

// Health is empty (nil) for whatever the switch does not tell.
type Health struct {
	CPU    *float64 `json:"cpu_pct"`
	Memory *float64 `json:"memory_pct"`
	Temp   *float64 `json:"temp_c"`
	Fan    *int     `json:"fan_rpm"`
}

type Details struct {
	Name   string
	Model  string
	Ports  []Port
	Health Health
	MACs   map[int][]string // addresses seen on each port, by port id
}

// Keeper stores what must survive a restart.
type Keeper interface {
	Add(at time.Time, uptime time.Duration, list []store.Reading) error
	See(at time.Time, byPort map[string][]string) error
}

// Source is a switch, real or simulated.
type Source interface {
	Traffic(ctx context.Context) (Traffic, error)
	Details(ctx context.Context) (Details, error)
}
