// Package config reads the settings file, which also holds the SNMP secrets.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/alerts"
	"github.com/juniorbarchini-oss/wirewatch/internal/logs"
)

type Switch struct {
	Address  string `json:"address"`
	Port     uint16 `json:"port"`
	User     string `json:"user"`
	AuthPass string `json:"auth_password"`
	PrivPass string `json:"priv_password"`
}

type Config struct {
	Listen   string `json:"listen"`
	Interval int    `json:"interval"`  // seconds between readings
	Timezone string `json:"timezone"`  // when a day starts, such as America/Asuncion
	HostsURL string `json:"hosts_url"` // where to ask for the names the router knows
	Switch   Switch `json:"switch"`

	Alerts alerts.Config `json:"alerts"`
	Logs   logs.Config   `json:"logs"`
}

// ErrNotConfigured means the program works but has no switch to read yet.
var ErrNotConfigured = errors.New("no switch configured")

// Load reads the file. Without a file, or without an address in it, it returns the defaults and ErrNotConfigured.
func Load(path string) (Config, error) {
	c := Config{Listen: ":8080", Interval: 2, Timezone: "UTC", Switch: Switch{Port: 161}}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	if err == nil {
		if err := json.Unmarshal(data, &c); err != nil {
			return c, fmt.Errorf("%s is not valid: %w", path, err)
		}
	}
	if v := os.Getenv("WIREWATCH_AUTH_PASSWORD"); v != "" {
		c.Switch.AuthPass = v
	}
	if v := os.Getenv("WIREWATCH_PRIV_PASSWORD"); v != "" {
		c.Switch.PrivPass = v
	}
	if v := os.Getenv("WIREWATCH_DISCORD_WEBHOOK"); v != "" {
		c.Alerts.Webhook = v
	}
	if c.Interval < 2 || c.Interval > 60 {
		return c, fmt.Errorf("interval must be between 2 and 60 seconds, not %d", c.Interval)
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return c, fmt.Errorf("timezone: %w", err)
	}
	if c.Switch.Address == "" {
		return c, ErrNotConfigured
	}
	if c.Switch.User == "" || c.Switch.AuthPass == "" || c.Switch.PrivPass == "" {
		return c, errors.New("the switch needs user, auth_password and priv_password")
	}
	return c, nil
}
