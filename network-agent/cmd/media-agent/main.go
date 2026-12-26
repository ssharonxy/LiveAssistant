package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/liveassistant/network-agent/media"
)

func main() {
	path := flag.String("config", "", "authorized media configuration")
	check := flag.Bool("check", false, "validate only")
	flag.Parse()
	c, e := media.Load(*path)
	if e != nil {
		log.Fatal(e)
	}
	if *check {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if e = c.Run(ctx); e != nil {
		log.Fatal(e)
	}
	log.Print("sealed ", c.Trial, " / ", c.Collector, "; inspect media.json for unavailable sources")
}
