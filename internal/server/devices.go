package server

import (
	"cmp"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
	"github.com/juniorbarchini-oss/wirewatch/internal/router"
	"github.com/juniorbarchini-oss/wirewatch/internal/store"
)

const maxName = 40

// Device is what the page shows of each address on the network.
type Device struct {
	MAC        string `json:"mac"`
	Name       string `json:"name"`        // given by a person
	RouterName string `json:"router_name"` // what the router calls it
	IP         string `json:"ip"`
	Port       int    `json:"port"` // 0 if the port no longer exists
	PortName   string `json:"port_name"`
	Online     bool   `json:"online"`
	FirstSeen  int64  `json:"first_seen"`
	LastSeen   int64  `json:"last_seen"`
}

func merge(seen []store.Device, hosts map[string]router.Host, state monitor.State) []Device {
	ports := map[string]int{}
	for _, p := range state.Ports {
		ports[p.Name] = p.ID
	}
	list := make([]Device, 0, len(seen))
	for _, d := range seen {
		h := hosts[d.MAC]
		list = append(list, Device{MAC: d.MAC, Name: d.Name, RouterName: h.Name, IP: h.IP, Port: ports[d.Port], PortName: d.Port,
			// The addresses are read every 30 s. Against the last reading, not the clock: a cut does not disconnect anybody.
			Online: d.LastSeen >= state.At/1000-90, FirstSeen: d.FirstSeen, LastSeen: d.LastSeen})
	}
	label := func(d Device) string { return strings.ToLower(cmp.Or(d.Name, d.RouterName, "\uffff"+d.MAC)) }
	slices.SortFunc(list, func(a, b Device) int { return cmp.Compare(label(a), label(b)) })
	return list
}

var macAddress = regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`)

func (s *site) devices(w http.ResponseWriter, _ *http.Request) {
	seen, err := s.store.Devices()
	if err != nil {
		fail(w, err)
		return
	}
	send(w, struct {
		Devices []Device `json:"devices"`
	}{merge(seen, s.hosts(), s.monitor.State())})
}

func (s *site) rename(w http.ResponseWriter, r *http.Request) {
	mac := strings.ToUpper(r.PathValue("mac"))
	var body struct {
		Name *string `json:"name"`
	}
	if !macAddress.MatchString(mac) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil || body.Name == nil {
		http.Error(w, "not a valid request", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(*body.Name)
	if utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, unicode.IsControl) {
		http.Error(w, "the name can have up to 40 characters", http.StatusBadRequest)
		return
	}
	found, err := s.store.Name(mac, name)
	switch {
	case err != nil:
		fail(w, err)
	case !found:
		http.Error(w, "no such device", http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

type portUsage struct {
	ID int `json:"id"`
	store.Usage
}

func (s *site) usage(w http.ResponseWriter, _ *http.Request) {
	byName, since, err := s.store.Usage(time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	list := []portUsage{}
	for _, p := range s.monitor.State().Ports {
		if u := byName[p.Name]; u != nil {
			list = append(list, portUsage{p.ID, *u})
		} else {
			list = append(list, portUsage{ID: p.ID})
		}
	}
	send(w, struct {
		Since string      `json:"since"`
		Ports []portUsage `json:"ports"`
	}{since, list})
}

func fail(w http.ResponseWriter, err error) {
	log.Printf("database: %v", err)
	http.Error(w, "the history could not be read", http.StatusInternalServerError)
}
