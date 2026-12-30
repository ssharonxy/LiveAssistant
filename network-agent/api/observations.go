package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/liveassistant/network-agent/collector"
)

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "method not allowed", 405)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	st := collector.Status{Phase: "idle"}
	agents := []collector.Status{}
	if s.Collector != nil {
		agents = append(agents, s.Collector.Status())
	} else if s.Workbench != nil {
		agents = append(agents, s.Workbench.agents()...)
	}
	agents = s.withRemote(agents)
	if len(agents) > 0 {
		st = agents[0]
	}
	for _, agent := range agents {
		if path == "agents/"+agent.ID || path == "agents/"+agent.ID+"/capabilities" {
			st = agent
			break
		}
	}
	var data any
	rows := []collector.State{}
	switch path {
	case "agents":
		data = agents
	case "agents/" + st.ID, "agents/" + st.ID + "/capabilities":
		if st.ID == "" {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(path, "/capabilities") {
			caps := map[string]map[string]string{}
			for _, d := range st.Sources {
				caps[d.ID] = d.Units
			}
			data = caps
		} else {
			data = st
		}
	case "topology":
		data = map[string]any{"graph_rev": st.Graph, "bindings": st.Sources, "edges": st.Edges}
	default:
		if path != "devices" && !strings.HasPrefix(path, "devices/") && path != "network/metrics" && path != "network/bindings" && path != "resources" && path != "encoder/status" {
			http.NotFound(w, r)
			return
		}
		var sources []collector.State
		for _, agent := range agents {
			if key := r.URL.Query().Get("collector_id"); key == "" || key == agent.ID {
				sources = append(sources, agent.Sources...)
			}
		}
		for _, d := range sources {
			switch {
			case path == "devices/"+d.ID && d.Point != "HOST":
				if data != nil {
					http.Error(w, "specify collector_id", 409)
					return
				}
				data = d
			case path == "devices" && d.Point != "HOST", strings.HasPrefix(path, "network/") && d.Point == "N1", path == "encoder/status" && d.Point == "D1", path == "resources" && d.Point == "HOST":
				rows = append(rows, d)
			}
		}
		if data == nil {
			if strings.HasPrefix(path, "devices/") {
				http.NotFound(w, r)
				return
			}
			data = rows
		}
	}
	writeJSON(w, 200, map[string]any{"success": true, "mode": st.Mode, "phase": st.Phase, "data": data})
}

var trialPath = regexp.MustCompile(`^/api/v1/trials(?:/T[0-9]+(?:/(?:evidence|timeline|alignments|assessment))?)?$`)

func newEvidenceClient() *http.Client {
	return &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{MaxConnsPerHost: 4, IdleConnTimeout: 30 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func proxy(w http.ResponseWriter, r *http.Request, client *http.Client) {
	if r.Method != "GET" {
		http.Error(w, "method not allowed", 405)
		return
	}
	if !trialPath.MatchString(r.URL.EscapedPath()) {
		http.NotFound(w, r)
		return
	}
	if len(r.URL.RawQuery) > 2048 {
		http.Error(w, "query too long", 400)
		return
	}
	// Construct a new request. Browser credentials and arbitrary upstream headers stay local.
	req, err := http.NewRequestWithContext(r.Context(), "GET", "http://127.0.0.1:17891"+r.URL.RequestURI(), nil)
	if err != nil {
		http.Error(w, "invalid query", 400)
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			http.Error(w, "evidence timeout", 504)
		} else {
			http.Error(w, "evidence unavailable", 503)
		}
		return
	}
	defer resp.Body.Close()
	const limit = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if errors.Is(err, context.DeadlineExceeded) {
		http.Error(w, "evidence timeout", 504)
		return
	}
	if len(body) > limit {
		http.Error(w, "narrow the query", 413)
		return
	}
	switch resp.StatusCode {
	case 200, 400, 403, 404, 409, 413, 429, 503, 504:
	default:
		http.Error(w, "invalid upstream response", 503)
		return
	}
	if err != nil || !json.Valid(body) {
		http.Error(w, "invalid evidence", 503)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
}
