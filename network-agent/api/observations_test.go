package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/liveassistant/network-agent/collector"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func call(s *Server, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1/api/v1/"+path, strings.NewReader(body))
	r.Header.Set("X-LiveAssistant-Token", s.Token)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestTrialProxyIsReadOnlyAndDropsCredentials(t *testing.T) {
	s := newTestServer(t)
	old := evidenceClient
	defer func() { evidenceClient = old }()
	count := 0
	evidenceClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		count++
		if r.URL.Host != "127.0.0.1:17891" || r.Header.Get("X-LiveAssistant-Token") != "" || r.Method != "GET" {
			t.Fatal("bad proxy request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"items":[false,null]}`))}, nil
	})}
	for _, path := range []string{"trials", "trials/T001", "trials/T001/evidence?points=A2,P2"} {
		w := call(s, "GET", path, "")
		if w.Code != 200 || w.Body.String() != `{"items":[false,null]}` {
			t.Fatal(w)
		}
	}
	for _, path := range []string{"trials/T001/clip", "trials/T001/assessment/extra", "trials/truth_private", "trials/T1%2Fevidence"} {
		if w := call(s, "GET", path, ""); w.Code != 404 {
			t.Fatal(w)
		}
	}
	if call(s, "POST", "trials", "").Code != 405 || count != 3 {
		t.Fatal("unexpected forwarding")
	}
}

func TestTCPAuthorizationAndSelection(t *testing.T) {
	s := newTestServer(t)
	body := `{"interface_id":"en0","address":"192.0.2.1:443"}`
	if call(s, "POST", "network/connectivity", body).Code != 403 {
		t.Fatal("missing grant")
	}
	s.Allowed = map[string]bool{"192.0.2.1:443": true}
	s.AuthorizedUntil = time.Now().Add(time.Minute)
	if call(s, "POST", "network/connectivity", body).Code != 200 {
		t.Fatal("authorized probe rejected")
	}
	if call(s, "POST", "network/connectivity", body).Code != 429 {
		t.Fatal("rate limit missing")
	}
	if w := call(s, "PUT", "network/selection", `{"interface_ids":["en0"]}`); w.Code != 200 || s.Snapshot.Selected("en1") {
		t.Fatal(w)
	}
}

func TestStatusRoutes(t *testing.T) {
	s := newTestServer(t)
	c, err := collector.Load("../config/mock.json")
	if err != nil {
		t.Fatal(err)
	}
	s.Collector = collector.New(c, s.Selected)
	for _, path := range []string{"agents", "agents/demo01", "agents/demo01/capabilities", "devices", "devices/uplink", "resources", "network/metrics", "network/bindings", "encoder/status", "topology"} {
		w := call(s, "GET", path, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"mode":"MOCK"`) {
			t.Fatal(path, w)
		}
	}
	if call(s, "GET", "devices/absent", "").Code != 404 {
		t.Fatal("unknown device")
	}
}
