// Package store keeps on disk what must survive a restart: the history, how much each port moved, and the devices.
package store

import (
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	keepMinutes = 30 * 24 * time.Hour
	keepHours   = 366 * 24 * time.Hour
	keepPending = 60 * 60             // seconds of history that wait in memory if the disk fails
	keepUnnamed = 30 * 24 * time.Hour // devices without a name that are gone, such as phones that change address
)

const schema = `
CREATE TABLE IF NOT EXISTS ports (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE IF NOT EXISTS minutes (port INTEGER, t INTEGER, rx REAL, tx REAL, rx_max REAL, tx_max REAL, n INTEGER NOT NULL DEFAULT 1, PRIMARY KEY (port, t)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS hours   (port INTEGER, t INTEGER, rx REAL, tx REAL, rx_max REAL, tx_max REAL, PRIMARY KEY (port, t)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS usage (day TEXT, port INTEGER, rx INTEGER, tx INTEGER, PRIMARY KEY (day, port)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS counters (port INTEGER PRIMARY KEY, rx TEXT, tx TEXT, boot INTEGER);
CREATE TABLE IF NOT EXISTS devices (mac TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', port TEXT NOT NULL DEFAULT '', first_seen INTEGER, last_seen INTEGER) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS logs (id INTEGER PRIMARY KEY AUTOINCREMENT, first INTEGER, last INTEGER, n INTEGER, severity INTEGER, source TEXT, text TEXT);
CREATE TABLE IF NOT EXISTS logs_ignored (day TEXT PRIMARY KEY, n INTEGER) WITHOUT ROWID;
PRAGMA user_version = 1;
`

// Reading is one port in one cycle. RX and TX are nil when there is no speed yet.
type Reading struct {
	Port    string
	In, Out uint64
	RX, TX  *float64
}

type sum struct {
	rx, tx, rxMax, txMax float64
	n                    int
}

type counter struct {
	in, out uint64
	boot    int64
	uptime  time.Duration // 0 if it comes from the disk
}

type sumKey struct {
	minute, port int64
}

type usageKey struct {
	day  string
	port int64
}

type Store struct {
	db   *sql.DB
	zone *time.Location

	mu       sync.Mutex
	ports    map[string]int64
	minute   int64 // the one being added up, Unix seconds
	sums     map[sumKey]*sum
	counters map[int64]counter
	moved    map[usageKey][2]uint64
	failed   error // of the last time it wrote, until one goes well
}

// Open opens or creates the database. The zone says when a day starts.
func Open(path string, zone *time.Location) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=cache_size(-2000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, zone: zone, ports: map[string]int64{}, sums: map[sumKey]*sum{}, counters: map[int64]counter{}, moved: map[usageKey][2]uint64{}}
	if err := s.load(); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func (s *Store) load() error {
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	rows, err := s.db.Query(`SELECT p.id, p.name, c.rx, c.tx, c.boot FROM ports p LEFT JOIN counters c ON c.port = p.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		var rx, tx sql.NullString
		var boot sql.NullInt64
		if err := rows.Scan(&id, &name, &rx, &tx, &boot); err != nil {
			return err
		}
		s.ports[name] = id
		if rx.Valid {
			c := counter{boot: boot.Int64}
			fmt.Sscan(rx.String, &c.in)
			fmt.Sscan(tx.String, &c.out)
			s.counters[id] = c
		}
	}
	return rows.Err()
}

// Close writes what is pending.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.flush()
	if e := s.db.Close(); err == nil {
		err = e
	}
	return err
}

func (s *Store) port(name string) (int64, error) {
	if id, found := s.ports[name]; found {
		return id, nil
	}
	r, err := s.db.Exec(`INSERT INTO ports (name) VALUES (?)`, name)
	if err != nil {
		return 0, err
	}
	id, err := r.LastInsertId()
	if err == nil {
		s.ports[name] = id
	}
	return id, err
}

// Add takes a reading of all the ports. The disk is touched once a minute. The error stays until a write goes well.
func (s *Store) Add(at time.Time, uptime time.Duration, list []Reading) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if minute := at.Unix() / 60 * 60; minute != s.minute {
		if s.minute != 0 {
			s.failed = s.flush()
		}
		s.minute = minute
	}
	boot, day := at.Add(-uptime).Unix(), at.In(s.zone).Format(time.DateOnly)
	for _, r := range list {
		id, err := s.port(r.Port)
		if err != nil {
			return err
		}
		now := counter{r.In, r.Out, boot, uptime}
		if before, found := s.counters[id]; found {
			again := restarted(before, now, at)
			in, out := moved(before.in, r.In, again), moved(before.out, r.Out, again)
			if in > 0 || out > 0 {
				k := usageKey{day, id}
				s.moved[k] = [2]uint64{s.moved[k][0] + in, s.moved[k][1] + out}
			}
		}
		s.counters[id] = now
		if r.RX == nil || r.TX == nil {
			continue
		}
		k := sumKey{s.minute, id}
		a := s.sums[k]
		if a == nil {
			a = &sum{}
			s.sums[k] = a
		}
		a.rx, a.tx, a.n = a.rx+*r.RX, a.tx+*r.TX, a.n+1
		a.rxMax, a.txMax = max(a.rxMax, *r.RX), max(a.txMax, *r.TX)
	}
	return s.failed
}

// restarted tells if the switch started again between two readings, which puts its counters at zero.
func restarted(before, now counter, at time.Time) bool {
	const wrap = 1 << 32 / 100 // seconds: after 497 days the uptime goes back to zero by itself
	if at.Unix()-before.boot >= wrap {
		return false
	}
	if before.uptime > 0 { // both seen by this process: the clock of the computer does not matter
		return now.uptime < before.uptime
	}
	return now.boot > before.boot+60
}

// moved is how many bytes went by between two readings, also if the program was off in between.
func moved(before, now uint64, restarted bool) uint64 {
	switch {
	case restarted: // everything it has now is from after the restart
		return now
	case now >= before:
		return now - before
	}
	return 0
}

func (s *Store) flush() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, a := range s.sums {
		if k.minute < s.minute-keepPending {
			delete(s.sums, k)
			continue
		}
		n := float64(a.n)
		// The same minute can come twice when the program restarts.
		if _, err := tx.Exec(`INSERT INTO minutes VALUES (?,?,?,?,?,?,?) ON CONFLICT DO UPDATE SET
			rx=(rx*n+excluded.rx*excluded.n)/(n+excluded.n), tx=(tx*n+excluded.tx*excluded.n)/(n+excluded.n), n=n+excluded.n,
			rx_max=max(rx_max,excluded.rx_max), tx_max=max(tx_max,excluded.tx_max)`, k.port, k.minute, a.rx/n, a.tx/n, a.rxMax, a.txMax, a.n); err != nil {
			return err
		}
	}
	for k, v := range s.moved {
		if _, err := tx.Exec(`INSERT INTO usage VALUES (?,?,?,?) ON CONFLICT DO UPDATE SET rx=rx+excluded.rx, tx=tx+excluded.tx`, k.day, k.port, int64(v[0]), int64(v[1])); err != nil {
			return err
		}
	}
	for id, c := range s.counters {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO counters VALUES (?,?,?,?)`, id, fmt.Sprint(c.in), fmt.Sprint(c.out), c.boot); err != nil {
			return err
		}
	}
	hour := s.minute / 3600 * 3600
	var done sql.NullInt64
	if err := tx.QueryRow(`SELECT max(t) FROM hours`).Scan(&done); err != nil {
		return err
	}
	if !done.Valid || done.Int64 < hour-3600 {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO hours SELECT port, t/3600*3600, avg(rx), avg(tx), max(rx_max), max(tx_max)
			FROM minutes WHERE t >= ? AND t < ? GROUP BY port, t/3600`, done.Int64, hour); err != nil {
			return err
		}
		for _, old := range []struct {
			query string
			keep  time.Duration
		}{
			{`DELETE FROM minutes WHERE t < ?`, keepMinutes},
			{`DELETE FROM hours WHERE t < ?`, keepHours},
			{`DELETE FROM devices WHERE name = '' AND last_seen < ?`, keepUnnamed},
		} {
			if _, err := tx.Exec(old.query, s.minute-int64(old.keep/time.Second)); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	clear(s.sums)
	clear(s.moved)
	return nil
}

// History is one port in columns, evenly spaced. A null is a moment without data.
type History struct {
	T     []int64    `json:"t"`
	RX    []*float64 `json:"rx"`
	TX    []*float64 `json:"tx"`
	RXMax []*float64 `json:"rx_max"`
	TXMax []*float64 `json:"tx_max"`
}

// Ranges are the spans that can be asked for, and how much time each point covers.
var Ranges = map[string]struct {
	table      string
	span, step int64
}{
	"1h":  {"minutes", 3600, 60},
	"24h": {"minutes", 86400, 60},
	"7d":  {"minutes", 7 * 86400, 600},
	"30d": {"minutes", 30 * 86400, 3600},
	"1y":  {"hours", 365 * 86400, 24 * 3600},
}

// History returns the past of a port until a moment. It starts at the first data there is.
func (s *Store) History(port, span string, until time.Time) (History, error) {
	r, found := Ranges[span]
	h := History{T: []int64{}, RX: []*float64{}, TX: []*float64{}, RXMax: []*float64{}, TXMax: []*float64{}}
	if !found {
		return h, fmt.Errorf("no such range: %s", span)
	}
	s.mu.Lock()
	id, known := s.ports[port]
	s.mu.Unlock()
	if !known {
		return h, nil
	}
	rows, err := s.db.Query(`SELECT t/?1*?1 AS b, avg(rx), avg(tx), max(rx_max), max(tx_max) FROM `+r.table+` WHERE port = ?2 AND t >= ?3 AND t <= ?4 GROUP BY b ORDER BY b`,
		r.step, id, until.Unix()-r.span, until.Unix())
	if err != nil {
		return h, err
	}
	defer rows.Close()
	add := func(t int64, v [4]*float64) {
		h.T, h.RX, h.TX, h.RXMax, h.TXMax = append(h.T, t), append(h.RX, v[0]), append(h.TX, v[1]), append(h.RXMax, v[2]), append(h.TXMax, v[3])
	}
	for rows.Next() {
		var t int64
		var v [4]float64
		if err := rows.Scan(&t, &v[0], &v[1], &v[2], &v[3]); err != nil {
			return h, err
		}
		if n := len(h.T); n > 0 && t > h.T[n-1]+r.step {
			add(h.T[n-1]+r.step, [4]*float64{}) // one null is enough to cut the line
		}
		add(t, [4]*float64{&v[0], &v[1], &v[2], &v[3]})
	}
	return h, rows.Err()
}

type Moved struct {
	RX int64 `json:"rx"`
	TX int64 `json:"tx"`
}

type Usage struct {
	Today     Moved `json:"today"`
	Month     Moved `json:"month"`
	LastMonth Moved `json:"last_month"`
}

// Usage returns the bytes of each port by name, and the first day counted ("" if none).
func (s *Store) Usage(now time.Time) (list map[string]*Usage, since string, err error) {
	now = now.In(s.zone)
	today, month := now.Format(time.DateOnly), now.Format("2006-01")
	last := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, s.zone).Format("2006-01")
	list = map[string]*Usage{}
	add := func(port, day string, rx, tx int64) {
		u := list[port]
		if u == nil {
			u = &Usage{}
			list[port] = u
		}
		plus := func(m *Moved) { m.RX, m.TX = m.RX+rx, m.TX+tx }
		if day == today {
			plus(&u.Today)
		}
		switch day[:7] {
		case month:
			plus(&u.Month)
		case last:
			plus(&u.LastMonth)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.QueryRow(`SELECT coalesce(min(day), '') FROM usage`).Scan(&since); err != nil {
		return nil, "", err
	}
	rows, err := s.db.Query(`SELECT p.name, u.day, u.rx, u.tx FROM usage u JOIN ports p ON p.id = u.port WHERE u.day >= ?`, last+"-01")
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var port, day string
		var rx, tx int64
		if err := rows.Scan(&port, &day, &rx, &tx); err != nil {
			return nil, "", err
		}
		add(port, day, rx, tx)
	}
	names := map[int64]string{}
	for name, id := range s.ports {
		names[id] = name
	}
	for k, v := range s.moved { // the minute not written yet
		add(names[k.port], k.day, int64(v[0]), int64(v[1]))
		if since == "" || k.day < since {
			since = k.day
		}
	}
	return list, since, rows.Err()
}

type Device struct {
	MAC       string `json:"mac"`
	Name      string `json:"name"` // given by a person
	Port      string `json:"port"`
	FirstSeen int64  `json:"first_seen"`
	LastSeen  int64  `json:"last_seen"`
}

// See notes which addresses the switch has on each port now.
func (s *Store) See(at time.Time, byPort map[string][]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for port, macs := range byPort {
		for _, mac := range macs {
			if _, err := tx.Exec(`INSERT INTO devices (mac, port, first_seen, last_seen) VALUES (?1,?2,?3,?3)
				ON CONFLICT DO UPDATE SET port=excluded.port, last_seen=excluded.last_seen, first_seen=coalesce(first_seen,excluded.first_seen)`, mac, port, at.Unix()); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Name gives a device a name, or takes it away with "". It returns false if the switch never saw that address.
func (s *Store) Name(mac, name string) (bool, error) {
	r, err := s.db.Exec(`UPDATE devices SET name = ? WHERE mac = ?`, name, mac)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

func (s *Store) Devices() ([]Device, error) {
	rows, err := s.db.Query(`SELECT mac, name, port, first_seen, last_seen FROM devices ORDER BY mac`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Device{}
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.MAC, &d.Name, &d.Port, &d.FirstSeen, &d.LastSeen); err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// Fill writes a made-up past, for the simulated switch.
func (s *Store) Fill(now time.Time, ports []string, speed func(port string, t int64) (rx, tx float64)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range ports {
		if _, err := s.port(name); err != nil {
			return err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	end := now.Unix() / 60 * 60
	for _, name := range ports {
		id := s.ports[name]
		days := map[string][2]float64{}
		for t := (end - 365*86400) / 3600 * 3600; t < end; {
			table, step := "hours", int64(3600)
			if t >= end-86400 {
				table, step = "minutes", 60
			} else if t >= end-30*86400 {
				table, step = "minutes", 600
			}
			rx, out := speed(name, t)
			if _, err := tx.Exec(`INSERT OR REPLACE INTO `+table+` (port, t, rx, tx, rx_max, tx_max) VALUES (?,?,?,?,?,?)`, id, t, rx, out, rx*1.4, out*1.4); err != nil {
				return err
			}
			day := time.Unix(t, 0).In(s.zone).Format(time.DateOnly)
			days[day] = [2]float64{days[day][0] + rx*float64(step)/8, days[day][1] + out*float64(step)/8}
			t += step
		}
		for day, v := range days {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO usage VALUES (?,?,?,?)`, day, id, int64(v[0]), int64(v[1])); err != nil {
				return err
			}
		}
	}
	log.Print("made up a year of history")
	return tx.Commit()
}
