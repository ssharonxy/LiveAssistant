package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/media"
)

// A local launch profile authorizes concrete jobs. HTTP cannot supply paths,
// process arguments, source addresses, or a database name.
type Profile struct {
	Purpose   string   `json:"purpose,omitempty"`
	Trial     string   `json:"trial_id"`
	Agent     string   `json:"agent_a"`
	Media     string   `json:"agent_b"`
	Config    string   `json:"assembly"`
	Review    string   `json:"observations"`
	ExternalA []string `json:"additional_a"`
	ExternalB []string `json:"additional_b"`
}
type Lab struct {
	DB       string    `json:"index"`
	Research string    `json:"research_dir"`
	Profiles []Profile `json:"profiles"`
}

func (b *Workbench) Configure(file string, selected func(string) bool, check func(string) error) error {
	f, e := os.Open(file)
	if e != nil {
		return e
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if d.Decode(&b.lab) != nil || d.Decode(new(any)) != io.EOF || !filepath.IsAbs(b.archive) || !filepath.IsAbs(b.lab.DB) || !filepath.IsAbs(b.lab.Research) {
		return errors.New("invalid lab configuration")
	}
	if err := check(b.lab.DB); err != nil {
		return err
	}
	b.selected = selected
	for _, p := range b.lab.Profiles {
		if !trialID.MatchString(p.Trial) || b.jobs[p.Trial] != nil {
			return errors.New("duplicate or invalid trial")
		}
		j := &job{ID: p.Trial, Phase: "configured", profile: p}
		if p.Agent != "" {
			c, e := collector.Load(p.Agent)
			if e != nil || c.Trial != p.Trial || check(c.Root) != nil {
				return errors.New("invalid Agent A profile")
			}
			j.A = &c
		}
		if p.Media != "" {
			c, e := media.Load(p.Media)
			if e != nil || c.Trial != p.Trial || check(c.Root) != nil {
				return errors.New("invalid Agent B profile")
			}
			if j.A != nil && (j.A.ID == c.Collector || j.A.Session != c.Session || j.A.Stream != c.Stream || j.A.Graph != c.Graph || j.A.Mode != c.Mode || !j.A.Start.Equal(c.Start)) {
				return errors.New("mismatched A/B context")
			}
			j.B = &c
		}
		if p.Purpose == "" {
			p.Purpose = "research"
		}
		if p.Purpose != "field" && p.Purpose != "research" || p.Purpose == "field" && (j.A == nil && j.B == nil || j.A != nil && j.A.Mode != "LIVE" || j.B != nil && j.B.Mode != "LIVE") {
			return errors.New("invalid task purpose")
		}
		j.profile.Purpose = p.Purpose
		if j.A != nil {
			j.A.Purpose = p.Purpose
		}
		b.jobs[p.Trial] = j
	}
	return nil
}

func (b *Workbench) tasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "read only", 405)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	items := []map[string]any{}
	for _, j := range b.jobs {
		item := map[string]any{"purpose": j.profile.Purpose, "trial_id": j.ID, "phase": j.Phase, "agent_a": j.A != nil, "agent_b": j.B != nil}
		if j.agent != nil {
			item["agent"] = j.agent.Status()
		}
		if j.B != nil {
			item["mode"] = j.B.Mode
		} else if j.A != nil {
			item["mode"] = j.A.Mode
		}
		items = append(items, item)
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (b *Workbench) trials(w http.ResponseWriter, r *http.Request, audit func(string, string, string, string, uint64)) {
	if r.Method != "POST" {
		proxy(w, r, b.client)
		return
	}
	if len(b.jobs) == 0 {
		http.Error(w, "trial control disabled", 405)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/trials")
	var id, action string
	if path == "" {
		var body struct {
			ID string `json:"trial_id"`
		}
		if !decodeRequest(w, r, &body) {
			http.Error(w, "profile required", 400)
			return
		}
		id, action = body.ID, "create"
	} else {
		parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		id, action = parts[0], parts[1]
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	j := b.jobs[id]
	if j == nil || b.closed {
		http.NotFound(w, r)
		return
	}
	switch action {
	case "create":
		if j.Phase == "configured" {
			j.Phase = "ready"
		}
	case "start":
		if j.Phase == "running" || j.A != nil && j.A.Mode == "LIVE" && !time.Now().Before(j.A.Expires) || j.B != nil && j.B.Mode == "LIVE" && !time.Now().Before(j.B.Until) {
			planningError(w, 409, "任务正在运行或采集授权已过期")
			return
		}
		if j.Phase != "ready" || j.A == nil && j.B == nil {
			http.Error(w, "not ready", 409)
			return
		}
		for _, other := range b.jobs {
			if other.Phase == "running" || other.Phase == "stopping" {
				http.Error(w, "recorder busy", 409)
				return
			}
		}
		ctx, stop := context.WithCancel(b.ctx)
		j.stop = stop
		j.Phase = "running"
		b.current = j
		if j.A != nil {
			j.agent = collector.New(*j.A, b.selected)
		}
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer stop()
			var wg sync.WaitGroup
			var aErr, bErr error
			if j.agent != nil {
				wg.Add(1)
				go func() { defer wg.Done(); aErr = j.agent.Run(ctx) }()
			}
			if j.B != nil {
				wg.Add(1)
				go func() { defer wg.Done(); bErr = j.B.Run(ctx) }()
			}
			wg.Wait()
			b.mu.Lock()
			defer b.mu.Unlock()
			j.Phase = "sealed"
			if aErr != nil || bErr != nil {
				j.Phase = "failed"
			}
		}()
	case "stop":
		if j.Phase == "running" {
			j.stop()
			j.Phase = "stopping"
		}
	case "import":
		if j.Phase == "importing" || j.Phase == "indexed" {
			break
		}
		if j.Phase != "sealed" && (j.Phase != "ready" || j.A != nil || j.B != nil) && j.Phase != "import_failed" {
			http.Error(w, "capture still open", 409)
			return
		}
		j.Phase = "importing"
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			err := b.ingest(j)
			b.mu.Lock()
			defer b.mu.Unlock()
			if err != nil {
				j.Phase = "import_failed"
			} else {
				j.Phase = "indexed"
			}
		}()
	default:
		http.NotFound(w, r)
		return
	}
	audit("", "采集任务", j.ID+" · "+action+" · "+j.Phase, "", 0)
	writeJSON(w, 200, j)
}
func (b *Workbench) ingest(j *job) error {
	b.importMu.Lock()
	defer b.importMu.Unlock()
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Hour)
	defer cancel()
	p := j.profile
	dir := filepath.Join(b.archive, j.ID)
	run := func(script string, args ...string) error {
		command := exec.CommandContext(ctx, "python3", append([]string{"-B", filepath.Join(b.lab.Research, script)}, args...)...)
		return command.Run()
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) && p.Config != "" {
		args := []string{dir, p.Config}
		if p.Review != "" {
			args = append(args, "--review", p.Review)
		}
		if j.A != nil {
			args = append(args, "--agent-a", filepath.Join(j.A.Root, j.A.Mode, j.A.Session, j.ID, j.A.ID))
		}
		if j.B != nil {
			args = append(args, "--agent-b", j.B.Dir())
		}
		for _, a := range p.ExternalA {
			args = append(args, "--agent-a", a)
		}
		for _, m := range p.ExternalB {
			args = append(args, "--agent-b", m)
		}
		if e := run("assemble.py", args...); e != nil {
			return e
		}
	}
	manifest, e := os.ReadFile(filepath.Join(dir, "manifest.json"))
	var identity struct {
		ID string `json:"trial_id"`
	}
	if e != nil || json.Unmarshal(manifest, &identity) != nil || identity.ID != j.ID {
		return errors.New("foreign trial")
	}
	return run("evidence.py", b.lab.DB, "--import-dir", dir)
}

// Snapshot only public fields. Input paths and relay addresses stay in the local profile.
func (b *Workbench) agents() []collector.Status {
	b.mu.Lock()
	j := b.current
	if j == nil {
		b.mu.Unlock()
		return nil
	}
	phase, manager, c := j.Phase, j.agent, j.B
	b.mu.Unlock()
	var result []collector.Status
	if manager != nil {
		result = append(result, manager.Status())
	}
	if c == nil {
		return result
	}
	st := collector.Status{Purpose: j.profile.Purpose, Until: c.Until, ID: c.Collector, Trial: c.Trial, Session: c.Session, Graph: c.Graph, Mode: c.Mode, Phase: phase}
	var bundle media.Bundle
	raw, err := os.ReadFile(filepath.Join(c.Dir(), "media.json"))
	sealed := err == nil && json.Unmarshal(raw, &bundle) == nil && bundle.Trial == c.Trial && bundle.Collector == c.Collector
	if sealed {
		st.Heartbeat = bundle.Ended
		st.Phase = "sealed"
	}
	for _, s := range c.Sources {
		state := collector.State{Source: collector.Source{ID: s.ID, Point: s.Point, Kind: s.Kind, Boundary: s.Boundary, Verified: s.Verified}, Units: map[string]string{}}
		state.Latest.Values = map[string]any{}
		state.Latest.Status = "unknown"
		if !s.Verified || phase == "failed" {
			state.Latest.Status = "unavailable"
		}
		if sealed {
			for _, track := range bundle.Tracks {
				if track.Point != s.Point {
					continue
				}
				state.Samples = len(track.Segments)
				state.Failures = len(track.Errors)
				state.Latest.Status = "unavailable"
				if state.Samples > 0 {
					state.Latest.Status = "valid"
					if state.Failures > 0 {
						state.Latest.Missing = map[string]string{"gaps": "invalid"}
					}
					state.Units["segments"] = "段"
					state.Latest.Values["segments"] = state.Samples
				}
			}
		} else if s.Verified && s.Kind != "file" {
			var progress struct {
				UTC     time.Time
				Frame   string
				Dropped string `json:"drop_frames"`
			}
			raw, err := os.ReadFile(filepath.Join(c.Dir(), s.Point, "progress.json"))
			if err == nil && json.Unmarshal(raw, &progress) == nil && !progress.UTC.IsZero() {
				state.Latest.Status = "valid"
				state.LastValid = &progress.UTC
				state.Latest.Observed = progress.UTC
				state.Interval = 2
				if progress.UTC.After(st.Heartbeat) {
					st.Heartbeat = progress.UTC
				}
				state.Units["frame"] = "帧"
				state.Latest.Values["frame"] = progress.Frame
				state.Units["drop_frames"] = "帧"
				state.Latest.Values["drop_frames"] = progress.Dropped
				if time.Since(progress.UTC) > 5*time.Second {
					state.Latest.Status = "stale"
				}
			}
		}
		st.Sources = append(st.Sources, state)
	}
	return append(result, st)
}
