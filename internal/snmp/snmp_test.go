package snmp

import "testing"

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
