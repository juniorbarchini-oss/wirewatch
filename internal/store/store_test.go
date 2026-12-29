package store

import (
	"path/filepath"
	"testing"
	"time"
)

var zone = time.FixedZone("here", -3*3600)

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path, zone)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func reading(in uint64, bps float64) []Reading {
	return []Reading{{Port: "Gi1/0/1", In: in, Out: 2 * in, RX: &bps, TX: &bps}}
}

func TestSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	start := time.Date(2026, 3, 10, 12, 0, 0, 0, zone)
	s := open(t, path)
	for i := range 90 { // three minutes, and speeds of 10 with a peak of 100
		v := 10.0
		if i == 40 {
			v = 100
		}
		if err := s.Add(start.Add(time.Duration(i)*2*time.Second), time.Hour+time.Duration(i)*2*time.Second, reading(uint64(i)*1000, v)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Ten minutes off: the switch kept counting.
	s = open(t, path)
	defer s.Close()
	later := start.Add(13 * time.Minute)
	if err := s.Add(later, time.Hour+13*time.Minute, reading(500_000, 10)); err != nil {
		t.Fatal(err)
	}
	list, since, err := s.Usage(later)
	if err != nil || since != "2026-03-10" {
		t.Fatal(err, since)
	}
	if u := list["Gi1/0/1"]; u.Today.RX != 500_000 || u.Month.TX != 1_000_000 || u.LastMonth.RX != 0 {
		t.Fatalf("%+v", u)
	}
	h, err := s.History("Gi1/0/1", "24h", later)
	if err != nil || len(h.T) != 3 {
		t.Fatal(err, h.T)
	}
	if *h.RXMax[1] != 100 || *h.RX[1] != 13 || *h.RX[0] != 10 {
		t.Fatal(*h.RXMax[1], *h.RX[1], *h.RX[0])
	}
}

func TestSwitchRestart(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "db"))
	defer s.Close()
	at := time.Date(2026, 3, 10, 12, 0, 0, 0, zone)
	s.Add(at, 100*time.Hour, reading(9_000_000, 1))
	s.Add(at.Add(5*time.Minute), 2*time.Minute, reading(700, 1)) // counters from zero
	s.Add(at.Add(6*time.Minute), 3*time.Minute, reading(500, 1)) // back without a restart: not believed
	list, _, err := s.Usage(at.Add(6 * time.Minute))
	if err != nil || list["Gi1/0/1"].Today.RX != 700 {
		t.Fatal(err, list["Gi1/0/1"])
	}
}

// The new counters can already be over the old ones.
func TestSwitchRestartWithMoreTraffic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	at := time.Date(2026, 3, 10, 12, 0, 0, 0, zone)
	for name, reopen := range map[string]bool{"running": false, "after being off": true} {
		s := open(t, path+name)
		s.Add(at, time.Hour, reading(100, 1))
		if reopen {
			s.Close()
			s = open(t, path+name)
		}
		s.Add(at.Add(5*time.Minute), 4*time.Minute, reading(160, 1))
		if list, _, _ := s.Usage(at.Add(5 * time.Minute)); list["Gi1/0/1"].Today.RX != 160 {
			t.Error(name, list["Gi1/0/1"])
		}
		s.Close()
	}
}

func TestNotARestart(t *testing.T) {
	at := time.Date(2026, 3, 10, 12, 0, 0, 0, zone)
	const limit = (1 << 32 / 100) * time.Second
	for name, c := range map[string]struct {
		uptime, later time.Duration
		after         time.Duration
	}{
		"the clock jumped":       {time.Hour, time.Hour, time.Hour + 2*time.Second},
		"the uptime came around": {limit - time.Second, 2 * time.Second, time.Second},
	} {
		s := open(t, filepath.Join(t.TempDir(), "db"))
		s.Add(at, c.uptime, reading(1_000_000, 1))
		s.Add(at.Add(c.later), c.after, reading(1_000_100, 1))
		if list, _, _ := s.Usage(at.Add(c.later)); list["Gi1/0/1"].Today.RX != 100 {
			t.Error(name, list["Gi1/0/1"])
		}
		s.Close()
	}
}

func TestSameMinuteTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	at := time.Date(2026, 3, 10, 12, 0, 0, 0, zone)
	s := open(t, path)
	for i := range 9 {
		s.Add(at.Add(time.Duration(i)*time.Second), time.Hour, reading(0, 100))
	}
	s.Close()
	s = open(t, path)
	defer s.Close()
	s.Add(at.Add(30*time.Second), time.Hour, reading(0, 0))
	s.Add(at.Add(time.Minute), time.Hour, reading(0, 0))
	if h, err := s.History("Gi1/0/1", "1h", at.Add(time.Minute)); err != nil || *h.RX[0] != 90 {
		t.Fatal(err, *h.RX[0])
	}
}

func TestDaysAreLocal(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "db"))
	defer s.Close()
	at := time.Date(2026, 2, 28, 23, 59, 0, 0, zone) // already March in UTC
	s.Add(at, time.Hour, reading(0, 1))
	s.Add(at.Add(30*time.Second), time.Hour, reading(100, 1))
	s.Add(at.Add(90*time.Second), time.Hour, reading(150, 1))
	list, _, err := s.Usage(at.Add(2 * time.Minute))
	if u := list["Gi1/0/1"]; err != nil || u.Today.RX != 50 || u.Month.RX != 50 || u.LastMonth.RX != 100 {
		t.Fatalf("%v %+v", err, u)
	}
}

func TestHoursAndGaps(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "db"))
	defer s.Close()
	at := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	for i := range 40 * 60 {
		if i/60 == 20 { // an hour without readings
			continue
		}
		if err := s.Add(at.Add(time.Duration(i)*time.Minute), time.Hour, reading(0, float64(i/60))); err != nil {
			t.Fatal(err)
		}
	}
	h, err := s.History("Gi1/0/1", "30d", at.Add(40*time.Hour))
	if err != nil || len(h.T) != 40 || h.RX[20] != nil || *h.RX[21] != 21 {
		t.Fatal(err, len(h.T))
	}
	y, err := s.History("Gi1/0/1", "1y", at.Add(40*time.Hour))
	if err != nil || len(y.T) != 2 || *y.RXMax[0] != 23 {
		t.Fatal(err, y.T)
	}
	if _, err := s.History("Gi1/0/1", "bad", at); err == nil {
		t.Fatal("took a range that does not exist")
	}
}

func TestDevices(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "db"))
	defer s.Close()
	at := time.Unix(1_800_000_000, 0)
	s.See(at, map[string][]string{"Gi1/0/1": {"02:00:00:00:00:01"}})
	if found, err := s.Name("02:00:00:00:00:01", "Desk"); !found || err != nil {
		t.Fatal(found, err)
	}
	if found, _ := s.Name("02:00:00:00:00:99", "Ghost"); found {
		t.Fatal("named a device nobody saw")
	}
	s.See(at.Add(time.Hour), map[string][]string{"Gi1/0/2": {"02:00:00:00:00:01"}})
	list, err := s.Devices()
	if err != nil || len(list) != 1 {
		t.Fatal(err, list)
	}
	if d := list[0]; d.Name != "Desk" || d.Port != "Gi1/0/2" || d.LastSeen-d.FirstSeen != 3600 {
		t.Fatalf("%+v", d)
	}
}

func TestAFailureIsRemembered(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "db"))
	defer s.Close()
	at := time.Date(2026, 3, 10, 12, 0, 0, 0, zone)
	s.Add(at, time.Hour, reading(0, 1))
	s.db.Exec(`ALTER TABLE minutes RENAME TO away`)
	for i := range 3 { // not only in the reading that tried to write
		if err := s.Add(at.Add(time.Minute+time.Duration(i)*2*time.Second), time.Hour, reading(10, 5)); err == nil {
			t.Fatal("the failure was forgotten at reading", i)
		}
	}
	s.db.Exec(`ALTER TABLE away RENAME TO minutes`)
	if err := s.Add(at.Add(2*time.Minute), time.Hour, reading(20, 1)); err != nil {
		t.Fatal(err)
	}
	h, err := s.History("Gi1/0/1", "1h", at.Add(2*time.Minute))
	if err != nil || len(h.T) != 2 || *h.RX[0] != 1 || *h.RX[1] != 5 { // each minute keeps its own
		t.Fatal(err, h.T)
	}
	if list, _, _ := s.Usage(at.Add(2 * time.Minute)); list["Gi1/0/1"].Today.RX != 20 {
		t.Fatal("lost what moved while it could not write", list["Gi1/0/1"])
	}
}
