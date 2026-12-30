// Package fleet aggregates field reports independently of the transport.
package fleet

import (
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/liveassistant/network-agent/collector"
)

const TTL = 15 * time.Second

var (
	ErrDenied  = errors.New("outside field grant")
	ErrStale   = errors.New("stale or duplicate report")
	ErrInvalid = errors.New("invalid report")
	id         = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	point      = regexp.MustCompile(`^(A[123]|V[012]|D1|N1|P1)$`)
)

type Identity struct {
	ID      string `json:"collector_id"`
	Session string `json:"session_id"`
	Trial   string `json:"trial_id"`
	Graph   string `json:"graph_rev"`
}

type Grant struct {
	Identity
	DNS     string    `json:"dns_name"`
	Until   time.Time `json:"authorized_until"`
	Sources []string  `json:"sources"`
}

type Report struct {
	Identity
	Mode      string        `json:"mode"`
	Purpose   string        `json:"purpose"`
	Phase     string        `json:"phase"`
	Until     time.Time     `json:"authorized_until"`
	Sent      time.Time     `json:"sent_at"`
	Heartbeat time.Time     `json:"heartbeat"`
	Sources   []Observation `json:"sources"`
}

type Observation struct {
	ID              string         `json:"source_id"`
	Kind            string         `json:"adapter"`
	Point           string         `json:"point_id"`
	Boundary        string         `json:"boundary"`
	Interval        int            `json:"interval_s"`
	Verified        bool           `json:"verified"`
	Observed        time.Time      `json:"observed_at"`
	Status          string         `json:"validity"`
	Application     string         `json:"application_interface,omitempty"`
	UnverifiedRoute bool           `json:"route_unverified,omitempty"`
	Partial         bool           `json:"partial,omitempty"`
	Values          map[string]any `json:"values"`
}

// Only the signals used by field checks cross the machine boundary.
func metric(k string, v any) bool {
	switch k {
	case "audio_ok", "video_ok", "interface_up", "outputActive", "outputReconnecting":
		_, ok := v.(bool)
		return ok
	case "frame":
		switch v.(type) {
		case int, int64, uint64, float64:
			return true
		}
	}
	return false
}

func Project(s collector.Status, now time.Time) Report {
	r := Report{Identity: Identity{s.ID, s.Session, s.Trial, s.Graph}, Mode: s.Mode, Purpose: s.Purpose, Phase: s.Phase, Until: s.Until, Heartbeat: s.Heartbeat, Sent: now}
	for _, src := range s.Sources {
		if src.Point == "HOST" {
			continue
		}
		v := src.Latest
		o := Observation{ID: src.ID, Kind: src.Kind, Point: src.Point, Boundary: src.Boundary, Interval: src.Interval, Verified: src.Verified, Observed: v.Observed, Status: v.Status, Application: v.ApplicationInterface, UnverifiedRoute: v.Binding == "route_unverified", Partial: len(v.Missing) > 0, Values: map[string]any{}}
		for k, x := range v.Values {
			if metric(k, x) && v.Missing[k] == "" {
				o.Values[k] = x
			}
		}
		r.Sources = append(r.Sources, o)
	}
	return r
}

type entry struct {
	sent   time.Time
	status collector.Status
}

type Registry struct {
	mu      sync.RWMutex
	now     func() time.Time
	grants  map[string]Grant
	entries map[string]entry
}

func New(grants []Grant, now func() time.Time) (*Registry, error) {
	r := &Registry{now: now, grants: map[string]Grant{}, entries: map[string]entry{}}
	if len(grants) == 0 || len(grants) > 128 {
		return nil, ErrDenied
	}
	names := map[string]bool{}
	for _, g := range grants {
		if !id.MatchString(g.ID) || !id.MatchString(g.DNS) || names[g.DNS] || r.grants[g.ID].ID != "" || !id.MatchString(g.Graph) || !regexp.MustCompile(`^S[0-9]+$`).MatchString(g.Session) || !regexp.MustCompile(`^T[0-9]+$`).MatchString(g.Trial) || !now().Before(g.Until) || len(g.Sources) == 0 || len(g.Sources) > 64 {
			return nil, ErrDenied
		}
		for i, k := range g.Sources {
			if !id.MatchString(k) || k == "host" || slices.Contains(g.Sources[:i], k) {
				return nil, ErrDenied
			}
		}
		names[g.DNS] = true
		g.Sources = slices.Clone(g.Sources)
		r.grants[g.ID] = g
	}
	return r, nil
}

func (o Observation) state(a collector.Status, now time.Time) (collector.State, error) {
	if !id.MatchString(o.Boundary) || !id.MatchString(o.Status) || !id.MatchString(o.Kind) || o.Kind == "mock" || o.Kind == "file" || !point.MatchString(o.Point) || o.Interval < 1 || o.Interval > 3600 || o.Application != "" && !id.MatchString(o.Application) || o.Observed.After(now) || o.Status == "valid" && o.Observed.IsZero() {
		return collector.State{}, ErrInvalid
	}
	s := collector.State{Source: collector.Source{ID: o.ID, Point: o.Point, Kind: o.Kind, Verified: o.Verified, Interval: o.Interval, Boundary: o.Boundary}, Units: map[string]string{}}
	v := collector.Reading{Observed: o.Observed, Status: o.Status, ApplicationInterface: o.Application, Values: map[string]any{}}
	for k, x := range o.Values {
		if !metric(k, x) {
			return collector.State{}, ErrInvalid
		}
		v.Values[k] = x
		s.Units[k] = "boolean"
		if k == "frame" {
			s.Units[k] = "count"
		}
	}
	if o.UnverifiedRoute {
		v.Binding = "route_unverified"
	}
	if o.Partial {
		v.Missing = map[string]string{"partial": "unknown"}
	}
	if v.Status == "valid" {
		t := o.Observed
		s.LastValid = &t
	}
	s.Latest = collector.Sample{Reading: v, Collector: a.ID, Session: a.Session, Trial: a.Trial, ID: o.ID, Point: o.Point}
	return s, nil
}

func (r *Registry) Accept(peer string, v Report) error {
	g, ok := r.grants[v.ID]
	now := r.now()
	if !ok || peer != g.DNS || g.Identity != v.Identity || v.Purpose != "field" || v.Mode != "LIVE" || v.Phase != "running" && v.Phase != "degraded" || !now.Before(g.Until) || !now.Before(v.Until) {
		return ErrDenied
	}
	if v.Sent.After(now) || v.Heartbeat.After(v.Sent) || now.Sub(v.Heartbeat) >= TTL {
		return ErrStale
	}
	if len(v.Sources) == 0 || len(v.Sources) > 64 {
		return ErrInvalid
	}
	a := collector.Status{ID: v.ID, Trial: v.Trial, Session: v.Session, Graph: v.Graph, Mode: v.Mode, Purpose: v.Purpose, Phase: v.Phase, Heartbeat: v.Heartbeat, Until: v.Until}
	if g.Until.Before(a.Until) {
		a.Until = g.Until
	}
	seen := map[string]bool{}
	for _, o := range v.Sources {
		if seen[o.ID] || !slices.Contains(g.Sources, o.ID) {
			return ErrDenied
		}
		seen[o.ID] = true
		s, err := o.state(a, now)
		if err != nil {
			return err
		}
		a.Sources = append(a.Sources, s)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.entries[a.ID]
	if !v.Sent.After(old.sent) || v.Heartbeat.Before(old.status.Heartbeat) {
		return ErrStale
	}
	r.entries[a.ID] = entry{v.Sent, a}
	return nil
}

func (r *Registry) Statuses() []collector.Status {
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.now()
	var out []collector.Status
	for _, e := range r.entries {
		a := e.status
		if !now.Before(a.Until) || now.Sub(a.Heartbeat) >= TTL {
			continue
		}
		a.Sources = slices.Clone(a.Sources)
		for i := range a.Sources {
			s := &a.Sources[i]
			s.Units = maps.Clone(s.Units)
			s.Latest.Values = maps.Clone(s.Latest.Values)
			s.Latest.Missing = maps.Clone(s.Latest.Missing)
			if s.LastValid != nil {
				t := *s.LastValid
				s.LastValid = &t
			}
			if s.Latest.Status == "valid" && now.Sub(s.Latest.Observed) > 3*time.Duration(s.Interval)*time.Second {
				s.Latest.Status = "stale"
				s.Latest.Values = nil
				a.Phase = "degraded"
			}
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b collector.Status) int { return strings.Compare(a.ID, b.ID) })
	return out
}
