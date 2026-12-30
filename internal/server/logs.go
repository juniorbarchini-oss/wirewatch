package server

import (
	"net/http"
	"strconv"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/store"
)

const linesPerPage = 100

// lines gives what the switch wrote, newest first. ?q= looks for a text and ?before= is the id to continue from.
func (s *site) lines(w http.ResponseWriter, r *http.Request) {
	answer := struct {
		Enabled bool        `json:"enabled"`
		Problem string      `json:"problem"`
		Ignored int         `json:"ignored_today"`
		More    bool        `json:"more"`
		Lines   []store.Log `json:"lines"`
	}{Enabled: s.logs != nil, Lines: []store.Log{}}
	if s.logs == nil {
		send(w, answer)
		return
	}
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			http.Error(w, "before must be the id of a line", http.StatusBadRequest)
			return
		}
		before = n
	}
	list, err := s.store.Logs(r.Context(), r.URL.Query().Get("q"), before, linesPerPage+1)
	if err != nil {
		fail(w, err)
		return
	}
	if len(list) > linesPerPage {
		answer.More, list = true, list[:linesPerPage]
	}
	ignored, err := s.store.Ignored(time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	answer.Lines, answer.Ignored, answer.Problem = list, ignored+s.logs.Waiting(), s.logs.Problem()
	send(w, answer)
}
