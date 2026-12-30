package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/internal/field"
	"github.com/liveassistant/network-agent/ipam"
)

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
	var out field.Summary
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
