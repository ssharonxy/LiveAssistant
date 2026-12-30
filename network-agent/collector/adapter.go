package collector

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"time"
)

type Reading struct {
	Details              map[string]string `json:"details,omitempty"`
	ApplicationInterface string            `json:"application_interface,omitempty"`
	RouteInterface       string            `json:"route_interface,omitempty"`
	Values               map[string]any    `json:"values"`
	// A missing metric can fail independently of the rest of the sample.
	Missing  map[string]string `json:"missing,omitempty"`
	Status   string            `json:"validity"`
	Observed time.Time         `json:"observed_at"`
	Binding  string            `json:"binding,omitempty"`
}

type Adapter interface {
	Units() map[string]string
	Poll(context.Context) Reading
	Close()
}

type base struct{ units map[string]string }

func (b base) Units() map[string]string { return b.units }

func (b base) Close() {}

func failure(status string) Reading { return Reading{Status: status, Values: map[string]any{}} }

func newAdapter(s Source, selected func(string) bool) Adapter {
	switch s.Kind {
	case "bmd_camera", "hyperdeck", "kiloview_dxx":
		return newRESTDevice(s)
	case "dm3_osc":
		return newMixer(s)
	case "atem_sdk":
		return newSwitcher(s)
	case "network", "gateway":
		return newNetwork(s, selected)
	case "ping":
		return &pingAdapter{base: base{map[string]string{"probe_rtt_ms": "ms", "probe_loss_pct": "%", "probe_samples": "count", "probe_jitter_ms": "ms"}}, s: s, selected: selected}
	case "obs":
		return newOBS(s)
	case "resource":
		return newHost(s.File)
	default:
		return &snapshot{base: base{s.Metrics}, source: s}
	}
}

type snapshot struct {
	base
	source Source
	seq    int
}

func (a *snapshot) Poll(ctx context.Context) Reading {
	s := a.source
	r := Reading{Values: map[string]any{}, Status: "valid"}
	if s.Kind == "mock" {
		a.seq++
		for k, u := range s.Metrics {
			switch u {
			case "bytes":
				r.Values[k] = a.seq * 500000
			case "bps":
				r.Values[k] = 4000000
			case "boolean":
				r.Values[k] = true
			case "dBFS":
				r.Values[k] = -18 + a.seq%4
			default:
				r.Values[k] = a.seq
			}
		}
		return r
	}
	info, err := os.Lstat(s.File)
	if errors.Is(err, os.ErrNotExist) {
		return failure("unavailable")
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return failure("invalid")
	}
	f, err := os.Open(s.File)
	if err != nil {
		return failure("invalid")
	}
	defer f.Close()
	var sample struct {
		ApplicationInterface string         `json:"application_interface,omitempty"`
		Source               string         `json:"source_id"`
		At                   time.Time      `json:"observed_at"`
		Values               map[string]any `json:"values"`
	}
	if decode(io.LimitReader(f, 1<<20), &sample) != nil || sample.Source != s.ID || sample.At.IsZero() || sample.At.After(time.Now()) {
		return failure("invalid")
	}
	if sample.ApplicationInterface != "" {
		if !identifier.MatchString(sample.ApplicationInterface) || s.Point != "D1" {
			return failure("invalid")
		}
		r.ApplicationInterface = sample.ApplicationInterface
	}
	r.Observed = sample.At
	if time.Since(sample.At) > time.Duration(s.Interval*3)*time.Second {
		r.Status = "stale"
		return r
	}
	for k, unit := range s.Metrics {
		v, ok := sample.Values[k]
		if !ok || v == nil {
			continue
		}
		_, b := v.(bool)
		n, num := v.(float64)
		if unit == "boolean" && b || unit != "boolean" && num && !math.IsInf(n, 0) {
			r.Values[k] = v
		} else {
			return failure("invalid")
		}
	}
	if len(r.Values) == 0 {
		return failure("unavailable")
	}
	return r
}

type rate struct {
	at    time.Time
	value uint64
	key   string
}

func (r *rate) next(now time.Time, n uint64, key string, limit time.Duration) (float64, bool) {
	old := *r
	*r = rate{now, n, key}
	dt := now.Sub(old.at)
	if old.at.IsZero() || dt <= 0 || dt > limit || key != old.key || n < old.value {
		return 0, false
	}
	return float64(n-old.value) * 8 / dt.Seconds(), true
}
