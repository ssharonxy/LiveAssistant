package collector

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Endpoints are fixed by the local profile. The browser can neither supply
// URLs nor choose operations. Some Dxx state-changing operations also use GET.
func restDevice(kind string) bool {
	return kind == "bmd_camera" || kind == "hyperdeck" || kind == "kiloview_dxx"
}

func deviceIP(host string) bool {
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Is4() && addr.IsPrivate()
}

var tokenName = regexp.MustCompile(`^LIVEASSISTANT_KILOVIEW_[A-Z0-9_]+$`)

func validateDevice(s Source) error {
	if s.File != "" || s.URL != "" || s.Interface != "" || len(s.Metrics) > 0 || (s.Kind != "kiloview_dxx" && s.PasswordEnv != "") {
		return errors.New("device fields must match the read-only adapter")
	}
	if !restDevice(s.Kind) {
		if !deviceIP(s.Target) || (s.Kind == "atem_sdk" && (s.Point != "P1" || s.Interval < 5)) ||
			(s.Kind == "dm3_osc" && (s.Point != "A2" || s.Interval < 2)) {
			return errors.New("check production point, private IPv4 and polling interval")
		}
		return nil
	}
	u, err := url.Parse(s.DeviceURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !deviceIP(u.Hostname()) ||
		s.DeviceURL != u.Scheme+"://"+u.Host || s.Target != "" || s.Interval < 3 {
		return errors.New("require private IPv4 HTTP(S) origin with explicit port and interval >= 3s")
	}
	ap, err := netip.ParseAddrPort(u.Host)
	if err != nil || ap.Port() == 0 || ap.String() != u.Host {
		return errors.New("invalid device port")
	}
	switch s.Kind {
	case "kiloview_dxx":
		if !tokenName.MatchString(s.PasswordEnv) || s.Point != "V2" && s.Point != "V1" {
			return errors.New("check Dxx token variable and video point")
		}
	case "bmd_camera":
		if s.Point != "V1" {
			return errors.New("camera must be mapped to V1")
		}
	case "hyperdeck":
		if s.Point != "P1" {
			return errors.New("recorder must observe P1")
		}
	}
	return nil
}

type deviceREST struct {
	base
	src    Source
	client *http.Client
}

func newRESTDevice(s Source) *deviceREST {
	units := map[string]string{"frame_width": "px", "frame_height": "px", "recording": "boolean"}
	switch s.Kind {
	case "bmd_camera":
		units["iso"] = "ISO"
		units["gain_db"] = "dB"
		units["shutter_speed"] = "denominator"
		units["shutter_angle"] = "degrees"
		units["white_balance"] = "K"
	case "hyperdeck":
		units["playing"] = "boolean"
		units["uptime"] = "s"
		units["media_slots"] = "count"
		units["remaining_bytes"] = "bytes"
		units["remaining_seconds"] = "s"
	case "kiloview_dxx":
		units = map[string]string{"preview_count": "count", "output_count": "count", "preview_status": "code"}
	}
	tr := &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 1, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 16384}
	return &deviceREST{base{units}, s, &http.Client{Transport: tr, Timeout: 850 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (d *deviceREST) Close() { d.client.CloseIdleConnections() }

func cleanLabel(v any) string {
	s, ok := v.(string)
	if !ok || len(s) > 128 || strings.Contains(s, "://") || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return ""
	}
	return strings.TrimSpace(s)
}

func (d *deviceREST) read(ctx context.Context, path, token string) (any, string) {
	child, cancel := context.WithTimeout(ctx, 650*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(child, http.MethodGet, d.src.DeviceURL+path, nil)
	if err != nil {
		return nil, "invalid"
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("app", token)
	}
	response, err := d.client.Do(req)
	if err != nil {
		return nil, "unavailable"
	}
	defer response.Body.Close()
	if response.StatusCode == 401 || response.StatusCode == 403 {
		return nil, "denied"
	}
	if response.StatusCode != 200 {
		return nil, "unavailable"
	}
	const size = 256 << 10
	data, err := io.ReadAll(io.LimitReader(response.Body, size+1))
	var out any
	if err != nil || len(data) > size || json.Unmarshal(data, &out) != nil {
		return nil, "invalid"
	}
	if d.src.Kind == "kiloview_dxx" {
		obj, _ := out.(map[string]any)
		if obj["result"] != "ok" {
			return nil, "invalid"
		}
		out = obj["data"]
	}
	return out, ""
}

func (d *deviceREST) Poll(ctx context.Context) Reading {
	if !d.src.Verified || ctx.Err() != nil {
		return failure("unknown")
	}
	if validateDevice(d.src) != nil {
		return failure("invalid")
	}
	token := ""
	if d.src.Kind == "kiloview_dxx" {
		token = os.Getenv(d.src.PasswordEnv)
		if token == "" || len(token) > 4096 || strings.ContainsAny(token, "\r\n") {
			return failure("unavailable")
		}
	}
	r := Reading{Values: map[string]any{}, Details: map[string]string{}, Missing: map[string]string{}, Status: "valid"}
	invalid, denied := false, false
	// Bound the entire request group, retaining successful fields if one call stalls.
	group, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	get := func(path string) any {
		if denied || group.Err() != nil {
			return nil
		}
		result, state := d.read(group, path, token)
		if state == "denied" {
			denied = true
		}
		if state == "invalid" {
			invalid = true
		}
		return result
	}
	obj := func(path string) map[string]any { v, _ := get(path).(map[string]any); return v }
	text := func(name string, v any) {
		if str := cleanLabel(v); str != "" && (token == "" || !strings.Contains(str, token)) {
			r.Details[name] = str
		}
	}
	number := func(name string, v any, min, max float64) {
		n, ok := v.(float64)
		if ok && n >= min && n <= max && math.Trunc(n) == n {
			r.Values[name] = n
		} else if v != nil {
			r.Missing[name] = "invalid"
			invalid = true
		}
	}
	boolean := func(name string, v any) {
		if b, ok := v.(bool); ok {
			r.Values[name] = b
		} else if v != nil {
			r.Missing[name] = "invalid"
			invalid = true
		}
	}
	if d.src.Kind == "kiloview_dxx" {
		info := obj("/api/info/get")
		text("model", info["device_name"])
		text("firmware", info["firmware_version"])
		text("version", info["software_version"])
		if items, ok := obj("/api/preview/get")["position"].([]any); ok {
			r.Values["preview_count"] = len(items)
			if len(items) == 1 {
				preview, _ := items[0].(map[string]any)
				text("preview_format", preview["resolution"])
				if v, ok := preview["status"].(float64); ok && math.Trunc(v) == v && v >= 0 && v <= 255 {
					r.Values["preview_status"] = v
				}
			}
		}
		if items, ok := get("/api/output/list").([]any); ok {
			r.Values["output_count"] = len(items)
		}
	} else {
		const api = "/control/api/v1"
		product := obj(api + "/system/product")
		text("model", product["productName"])
		text("version", product["softwareVersion"])
		format := obj(api + "/system/videoFormat")
		text("format", format["name"])
		number("frame_width", format["width"], 1, 65536)
		number("frame_height", format["height"], 1, 65536)
		boolean("recording", obj(api + "/transports/0/record")["recording"])
		if d.src.Kind == "bmd_camera" {
			number("iso", obj(api + "/video/iso")["iso"], 1, 10000000)
			number("white_balance", obj(api + "/video/whiteBalance")["whiteBalance"], 1, 100000)
			number("gain_db", obj(api + "/video/gain")["gain"], -128, 128)
			shutter := obj(api + "/video/shutter")
			number("shutter_speed", shutter["shutterSpeed"], 1, 10000000)
			if a, ok := shutter["shutterAngle"].(float64); ok && a > 0 && a <= 360 {
				r.Values["shutter_angle"] = a
			}
		} else {
			boolean("playing", get(api+"/transports/0/play"))
			number("uptime", obj(api + "/system/uptime")["uptimeSeconds"], 0, 1e12)
			if media, ok := obj(api + "/media/workingset")["workingset"].([]any); ok {
				r.Values["media_slots"] = len(media)
				for _, entry := range media {
					slot, _ := entry.(map[string]any)
					if slot["activeDisk"] != true && len(media) != 1 {
						continue
					}
					number("remaining_bytes", slot["remainingSpace"], 0, 1<<53)
					number("remaining_seconds", slot["remainingRecordTime"], 0, 1e12)
					break
				}
			}
		}
		text("timecode", obj(api + "/transports/0/timecode")["display"])
	}
	if denied {
		return failure("unavailable")
	}
	if len(r.Values) == 0 && len(r.Details) == 0 {
		if invalid {
			return failure("invalid")
		}
		return failure("unavailable")
	}
	return r
}
