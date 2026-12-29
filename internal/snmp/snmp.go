// Package snmp reads a real switch with SNMPv3. It only asks: there is no code that writes.
package snmp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/juniorbarchini-oss/wirewatch/internal/config"
	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
)

const (
	sysDescr  = "1.3.6.1.2.1.1.1.0"
	sysUpTime = "1.3.6.1.2.1.1.3.0"
	sysName   = "1.3.6.1.2.1.1.5.0"

	ifAdmin       = "1.3.6.1.2.1.2.2.1.7"
	ifOper        = "1.3.6.1.2.1.2.2.1.8"
	ifInDiscards  = "1.3.6.1.2.1.2.2.1.13"
	ifInErrors    = "1.3.6.1.2.1.2.2.1.14"
	ifOutDiscards = "1.3.6.1.2.1.2.2.1.19"
	ifOutErrors   = "1.3.6.1.2.1.2.2.1.20"
	ifName        = "1.3.6.1.2.1.31.1.1.1.1"
	ifHCIn        = "1.3.6.1.2.1.31.1.1.1.6"
	ifHCOut       = "1.3.6.1.2.1.31.1.1.1.10"
	ifSpeed       = "1.3.6.1.2.1.31.1.1.1.15"
	ifAlias       = "1.3.6.1.2.1.31.1.1.1.18"
	lagKey        = "1.2.840.10006.300.43.1.2.1.1.5"  // on the N-Series, the id of the group it is configured in
	lagOf         = "1.2.840.10006.300.43.1.2.1.1.13" // the group it is working in, 0 while it is down

	bridgePorts = "1.3.6.1.2.1.17.1.4.1.2"     // the port id of each bridge port
	addresses   = "1.3.6.1.2.1.17.7.1.2.2.1.2" // bridge port of each address, by VLAN and address

	// Dell N-Series
	dell      = "1.3.6.1.4.1.674.10895.5000.2.6132.1.1."
	dellFree  = dell + "1.1.4.1.0"
	dellTotal = dell + "1.1.4.2.0"
	dellCPU   = dell + "1.1.4.9.0"
	dellFans  = dell + "43.1.6.1.4"
	dellTemps = dell + "43.1.8.1.5"

	perRequest = 40 // values in one request, so that the answer fits in a packet
)

type Switch struct {
	client *gosnmp.GoSNMP
	open   bool
	ports  []int
}

func New(c config.Switch) *Switch {
	return &Switch{client: &gosnmp.GoSNMP{
		Target: c.Address, Port: c.Port, Version: gosnmp.Version3, Timeout: 2 * time.Second, Retries: 1, MaxOids: perRequest,
		SecurityModel: gosnmp.UserSecurityModel, MsgFlags: gosnmp.AuthPriv,
		SecurityParameters: &gosnmp.UsmSecurityParameters{
			UserName:               c.User,
			AuthenticationProtocol: gosnmp.SHA, AuthenticationPassphrase: c.AuthPass,
			PrivacyProtocol: gosnmp.AES, PrivacyPassphrase: c.PrivPass,
		},
	}}
}

// do opens the connection if needed, and drops it on any failure so that the next reading starts clean.
func (s *Switch) do(ctx context.Context, f func() error) error {
	s.client.Context = ctx
	if !s.open {
		if err := s.client.Connect(); err != nil {
			return explain(err)
		}
		s.open = true
	}
	if err := f(); err != nil {
		s.client.Conn.Close()
		s.open = false
		return explain(err)
	}
	return nil
}

func explain(err error) error {
	if strings.Contains(err.Error(), "timeout") {
		return errors.New("the switch does not answer")
	}
	return fmt.Errorf("cannot read the switch: %w", err)
}

func (s *Switch) get(oids []string) (map[string]gosnmp.SnmpPDU, error) {
	got := make(map[string]gosnmp.SnmpPDU, len(oids))
	for len(oids) > 0 {
		n := min(perRequest, len(oids))
		r, err := s.client.Get(oids[:n])
		if err != nil {
			return nil, err
		}
		if r.Error != gosnmp.NoError {
			return nil, fmt.Errorf("the switch answered %s", r.Error)
		}
		for _, v := range r.Variables {
			switch v.Type {
			case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView, gosnmp.Null:
			default:
				got[strings.TrimPrefix(v.Name, ".")] = v
			}
		}
		oids = oids[n:]
	}
	return got, nil
}

// number is 0 for anything that is not a number or is negative; valid tells them apart.
func number(v gosnmp.SnmpPDU) uint64 {
	if !valid(v) {
		return 0
	}
	return gosnmp.ToBigInt(v.Value).Uint64()
}

func valid(v gosnmp.SnmpPDU) bool {
	switch v.Type {
	case gosnmp.Integer, gosnmp.Counter32, gosnmp.Gauge32, gosnmp.Uinteger32, gosnmp.TimeTicks, gosnmp.Counter64:
		return gosnmp.ToBigInt(v.Value).Sign() >= 0
	}
	return false
}

func text(v gosnmp.SnmpPDU) string {
	b, _ := v.Value.([]byte)
	return strings.TrimSpace(strings.ToValidUTF8(string(b), ""))
}

func at(oid string, id int) string { return oid + "." + strconv.Itoa(id) }

func (s *Switch) Traffic(ctx context.Context) (monitor.Traffic, error) {
	t := monitor.Traffic{Ports: map[int]monitor.Counters{}}
	err := s.do(ctx, func() error {
		oids := []string{sysUpTime}
		for _, id := range s.ports {
			oids = append(oids, at(ifHCIn, id), at(ifHCOut, id), at(ifOper, id))
		}
		start := time.Now()
		got, err := s.get(oids)
		if err != nil {
			return err
		}
		t.At = start.Add(time.Since(start) / 2)
		up := got[sysUpTime]
		if !valid(up) {
			return errors.New("no uptime in the answer")
		}
		t.Uptime = time.Duration(number(up)) * 10 * time.Millisecond
		for _, id := range s.ports {
			in, out, oper := got[at(ifHCIn, id)], got[at(ifHCOut, id)], got[at(ifOper, id)]
			if valid(in) && valid(out) && valid(oper) {
				t.Ports[id] = monitor.Counters{In: number(in), Out: number(out), Up: number(oper) == 1}
			}
		}
		return nil
	})
	return t, err
}

func (s *Switch) Details(ctx context.Context) (monitor.Details, error) {
	var d monitor.Details
	err := s.do(ctx, func() error {
		names, err := s.client.BulkWalkAll(ifName)
		if err != nil {
			return err
		}
		isGroup := map[int]bool{}
		for _, v := range names {
			if kind, _ := classify(text(v)); kind == "lag" {
				isGroup[last(v.Name)] = true
			}
		}
		lag, used := map[int]int{}, map[int]bool{}
		for _, column := range []string{lagOf, lagKey} { // the configured one wins
			list, err := s.client.BulkWalkAll(column)
			if err != nil {
				return err
			}
			for _, v := range list {
				if g := int(number(v)); isGroup[g] {
					lag[last(v.Name)] = g
				}
			}
		}
		for _, g := range lag {
			used[g] = true
		}
		var ids []int
		for _, v := range names {
			p := monitor.Port{ID: last(v.Name), Name: text(v)}
			p.Kind, p.Number = classify(p.Name)
			if p.Kind == "" || p.Kind == "lag" && !used[p.ID] {
				continue
			}
			p.LAG = lag[p.ID]
			ids = append(ids, p.ID)
			d.Ports = append(d.Ports, p)
		}
		if len(ids) == 0 {
			return errors.New("no ports found")
		}
		oids := []string{sysName, sysDescr, dellFree, dellTotal, dellCPU}
		for _, id := range ids {
			for _, o := range []string{ifAlias, ifAdmin, ifSpeed, ifInErrors, ifOutErrors, ifInDiscards, ifOutDiscards} {
				oids = append(oids, at(o, id))
			}
		}
		got, err := s.get(oids)
		if err != nil {
			return err
		}
		count := func(oid string, id int) uint64 { return number(got[at(oid, id)]) }
		for i := range d.Ports {
			p := &d.Ports[i]
			p.Alias = text(got[at(ifAlias, p.ID)])
			p.AdminUp = count(ifAdmin, p.ID) == 1
			p.Speed = int(count(ifSpeed, p.ID))
			p.Errors = count(ifInErrors, p.ID) + count(ifOutErrors, p.ID)
			p.Discards = count(ifInDiscards, p.ID) + count(ifOutDiscards, p.ID)
		}
		d.Name = text(got[sysName])
		d.Model, _, _ = strings.Cut(text(got[sysDescr]), ",")
		d.Health.CPU = percent(text(got[dellCPU]))
		if free, total := got[dellFree], got[dellTotal]; valid(free) && number(total) > 0 {
			used := 100 * (1 - float64(number(free))/float64(number(total)))
			d.Health.Memory = &used
		}
		// The hottest sensor and the slowest fan. A switch without them is fine.
		if list, err := s.client.BulkWalkAll(dellTemps); err == nil && len(list) > 0 {
			hot := 0.0
			for _, v := range list {
				hot = max(hot, float64(number(v)))
			}
			d.Health.Temp = &hot
		}
		if list, err := s.client.BulkWalkAll(dellFans); err == nil && len(list) > 0 {
			slow := int(number(list[0]))
			for _, v := range list {
				slow = min(slow, int(number(v)))
			}
			d.Health.Fan = &slow
		}
		if list, err := s.client.BulkWalkAll(addresses); err == nil {
			bridge := map[int]int{}
			if list, err := s.client.BulkWalkAll(bridgePorts); err == nil {
				for _, v := range list {
					bridge[last(v.Name)] = int(number(v))
				}
			}
			d.MACs = byPort(list, bridge, ids)
		}
		s.ports = ids
		return nil
	})
	return d, err
}

// byPort groups the addresses by port id. One that is in several VLANs counts once, on the first port.
func byPort(list []gosnmp.SnmpPDU, bridge map[int]int, ids []int) map[int][]string {
	macs, seen := map[int][]string{}, map[string]bool{}
	for _, v := range list {
		id, mac := int(number(v)), address(v.Name)
		if known, found := bridge[id]; found {
			id = known
		}
		if mac != "" && !seen[mac] && slices.Contains(ids, id) {
			seen[mac] = true
			macs[id] = append(macs[id], mac)
		}
	}
	return macs
}

// address reads the MAC address in the last six numbers of an OID.
func address(oid string) string {
	parts := strings.Split(oid, ".")
	if len(parts) < 6 {
		return ""
	}
	mac := make(net.HardwareAddr, 6)
	for i, p := range parts[len(parts)-6:] {
		n, err := strconv.ParseUint(p, 10, 8)
		if err != nil {
			return ""
		}
		mac[i] = byte(n)
	}
	return strings.ToUpper(mac.String())
}

func last(oid string) int {
	n, _ := strconv.Atoi(oid[strings.LastIndex(oid, ".")+1:])
	return n
}

var portName = regexp.MustCompile(`^(Gi|Te|Po)(?:\d+/\d+/)?(\d+)$`)

// classify tells what a port is by its name. The others, such as CPU or stacking ports, are not shown.
func classify(name string) (kind string, position int) {
	m := portName.FindStringSubmatch(name)
	if m == nil {
		return "", 0
	}
	position, _ = strconv.Atoi(m[2])
	return map[string]string{"Gi": "rj45", "Te": "sfp", "Po": "lag"}[m[1]], position
}

var firstPercent = regexp.MustCompile(`\(\s*([\d.]+)%\)`)

// percent takes the first value of "5 Sec (  7.31%)  60 Sec (  8.34%) ...".
func percent(s string) *float64 {
	m := firstPercent.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return nil
	}
	return &v
}
