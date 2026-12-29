package snmp

import (
	"testing"

	"github.com/gosnmp/gosnmp"
)

func TestClassify(t *testing.T) {
	for name, want := range map[string]struct {
		kind string
		n    int
	}{"Gi1/0/24": {"rj45", 24}, "Te1/0/2": {"sfp", 2}, "Po1": {"lag", 1}, "Tw1/0/1": {"", 0}, "CPU": {"", 0}, "Vl1": {"", 0}} {
		if k, n := classify(name); k != want.kind || n != want.n {
			t.Errorf("%s: %q %d", name, k, n)
		}
	}
}

func TestPercent(t *testing.T) {
	if v := percent("    5 Sec (  7.31%)    60 Sec (  8.34%)   300 Sec (  8.83%) "); v == nil || *v != 7.31 {
		t.Fatal(v)
	}
	if percent("") != nil {
		t.Fatal("a value from nothing")
	}
}

func TestUnexpectedValues(t *testing.T) {
	for name, v := range map[string]gosnmp.SnmpPDU{
		"nothing":  {},
		"text":     {Type: gosnmp.OctetString, Value: []byte("12")},
		"negative": {Type: gosnmp.Integer, Value: -1},
	} {
		if valid(v) || number(v) != 0 {
			t.Errorf("%s: taken as %d", name, number(v))
		}
	}
	if v := (gosnmp.SnmpPDU{Type: gosnmp.Counter64, Value: uint64(1) << 63}); !valid(v) || number(v) != 1<<63 {
		t.Error("lost a big counter")
	}
}

func TestAddress(t *testing.T) {
	if mac := address("." + addresses + ".1.2.0.0.171.205.239"); mac != "02:00:00:AB:CD:EF" {
		t.Fatal(mac)
	}
	if mac := address("1.2.0.0.171.205.300"); mac != "" {
		t.Fatal(mac)
	}
}

func TestByPort(t *testing.T) {
	row := func(vlan, end string, port int) gosnmp.SnmpPDU {
		return gosnmp.SnmpPDU{Name: "." + addresses + "." + vlan + ".2.0.0.0.0." + end, Type: gosnmp.Integer, Value: port}
	}
	got := byPort([]gosnmp.SnmpPDU{row("1", "1", 5), row("2", "1", 6), row("1", "2", 6), row("1", "3", 99)}, map[int]int{5: 1, 6: 2}, []int{1, 2})
	if len(got) != 2 || len(got[1]) != 1 || len(got[2]) != 1 || got[2][0] != "02:00:00:00:00:02" {
		t.Fatal(got)
	}
}
