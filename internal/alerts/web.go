package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
)

// Run checks every few seconds until ctx ends.
func (a *Alerts) Run(ctx context.Context, state func() monitor.State) {
	var asked, tried time.Time
	var lastError string
	tell := func(what string, err error) {
		if err != nil && ctx.Err() == nil && err.Error() != lastError {
			lastError = err.Error()
			log.Printf("%s failed: %v", what, err)
		}
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		if a.c.QuietURL != "" && time.Since(asked) >= 30*time.Second {
			asked = time.Now()
			hosts, err := quiet(ctx, a.c.QuietURL)
			tell("asking who is off on purpose", err)
			if err == nil {
				a.Quiet(time.Now(), hosts)
			}
		}
		a.Check(time.Now(), state())
		if len(a.Queue) > 0 && time.Since(tried) >= 30*time.Second {
			err := a.Send(func(text string) error { return post(ctx, a.c.Webhook, text) })
			tell("telling Discord", err)
			if err != nil && !errors.Is(err, errRejected) {
				tried = time.Now()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func quiet(ctx context.Context, address string) ([]string, error) {
	var answer struct {
		Hosts *[]string `json:"hosts"`
	}
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, errAddress
	}
	if err := do(r, &answer); err != nil {
		return nil, err
	}
	if answer.Hosts == nil {
		return nil, errors.New("the answer has no hosts")
	}
	return *answer.Hosts, nil
}

func post(ctx context.Context, webhook, text string) error {
	data, _ := json.Marshal(map[string]any{"username": "Wirewatch", "content": text, "allowed_mentions": map[string]any{"parse": []string{}}})
	r, err := http.NewRequestWithContext(ctx, "POST", webhook, bytes.NewReader(data))
	if err != nil {
		return errAddress
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "Wirewatch")
	err = do(r, nil)
	if err == status(http.StatusBadRequest) {
		return errRejected
	}
	return err
}

// do asks without following redirects. Its errors never have the address, because the one of Discord is a secret.
func do(r *http.Request, answer any) error {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	res, err := http.DefaultTransport.RoundTrip(r.WithContext(ctx))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return status(res.StatusCode)
	}
	if answer == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(answer)
}

type status int

func (s status) Error() string { return fmt.Sprintf("the answer was %d", int(s)) }

var errAddress = errors.New("the address is not valid")
