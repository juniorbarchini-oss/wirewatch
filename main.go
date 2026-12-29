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
	"syscall"
	"time"

	"github.com/juniorbarchini-oss/wirewatch/internal/config"
	"github.com/juniorbarchini-oss/wirewatch/internal/demo"
	"github.com/juniorbarchini-oss/wirewatch/internal/monitor"
	"github.com/juniorbarchini-oss/wirewatch/internal/server"
	"github.com/juniorbarchini-oss/wirewatch/internal/snmp"
)

const version = "0.1.0"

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
	m := monitor.New(source, time.Duration(c.Interval)*time.Second, version, *simulated)
	if waiting {
		m.Fail("No switch configured yet: write " + *path + " and restart")
	} else {
		go m.Run(ctx)
	}

	files, err := fs.Sub(web, "web")
	if err != nil {
		log.Fatal(err)
	}
	s := &http.Server{Addr: c.Listen, Handler: server.New(m, files), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		s.Close()
	}()
	log.Printf("Wirewatch %s on %s, a reading every %d s", version, c.Listen, c.Interval)
	if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
