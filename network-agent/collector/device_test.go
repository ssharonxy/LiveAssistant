package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type deviceTransport func(*http.Request) *http.Response

func (f deviceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func profile(t *testing.T) Config {
	t.Helper()
	data, err := os.ReadFile("../config/8306.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var c Config
	if e := json.Unmarshal(data, &c); e != nil {
		t.Fatal(e)
	}
	if c.validate() == nil {
		t.Fatal("unconfigured profile enabled")
	}
	c.ClockError = new(float64)
	c.Expires = time.Now().Add(time.Minute)
	c.Root = t.TempDir()
	for i := range c.Sources {
		s := &c.Sources[i]
		if s.Verified {
			t.Fatal("sample must not be enabled")
		}
		s.Verified = true
		s.DeviceURL = strings.ReplaceAll(s.DeviceURL, "192.0.2.", "192.168.10.")
		s.Target = strings.ReplaceAll(s.Target, "192.0.2.", "192.168.10.")
	}
	if e := c.validate(); e != nil {
		t.Fatal(e)
	}
	return c
}
func TestDeviceConfigAndPrivacy(t *testing.T) {
	c := profile(t)
	for _, url := range []string{"http://127.0.0.1:80", "https://10.0.0.2:0", "http://10.0.0.1:80/sys/reset",
		"http://host:80", "http://user@10.0.0.1:80", "http://10.0.0.1:80?x=1", "https://10.0.0.1:80#x", "https://8.8.8.8:443"} {
		s := c.Sources[2]
		s.DeviceURL = url
		if validateDevice(s) == nil {
			t.Fatal("accepted URL", url)
		}
	}
	s := c.Sources[5]
	s.PasswordEnv = "PATH"
	if validateDevice(s) == nil {
		t.Fatal("unrelated variable")
	}
	status := New(c, nil).Status()
	data, _ := json.Marshal(status)
	rec, err := begin(c, c.Sources)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(filepath.Join(rec.dir, "context.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"192.168.10", "KILOVIEW_8306", "password_env", "device_url", "target_ip"} {
		if bytes.Contains(data, []byte(v)) || bytes.Contains(archive, []byte(v)) {
			t.Fatal("address or credential name leaked")
		}
	}
	c.Mode = "MOCK"
	c.Purpose = "research"
	if c.validate() == nil {
		t.Fatal("live adapter in mock")
	}
}
func TestDeviceRESTFixtures(t *testing.T) {
	c := profile(t)
	t.Setenv(c.Sources[5].PasswordEnv, "fixture-token")
	bmd := map[string]string{
		"/system/product":      `{"productName":"Studio","softwareVersion":"1.0","secret":"private"}`,
		"/system/videoFormat":  `{"name":"1080p","width":1920,"height":1080}`,
		"/transports/0/record": `{"recording":false}`, "/transports/0/timecode": `{"display":"00:01:02:03"}`,
	}
	camera := map[string]string{"/video/iso": `{"iso":800}`, "/video/whiteBalance": `{"whiteBalance":5600}`,
		"/video/shutter": `{"shutterAngle":172.8}`, "/video/gain": `{"gain":-6}`}
	deck := map[string]string{"/transports/0/play": "true", "/system/uptime": `{"uptimeSeconds":90}`,
		"/media/workingset": `{"workingset":[null,{"activeDisk":true,"remainingSpace":50000,"remainingRecordTime":83}]}`}
	decoder := map[string]string{"/info/get": `{"result":"ok","data":{"firmware_version":"1","serial_number":"private","device_name":"fixture-token"}}`,
		"/preview/get": `{"result":"ok","data":{"position":[{"resolution":"1080p","status":2,"stream_url":"private"}]}}`,
		"/output/list": `{"result":"ok","data":[{},{}]}`}
	for _, idx := range []int{2, 4, 5} {
		s := c.Sources[idx]
		t.Run(s.Kind, func(t *testing.T) {
			d := newRESTDevice(s)
			defer d.Close()
			expected := map[string]string{}
			token := ""
			if idx == 5 {
				token = "fixture-token"
				for path, body := range decoder {
					expected["/api"+path] = body
				}
			} else {
				for path, body := range bmd {
					expected["/control/api/v1"+path] = body
				}
				other := camera
				if idx == 4 {
					other = deck
				}
				for path, body := range other {
					expected["/control/api/v1"+path] = body
				}
			}
			d.client.Transport = deviceTransport(func(r *http.Request) *http.Response {
				body, ok := expected[r.URL.Path]
				if !ok || r.Method != "GET" || r.URL.String() != s.DeviceURL+r.URL.Path || r.Header.Get("app") != token || r.Body != nil {
					t.Fatalf("unexpected request %s %s", r.Method, r.URL)
				}
				delete(expected, r.URL.Path)
				return reply(200, body)
			})
			v := d.Poll(context.Background())
			raw, _ := json.Marshal(v)
			if len(expected) > 0 || v.Status != "valid" || bytes.Contains(raw, []byte("private")) || bytes.Contains(raw, []byte("fixture-token")) {
				t.Fatal(expected, string(raw))
			}
			for key := range v.Values {
				if d.Units()[key] == "" {
					t.Fatal("missing unit", key)
				}
			}
			if idx != 5 && (v.Values["recording"] != false || v.Details["timecode"] != "00:01:02:03") {
				t.Fatal(v)
			}
			switch idx {
			case 2:
				if v.Values["iso"] != float64(800) || v.Values["shutter_angle"] != 172.8 {
					t.Fatal(v)
				}
			case 4:
				if v.Values["playing"] != true || v.Values["remaining_seconds"] != float64(83) {
					t.Fatal(v)
				}
			case 5:
				if v.Values["output_count"] != 2 || v.Values["preview_status"] != float64(2) {
					t.Fatal(v)
				}
			}
		})
	}
}
func TestDeviceNoRedirectOrUnverifiedRequests(t *testing.T) {
	s := profile(t).Sources[5]
	d := newRESTDevice(s)
	defer d.Close()
	calls := 0
	d.client.Transport = deviceTransport(func(r *http.Request) *http.Response {
		calls++
		if strings.Contains(r.URL.Path, "sys/") {
			t.Fatal("redirect followed")
		}
		out := reply(302, "")
		out.Header.Set("Location", "/sys/reboot")
		return out
	})
	t.Setenv(s.PasswordEnv, "")
	if d.Poll(context.Background()).Status != "unavailable" || calls != 0 {
		t.Fatal("missing token")
	}
	t.Setenv(s.PasswordEnv, "secret")
	d.src.Verified = false
	if d.Poll(context.Background()).Status != "unknown" || calls != 0 {
		t.Fatal("unverified")
	}
	d.src.Verified = true
	if d.Poll(context.Background()).Status != "unavailable" || calls != 3 {
		t.Fatal(calls)
	}
	calls = 0
	d.client.Transport = deviceTransport(func(*http.Request) *http.Response { calls++; return reply(403, "") })
	if d.Poll(context.Background()).Status != "unavailable" || calls != 1 {
		t.Fatal("authorization failure should stop poll")
	}
	for _, body := range []string{"bad", strings.Repeat("a", 256*1024+1), `{"result":"error","data":{"status":1}}`} {
		d.client.Transport = deviceTransport(func(*http.Request) *http.Response { return reply(200, body) })
		if d.Poll(context.Background()).Status != "invalid" {
			t.Fatal("bad response accepted")
		}
	}
}
func TestReadOnlyScene(t *testing.T) {
	if string(sceneRequest("scene_a")) != "/yosc:req/sscurrent_ex\x00\x00,s\x00\x00scene_a\x00" || sceneRequest("other") != nil {
		t.Fatal("request")
	}
	packet := append(oscString("/yosc:ok/sscurrent_ex"), oscString(",sis")...)
	packet = append(packet, oscString("scene_a")...)
	packet = append(packet, 0, 0, 0, 19)
	packet = append(packet, oscString("modified")...)
	if n, ok := parseScene(packet, "scene_a"); !ok || n != 19 {
		t.Fatal(n)
	}
	if _, ok := parseScene(packet, "scene_b"); ok {
		t.Fatal("crossed scene")
	}
	for i := 0; i < len(packet); i++ {
		if _, ok := parseScene(packet[:i], "scene_a"); ok {
			t.Fatal(i)
		}
	}
	m := newMixer(profile(t).Sources[1])
	m.read = func(ctx context.Context, ip, name string) (int, bool) { return 19, name == "scene_a" }
	if r := m.Poll(context.Background()); r.Values["scene_a"] != 19 || len(r.Values) != 1 {
		t.Fatal(r)
	}
}
func TestATEMSnapshot(t *testing.T) {
	a := newSwitcher(profile(t).Sources[0])
	a.read = func(context.Context, string) ([]byte, error) {
		return []byte(`{"model":"ATEM 4K8","program_input":0,"preview_input":7,"video_mode":27}`), nil
	}
	if v := a.Poll(context.Background()); v.Values["program_input"] != int64(0) || v.Values["preview_input"] != int64(7) {
		t.Fatal(v)
	}
	a.read = func(context.Context, string) ([]byte, error) { return []byte(`{"model":"4K8"}`), nil }
	if a.Poll(context.Background()).Status != "invalid" {
		t.Fatal("missing PGM")
	}
	a.read = func(context.Context, string) ([]byte, error) { return nil, errors.New("missing SDK") }
	if a.Poll(context.Background()).Status != "unavailable" {
		t.Fatal("missing SDK")
	}
}

func TestDeviceRecordAndSeal(t *testing.T) {
	c := profile(t)
	c.Sources = c.Sources[2:3]
	m := New(c, nil)
	d := m.adapters[0].(*deviceREST)
	d.client.Transport = deviceTransport(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/control/api/v1/system/product":
			return reply(200, `{"productName":"Studio Camera"}`)
		case "/control/api/v1/video/iso":
			return reply(200, `{"iso":800}`)
		case "/control/api/v1/transports/0/record":
			return reply(200, `{"recording":false}`)
		default:
			return reply(501, "")
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- m.Run(ctx) }()
	for ctx.Err() == nil && m.Status().Sources[0].Samples == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	sample := m.Status().Sources[0].Latest
	if sample.Status != "valid" || sample.Values["iso"] != float64(800) || sample.Values["recording"] != false ||
		sample.Missing["white_balance"] != "unavailable" || sample.Details["model"] != "Studio Camera" {
		t.Fatal(sample)
	}
	dir := filepath.Join(c.Root, c.Mode, c.Session, c.Trial, c.ID)
	files, err := filepath.Glob(filepath.Join(dir, "samples-*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatal("missing archived measurements")
	}
	raw, err := os.ReadFile(files[0])
	if err != nil || !bytes.Contains(raw, []byte(`"iso":800`)) || bytes.Contains(raw, []byte("192.168.10.")) {
		t.Fatal("incorrect archived sample")
	}
}
