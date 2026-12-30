package api

import (
	"strings"
	"testing"
	"time"

	"github.com/liveassistant/network-agent/collector"
)

type statuses []collector.Status

func (s statuses) Statuses() []collector.Status { return s }

func TestRemoteViews(t *testing.T) {
	s := newTestServer(t)
	a := collector.Status{ID: "a", Mode: "LIVE", Purpose: "field", Phase: "running", Until: time.Now().Add(time.Hour), Sources: []collector.State{{Source: collector.Source{ID: "mic", Point: "A1"}}}}
	b := a
	b.ID = "b"
	s.Remote = statuses{a, b}
	if len(s.fieldAgents(false)) != 2 || len(s.withRemote([]collector.Status{a})) != 2 {
		t.Fatal("incorrect grouping")
	}
	for path, code := range map[string]int{"agents": 200, "agents/b": 200, "devices/mic": 409, "devices/mic?collector_id=b": 200, "devices/mic?collector_id=c": 404} {
		w := call(s, "GET", path, "")
		if w.Code != code {
			t.Fatal(path, w.Code)
		}
		if path == "agents" && !strings.Contains(w.Body.String(), `"collector_id":"b"`) {
			t.Fatal("not merged")
		}
	}
}
