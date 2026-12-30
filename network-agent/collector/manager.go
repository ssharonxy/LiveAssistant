package collector

import (
	"context"
	"errors"
	"sync"
	"time"
)

type Sample struct {
	Reading
	ID        string    `json:"source_id"`
	Point     string    `json:"point_id"`
	Collector string    `json:"collector_id"`
	Session   string    `json:"session_id"`
	Trial     string    `json:"trial_id"`
	UTC       time.Time `json:"host_utc"`
	Mono      int64     `json:"mono_ns"`
	Offset    float64   `json:"trial_offset_s"`
	Latency   int64     `json:"poll_ms"`
}
type State struct {
	Source
	Units     map[string]string `json:"units"`
	Latest    Sample            `json:"latest"`
	LastValid *time.Time        `json:"last_valid,omitempty"`
	Samples   int               `json:"samples"`
	Failures  int               `json:"failed_samples"`
	Missed    int               `json:"missed_intervals"`
}
type Status struct {
	Purpose   string    `json:"purpose,omitempty"`
	Until     time.Time `json:"authorized_until"`
	Edges     []Edge    `json:"edges,omitempty"`
	QueuePeak int       `json:"peak_pending_samples"`
	ID        string    `json:"collector_id"`
	Trial     string    `json:"trial_id"`
	Session   string    `json:"session_id"`
	Graph     string    `json:"graph_rev"`
	Mode      string    `json:"mode"`
	Phase     string    `json:"phase"`
	Heartbeat time.Time `json:"heartbeat"`
	Sources   []State   `json:"sources"`
}
type Manager struct {
	mu       sync.RWMutex
	status   Status
	cfg      Config
	adapters []Adapter
}

func New(c Config, selected func(string) bool) *Manager {
	m := &Manager{cfg: c, status: Status{Purpose: c.Purpose, Until: c.Expires, Edges: c.Edges, ID: c.ID, Session: c.Session, Trial: c.Trial, Graph: c.Graph, Mode: c.Mode, Phase: "ready"}}
	src := append([]Source(nil), c.Sources...)
	if c.Mode == "LIVE" {
		src = append(src, Source{ID: "host", Kind: "resource", Boundary: "collector", Point: "HOST", File: c.Root, Verified: true, Interval: 5})
	}
	for _, s := range src {
		a := newAdapter(s, selected)
		m.adapters = append(m.adapters, a)
		s.File = ""
		s.URL = ""
		s.DeviceURL = ""
		s.PasswordEnv = ""
		s.Target = ""
		m.status.Sources = append(m.status.Sources, State{Source: s, Units: a.Units(), Latest: Sample{Reading: failure("unknown")}})
	}
	return m
}

func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v := m.status
	v.Sources = append([]State(nil), v.Sources...)
	if v.Phase == "running" {
		for i := range v.Sources {
			s := &v.Sources[i]
			if s.Latest.Status == "valid" && !s.Latest.Observed.IsZero() && time.Since(s.Latest.Observed) > time.Duration(s.Interval*3)*time.Second {
				s.Latest.Reading = failure("stale")
			}
			if s.Latest.Status != "valid" || len(s.Latest.Missing) > 0 {
				v.Phase = "degraded"
			}
		}
	}
	return v
}

type result struct {
	index  int
	sample Sample
}

func (m *Manager) poll(ctx context.Context, start time.Time, idx int, s State, out chan<- result) {
	a := m.adapters[idx]
	defer a.Close()
	interval := time.Duration(s.Interval) * time.Second
	timeout := min(3*time.Second, interval*2)
	delay := interval
	for ctx.Err() == nil {
		before := time.Now()
		child, cancel := context.WithTimeout(ctx, timeout)
		var r Reading
		if s.Verified {
			r = a.Poll(child)
		} else {
			r = failure("unknown")
		}
		// Pre-roll device files do not establish a state for this trial.
		if !r.Observed.IsZero() && r.Observed.Before(m.cfg.Start) && r.Status == "valid" {
			r = failure("stale")
		}
		if child.Err() != nil {
			r = failure("invalid")
			a.Close()
		}
		cancel()
		now := time.Now()
		if ctx.Err() != nil {
			return
		}
		if r.Observed.IsZero() {
			r.Observed = now.UTC()
		}
		if r.Values == nil {
			r.Values = map[string]any{}
		}
		if r.Status == "valid" {
			if r.Missing == nil {
				r.Missing = map[string]string{}
			}
			for k := range s.Units {
				if _, ok := r.Values[k]; !ok && r.Missing[k] == "" {
					r.Missing[k] = "unavailable"
				}
			}
		}
		sample := Sample{Reading: r, ID: s.ID, Point: s.Point, Collector: m.cfg.ID, Session: m.cfg.Session, Trial: m.cfg.Trial, UTC: now.UTC(), Mono: now.Sub(start).Nanoseconds(), Offset: now.Sub(start).Seconds() + start.Sub(m.cfg.Start).Seconds(), Latency: now.Sub(before).Milliseconds()}
		select {
		case out <- result{idx, sample}:
		case <-ctx.Done():
			return
		}
		if r.Status == "invalid" || r.Status == "unavailable" {
			delay = min(8*interval, delay*2)
		} else {
			delay = interval
		}
		wait := time.Until(before.Add(delay))
		if wait < 0 {
			wait = interval
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (m *Manager) record(v result, pending int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status.QueuePeak = max(pending, m.status.QueuePeak)
	s := &m.status.Sources[v.index]
	if s.Samples > 0 {
		elapsed := time.Duration(v.sample.Mono - s.Latest.Mono)
		s.Missed += max(0, int(elapsed.Round(time.Second*time.Duration(s.Interval))/(time.Second*time.Duration(s.Interval)))-1)
	}
	s.Latest = v.sample
	s.Samples++
	if v.sample.Status == "valid" {
		t := v.sample.Observed
		s.LastValid = &t
	} else {
		s.Failures++
	}
}

func (m *Manager) beat() { m.mu.Lock(); defer m.mu.Unlock(); m.status.Heartbeat = time.Now().UTC() }

// Run owns one trial. Start/stop are local process actions, never browser RPCs.
func (m *Manager) Run(parent context.Context) (err error) {
	m.mu.Lock()
	if m.status.Phase != "ready" {
		m.mu.Unlock()
		return errors.New("trial already started")
	}
	m.status.Phase = "starting"
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.status.Phase = "sealed"
		if err != nil {
			m.status.Phase = "failed"
		}
	}()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if m.cfg.Mode == "LIVE" {
		var expire context.CancelFunc
		ctx, expire = context.WithDeadline(ctx, m.cfg.Expires)
		defer expire()
	}
	if !m.cfg.Start.IsZero() && time.Until(m.cfg.Start) > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(m.cfg.Start)):
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	start := time.Now()
	if m.cfg.Start.IsZero() {
		m.cfg.Start = start.UTC()
	}
	initial := m.Status()
	var sources []Source
	for _, s := range initial.Sources {
		sources = append(sources, s.Source)
	}
	a, err := begin(m.cfg, sources)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.status.Phase = "running"
	m.mu.Unlock()
	m.beat()
	err = a.append("heartbeat", 0, m.Status())
	if err != nil {
		return a.seal(nil, err)
	}
	results := make(chan result, 2*len(sources))
	var wg sync.WaitGroup
	for i, s := range initial.Sources {
		wg.Add(1)
		go func(i int, s State) { defer wg.Done(); m.poll(ctx, start, i, s, results) }(i, s)
	}
	go func() { wg.Wait(); close(results) }()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if err == nil {
				m.beat()
				err = a.append("heartbeat", time.Since(start), m.Status())
				if err != nil {
					cancel()
				}
			}
		case v, ok := <-results:
			if !ok {
				q := m.Status()
				q.Phase = "sealed"
				return a.seal(map[string]any{"final": q, "started_at": start.UTC(), "ended_at": time.Now().UTC(), "authorization_expired": m.cfg.Mode == "LIVE" && !time.Now().Before(m.cfg.Expires)}, err)
			}
			if err != nil {
				continue
			}
			m.record(v, len(results))
			err = a.append("samples", time.Since(start), v.sample)
			if err != nil {
				cancel()
			}
		}
	}
}
