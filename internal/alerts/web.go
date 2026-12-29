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
	"net/url"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
)

var client = &http.Client{Timeout: 10 * time.Second}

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
			a.Quiet(time.Now(), hosts)
		}
		a.Check(time.Now(), state())
		if len(a.Queue) > 0 && time.Since(tried) >= 30*time.Second {
			err := a.Send(func(text string) error { return post(ctx, a.c.Webhook, text) })
			tell("telling Discord", err)
			if err != nil {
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
		Hosts []string `json:"hosts"`
	}
	r, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, hide(err)
	}
	err = do(r, &answer)
	return answer.Hosts, err
}

func post(ctx context.Context, webhook, text string) error {
	data, _ := json.Marshal(map[string]any{"username": "Wirewatch", "content": text, "allowed_mentions": map[string]any{"parse": []string{}}})
	r, err := http.NewRequestWithContext(ctx, "POST", webhook, bytes.NewReader(data))
	if err != nil {
		return hide(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "Wirewatch")
	return do(r, nil)
}

func do(r *http.Request, answer any) error {
	res, err := client.Do(r)
	if err != nil {
		return hide(err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("the answer was %s", res.Status)
	}
	if answer == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(answer)
}

// hide takes the address out of an error, because the one of Discord is a secret.
func hide(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}
