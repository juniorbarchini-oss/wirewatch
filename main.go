// Wirewatch shows the traffic of every port of a managed switch, live.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/juniorbarchini-oss/wirewatch/internal/alerts"
	"github.com/juniorbarchini-oss/wirewatch/internal/config"
	"github.com/juniorbarchini-oss/wirewatch/internal/demo"
	"github.com/juniorbarchini-oss/wirewatch/internal/logs"
	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
	"github.com/juniorbarchini-oss/wirewatch/internal/router"
	"github.com/juniorbarchini-oss/wirewatch/internal/server"
	"github.com/juniorbarchini-oss/wirewatch/internal/snmp"
	"github.com/juniorbarchini-oss/wirewatch/internal/store"
)

const version = "0.4.0"

//go:embed web
var web embed.FS

func main() {
	path := flag.String("config", "/data/config.json", "settings file")
	simulated := flag.Bool("demo", false, "show a simulated switch")
	show := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *show {
		fmt.Println(version)
		return
	}

	c, err := config.Load(*path)
	waiting := errors.Is(err, config.ErrNotConfigured)
	if err != nil && !waiting {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var source monitor.Source = snmp.New(c.Switch)
	if *simulated {
		source, waiting = demo.New(), false
	}
	db, err := open(*path, c.Timezone, *simulated)
	m := monitor.New(source, time.Duration(c.Interval)*time.Second, version, *simulated)
	if err != nil {
		m.Warn("There is no history: " + err.Error())
	} else {
		m.Keep(db)
	}
	hosts := demo.Hosts
	if !*simulated {
		hosts = follow(ctx, c.HostsURL)
	}
	if c.Alerts.Webhook != "" && len(c.Alerts.Ports) > 0 && !waiting && !*simulated {
		place, _ := time.LoadLocation(c.Timezone) // Load checked it
		a := alerts.New(c.Alerts, filepath.Join(filepath.Dir(*path), "alerts.json"), place, time.Now())
		told := make(chan struct{})
		go func() {
			defer close(told)
			a.Run(ctx, m.State)
		}()
		defer func() { <-told }()
	}
	var received *logs.Receiver
	kept := make(chan struct{})
	if db != nil && (c.Logs.Listen != "" || *simulated) {
		received = logs.New(c.Logs, c.Switch.Address, db)
		if !waiting && !*simulated {
			go func() {
				defer close(kept)
				received.Run(ctx)
			}()
		}
	}
	if received == nil || waiting || *simulated {
		close(kept)
	}
	done := make(chan struct{})
	if waiting {
		close(done)
		m.Fail("No switch configured yet: write " + *path + " and restart")
	} else {
		go func() {
			defer close(done)
			m.Run(ctx)
		}()
	}

	files, err := fs.Sub(web, "web")
	if err != nil {
		log.Fatal(err)
	}
	s := &http.Server{Addr: c.Listen, Handler: server.New(m, db, hosts, received, files), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		s.Close()
	}()
	log.Printf("Wirewatch %s on %s, a reading every %d s", version, c.Listen, c.Interval)
	if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
	<-kept // the last lines have to be written before the database closes
	if db != nil {
		if err := db.Close(); err != nil {
			log.Print(err)
		}
	}
}

// open keeps the database beside the settings, or in memory for the simulated switch.
func open(config, zone string, simulated bool) (*store.Store, error) {
	place, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	if !simulated {
		return store.Open(filepath.Join(filepath.Dir(config), "wirewatch.db"), place)
	}
	db, err := store.Open(":memory:", place)
	if err != nil {
		return nil, err
	}
	return db, demo.Fill(db)
}

// follow asks the router for its clients every 5 minutes and keeps the last good answer.
func follow(ctx context.Context, url string) func() map[string]router.Host {
	var known atomic.Pointer[map[string]router.Host]
	known.Store(&map[string]router.Host{})
	if url != "" {
		go func() {
			for {
				if hosts, err := router.Hosts(ctx, url); err != nil {
					log.Printf("asking for the names of the router failed: %v", err)
				} else {
					known.Store(&hosts)
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(5 * time.Minute):
				}
			}
		}()
	}
	return func() map[string]router.Host { return *known.Load() }
}
