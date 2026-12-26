//go:build integration

package collector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Loopback only. No credentials, device commands or real encoder required.
func TestOBSReadOnly(t *testing.T) {
	t.Setenv("TEST_OBS_SECRET", "test")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.Close()
		ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		ws.WriteMessage(websocket.TextMessage, []byte(`{"op":0,"d":{"authentication":{"challenge":"C","salt":"S"}}}`))
		var identify struct {
			Op int
			D  struct {
				Authentication     string
				EventSubscriptions int
			}
		}
		if ws.ReadJSON(&identify) != nil || identify.Op != 1 || identify.D.Authentication != obsHash(obsHash("testS")+"C") || identify.D.EventSubscriptions != 0 {
			t.Error("unexpected identify")
			return
		}
		ws.WriteMessage(websocket.TextMessage, []byte(`{"op":2}`))
		for i := 0; i < 2; i++ {
			var req struct {
				Op int
				D  struct{ RequestType string }
			}
			if ws.ReadJSON(&req) != nil || req.Op != 6 || req.D.RequestType != "GetStreamStatus" {
				t.Error("unexpected request")
				return
			}
			ws.WriteMessage(websocket.TextMessage, []byte(`{"op":7,"d":{"requestType":"GetStreamStatus","requestId":"sample","requestStatus":{"result":true},"responseData":{"outputActive":true,"outputReconnecting":false,"outputBytes":9007199254740993,"outputDuration":1200,"outputCongestion":0.25}}}`))
		}
	}))
	defer server.Close()
	a := newOBS(Source{URL: "ws" + strings.TrimPrefix(server.URL, "http"), PasswordEnv: "TEST_OBS_SECRET", Interval: 1})
	defer a.Close()
	r := a.Poll(context.Background())
	if r.Status != "valid" || r.Values["outputBytes"] != uint64(9007199254740993) || r.Values["send_bps"] != nil {
		t.Fatal(r)
	}
	if v := a.Poll(context.Background()); v.Values["send_bps"] != float64(0) {
		t.Fatal(v)
	}
	if v := a.Poll(context.Background()); v.Status != "invalid" || a.conn != nil {
		t.Fatal(v)
	}
}

func TestLocalCounters(t *testing.T) {
	name := "lo"
	if runtime.GOOS == "darwin" {
		name = "lo0"
	}
	a := newNetwork(Source{Kind: "network", Target: "127.0.0.1", Interface: name, Interval: 1}, func(string) bool { return true })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := a.Poll(ctx)
	if r.Status != "valid" || r.Values["tx_bytes"] == nil {
		t.Fatal(r.Status, r.Missing)
	}
	if r = a.Poll(ctx); r.Values["tx_bps"] == nil {
		t.Fatal("no rate", r.Status, r.Missing)
	}
}

func TestLocalResources(t *testing.T) {
	h := newHost(t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	v := h.Poll(ctx).Values
	for k := range v {
		t.Log("available", k)
	}
	if v["disk_free_bytes"] == nil || runtime.GOOS == "darwin" && v["cpu_busy_pct"] == nil {
		t.Error("missing local counters")
	}
}
