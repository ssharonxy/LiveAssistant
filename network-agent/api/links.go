package api

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/internal/field"
	"github.com/liveassistant/network-agent/ipam"
)

// Only explicit field profiles can contribute. Configured instances can be
// bound before starting a job, but cannot supply evidence while idle.
func (s *Server) fieldAgents(configured bool) []collector.Status {
	var out []collector.Status
	add := func(a collector.Status) {
		if a.Mode == "LIVE" && a.Purpose == "field" {
			out = append(out, a)
		}
	}
	if s.Collector != nil {
		add(s.Collector.Status())
	}
	if b := s.Workbench; b != nil {
		for _, a := range b.agents() {
			add(a)
		}
		if configured {
			b.mu.Lock()
			defer b.mu.Unlock()
			for _, j := range b.jobs {
				if j.profile.Purpose != "field" || j == b.current {
					continue
				}
				if j.A != nil {
					add(collector.New(*j.A, s.Selected).Status())
				}
				if c := j.B; c != nil {
					st := collector.Status{ID: c.Collector, Session: c.Session, Trial: c.Trial, Graph: c.Graph, Mode: c.Mode, Phase: j.Phase, Purpose: "field", Until: c.Until}
					for _, src := range c.Sources {
						st.Sources = append(st.Sources, collector.State{Source: collector.Source{ID: src.ID, Point: src.Point, Kind: src.Kind, Verified: src.Verified}})
					}
					add(st)
				}
			}
		}
	}
	return s.withRemote(out)
}

// Local IDs take precedence. A remote node can never replace a local job.
func (s *Server) withRemote(local []collector.Status) []collector.Status {
	if s.Remote == nil {
		return local
	}
	seen := map[string]bool{}
	for _, a := range local {
		seen[a.ID] = true
	}
	for _, a := range s.Remote.Statuses() {
		if !seen[a.ID] && a.Mode == "LIVE" && a.Purpose == "field" {
			local = append(local, a)
			seen[a.ID] = true
		}
	}
	return local
}

func (s *Server) links(w http.ResponseWriter, r *http.Request, store *ipam.Store, db ipam.State) {
	if r.Method == "PUT" {
		var in ipam.LinkEdit
		raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if e != nil || ipam.Decode(raw, &in) != nil || in.Base == nil {
			planningError(w, 400, "缺少修订号或连接字段无效")
			return
		}
		if in.Action == "bind" {
			a, src, ok := field.FindSource(s.fieldAgents(true), in.Binding)
			if !ok || !src.Verified || src.Kind == "file" || src.Kind == "mock" || !time.Now().Before(a.Until) {
				planningError(w, 422, "请选择已授权且核实的现场来源")
				return
			}
			if in.Binding.Until.IsZero() || in.Binding.Until.After(a.Until) {
				in.Binding.Until = a.Until
			}
		}
		db, e = store.SaveLink(in)
		if errors.Is(e, ipam.ErrConflict) {
			planningError(w, 409, e.Error())
			return
		}
		if e != nil {
			planningError(w, 422, e.Error())
			return
		}
		s.audit(r.URL.Query().Get("activity_id"), "连接与绑定", in.Action+" "+in.Binding.Port+" "+in.Binding.Source+" "+in.Link.ID, in.Link.By, db.Revision)
	}
	v := db.Relations()
	program := r.URL.Query().Get("program_id")
	if program == "" {
		program = "main"
	}
	graphs := []map[string]any{}
	now := time.Now()
	for _, a := range s.fieldAgents(false) {
		if !now.Before(a.Until) || a.Phase != "running" && a.Phase != "degraded" {
			continue
		}
		bound := map[string]bool{}
		for _, b := range v.Bindings {
			if field.Matches(a, b) && b.Program == program && now.Before(b.Until) {
				bound[b.Source] = true
			}
		}
		var edges []collector.Edge
		for _, edge := range a.Edges {
			if bound[edge.From] && bound[edge.To] {
				edges = append(edges, edge)
			}
		}
		if len(edges) > 0 {
			graphs = append(graphs, map[string]any{"collector_id": a.ID, "graph_rev": a.Graph, "edges": edges})
		}
	}
	resp := map[string]any{"revision": db.Revision, "devices": db.Devices(), "links": v.Links, "bindings": v.Bindings, "programs": v.Programs, "graphs": graphs}
	if r.URL.Query().Get("settings") == "1" {
		resp["agents"] = s.fieldAgents(true)
	}
	writeJSON(w, 200, resp)
}
