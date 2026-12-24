package collector

import (
	"context"
	"encoding/json"
	"math"
	"net"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/liveassistant/network-agent/network"
)

type egress struct {
	base
	s             Source
	selected      func(string) bool
	manager       network.InterfaceManager
	routes        network.RouteManager
	rx, tx        rate
	previousRoute string
}

func newNetwork(s Source, selected func(string) bool) *egress {
	units := map[string]string{"interface_up": "boolean", "rx_bytes": "bytes", "tx_bytes": "bytes", "rx_packets": "packets", "tx_packets": "packets", "rx_errors": "count", "tx_errors": "count", "rx_bps": "bps", "tx_bps": "bps", "sample_interval_ms": "ms"}
	if s.Kind == "network" {
		units["route_changed"] = "boolean"
	}
	if runtime.GOOS == "linux" {
		units["tx_dropped"] = "count"
	}
	if s.Kind == "gateway" {
		units["backlog_bytes"] = "bytes"
		units["queue_drops"] = "count"
		units["overlimits"] = "count"
	}
	iface := network.SystemInterfaceManager{}
	return &egress{base: base{units}, s: s, selected: selected, manager: iface, routes: network.SystemRouteManager{Interfaces: iface}}
}

func (a *egress) Poll(ctx context.Context) Reading {
	s := a.s
	oldRX, oldTX := a.rx, a.tx
	a.rx, a.tx = rate{}, rate{}
	previous := a.previousRoute
	a.previousRoute = ""
	if !a.selected(s.Interface) {
		return failure("unknown")
	}
	if s.Kind == "network" {
		route, err := a.routes.BestRoute(ctx, s.Target)
		if err != nil || route == nil || route.InterfaceID == "" {
			return Reading{Status: "unknown", Binding: "route_unverified"}
		}
		a.previousRoute = route.InterfaceID + "|" + route.Source
		if route.InterfaceID != s.Interface {
			return Reading{Status: "unknown", Binding: "route_unverified", RouteInterface: route.InterfaceID}
		}
	}
	i, err := a.manager.GetInterface(s.Interface)
	if err != nil {
		return failure("unavailable")
	}
	now := time.Now()
	r := Reading{Status: "valid", Values: map[string]any{"interface_up": i.Status == "connected"}, Missing: map[string]string{}, Binding: "verified", Observed: now.UTC()}
	if s.Kind == "network" {
		r.RouteInterface = s.Interface
		if previous != "" {
			r.Values["route_changed"] = previous != a.previousRoute
		} else {
			r.Missing["route_changed"] = "unknown"
		}
	}
	if i.Status != "connected" {
		return r
	}
	if !i.CountersValid {
		for k := range a.units {
			if k != "interface_up" && k != "route_changed" {
				r.Missing[k] = "invalid"
			}
		}
		return r
	}
	v := r.Values
	v["rx_bytes"], v["tx_bytes"] = i.RXBytes, i.TXBytes
	v["rx_packets"], v["tx_packets"] = i.RXPackets, i.TXPackets
	v["rx_errors"], v["tx_errors"] = i.RXErrors, i.TXErrors
	if i.TXDropped != nil {
		v["tx_dropped"] = *i.TXDropped
	}
	key := i.ID + "." + strconv.Itoa(i.Index) + "." + i.MACAddress + "." + a.previousRoute
	limit := time.Duration(3*s.Interval) * time.Second
	if !oldTX.at.IsZero() {
		v["sample_interval_ms"] = now.Sub(oldTX.at).Milliseconds()
	} else {
		r.Missing["sample_interval_ms"] = "unknown"
	}
	if speed, ok := oldRX.next(now, i.RXBytes, key, limit); ok {
		v["rx_bps"] = speed
	} else {
		r.Missing["rx_bps"] = "unknown"
	}
	if speed, ok := oldTX.next(now, i.TXBytes, key, limit); ok {
		v["tx_bps"] = speed
	} else {
		r.Missing["tx_bps"] = "unknown"
	}
	a.rx, a.tx = oldRX, oldTX
	if s.Kind == "gateway" && runtime.GOOS == "linux" {
		out, e := exec.CommandContext(ctx, "tc", "-s", "-j", "qdisc", "show", "dev", s.Interface).Output()
		if e == nil {
			addQueue(out, v)
		}
	}
	return r
}

func addQueue(data []byte, v map[string]any) {
	var rows []struct {
		Root                       bool
		Backlog, Drops, Overlimits *uint64
	}
	if json.Unmarshal(data, &rows) != nil {
		return
	}
	for _, q := range rows {
		if !q.Root {
			continue
		}
		if q.Backlog != nil {
			v["backlog_bytes"] = *q.Backlog
		}
		if q.Drops != nil {
			v["queue_drops"] = *q.Drops
		}
		if q.Overlimits != nil {
			v["overlimits"] = *q.Overlimits
		}
		return
	}
}

// One authorized IPv4 echo per poll. Timeouts count only if ping confirms transmission.
type pingAdapter struct {
	base
	s        Source
	selected func(string) bool
	window   []float64
}

var echoTime = regexp.MustCompile(`time[=<]([0-9.]+) *ms`)

func (p *pingAdapter) Poll(ctx context.Context) Reading {
	s := p.s
	if !p.selected(s.Interface) {
		p.window = nil
		return failure("unknown")
	}
	if _, err := net.InterfaceByName(s.Interface); err != nil {
		return failure("unavailable")
	}
	args := []string{"-n", "-c", "1", "-I", s.Interface, "-W", "1", s.Target}
	if runtime.GOOS == "darwin" {
		args = []string{"-n", "-c", "1", "-b", s.Interface, "-W", "700", "-t", "1", s.Target}
	}
	cmd := exec.CommandContext(ctx, "ping", args...)
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	data, _ := cmd.Output()
	out := string(data)
	if !strings.Contains(out, "1 packets transmitted") && !strings.Contains(out, "1 packet transmitted") {
		return failure("invalid")
	}
	v := map[string]any{}
	ms := -1.0
	if m := echoTime.FindStringSubmatch(out); m != nil {
		var err error
		ms, err = strconv.ParseFloat(m[1], 64)
		if err != nil {
			return failure("invalid")
		}
		v["probe_rtt_ms"] = ms
	} else if !strings.Contains(out, "100% packet loss") && !strings.Contains(out, "100.0% packet loss") {
		return failure("invalid")
	}
	p.window = append(p.window, ms)
	if len(p.window) > 30 {
		p.window = p.window[1:]
	}
	lost, pairs := 0, 0
	var sum float64
	for i, x := range p.window {
		if x < 0 {
			lost++
		} else if i > 0 && p.window[i-1] >= 0 {
			pairs++
			sum += math.Abs(x - p.window[i-1])
		}
	}
	if pairs > 0 {
		v["probe_jitter_ms"] = sum / float64(pairs)
	}
	v["probe_loss_pct"] = 100 * float64(lost) / float64(len(p.window))
	v["probe_samples"] = len(p.window)
	return Reading{Values: v, Status: "valid", Binding: "probe_only"}
}
