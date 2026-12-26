package collector

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/liveassistant/network-agent/network"
)

func TestRateActualIntervalResetAndGap(t *testing.T) {
	now := time.Now()
	var r rate
	for _, tc := range []struct {
		sec   int
		n     uint64
		key   string
		want  float64
		valid bool
	}{
		{0, 0, "en1", 0, false}, {2, 100, "en1", 400, true}, {3, 100, "en1", 0, true}, {4, 20, "en1", 0, false}, {5, 30, "en0", 0, false}, {11, 50, "en0", 0, false},
	} {
		if speed, ok := r.next(now.Add(time.Second*time.Duration(tc.sec)), tc.n, tc.key, 3*time.Second); speed != tc.want || ok != tc.valid {
			t.Errorf("at %d got %f %v", tc.sec, speed, ok)
		}
	}
}

type fakeNet struct {
	network.InterfaceManager
	network.RouteManager
	item  network.NetworkInterfaceInfo
	route string
}

func (f *fakeNet) GetInterface(_ string) (*network.NetworkInterfaceInfo, error) { return &f.item, nil }

func (f *fakeNet) BestRoute(context.Context, string) (*network.RouteInfo, error) {
	return &network.RouteInfo{InterfaceID: f.route}, nil
}

func TestEgressCounterValidityAndRouteSwitch(t *testing.T) {
	enabled := true
	a := newNetwork(Source{Kind: "network", Interface: "en0", Interval: 1}, func(string) bool { return enabled })
	f := &fakeNet{item: network.NetworkInterfaceInfo{ID: "en0", Status: "connected"}, route: "en0"}
	a.manager, a.routes = f, f
	poll := func() Reading { return a.Poll(context.Background()) }
	if r := poll(); r.Values["tx_bytes"] != nil || r.Missing["tx_bytes"] != "invalid" {
		t.Fatal(r)
	}
	f.item.CountersValid = true
	if r := poll(); r.Values["tx_bytes"] != uint64(0) || r.Values["tx_bps"] != nil {
		t.Fatal(r)
	}
	f.route = "en1"
	if r := poll(); r.Status != "unknown" || r.Values["tx_bytes"] != nil {
		t.Fatal(r)
	}
	f.route = "en0"
	if r := poll(); r.Values["tx_bps"] != nil {
		t.Fatal("rate crossed route change")
	}
	enabled = false
	if r := poll(); r.Status != "unknown" {
		t.Fatal(r)
	}
}

func TestQueueRootOnly(t *testing.T) {
	values := map[string]any{}
	addQueue([]byte(`[{"drops":55},{"root":true,"backlog":0,"drops":2}]`), values)
	if values["queue_drops"] != uint64(2) || values["backlog_bytes"] != uint64(0) || values["overlimits"] != nil {
		t.Fatal(values)
	}
}

func TestSnapshotQuality(t *testing.T) {
	path := filepath.Join(t.TempDir(), "latest.json")
	a := newAdapter(Source{ID: "mix", Kind: "dm3s", Interval: 1, File: path, Metrics: map[string]string{"level": "dBFS", "on": "boolean"}}, nil)
	poll := func() Reading { return a.Poll(context.Background()) }
	if r := poll(); r.Status != "unavailable" {
		t.Fatal(r)
	}
	write := func(at time.Time, level string) {
		data := fmt.Sprintf(`{"source_id":"mix","observed_at":"%s","values":{"level":%s,"on":false,"extra":10}}`, at.UTC().Format(time.RFC3339Nano), level)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(time.Now().Add(-time.Minute), "0")
	if r := poll(); r.Status != "stale" || len(r.Values) != 0 {
		t.Fatal(r)
	}
	write(time.Now(), "-24.8")
	if r := poll(); r.Status != "valid" || r.Values["level"] != -24.8 || r.Values["on"] != false || len(r.Values) != 2 {
		t.Fatal(r)
	}
	write(time.Now(), `"loud"`)
	if r := poll(); r.Status != "invalid" {
		t.Fatal(r)
	}
}

func TestConfigRejectsMixedModesAndExpiredAccess(t *testing.T) {
	c, e := Load("../config/mock.json")
	if e != nil {
		t.Fatal(e)
	}
	c.Sources[0].Kind = "network"
	c.Sources[0].Interface = "en0"
	c.Sources[0].Target = "192.0.2.1"
	if c.validate() == nil {
		t.Fatal("real input in MOCK")
	}
	c.Mode = "LIVE"
	c.Sources = c.Sources[:1]
	if c.validate() == nil {
		t.Fatal("missing expiry accepted")
	}
	c.Expires = time.Now().Add(time.Minute)
	if e := c.validate(); e != nil {
		t.Fatal(e)
	}
	c.Trial = "../T1"
	if c.validate() == nil {
		t.Fatal("unsafe trial accepted")
	}
}

func TestRecordSealAndNoOverwrite(t *testing.T) {
	c, e := Load("../config/mock.json")
	if e != nil {
		t.Fatal(e)
	}
	c.Root = t.TempDir()
	m := New(c, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx) }()
	for ctx.Err() == nil {
		st := m.Status()
		all := true
		for _, s := range st.Sources {
			if s.Samples == 0 {
				all = false
			}
		}
		if all {
			break
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	st := m.Status()
	if st.Phase != "sealed" || st.Sources[4].Latest.Status != "unknown" || st.Sources[4].LastValid != nil {
		t.Fatal(st)
	}
	dir := filepath.Join(c.Root, c.Mode, c.Session, c.Trial, c.ID)
	b, err := os.ReadFile(filepath.Join(dir, "checksums.json"))
	if err != nil {
		t.Fatal(err)
	}
	var sums map[string]string
	if json.Unmarshal(b, &sums) != nil || len(sums) != 4 {
		t.Fatalf("bad seal %s", b)
	}
	for name, sum := range sums {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != sum {
			t.Error(name)
		}
	}
	if New(c, nil).Run(context.Background()) == nil {
		t.Fatal("trial overwritten")
	}
}

func TestRotationPreservesSealedSegments(t *testing.T) {
	c, _ := Load("../config/mock.json")
	c.Root = t.TempDir()
	a, e := begin(c, nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, sec := range []int{0, 59, 60} {
		if e = a.append("samples", time.Duration(sec)*time.Second, sec); e != nil {
			t.Fatal(e)
		}
	}
	b, e := os.ReadFile(filepath.Join(a.dir, "samples-000000.jsonl"))
	if e != nil || string(b) != "0\n59\n" {
		t.Fatal(string(b), e)
	}
	if e = a.seal(nil, os.ErrInvalid); e == nil {
		t.Fatal("partial trial sealed")
	}
	if _, e = os.Stat(filepath.Join(a.dir, "checksums.json")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
