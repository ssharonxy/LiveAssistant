package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/ipam"
	"github.com/liveassistant/network-agent/network"
	"github.com/liveassistant/network-agent/storage"
)

type Server struct {
	IPAM            *ipam.Store
	Workbench       *Workbench
	Interfaces      network.InterfaceManager
	Snapshot        network.SnapshotManager
	Routes          network.RouteManager
	Access          network.NetworkAccess
	Store           storage.Store
	Token           string
	Static          http.Handler
	Logger          *slog.Logger
	logMu           sync.Mutex
	clientsMu       sync.Mutex
	clients         map[*websocket.Conn]chan any
	stateMu         sync.RWMutex
	selectionMu     sync.Mutex
	selected        map[string]bool
	Collector       *collector.Manager
	Allowed         map[string]bool
	AuthorizedUntil time.Time
	nextProbe       time.Time
	last            network.Snapshot
}

func NewServer(interfaces network.InterfaceManager, routes network.RouteManager, access network.NetworkAccess, store storage.Store, static http.Handler, logger *slog.Logger) (*Server, error) {
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("create session token: %w", err)
	}
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		Interfaces: interfaces,
		Snapshot:   network.SnapshotManager{Interfaces: interfaces, Routes: routes},
		Routes:     routes,
		Access:     access,
		Store:      store,
		IPAM:       &ipam.Store{Path: filepath.Join(filepath.Dir(store.Path), "ipam-plan.json")},
		Token:      base64.RawURLEncoding.EncodeToString(tokenBytes),
		Static:     static,
		Logger:     logger,
		clients:    map[*websocket.Conn]chan any{},
	}
	settings, err := store.Load()
	if err != nil {
		return nil, err
	}
	selected := map[string]bool{}
	for _, id := range settings.InterfaceIDs {
		selected[id] = true
	}
	s.selected = selected
	s.Snapshot.Selected = s.Selected
	return s, nil
}

func (s *Server) Selected(id string) bool {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return len(s.selected) == 0 || s.selected[id]
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	bench := s.Workbench
	if bench == nil {
		bench = NewWorkbench("", "")
	}
	mux.HandleFunc("/api/v1/media/", bench.clip)
	mux.HandleFunc("/api/v1/diagnoses", bench.diagnoses)
	mux.HandleFunc("/api/v1/diagnoses/", bench.diagnoses)
	mux.HandleFunc("/api/v1/tasks", bench.tasks)
	trials := func(w http.ResponseWriter, r *http.Request) { bench.trials(w, r, s.audit) }
	mux.HandleFunc("/api/v1/trials", trials)
	mux.HandleFunc("/api/v1/trials/", trials)
	for _, p := range []string{"agents", "agents/", "devices", "devices/", "network/metrics", "network/bindings", "encoder/status", "resources", "topology"} {
		mux.HandleFunc("/api/v1/"+p, s.status)
	}
	mux.HandleFunc("/api/v1/records", s.records)
	mux.HandleFunc("/api/v1/field/", s.field)
	mux.HandleFunc("/api/v1/session", s.session)
	mux.HandleFunc("/api/v1/activities", s.activities)
	mux.HandleFunc("/api/v1/ipam/", s.planning)
	mux.HandleFunc("/api/v1/network/interfaces", s.interfaces)
	mux.HandleFunc("/api/v1/network/snapshot", s.snapshot)
	mux.HandleFunc("/api/v1/network/selection", s.selection)
	mux.HandleFunc("/api/v1/network/route", s.route)
	mux.HandleFunc("/api/v1/network/connectivity", s.connectivity)
	mux.HandleFunc("/api/v1/events", s.websocket)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		info := map[string]any{"status": "ok"}
		if s.Collector != nil {
			st := s.Collector.Status()
			info["collector"] = st.Phase
			info["heartbeat"] = st.Heartbeat
		}
		writeJSON(w, http.StatusOK, info)
	})
	if s.Static != nil {
		mux.Handle("/", s.Static)
	}
	return s.security(mux)
}

func (s *Server) security(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowedHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Allow", "GET, PUT, POST, OPTIONS")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		isAPI := strings.HasPrefix(r.URL.Path, "/api/v1/")
		if isAPI && r.URL.Path != "/api/v1/session" && r.URL.Path != "/api/v1/events" && !s.authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func allowedHost(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	return h == "127.0.0.1" || h == "localhost" || h == "[::1]" || h == "::1"
}

func (s *Server) authorized(r *http.Request) bool {
	token := r.Header.Get("X-LiveAssistant-Token")
	if token == "" {
		token = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	return token != "" && token == s.Token
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", 405)
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "token": s.Token, "websocket": "/api/v1/events"})
}

func (s *Server) interfaces(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", 405)
		return
	}
	items, err := s.Interfaces.GetInterfaces()
	if err != nil {
		serverError(w, err)
		return
	}
	for i := range items {
		items[i].Selected = s.Selected(items[i].ID)
	}
	s.stateMu.RLock()
	mode := "specified"
	if len(s.selected) == 0 {
		mode = "all"
	}
	s.stateMu.RUnlock()
	var allowed []string
	for addr, ok := range s.Allowed {
		if ok {
			allowed = append(allowed, addr)
		}
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": items, "selection_mode": mode, "allowed": allowed, "authorized_until": s.AuthorizedUntil})
}

func (s *Server) snapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", 405)
		return
	}
	snap, err := s.Snapshot.Capture(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": snap})
}

func (s *Server) selection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		Mode         string   `json:"mode"`
		InterfaceIDs []string `json:"interface_ids"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", 400)
		return
	}
	if req.Mode == "" && len(req.InterfaceIDs) > 0 {
		req.Mode = "specified"
	}
	if req.Mode != "specified" && req.Mode != "all" || req.Mode == "specified" && len(req.InterfaceIDs) == 0 || req.Mode == "all" && (req.InterfaceIDs == nil || len(req.InterfaceIDs) != 0) {
		planningError(w, 400, "请选择全部接口或至少指定一个接口")
		return
	}
	available, err := s.Interfaces.GetInterfaces()
	if err != nil {
		serverError(w, err)
		return
	}
	valid := map[string]bool{}
	for _, i := range available {
		valid[i.ID] = true
	}
	seen := map[string]bool{}
	for _, id := range req.InterfaceIDs {
		if !valid[id] {
			http.Error(w, "unknown interface: "+id, 400)
			return
		}
		if seen[id] {
			http.Error(w, "duplicate interface: "+id, 400)
			return
		}
		seen[id] = true
	}
	s.selectionMu.Lock()
	defer s.selectionMu.Unlock()
	if err := s.Store.Save(storage.Settings{InterfaceIDs: req.InterfaceIDs}); err != nil {
		serverError(w, err)
		return
	}
	s.stateMu.Lock()
	s.selected = seen
	s.last = network.Snapshot{}
	s.stateMu.Unlock()
	s.audit("", "监测范围", req.Mode+" "+strings.Join(req.InterfaceIDs, ","), "", 0)
	writeJSON(w, 200, map[string]any{"success": true, "interface_ids": req.InterfaceIDs})
}

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", 405)
		return
	}
	target := r.URL.Query().Get("target")
	if target == "" {
		http.Error(w, "target is required", 400)
		return
	}
	value, err := s.Routes.BestRoute(r.Context(), target)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": value})
}

func (s *Server) connectivity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req struct {
		InterfaceID string `json:"interface_id"`
		Network     string `json:"network"`
		Address     string `json:"address"`
		TimeoutMS   int    `json:"timeout_ms"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", 400)
		return
	}
	if req.Network == "" {
		req.Network = "tcp"
	}
	if req.Address == "" || req.InterfaceID == "" {
		http.Error(w, "interface_id and address are required", 400)
		return
	}
	ap, parseErr := netip.ParseAddrPort(req.Address)
	if req.Network != "tcp" || parseErr != nil || !s.Allowed[ap.String()] || !s.Selected(req.InterfaceID) || !time.Now().Before(s.AuthorizedUntil) {
		http.Error(w, "target or interface not authorized", 403)
		return
	}
	s.stateMu.Lock()
	if time.Now().Before(s.nextProbe) {
		s.stateMu.Unlock()
		http.Error(w, "rate limited", 429)
		return
	}
	s.nextProbe = time.Now().Add(time.Second)
	s.stateMu.Unlock()
	timeout := 5 * time.Second
	if req.TimeoutMS > 0 && req.TimeoutMS < 30000 {
		timeout = time.Duration(req.TimeoutMS) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), min(timeout, time.Until(s.AuthorizedUntil)))
	defer cancel()
	started := time.Now()
	conn, err := s.Access.DialContext(ctx, req.InterfaceID, req.Network, req.Address)
	elapsed := time.Since(started)
	result := map[string]any{
		"interface_id": req.InterfaceID, "network": req.Network, "address": req.Address,
		"checked_at": started.UTC(), "reachable": err == nil, "tcp_available": err == nil,
		"elapsed_ms": elapsed.Milliseconds(), "tcp_connect_ms": nil,
	}
	if err != nil {
		result["error"] = err.Error()
	} else {
		result["tcp_connect_ms"] = float64(elapsed) / float64(time.Millisecond)
		_ = conn.Close()
	}
	s.audit("", "授权检测", fmt.Sprintf("%s · %s · TCP 连接成功 %t", req.InterfaceID, req.Address, err == nil), "", 0)
	writeJSON(w, 200, map[string]any{"success": err == nil, "data": result})
}

func (s *Server) websocket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "websocket upgrade required", 400)
		return
	}
	if !s.authorized(r) && r.URL.Query().Get("token") != s.Token {
		http.Error(w, "unauthorized", 401)
		return
	}
	up := websocket.Upgrader{}
	c, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()
	messages := make(chan any, 8)
	s.clientsMu.Lock()
	s.clients[c] = messages
	s.clientsMu.Unlock()
	defer func() { s.clientsMu.Lock(); delete(s.clients, c); s.clientsMu.Unlock() }()
	done := make(chan struct{})
	c.SetReadLimit(1024)
	go func() {
		defer close(done)
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	}()
	s.stateMu.RLock()
	last := s.last
	s.stateMu.RUnlock()
	send := func(msg any) error { c.SetWriteDeadline(time.Now().Add(2 * time.Second)); return c.WriteJSON(msg) }
	if last.SnapshotID != "" && send(map[string]any{"type": "network.snapshot", "data": last}) != nil {
		return
	}
	for {
		select {
		case <-done:
			return
		case v := <-messages:
			if send(v) != nil {
				return
			}
		}
	}
}

func (s *Server) Broadcast(event network.NetworkEvent) {
	if event.InterfaceID != "" && !s.Selected(event.InterfaceID) {
		return
	}
	payload := map[string]any{"type": "network.changed", "data": event}
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	for c, ch := range s.clients {
		select {
		case ch <- payload:
		default:
			c.Close()
			delete(s.clients, c)
		}
	}
}

func (s *Server) SetLast(snapshot network.Snapshot) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.last = snapshot
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func serverError(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
}
