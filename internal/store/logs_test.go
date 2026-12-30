package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestLogs(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "db"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	line := func(ago time.Duration, text string) Log {
		at := now.Add(-ago).Unix()
		return Log{First: at, Last: at, Count: 1, Severity: 5, Source: "TRAPMGR", Text: text}
	}
	add := func(ignored int, list ...Log) {
		t.Helper()
		if err := db.AddLogs(now, list, ignored); err != nil {
			t.Fatal(err)
		}
	}
	add(0, line(31*24*time.Hour, "very old"), line(3*time.Hour, "Link Up: Gi1/0/1"))
	add(4, line(time.Hour, "Link Up: Gi1/0/1")) // the same, but too late to be a repetition
	add(3, line(50*time.Minute, "Link Up: Gi1/0/1"), line(time.Minute, "100% _done_"))
	add(0)

	list, err := db.Logs(context.Background(), "", 0, 10)
	if err != nil || len(list) != 4 {
		t.Fatalf("%v %+v", err, list)
	}
	if list[0].Text != "100% _done_" || list[1].Count != 2 || list[1].Last-list[1].First != 600 || list[2].Count != 1 {
		t.Errorf("%+v", list)
	}
	for text, want := range map[string]int{"link up": 2, "trapmgr": 4, "%": 1, "_": 1, "'": 0} {
		if got, err := db.Logs(context.Background(), text, 0, 10); err != nil || len(got) != want {
			t.Errorf("%q: %d lines, not %d (%v)", text, len(got), want, err)
		}
	}
	if got, _ := db.Logs(context.Background(), "", list[1].ID, 1); len(got) != 1 || got[0].ID != list[2].ID {
		t.Errorf("the next page: %+v", got)
	}
	if n, err := db.Ignored(now); err != nil || n != 7 {
		t.Errorf("ignored: %d %v", n, err)
	}
	if n, _ := db.Ignored(now.Add(24 * time.Hour)); n != 0 {
		t.Errorf("ignored tomorrow: %d", n)
	}
	if err := db.TrimLogs(now); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Logs(context.Background(), "very old", 0, 10); len(got) != 0 {
		t.Error("the old line is still there")
	}
	if got, _ := db.Logs(context.Background(), "", 0, 10); len(got) != 3 {
		t.Errorf("%d lines after forgetting the old one", len(got))
	}
}
