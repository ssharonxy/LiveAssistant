package field

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/ipam"
)

func TestProgramChecksAndIsolation(t *testing.T) {
	now := time.Now().UTC()
	db := ipam.State{}
	plan := ipam.Empty()
	for i := range 12 {
		id := fmt.Sprintf("device%d", i)
		address := fmt.Sprintf("192.168.10.%d", 30+i)
		p := ipam.Port{Device: id, ID: "LAN", Name: id, Mode: "static", IP: address}
		plan.Ports = append(plan.Ports, p)
		if i == 1 {
			address = "192.168.10.55"
		}
		d := ipam.Device{ID: id, Name: id, Use: "摄像机", Ports: []ipam.Jack{{ID: "LAN", Mode: "static", Observed: address, At: now.Format(time.RFC3339), Source: "人工"}}}
		if i == 10 {
			d.Use = "编码"
		}
		if i == 11 {
			d.Use = "返看"
		}
		db.Inventory = append(db.Inventory, d)
	}
	db.History = []ipam.Version{{Plan: plan, Revision: 2}}
	b := ipam.Binding{Program: "main", Stage: "encoding", Port: "device10:LAN", Collector: "agent", Session: "s1", Trial: "T001", Source: "enc", Graph: "g", Expected: "en0", Start: now.Add(-time.Minute), Until: now.Add(time.Hour)}
	db.Field.Bindings = []ipam.Binding{b}
	a := collector.Status{Purpose: "field", Mode: "LIVE", ID: b.Collector, Session: b.Session, Trial: b.Trial, Graph: b.Graph, Phase: "running", Until: b.Until, Heartbeat: now}
	src := collector.State{Source: collector.Source{Verified: true, ID: b.Source, Kind: "encoder", Point: "D1", Interval: 1}}
	src.Latest.Reading = collector.Reading{ApplicationInterface: "en1", Status: "valid", Observed: now, Values: map[string]any{"outputActive": true}}
	a.Sources = []collector.State{src}
	check := func(agent collector.Status, at time.Time, n, bad, pending int) {
		t.Helper()
		mock := agent
		mock.Mode = "MOCK"
		result := Evaluate(db, "main", []collector.Status{mock, agent}, at)
		if result.Counts[Good] != n || result.Counts[Unknown] != pending || result.Counts[Trouble] != bad || len(result.Devices) != 12 {
			t.Fatal(result.Counts, result.Findings)
		}
	}
	check(a, now, 9, 2, 1)
	db.Inventory[1].Ports[0].Observed = plan.Ports[1].IP
	check(a, now, 10, 1, 1)
	check(a, now.Add(5*time.Second), 10, 0, 2)
	for _, change := range []func(*collector.Status){
		func(a *collector.Status) { a.Purpose = "research" },
		func(a *collector.Status) { a.Mode = "REPLAY" },
		func(a *collector.Status) { a.Session = "other" },
		func(a *collector.Status) { a.Graph = "new" },
		func(a *collector.Status) { a.Phase = "sealed" },
		func(a *collector.Status) { a.Until = now },
	} {
		other := a
		change(&other)
		check(other, now, 10, 0, 2)
	}
	a.Sources[0].Latest.ApplicationInterface = ""
	a.Sources[0].Latest.RouteInterface = "en1"
	check(a, now, 10, 0, 2)
	a.Sources[0].Latest.ApplicationInterface = "en0"
	check(a, now, 11, 0, 1)
	check(a, now.Add(9*time.Hour), 0, 0, 12)
	if Evaluate(db, "other", []collector.Status{a}, now).Counts[Good] != 10 {
		t.Fatal("foreign program evidence")
	}
}

func TestAddressConfigurationDifferences(t *testing.T) {
	now := time.Now()
	p := ipam.Port{ID: "LAN", Mode: "static", IP: "192.168.10.30"}
	s := ipam.Subnet{CIDR: "192.168.10.0/24", Site: "local", Scope: "main", Gateway: "192.168.10.1"}
	j := ipam.Jack{Mode: "static", Observed: p.IP, At: now.Format(time.RFC3339), Source: "人工", Mask: "255.255.0.0", Gateway: "192.168.10.2", Scope: "local:other"}
	f := addressFinding(Finding{}, j, p, s, now)
	if f.Status != Trouble || !strings.Contains(f.Reason, "掩码") || !strings.Contains(f.Reason, "网关") || !strings.Contains(f.Reason, "地址域") {
		t.Fatal(f)
	}
	j.Mask = "255.255.255.0"
	j.Gateway = s.Gateway
	j.Scope = "local:main"
	if f = addressFinding(Finding{}, j, p, s, now); f.Status != Good {
		t.Fatal(f)
	}
}
