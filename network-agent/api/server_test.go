package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/liveassistant/network-agent/network"
	"github.com/liveassistant/network-agent/storage"
)

type testInterfaces struct {
	items []network.NetworkInterfaceInfo
}

func (m testInterfaces) GetInterfaces() ([]network.NetworkInterfaceInfo, error) { return m.items, nil }
func (m testInterfaces) GetInterface(id string) (*network.NetworkInterfaceInfo, error) {
	for _, item := range m.items {
		if item.ID == id {
			return &item, nil
		}
	}
	return nil, os.ErrNotExist
}

type testRoutes struct{}

func (testRoutes) DefaultRoute(context.Context) (*network.RouteInfo, error) {
	return &network.RouteInfo{Target: "0.0.0.0/0", InterfaceID: "en0"}, nil
}
func (testRoutes) BestRoute(context.Context, string) (*network.RouteInfo, error) {
	return &network.RouteInfo{Target: "1.1.1.1", InterfaceID: "en0", Source: "192.0.2.2"}, nil
}

type testAccess struct{}

func (testAccess) DialContext(context.Context, string, string, string) (net.Conn, error) {
	return nil, io.EOF
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	item := network.NetworkInterfaceInfo{
		ID: "en0", Name: "en0", Index: 1, Type: network.InterfaceWiFi,
		Status: "connected", IPv4: []network.IPAddressInfo{{Address: "192.0.2.2", PrefixLength: 24}},
	}
	manager := testInterfaces{items: []network.NetworkInterfaceInfo{item}}
	static := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("network page")) })
	server, err := NewServer(manager, testRoutes{}, testAccess{}, storage.Store{Path: t.TempDir() + "/settings.json"}, static, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func TestStaticPageDoesNotRequireToken(t *testing.T) {
	server := newTestServer(t)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/network.html", nil)
	request.Host = "127.0.0.1"
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("static status = %d", recorder.Code)
	}
}

func TestSnapshotEndpointReturnsData(t *testing.T) {
	server := newTestServer(t)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/network/snapshot", nil)
	request.Host = "127.0.0.1"
	request.Header.Set("X-LiveAssistant-Token", server.Token)
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("snapshot status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var body struct {
		Success bool             `json:"success"`
		Data    network.Snapshot `json:"data"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !body.Success || len(body.Data.Interfaces) != 1 {
		t.Fatalf("unexpected snapshot response: %+v", body)
	}
}

func TestSessionAndProtectedInterfaces(t *testing.T) {
	server := newTestServer(t)
	handler := server.Handler()
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/network/interfaces", nil)
	request.Host = "127.0.0.1"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", recorder.Code)
	}

	sessionRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/session", nil)
	sessionRequest.Host = "127.0.0.1"
	sessionRecorder := httptest.NewRecorder()
	handler.ServeHTTP(sessionRecorder, sessionRequest)
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(sessionRecorder.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Token != server.Token {
		t.Fatal("session token mismatch")
	}

	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/network/interfaces", nil)
	request.Host = "127.0.0.1"
	request.Header.Set("X-LiveAssistant-Token", body.Token)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("authorized status = %d", recorder.Code)
	}
}

func TestSelectionRejectsUnknownInterface(t *testing.T) {
	server := newTestServer(t)
	request := httptest.NewRequest(http.MethodPut, "http://127.0.0.1/api/v1/network/selection", strings.NewReader(`{"interface_ids":["unknown"]}`))
	request.Host = "127.0.0.1"
	request.Header.Set("X-LiveAssistant-Token", server.Token)
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}
