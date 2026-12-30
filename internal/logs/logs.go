// Package logs receives what the switch sends to its syslog server, and keeps what is worth reading.
package logs

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/juniorbarchini-oss/wirewatch/internal/store"
)

type Config struct {
	Listen string   `json:"listen"` // UDP address, such as :514. Empty: no logs
	Ignore []string `json:"ignore"` // lines with any of these texts are counted, not kept
}

const (
	maxText    = 500
	maxPending = 2000 // lines that wait in memory for the disk
	writeEvery = 2 * time.Second
	countEvery = time.Minute // the ignored ones alone are not worth touching the disk more often
	trimEvery  = time.Hour
	trimAfter  = 5000 // or after this many lines, if they come in a flood
	retryEvery = 30 * time.Second
)

// Keeper is where the lines end up.
type Keeper interface {
	AddLogs(at time.Time, list []store.Log, ignored int) error
	TrimLogs(at time.Time) error
}

type Receiver struct {
	c      Config
	sender string // only what comes from the switch is accepted
	keeper Keeper

	mu                 sync.Mutex
	pending            []store.Log
	ignored            int
	lost               int
	listening, writing string // what is wrong, or ""
}

func New(c Config, sender string, keeper Keeper) *Receiver {
	return &Receiver{c: c, sender: sender, keeper: keeper}
}

// Problem says why no lines are arriving or being kept, or "".
func (r *Receiver) Problem() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cmp.Or(r.listening, r.writing)
}

// Waiting is how many ignored lines are not on disk yet.
func (r *Receiver) Waiting() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ignored
}

func (r *Receiver) fail(what *string, err error) {
	text := ""
	if err != nil {
		text = err.Error()
	}
	r.mu.Lock()
	changed := text != *what
	*what = text
	r.mu.Unlock()
	if changed && err != nil {
		log.Printf("logs: %v", err)
	}
}

// Run listens until the context ends, and writes what is left before returning.
func (r *Receiver) Run(ctx context.Context) {
	heard, written := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(written)
		r.write(heard)
	}()
	for ctx.Err() == nil {
		if err := r.listen(ctx); err != nil && ctx.Err() == nil {
			r.fail(&r.listening, err)
			select {
			case <-ctx.Done():
			case <-time.After(retryEvery):
			}
		}
	}
	close(heard) // only now is there nothing left to take
	<-written
}

func (r *Receiver) listen(ctx context.Context) error {
	from, err := net.DefaultResolver.LookupNetIP(ctx, "ip", r.sender)
	if err != nil {
		return fmt.Errorf("the address of the switch: %w", err)
	}
	allowed := map[netip.Addr]bool{}
	for _, a := range from {
		allowed[a.Unmap()] = true
	}
	p, err := net.ListenPacket("udp", r.c.Listen)
	if err != nil {
		return err
	}
	defer p.Close()
	defer context.AfterFunc(ctx, func() { p.Close() })()
	r.fail(&r.listening, nil)
	buffer := make([]byte, 8192)
	for {
		n, sender, err := p.ReadFrom(buffer)
		if err != nil {
			return err
		}
		if u, ok := sender.(*net.UDPAddr); ok && allowed[u.AddrPort().Addr().Unmap()] {
			r.take(string(buffer[:n]), time.Now())
		}
	}
}

func (r *Receiver) take(line string, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, text := range r.c.Ignore {
		if text != "" && strings.Contains(line, text) {
			r.ignored++
			return
		}
	}
	l := parse(line)
	if l.Text == "" {
		return
	}
	// The hour is that of arrival: the clock of a switch is often wrong.
	l.First, l.Last, l.Count = at.Unix(), at.Unix(), 1
	if n := len(r.pending); n > 0 && l.Repeats(r.pending[n-1]) {
		r.pending[n-1].Last = l.Last
		r.pending[n-1].Count++
		return
	}
	if len(r.pending) >= maxPending {
		r.lost++
		return
	}
	r.pending = append(r.pending, l)
}

func (r *Receiver) write(heard <-chan struct{}) {
	tick := time.NewTicker(writeEvery)
	defer tick.Stop()
	var counted, trimmed time.Time
	added := 0
	for {
		ending := false
		select {
		case <-heard:
			ending = true
		case <-tick.C:
		}
		now := time.Now()
		added += r.flush(now, ending || now.Sub(counted) >= countEvery, &counted)
		if ending {
			r.mu.Lock()
			if n := len(r.pending); n > 0 {
				log.Printf("logs: %d lines lost, they could not be written before stopping", n)
			}
			r.mu.Unlock()
			return
		}
		if now.Sub(trimmed) >= trimEvery || added >= trimAfter {
			trimmed, added = now, 0
			if err := r.keeper.TrimLogs(now); err != nil {
				log.Printf("logs: forgetting the old ones failed: %v", err)
			}
		}
	}
}

// flush writes what is waiting and returns how many lines it wrote.
func (r *Receiver) flush(now time.Time, count bool, counted *time.Time) int {
	r.mu.Lock()
	list, ignored, lost := r.pending, r.ignored, r.lost
	if len(list) == 0 && (!count || ignored == 0) {
		r.mu.Unlock()
		return 0
	}
	r.pending, r.ignored, r.lost = nil, 0, 0
	r.mu.Unlock()
	if lost > 0 {
		log.Printf("logs: %d lines lost, they came faster than they can be written", lost)
	}
	if err := r.keeper.AddLogs(now, list, ignored); err != nil {
		r.mu.Lock()
		r.pending = append(list, r.pending...)
		if len(r.pending) > maxPending {
			r.lost += len(r.pending) - maxPending
			r.pending = r.pending[:maxPending]
		}
		r.ignored += ignored
		r.mu.Unlock()
		r.fail(&r.writing, fmt.Errorf("writing the logs failed: %w", err))
		return 0
	}
	*counted = now
	r.fail(&r.writing, nil)
	return len(list)
}

var (
	priority = regexp.MustCompile(`^<(\d{1,3})>\s*`)
	header   = regexp.MustCompile(`^[A-Z][a-z]{2} [ \d]?\d \d\d:\d\d:\d\d(\.\d+)? \S+ `)
	program  = regexp.MustCompile(`^([\w./-]+)(\[[^\]]*\])?: `)
	place    = regexp.MustCompile(`^\S+\(\d+\) \d+ %% ((NOTE|INFO|WARN|ERR|ERRR|CRIT|ALRT|EMER|DBG) )?`) // file, line and number that a Dell puts before the text
)

// parse takes a line apart: "<189>Dec 29 23:30:56 name TRAPMGR[task]: traputil.c(753) 319343 %% NOTE Link Up: Gi1/0/19".
func parse(line string) store.Log {
	l := store.Log{Severity: 5}
	line = strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, strings.ToValidUTF8(line, "?")))
	if m := priority.FindStringSubmatch(line); m != nil {
		n, _ := strconv.Atoi(m[1])
		l.Severity = n % 8
		line = line[len(m[0]):]
	}
	line = line[len(header.FindString(line)):]
	if m := program.FindStringSubmatch(line); m != nil {
		l.Source = strings.Clone(m[1])
		line = line[len(m[0]):]
	}
	line = strings.TrimSpace(line[len(place.FindString(line)):])
	if r := []rune(line); len(r) > maxText {
		line = string(r[:maxText]) + "…"
	}
	l.Text = strings.Clone(line) // or the whole packet would stay in memory
	return l
}
