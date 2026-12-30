package fleet

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/liveassistant/network-agent/collector"
)

func TestIsolationExpiryAndProjection(t *testing.T) {
	now := time.Now().UTC()
	grant := func(id string) Grant {
		return Grant{Identity: Identity{id, "S1", "T1", "g"}, DNS: id + ".field", Sources: []string{"mic"}, Until: now.Add(time.Minute)}
	}
	reg, err := New([]Grant{grant("b"), grant("a")}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	st := collector.Status{Purpose: "field", Mode: "LIVE", Phase: "running", Heartbeat: now, Until: now.Add(time.Hour), ID: "a", Session: "S1", Trial: "T1", Graph: "g",
		Sources: []collector.State{{Source: collector.Source{ID: "mic", Kind: "snapshot", Boundary: "in", Interval: 1, Point: "A1", Verified: true, PasswordEnv: "secret", DeviceURL: "secret", File: "secret"},
			Latest: collector.Sample{Reading: collector.Reading{Observed: now, Status: "valid", Values: map[string]any{"audio_ok": true, "secret": true}, Details: map[string]string{"name": "secret"}}}}}}
	v := Project(st, now)
	data, _ := json.Marshal(v)
	if strings.Contains(string(data), "secret") {
		t.Fatal("configuration leaked")
	}
	if reg.Accept("b.field", v) != ErrDenied {
		t.Fatal("wrong peer")
	}
	for _, mutate := range []func(*Report){func(x *Report) { x.Mode = "MOCK" }, func(x *Report) { x.Purpose = "research" }, func(x *Report) { x.Trial = "T2" }, func(x *Report) { x.Graph = "g2" }, func(x *Report) { x.Sources[0].ID = "other" }, func(x *Report) { x.Sources[0].Values["extra"] = true }, func(x *Report) { x.Heartbeat = now.Add(-TTL) }} {
		x := Project(st, now)
		mutate(&x)
		if reg.Accept("a.field", x) == nil {
			t.Fatal("accepted invalid report")
		}
	}
	if e := reg.Accept("a.field", v); e != nil {
		t.Fatal(e)
	}
	if reg.Accept("a.field", v) != ErrStale {
		t.Fatal("replay")
	}
	v.ID = "b"
	v.Sources[0].Values["audio_ok"] = false
	if e := reg.Accept("b.field", v); e != nil {
		t.Fatal(e)
	}
	all := reg.Statuses()
	if len(all) != 2 || all[0].Sources[0].Latest.Values["audio_ok"] != true || all[1].Sources[0].Latest.Values["audio_ok"] != false || all[0].Until != grant("a").Until {
		t.Fatal("isolation or deadline")
	}
	now = now.Add(4 * time.Second)
	if reg.Statuses()[0].Sources[0].Latest.Status != "stale" {
		t.Fatal("stale sample")
	}
	now = now.Add(11 * time.Second)
	if len(reg.Statuses()) != 0 {
		t.Fatal("expired heartbeat")
	}
}
