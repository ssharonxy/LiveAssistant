package api

import (
	"encoding/json"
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
		result := evaluate(db, "main", []collector.Status{mock, agent}, at)
		if result.Counts[good] != n || result.Counts[unknown] != pending || result.Counts[trouble] != bad || len(result.Devices) != 12 {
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
	if evaluate(db, "other", []collector.Status{a}, now).Counts[good] != 10 {
		t.Fatal("foreign program evidence")
	}
}

func TestFieldRecordsAndInventory(t *testing.T) {
	s := newTestServer(t)
	a, _ := s.IPAM.SaveActivity("", "同名", false)
	b, _ := s.IPAM.SaveActivity("", "同名", false)
	run := func(method, path, body, id string, want int) string {
		t.Helper()
		w := call(s, method, path+"?activity_id="+id, body)
		if w.Code != want {
			t.Fatalf("%s: %d, %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	inventory := `{"base_revision":0,"devices":[{"device_id":"cam","name":"摄像机","use":"摄像机","ports":[{"port_id":"LAN","mode":"static"},{"port_id":"A","mode":"none"}]}]}`
	run("PUT", "ipam/inventory", inventory, a.ID, 200)
	run("PUT", "ipam/inventory", inventory, a.ID, 409)
	run("PUT", "ipam/links", `{"base_revision":1,"action":"add","link":{"from":"cam:A","to":"foreign:A","program_id":"main","kind":"video","start":"2026-01-01T00:00:00Z","evidence":"manual","role":"主"}}`, a.ID, 422)
	run("POST", "field/checks", `{"base_revision":1,"version":0,"port_keys":[]}`, a.ID, 400)
	run("POST", "field/checks", `{"base_revision":1,"version":1}`, a.ID, 409)
	run("POST", "field/checks", `{"base_revision":1,"version":0,"port_keys":["x:LAN"]}`, a.ID, 422)
	var out summary
	body := run("POST", "field/checks", `{"base_revision":1,"version":0,"port_keys":["cam:LAN"]}`, a.ID, 200)
	if json.Unmarshal([]byte(body), &out) != nil || out.Last == nil || len(out.Last.Results) != 1 {
		t.Fatal(body)
	}
	review := fmt.Sprintf(`{"base_revision":1,"version":0,"check_id":"%s","issue_id":"cam:LAN/address","author":"A","note":"已处理"}`, out.Last.ID)
	run("POST", "field/reviews", review, a.ID, 200)
	run("POST", "field/reviews", strings.Replace(review, "revision\":1", "revision\":0", 1), b.ID, 404)
	if strings.Contains(run("GET", "records", "", b.ID, 200), "已处理") {
		t.Fatal("records leaked")
	}
	if !strings.Contains(run("GET", "field/issues", "", a.ID, 200), "已处理") {
		t.Fatal("missing history")
	}
	if !strings.Contains(run("GET", "field/summary", "", a.ID, 200), `"待核实":1`) {
		t.Fatal("manual note changed verdict")
	}
}
func TestExplicitSelectionMode(t *testing.T) {
	s := newTestServer(t)
	for _, v := range []struct {
		body string
		code int
		all  bool
	}{
		{`{"mode":"specified","interface_ids":["en0"]}`, 200, false},
		{`{"mode":"specified","interface_ids":[]}`, 400, false},
		{`{"interface_ids":[]}`, 400, false},
		{`{"mode":"all","interface_ids":["en0"]}`, 400, false},
		{`{"mode":"all","interface_ids":[]}`, 200, true},
	} {
		if w := call(s, "PUT", "network/selection", v.body); w.Code != v.code || s.Selected("new") != v.all {
			t.Fatal(v, w)
		}
	}
}

func TestExplicitFieldSourceLifecycle(t *testing.T) {
	s := newTestServer(t)
	a, _ := s.IPAM.SaveActivity("", "录制", false)
	put := func(path, body string, want int) string {
		t.Helper()
		w := call(s, "PUT", "ipam/"+path+"?activity_id="+a.ID, body)
		if w.Code != want {
			t.Fatalf("got %d: %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	put("inventory", `{"base_revision":0,"devices":[{"device_id":"cam","name":"机位","use":"摄像机","ports":[{"port_id":"A","mode":"none"}]}]}`, 200)
	config := collector.Config{Mode: "LIVE", Session: "S", Trial: "T1", Graph: "g", ID: "a", Expires: time.Now().Add(time.Hour), Sources: []collector.Source{{ID: "src", Point: "V1", Verified: true, Kind: "snapshot", Interval: 1}}}
	bind := `{"action":"bind","base_revision":1,"binding":{"program_id":"main","port":"cam:A","stage":"production","session_id":"S","trial_id":"T1","collector_id":"a","source_id":"src","graph_rev":"g"}}`
	s.Collector = collector.New(config, s.Selected)
	put("links", bind, 422)
	config.Purpose = "field"
	s.Collector = collector.New(config, s.Selected)
	var v ipam.Relations
	if json.Unmarshal([]byte(put("links", bind, 200)), &v) != nil || len(v.Bindings) != 1 {
		t.Fatal(v)
	}
	put("inventory", `{"base_revision":2,"devices":[]}`, 422)
	data, _ := json.Marshal(v.Bindings[0])
	put("links", fmt.Sprintf(`{"base_revision":2,"action":"unbind","binding":%s}`, data), 200)
	if s.Collector.Status().Phase != "ready" {
		t.Fatal("binding changed collection state")
	}
	put("inventory", `{"base_revision":3,"devices":[]}`, 200)
}

func TestAddressConfigurationDifferences(t *testing.T) {
	now := time.Now()
	p := ipam.Port{ID: "LAN", Mode: "static", IP: "192.168.10.30"}
	s := ipam.Subnet{CIDR: "192.168.10.0/24", Site: "local", Scope: "main", Gateway: "192.168.10.1"}
	j := ipam.Jack{Mode: "static", Observed: p.IP, At: now.Format(time.RFC3339), Source: "人工", Mask: "255.255.0.0", Gateway: "192.168.10.2", Scope: "local:other"}
	f := addressFinding(finding{}, j, p, s, now)
	if f.Status != trouble || !strings.Contains(f.Reason, "掩码") || !strings.Contains(f.Reason, "网关") || !strings.Contains(f.Reason, "地址域") {
		t.Fatal(f)
	}
	j.Mask = "255.255.255.0"
	j.Gateway = s.Gateway
	j.Scope = "local:main"
	if f = addressFinding(finding{}, j, p, s, now); f.Status != good {
		t.Fatal(f)
	}
}
