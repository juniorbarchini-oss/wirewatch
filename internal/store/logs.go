package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const (
	keepLogs   = 30 * 24 * time.Hour
	maxLogs    = 20_000  // lines on disk, whatever their age
	repeatedIn = 60 * 60 // seconds: the same line again within this time is counted, not written again
)

// Log is a line the switch sent, or several equal ones in a row.
type Log struct {
	ID       int64  `json:"id"`
	First    int64  `json:"first"`
	Last     int64  `json:"last"`
	Count    int    `json:"count"`
	Severity int    `json:"severity"` // 0 emergency to 7 debug
	Source   string `json:"source"`
	Text     string `json:"text"`
}

// Repeats tells if a line is the same as the one before it, a short time later.
func (l Log) Repeats(before Log) bool {
	return l.Severity == before.Severity && l.Source == before.Source && l.Text == before.Text && l.First-before.Last <= repeatedIn
}

// AddLogs writes new lines, oldest first, and how many were ignored since the last time.
func (s *Store) AddLogs(at time.Time, list []Log, ignored int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if len(list) > 0 {
		var last Log
		err := tx.QueryRow(`SELECT id, first, last, n, severity, source, text FROM logs ORDER BY id DESC LIMIT 1`).
			Scan(&last.ID, &last.First, &last.Last, &last.Count, &last.Severity, &last.Source, &last.Text)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && list[0].Repeats(last) {
			if _, err := tx.Exec(`UPDATE logs SET last = max(last, ?), n = n + ? WHERE id = ?`, list[0].Last, list[0].Count, last.ID); err != nil {
				return err
			}
			list = list[1:]
		}
	}
	for _, l := range list {
		if _, err := tx.Exec(`INSERT INTO logs (first, last, n, severity, source, text) VALUES (?,?,?,?,?,?)`, l.First, l.Last, l.Count, l.Severity, l.Source, l.Text); err != nil {
			return err
		}
	}
	if ignored > 0 {
		if _, err := tx.Exec(`INSERT INTO logs_ignored VALUES (?,?) ON CONFLICT DO UPDATE SET n = n + excluded.n`, at.In(s.zone).Format(time.DateOnly), ignored); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// TrimLogs forgets the old lines.
func (s *Store) TrimLogs(at time.Time) error {
	old := at.Add(-keepLogs)
	if _, err := s.db.Exec(`DELETE FROM logs WHERE last < ? OR id <= (SELECT max(id) FROM logs) - ?`, old.Unix(), maxLogs); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM logs_ignored WHERE day < ?`, old.In(s.zone).Format(time.DateOnly))
	return err
}

// Logs returns lines, newest first: those with some text in them, older than a line if before is not 0.
func (s *Store) Logs(ctx context.Context, text string, before int64, limit int) ([]Log, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, first, last, n, severity, source, text FROM logs
		WHERE (?1 = 0 OR id < ?1) AND (?2 = '' OR instr(lower(source || ' ' || text), lower(?2)) > 0) ORDER BY id DESC LIMIT ?3`, before, text, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Log{}
	for rows.Next() {
		var l Log
		if err := rows.Scan(&l.ID, &l.First, &l.Last, &l.Count, &l.Severity, &l.Source, &l.Text); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

// Ignored is how many lines were thrown away on the day of that moment.
func (s *Store) Ignored(at time.Time) (n int, err error) {
	err = s.db.QueryRow(`SELECT coalesce(sum(n), 0) FROM logs_ignored WHERE day = ?`, at.In(s.zone).Format(time.DateOnly)).Scan(&n)
	return n, err
}
