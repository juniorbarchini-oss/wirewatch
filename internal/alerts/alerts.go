// Package alerts tells on Discord what goes wrong with the ports that matter, once when it starts and once when it ends.
package alerts

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
)

const (
	hold      = 2 * time.Minute  // how long something must last, to start or to end
	settle    = 10 * time.Minute // time for everything to come back after a start or a quiet time
	manyFails = 10               // errors in an hour
	slowest   = 1000             // Mbit/s
	maxQueue  = 50
	longest   = 1900             // Discord takes 2000 characters
	blind     = 30 * time.Second // without readings for longer than this, what was being counted starts again
)

// Port is one that matters.
type Port struct {
	Name string `json:"name"` // what is connected, for the messages
	Host string `json:"host"` // its name in the answer of quiet_url
	Down bool   `json:"down"` // tell when it has no link
}

type Config struct {
	Webhook  string          `json:"discord_webhook"`
	QuietURL string          `json:"quiet_url"`
	Ports    map[string]Port `json:"ports"` // by the name of the port
}

// alert is something that is wrong, or that was and is about to be told.
type alert struct {
	Text  string    `json:"text"`
	Since time.Time `json:"since"`
	Clear time.Time `json:"clear"` // since when it looks fine, zero if it does not
}

// message waits until Discord takes it.
type message struct {
	Key  string `json:"key"` // the alert that starts with it, empty if it is the end of one
	Text string `json:"text"`
}

type saved struct {
	Active map[string]*alert `json:"active"`
	Queue  []message         `json:"queue"`
}

// Alerts is used from one goroutine only.
type Alerts struct {
	c       Config
	path    string
	place   *time.Location
	started time.Time
	checked bool                 // the names of the ports in the settings
	pending map[string]*alert    // wrong, but not for long enough
	quiet   map[string]bool      // off on purpose, by the last good answer
	left    map[string]time.Time // when each host left that list
	seen    time.Time            // last good picture of the switch
	saved
}

// New reads what was going on before a restart. An empty path keeps nothing.
func New(c Config, path string, place *time.Location, now time.Time) *Alerts {
	a := &Alerts{c: c, path: path, place: place, started: now, pending: map[string]*alert{}, quiet: map[string]bool{}, left: map[string]time.Time{}}
	if path != "" {
		data, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(data, &a.saved)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("the alerts from before are lost: %v", err)
			a.saved = saved{}
		}
	}
	if a.Active == nil {
		a.Active = map[string]*alert{}
	}
	for key, x := range a.Active {
		if x == nil {
			log.Printf("the alert from before %q is lost", key)
			delete(a.Active, key)
		} else {
			x.Clear = time.Time{} // nobody was looking
		}
	}
	return a
}

// Quiet says which hosts are off on purpose. Call it only with a good answer: until the next one, this is what counts.
func (a *Alerts) Quiet(now time.Time, hosts []string) {
	list := map[string]bool{}
	for _, h := range hosts {
		list[strings.ToLower(h)] = true
	}
	for h := range a.quiet {
		if !list[h] {
			a.left[h] = now
		}
	}
	a.quiet = list
}

func (a *Alerts) silenced(now time.Time, host string) bool {
	host = strings.ToLower(host)
	at, found := a.left[host]
	return host != "" && (a.quiet[host] || found && now.Sub(at) < settle)
}

// restart forgets how long the things that start with prefix have been wrong or fine.
func (a *Alerts) restart(prefix string) {
	for key := range a.pending {
		if strings.HasPrefix(key, prefix) {
			delete(a.pending, key)
		}
	}
	for key, x := range a.Active {
		if strings.HasPrefix(key, prefix) {
			x.Clear = time.Time{}
		}
	}
}

// Check compares one picture of the switch with the one before.
func (a *Alerts) Check(now time.Time, s monitor.State) {
	if !s.OK { // nothing is known
		return
	}
	if now.Sub(a.seen) > blind {
		a.restart("")
	}
	a.seen = now
	changed := false
	seen := map[string]bool{}
	for _, p := range s.Ports {
		c, found := a.c.Ports[p.Name]
		if !found {
			continue
		}
		seen[p.Name] = true
		if unknown(p) {
			a.restart(p.Name + " ")
			continue
		}
		wrong, unsure := problems(p, c, s.Ports)
		waiting := now.Sub(a.started) < settle || a.silenced(now, c.Host)
		for _, rule := range []string{"down", "links", "speed", "errors"} {
			key := p.Name + " " + rule
			if unsure && (rule == "links" || rule == "speed") {
				a.restart(key) // not fixed, only impossible to tell
				continue
			}
			changed = a.follow(now, key, label(p, c), wrong[rule], waiting) || changed
		}
	}
	if !a.checked {
		a.checked = true
		for name := range a.c.Ports {
			if !seen[name] {
				log.Printf("alerts: the switch has no port called %s", name)
			}
		}
	}
	for key, x := range a.Active {
		name, _, _ := strings.Cut(key, " ")
		if _, watched := a.c.Ports[name]; !watched {
			delete(a.Active, key)
			a.Queue = slices.DeleteFunc(a.Queue, func(m message) bool { return m.Key == key })
			changed = true
		} else if !seen[name] { // the switch does not show it now
			x.Clear = time.Time{}
		}
	}
	if changed {
		a.save()
	}
}

func (a *Alerts) follow(now time.Time, key, label, text string, waiting bool) (changed bool) {
	active := a.Active[key]
	switch {
	case active != nil && text != "":
		active.Clear = time.Time{}
	case active != nil:
		if active.Clear.IsZero() {
			active.Clear = now
		}
		if now.Sub(active.Clear) < hold {
			return false
		}
		a.end(key, label, active)
		return true
	case text == "" || waiting:
		delete(a.pending, key)
	case a.pending[key] == nil:
		a.pending[key] = &alert{Since: now}
	case now.Sub(a.pending[key].Since) >= hold:
		found := a.pending[key]
		delete(a.pending, key)
		found.Text = text
		a.Active[key] = found
		a.add(message{key, fmt.Sprintf("🔴 **%s**: %s, since %s", label, text, a.clock(found.Since, now))})
		return true
	}
	return false
}

// end tells that it is over. If the start is still waiting, such as without internet, one message says it all.
func (a *Alerts) end(key, label string, x *alert) {
	delete(a.Active, key)
	when := fmt.Sprintf("%s to %s (%s)", a.clock(x.Since, x.Clear), x.Clear.In(a.place).Format("15:04"), lasted(x.Clear.Sub(x.Since)))
	text := fmt.Sprintf("🟢 **%s**: fine again. It was: %s, %s", label, x.Text, when)
	if i := slices.IndexFunc(a.Queue, func(m message) bool { return m.Key == key }); i >= 0 {
		a.Queue[i] = message{Text: text}
		return
	}
	a.add(message{Text: text})
}

func (a *Alerts) add(m message) {
	log.Print(m.Text)
	if r := []rune(m.Text); len(r) > longest {
		m.Text = string(r[:longest]) + "…"
	}
	a.Queue = append(a.Queue, m)
	if len(a.Queue) > maxQueue {
		log.Printf("too many messages waiting, this one is lost: %s", a.Queue[0].Text)
		a.Queue = a.Queue[len(a.Queue)-maxQueue:]
	}
}

// errRejected means that this message will never be taken, but others may be.
var errRejected = errors.New("Discord does not take this message")

// next is the first message that can go, or -1. The start of something that looks fine by now, or that was not
// looked at again after a restart, stays: it may end up in one message with its end.
func (a *Alerts) next() int {
	return slices.IndexFunc(a.Queue, func(m message) bool {
		x := a.Active[m.Key]
		return x == nil || a.checked && x.Clear.IsZero()
	})
}

// Send delivers one message, so that a slow Discord does not stop the checks.
func (a *Alerts) Send(post func(text string) error) error {
	i := a.next()
	if i < 0 {
		return nil
	}
	err := post(a.Queue[i].Text)
	if err != nil && !errors.Is(err, errRejected) {
		return err
	}
	a.Queue = slices.Delete(a.Queue, i, i+1)
	a.save()
	return err
}

func (a *Alerts) save() {
	if a.path == "" {
		return
	}
	data, _ := json.Marshal(a.saved)
	f, err := os.OpenFile(a.path+".new", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err == nil {
		_, err = f.Write(data)
		err = errors.Join(err, f.Sync(), f.Close()) // the power may go at any time
	}
	if err == nil {
		err = os.Rename(a.path+".new", a.path)
	}
	if err != nil {
		log.Printf("saving the alerts failed: %v", err)
	}
}

// clock shows the time, and the day too if it is not the same as the other one.
func (a *Alerts) clock(t, other time.Time) string {
	t, other = t.In(a.place), other.In(a.place)
	if t.Format(time.DateOnly) != other.Format(time.DateOnly) {
		return t.Format("Jan 2 15:04")
	}
	return t.Format("15:04")
}

func lasted(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

func label(p monitor.PortS, c Port) string {
	for _, name := range []string{c.Name, p.Alias} {
		if name != "" {
			return name + " (" + p.Name + ")"
		}
	}
	return p.Name
}

// unknown is a port that was missing in the last answer: without link the traffic is 0, not empty.
func unknown(p monitor.PortS) bool { return !p.Up && p.RX == nil }

// problems says what is wrong with a port, by rule, and if there is no telling about its links.
func problems(p monitor.PortS, c Port, all []monitor.PortS) (wrong map[string]string, unsure bool) {
	wrong = map[string]string{}
	unsure = !p.Up
	links := []monitor.PortS{p}
	if p.Kind == "lag" {
		links = nil
		for _, x := range all {
			if slices.Contains(p.Members, x.ID) {
				links = append(links, x)
			}
		}
	}
	if !p.Up {
		if c.Down {
			wrong["down"] = "no link"
			if !p.AdminUp {
				wrong["down"] = "disabled on the switch"
			}
		}
	} else {
		var missing, slow []string
		for _, x := range links {
			switch {
			case unknown(x):
				unsure = true
			case !x.Up && !x.AdminUp:
				missing = append(missing, x.Name+" is disabled on the switch")
			case !x.Up:
				missing = append(missing, x.Name+" has no link")
			case x.Speed > 0 && x.Speed < slowest: // 0 is not known yet
				slow = append(slow, fmt.Sprintf("%s at %d Mbit/s", x.Name, x.Speed))
			}
		}
		if len(missing) > 0 {
			wrong["links"] = fmt.Sprintf("only %d of %d links, %s", len(links)-len(missing), len(links), strings.Join(missing, ", "))
		}
		if len(slow) > 0 {
			wrong["speed"] = "slow link, " + strings.Join(slow, ", ")
		}
	}
	if p.ErrorsHour >= manyFails {
		wrong["errors"] = "errors are growing"
	}
	return wrong, unsure
}
