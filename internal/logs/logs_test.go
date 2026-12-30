package logs

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/store"
)

func TestParse(t *testing.T) {
	for line, want := range map[string]store.Log{
		"<189>Dec 29 23:30:56 n2024-1 TRAPMGR[trapTask]: traputil.c(753) 319343 %% NOTE Link Up: Gi1/0/19\n": {Severity: 5, Source: "TRAPMGR", Text: "Link Up: Gi1/0/19"},
		"<190>Dec  9 03:30:56 n2024-1 CLI_WEB[emWeb]: cmd_logger_api.c(260) 1 %% INFO [CLI:me:192.0.2.1] in": {Severity: 6, Source: "CLI_WEB", Text: "[CLI:me:192.0.2.1] in"},
		"<187>Dec 29 23:30:56 other kernel: something: else":                                                 {Severity: 3, Source: "kernel", Text: "something: else"},
		"no format at all": {Severity: 5, Text: "no format at all"},
		"<13>a\x00b\xff":   {Severity: 5, Text: "a b?"},
		"":                 {Severity: 5},
	} {
		if got := parse(line); got != want {
			t.Errorf("%q: %+v", line, got)
		}
	}
	if got := parse(strings.Repeat("ñ", 5000)); len([]rune(got.Text)) != maxText+1 {
		t.Errorf("a long line keeps %d characters", len([]rune(got.Text)))
	}
}

type disk struct {
	err     error
	list    []store.Log
	ignored int
}

func (d *disk) AddLogs(_ time.Time, list []store.Log, ignored int) error {
	if d.err != nil {
		return d.err
	}
	d.list, d.ignored = append(d.list, list...), d.ignored+ignored
	return nil
}
func (d *disk) TrimLogs(time.Time) error { return nil }

func TestTake(t *testing.T) {
	d := &disk{err: errors.New("full")}
	r := New(Config{Ignore: []string{"", "Invalid Forward Delay"}}, "", d)
	now := time.Now()
	r.take("<189>x: Invalid Forward Delay", now)
	r.take("<189>x: one", now)
	r.take("<189>x: one", now.Add(time.Second))
	r.take("<189>x: two", now)
	var counted time.Time
	r.flush(now, true, &counted)
	if r.Problem() == "" || r.Waiting() != 1 {
		t.Errorf("with the disk full: %q, %d waiting", r.Problem(), r.Waiting())
	}
	d.err = nil
	r.flush(now, true, &counted)
	if r.Problem() != "" || d.ignored != 1 || len(d.list) != 2 || d.list[0].Count != 2 || d.list[1].Text != "two" {
		t.Errorf("%q %+v", r.Problem(), d)
	}
	r.take("<189>Invalid Forward Delay", now)
	r.flush(now, false, &counted)
	if d.ignored != 1 || r.Waiting() != 1 {
		t.Error("an ignored line alone touched the disk")
	}
	for i := range maxPending + 10 {
		r.take(fmt.Sprint(i), now)
	}
	if len(r.pending) != maxPending || r.lost != 10 {
		t.Errorf("%d waiting, %d lost", len(r.pending), r.lost)
	}
}

func TestRun(t *testing.T) {
	free, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.LocalAddr().String()
	free.Close()
	for sender, want := range map[string]int{"127.0.0.1": 1, "192.0.2.1": 0} {
		db, err := store.Open(filepath.Join(t.TempDir(), "db"), time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(context.Background())
		r := New(Config{Listen: address}, sender, db)
		ended := make(chan struct{})
		go func() { defer close(ended); r.Run(ctx) }()
		c, err := net.Dial("udp", address)
		if err != nil {
			t.Fatal(err)
		}
		for range 20 { // it may not be listening yet
			c.Write([]byte("<189>hello"))
			time.Sleep(10 * time.Millisecond)
		}
		c.Close()
		stop()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatal("it does not end")
		}
		if list, err := db.Logs(context.Background(), "", 0, 10); err != nil || len(list) != want {
			t.Errorf("from %s: %v %+v", sender, err, list)
		}
		db.Close()
	}
}

// A line that was read just before stopping is written too, and what cannot be written does not block the end.
func TestStop(t *testing.T) {
	for _, d := range []*disk{{}, {err: errors.New("full")}} {
		r := New(Config{}, "", d)
		heard, ended := make(chan struct{}), make(chan struct{})
		go func() { defer close(ended); r.write(heard) }()
		r.take("last", time.Now())
		close(heard)
		select {
		case <-ended:
		case <-time.After(time.Second):
			t.Fatal("it does not end")
		}
		if d.err == nil && len(d.list) != 1 {
			t.Error("the last line was not written")
		}
	}
}
