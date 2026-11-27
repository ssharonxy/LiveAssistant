package api

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/liveassistant/network-agent/network"
	"github.com/liveassistant/network-agent/storage"
)

type Server struct {
	Interfaces network.InterfaceManager
	Snapshot   network.SnapshotManager
	Routes     network.RouteManager
	Access     network.NetworkAccess
	Store      storage.Store
	Token      string
	Static     http.Handler
	Logger     *slog.Logger
	clientsMu  sync.Mutex
	clients    map[net.Conn]struct{}
	last       network.Snapshot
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
		Token:      base64.RawURLEncoding.EncodeToString(tokenBytes),
		Static:     static,
		Logger:     logger,
		clients:    map[net.Conn]struct{}{},
	}
	settings, _ := store.Load()
	selected := map[string]bool{}
	for _, id := range settings.InterfaceIDs {
		selected[id] = true
	}
	s.Snapshot.Selected = func(id string) bool {
		if len(selected) == 0 {
			return true
		}
		return selected[id]
	}
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session", s.session)
	mux.HandleFunc("/api/v1/network/interfaces", s.interfaces)
	mux.HandleFunc("/api/v1/network/snapshot", s.snapshot)
	mux.HandleFunc("/api/v1/network/selection", s.selection)
	mux.HandleFunc("/api/v1/network/route", s.route)
	mux.HandleFunc("/api/v1/network/connectivity", s.connectivity)
	mux.HandleFunc("/api/v1/events", s.websocket)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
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
		if origin := r.Header.Get("Origin"); origin != "" && !allowedOrigin(origin) {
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
func allowedOrigin(origin string) bool {
	return strings.HasPrefix(origin, "http://127.0.0.1:") || strings.HasPrefix(origin, "http://localhost:") || origin == "http://127.0.0.1" || origin == "http://localhost"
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
	settings, _ := s.Store.Load()
	selected := map[string]bool{}
	for _, id := range settings.InterfaceIDs {
		selected[id] = true
	}
	for i := range items {
		items[i].Selected = len(selected) == 0 || selected[items[i].ID]
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": items})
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
		InterfaceIDs []string `json:"interface_ids"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", 400)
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
	if err := s.Store.Save(storage.Settings{InterfaceIDs: req.InterfaceIDs}); err != nil {
		serverError(w, err)
		return
	}
	s.Snapshot.Selected = func(id string) bool {
		if len(req.InterfaceIDs) == 0 {
			return true
		}
		return seen[id]
	}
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
	timeout := 5 * time.Second
	if req.TimeoutMS > 0 && req.TimeoutMS < 30000 {
		timeout = time.Duration(req.TimeoutMS) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	started := time.Now()
	conn, err := s.Access.DialContext(ctx, req.InterfaceID, req.Network, req.Address)
	result := map[string]any{"interface_id": req.InterfaceID, "network": req.Network, "address": req.Address, "checked_at": started.UTC(), "reachable": err == nil, "tcp_available": err == nil, "elapsed_ms": time.Since(started).Milliseconds()}
	if err != nil {
		result["error"] = err.Error()
	} else {
		_ = conn.Close()
	}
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
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		http.Error(w, "missing websocket key", 400)
		return
	}
	h, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "websocket unsupported", 500)
		return
	}
	conn, buf, err := h.Hijack()
	if err != nil {
		return
	}
	accept := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	_, _ = buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(accept[:]) + "\r\n\r\n")
	_ = buf.Flush()
	s.clientsMu.Lock()
	s.clients[conn] = struct{}{}
	s.clientsMu.Unlock()
	defer func() { s.clientsMu.Lock(); delete(s.clients, conn); s.clientsMu.Unlock(); _ = conn.Close() }()
	if s.last.SnapshotID != "" {
		_ = writeFrame(conn, map[string]any{"type": "network.snapshot", "data": s.last})
	}
	buf.Reader.ReadByte() // wait until the browser closes or sends data
}

func (s *Server) Broadcast(event network.NetworkEvent) {
	payload := map[string]any{"type": "network.changed", "data": event}
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	for c := range s.clients {
		if err := writeFrame(c, payload); err != nil {
			_ = c.Close()
			delete(s.clients, c)
		}
	}
}
func (s *Server) SetLast(snapshot network.Snapshot) { s.last = snapshot }
func writeFrame(conn net.Conn, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	frame := []byte{0x81}
	n := len(b)
	if n < 126 {
		frame = append(frame, byte(n))
	} else if n <= 65535 {
		frame = append(frame, 126, byte(n>>8), byte(n))
	} else {
		frame = append(frame, 127, 0, 0, 0, 0, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	frame = append(frame, b...)
	_, err = conn.Write(frame)
	return err
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func serverError(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": err.Error()})
}
