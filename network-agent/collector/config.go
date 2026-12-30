// Package collector records read-only observations. It never infers program health.
package collector

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Edges are explicitly supplied by the operator. Reachability never creates edges.
type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Kind     string `json:"kind"`
	Verified bool   `json:"verified"`
}

type Config struct {
	Purpose     string    `json:"purpose,omitempty"`
	Edges       []Edge    `json:"edges,omitempty"`
	Session     string    `json:"session_id"`
	Trial       string    `json:"trial_id"`
	ID          string    `json:"collector_id"`
	Mode        string    `json:"mode"`
	Graph       string    `json:"graph_rev"`
	Stream      string    `json:"stream_session_id"`
	Root        string    `json:"output_dir"`
	ClockError  *float64  `json:"clock_error_ms"`
	ClockSource string    `json:"clock_source"`
	Start       time.Time `json:"trial_start_utc"`
	Expires     time.Time `json:"authorized_until"`
	Segment     int       `json:"segment_s"`
	Allow       []string  `json:"allowed_tcp"`
	Sources     []Source  `json:"sources"`
}

type Source struct {
	DeviceURL   string            `json:"device_url,omitempty"`
	ID          string            `json:"source_id"`
	Point       string            `json:"point_id"`
	Kind        string            `json:"adapter"`
	Boundary    string            `json:"boundary"`
	Interval    int               `json:"interval_s,omitempty"`
	Interface   string            `json:"interface,omitempty"`
	Target      string            `json:"target_ip,omitempty"`
	Verified    bool              `json:"verified"`
	File        string            `json:"snapshot_file,omitempty"`
	URL         string            `json:"obs_url,omitempty"`
	PasswordEnv string            `json:"password_env,omitempty"`
	Metrics     map[string]string `json:"metrics,omitempty"`
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
var points = map[string]bool{"A1": true, "A2": true, "A3": true, "V0": true, "V1": true, "V2": true, "D1": true, "N1": true, "P1": true}

func decode(r io.Reader, v any) error {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing JSON")
	}
	return nil
}

func Load(path string) (Config, error) {
	var c Config
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	if err = decode(f, &c); err != nil {
		return c, err
	}
	err = c.validate()
	return c, err
}

func (c *Config) validate() error {
	if !regexp.MustCompile(`^S[0-9]+$`).MatchString(c.Session) || !regexp.MustCompile(`^T[0-9]+$`).MatchString(c.Trial) || !identifier.MatchString(c.ID) || !identifier.MatchString(c.Graph) || !identifier.MatchString(c.Stream) || !filepath.IsAbs(c.Root) || len(c.Sources) == 0 || len(c.Sources) > 64 {
		return errors.New("invalid trial, collector, path or sources")
	}
	if c.Purpose != "" && c.Purpose != "field" && c.Purpose != "research" || c.Purpose == "field" && c.Mode != "LIVE" {
		return errors.New("invalid recording purpose")
	}
	if c.Mode != "MOCK" && c.Mode != "LIVE" {
		return errors.New("recording mode must be MOCK or LIVE")
	}
	if c.ClockError == nil || *c.ClockError < 0 || !identifier.MatchString(c.ClockSource) {
		return errors.New("clock source and nonnegative uncertainty required")
	}
	if c.Mode == "LIVE" && (!c.Expires.After(time.Now()) || !c.Expires.After(c.Start)) {
		return errors.New("valid authorization deadline required")
	}
	if c.Segment == 0 {
		c.Segment = 60
	}
	if c.Segment < 1 || c.Segment > 3600 {
		return errors.New("invalid segment duration")
	}
	for _, a := range c.Allow {
		ap, e := netip.ParseAddrPort(a)
		if e != nil || ap.Port() == 0 || !unicast(ap.Addr()) || a != ap.String() || c.Mode == "MOCK" {
			return errors.New("invalid authorized TCP endpoint")
		}
	}
	for _, edge := range c.Edges {
		if !identifier.MatchString(edge.From) || !identifier.MatchString(edge.To) || edge.From == edge.To {
			return errors.New("invalid route edge")
		}
		switch edge.Kind {
		case "network", "audio", "video", "management":
		default:
			return errors.New("invalid edge kind")
		}
	}
	seen := map[string]bool{"host": true}
	for i := range c.Sources {
		s := &c.Sources[i]
		if s.Interval == 0 {
			s.Interval = 1
		}
		if !identifier.MatchString(s.ID) || seen[s.ID] || !points[s.Point] || !identifier.MatchString(s.Boundary) || s.Interval < 1 || s.Interval > 3600 || (c.Mode == "MOCK") != (s.Kind == "mock") {
			return fmt.Errorf("invalid source %d or mixed data modes", i)
		}
		seen[s.ID] = true
		if len(s.Metrics) > 128 {
			return errors.New("too many source metrics")
		}
		for k, u := range s.Metrics {
			if !identifier.MatchString(k) || !(identifier.MatchString(u) || u == "%") {
				return errors.New("invalid metric or unit")
			}
		}
		if s.DeviceURL != "" && !restDevice(s.Kind) {
			return errors.New("unexpected device URL")
		}
		switch s.Kind {
		case "bmd_camera", "hyperdeck", "kiloview_dxx", "dm3_osc", "atem_sdk":
			if err := validateDevice(*s); err != nil {
				return fmt.Errorf("source %d: %w", i, err)
			}
		case "network", "gateway", "ping":
			if s.Point != "N1" || !identifier.MatchString(s.Interface) {
				return errors.New("N1 interface required")
			}
			if s.Kind != "gateway" {
				ip, e := netip.ParseAddr(s.Target)
				if e != nil || !unicast(ip) || (s.Kind == "ping" && !ip.Is4()) {
					return errors.New("invalid destination IP")
				}
			}
		case "obs":
			u, e := url.Parse(s.URL)
			if e != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" || s.Point != "D1" {
				return errors.New("invalid OBS endpoint")
			}
			ap, e := netip.ParseAddrPort(u.Host)
			if e != nil || ap.Port() == 0 || !unicast(ap.Addr()) || !(u.Scheme == "wss" || u.Scheme == "ws" && ap.Addr().IsLoopback()) {
				return errors.New("OBS requires loopback ws or trusted wss with explicit IP:port")
			}
		case "snapshot", "atem", "dm3s", "encoder":
			if !filepath.IsAbs(s.File) || len(s.Metrics) == 0 || s.Kind == "encoder" && s.Point != "D1" {
				return errors.New("time-stamped snapshot file and metrics required")
			}
		case "mock":
			if len(s.Metrics) == 0 {
				return errors.New("mock metrics required")
			}
		default:
			return fmt.Errorf("unsupported adapter %d", i)
		}
	}
	return nil
}

func unicast(ip netip.Addr) bool {
	return ip.Zone() == "" && (ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}
