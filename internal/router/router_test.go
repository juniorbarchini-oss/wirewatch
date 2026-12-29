package router

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	hosts, err := parse(strings.NewReader(`[{"_id":"x","InternetGatewayDevice":{"LANDevice":{"1":{"Hosts":{"HostNumberOfEntries":{"_value":2},"Host":{
		"1":{"MACAddress":{"_value":"02:00:00:00:00:0a"},"HostName":{"_value":" Tablet "},"IPAddress":{"_value":"192.0.2.5"}},
		"2":{"MACAddress":{"_value":"02:00:00:00:00:0B"},"HostName":{"_value":""}},
		"3":{"HostName":{"_value":"no address"}}}}}}}}]`))
	if err != nil || len(hosts) != 2 {
		t.Fatal(err, hosts)
	}
	if h := hosts["02:00:00:00:00:0A"]; h.Name != "Tablet" || h.IP != "192.0.2.5" {
		t.Fatalf("%+v", h)
	}
}
