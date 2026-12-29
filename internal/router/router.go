// Package router asks the home router who its clients are, through a TR-069 server with the API of GenieACS.
package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Host struct {
	Name string
	IP   string
}

// Hosts returns the clients the router knows, by MAC address in capitals.
func Hosts(ctx context.Context, base string) (map[string]Host, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/devices/?projection=InternetGatewayDevice.LANDevice", nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the router server answered %s", res.Status)
	}
	return parse(io.LimitReader(res.Body, 8<<20))
}

func parse(r io.Reader) (map[string]Host, error) {
	var tree any
	if err := json.NewDecoder(r).Decode(&tree); err != nil {
		return nil, err
	}
	hosts := map[string]Host{}
	walk(tree, hosts)
	return hosts, nil
}

// walk looks for anything with a MACAddress and a HostName, wherever the router puts it.
func walk(node any, hosts map[string]Host) {
	switch n := node.(type) {
	case []any:
		for _, child := range n {
			walk(child, hosts)
		}
	case map[string]any:
		get := func(key string) string {
			m, _ := n[key].(map[string]any)
			s, _ := m["_value"].(string)
			return strings.TrimSpace(s)
		}
		if _, isHost := n["HostName"]; isHost {
			if mac := strings.ToUpper(get("MACAddress")); mac != "" {
				hosts[mac] = Host{get("HostName"), get("IPAddress")}
			}
			return
		}
		for _, child := range n {
			walk(child, hosts)
		}
	}
}
