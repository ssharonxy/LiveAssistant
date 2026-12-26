// Package media manages independent, read-only Agent B recordings.
package media

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Session   string    `json:"session_id"`
	Trial     string    `json:"trial_id"`
	Collector string    `json:"collector_id"`
	Mode      string    `json:"mode"`
	Graph     string    `json:"graph_rev"`
	Stream    string    `json:"stream_session_id"`
	Start     time.Time `json:"trial_start_utc"`
	Until     time.Time `json:"authorized_until"`
	ErrorMS   *float64  `json:"clock_error_ms"`
	Root      string    `json:"output_dir"`
	Segment   int       `json:"segment_s"`
	Sources   []Source  `json:"sources"`
}

type Source struct {
	ID          string   `json:"source_id"`
	Point       string   `json:"point_id"`
	Boundary    string   `json:"boundary"`
	Kind        string   `json:"adapter"`
	File        string   `json:"file,omitempty"`
	EndpointEnv string   `json:"endpoint_env,omitempty"`
	Device      string   `json:"device,omitempty"`
	FPS         string   `json:"fps,omitempty"`
	Format      string   `json:"size,omitempty"`
	Offset      *float64 `json:"offset_s,omitempty"`
	Verified    bool     `json:"verified"`
	SameSession bool     `json:"same_session,omitempty"`
	Independent bool     `json:"independent,omitempty"`
}

type Part struct {
	Name    string          `json:"name"`
	Start   float64         `json:"start_s"`
	End     float64         `json:"end_s"`
	SHA     string          `json:"sha256"`
	Streams json.RawMessage `json:"streams"`
}
type Track struct {
	Source
	Status   string    `json:"status"`
	UTC      time.Time `json:"host_utc"`
	Mono     int64     `json:"mono_ns"`
	Segments []Part    `json:"segments"`
	Errors   []string  `json:"errors,omitempty"`
}
type Bundle struct {
	Config
	Tracks  []Track   `json:"tracks"`
	Ended   time.Time `json:"ended_at"`
	Version string    `json:"ffmpeg_version"`
}

var name = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

func Load(path string) (Config, error) {
	var c Config
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF {
		return c, errors.New("invalid media configuration")
	}
	if c.Segment == 0 {
		c.Segment = 60
	}
	return c, c.Validate()
}
func (c Config) Validate() error {
	if !regexp.MustCompile(`^S[0-9]+$`).MatchString(c.Session) || !regexp.MustCompile(`^T[0-9]+$`).MatchString(c.Trial) || !name.MatchString(c.Collector) || !name.MatchString(c.Graph) || !name.MatchString(c.Stream) || c.Start.IsZero() || c.ErrorMS == nil || *c.ErrorMS < 0 || !filepath.IsAbs(c.Root) || c.Segment < 1 || c.Segment > 600 || len(c.Sources) == 0 {
		return errors.New("invalid trial, clock or output")
	}
	if c.Mode != "MOCK" && (c.Mode != "LIVE" || !c.Until.After(time.Now()) || !c.Until.After(c.Start)) {
		return errors.New("recording not authorized")
	}
	seen := map[string]bool{}
	for _, s := range c.Sources {
		if !name.MatchString(s.ID) || !name.MatchString(s.Boundary) || !regexp.MustCompile(`^(P[123]|A[123]|V[012])$`).MatchString(s.Point) || seen[s.Point] {
			return errors.New("invalid or duplicate point")
		}
		seen[s.Point] = true
		if !s.Verified {
			continue
		}
		if s.Point == "P2" && (!s.SameSession || s.Boundary != "receiver" && s.Boundary != "sender_copy" || s.Kind == "avfoundation") {
			return errors.New("P2 must be the same encoded session")
		}
		if s.Point == "P3" && (!s.Independent || s.Boundary != "playback") {
			return errors.New("P3 requires independent playback")
		}
		boundaries := map[string]string{"P1": "pgm", "A1": "pre_mute", "A2": "physical_output", "A3": "switcher_input", "V0": "reference", "V1": "switcher_input", "V2": "encoder_input"}
		if want, ok := boundaries[s.Point]; ok && (s.Boundary != want || s.Point == "V0" && !s.Independent) {
			return errors.New("wrong or unverified physical boundary")
		}
		if c.Mode == "MOCK" && s.Kind != "file" {
			return errors.New("MOCK only accepts test files")
		}
		switch s.Kind {
		case "file":
			if !filepath.IsAbs(s.File) || s.Offset == nil || *s.Offset < 0 || !regexp.MustCompile(`(?i)\.(mp4|mkv|mov|wav|ts|flv|webm)$`).MatchString(s.File) {
				return errors.New("file and offset_s required")
			}
		case "avfoundation":
			if !regexp.MustCompile(`^([0-9]+|none):([0-9]+|none)$`).MatchString(s.Device) || !regexp.MustCompile(`^[0-9]+(\.[0-9]+|/[0-9]+)?$`).MatchString(s.FPS) || !regexp.MustCompile(`^[0-9]+x[0-9]+$`).MatchString(s.Format) {
				return errors.New("verified device:audio, fps and size required")
			}
		case "relay":
			u, e := url.Parse(os.Getenv(s.EndpointEnv))
			if e != nil || u.Host == "" || s.Point != "P2" || u.Scheme != "rtmp" && u.Scheme != "rtmps" {
				return errors.New("authorized P2 relay missing")
			}
		default:
			return errors.New("unsupported media adapter")
		}
	}
	return nil
}
func (c Config) Dir() string { return filepath.Join(c.Root, c.Mode, c.Session, c.Trial, c.Collector) }
func save(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	if e = os.WriteFile(path+".partial", b, 0600); e != nil {
		return e
	}
	return os.Rename(path+".partial", path)
}
func hash(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	return fmt.Sprintf("%x", h.Sum(nil)), e
}
func inspect(path string, start float64) (Part, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-show_entries", "format=duration:stream=index,codec_type,codec_name,width,height,start_time,time_base,avg_frame_rate,channels,sample_rate", "-of", "json", path).Output()
	var probe struct {
		Format  struct{ Duration string }
		Streams []json.RawMessage
	}
	if e != nil || json.Unmarshal(b, &probe) != nil || len(probe.Streams) == 0 {
		return Part{}, errors.New("probe failed")
	}
	duration, e := strconv.ParseFloat(probe.Format.Duration, 64)
	if e != nil || duration <= 0 {
		return Part{}, errors.New("missing duration")
	}
	sha, e := hash(path)
	streams, _ := json.Marshal(probe.Streams)
	return Part{filepath.Base(path), start, start + duration, sha, streams}, e
}

func copyFile(ctx context.Context, source, dest string) error {
	info, e := os.Lstat(source)
	if e != nil || !info.Mode().IsRegular() {
		return errors.New("not a recording")
	}
	in, e := os.Open(source)
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.OpenFile(dest+".partial", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer out.Close()
	for ctx.Err() == nil {
		_, e = io.CopyN(out, in, 1<<20)
		if e == io.EOF {
			if e = out.Sync(); e != nil {
				return e
			}
			if e = out.Close(); e != nil {
				return e
			}
			return os.Rename(dest+".partial", dest)
		}
		if e != nil {
			return e
		}
	}
	return ctx.Err()
}

// Only finalized segments are indexed. Never store an endpoint or raw FFmpeg stderr.
func (c Config) capture(ctx context.Context, origin time.Time, s Source) Track {
	public := s
	public.File = ""
	public.EndpointEnv = ""
	public.Device = ""
	t := Track{Source: public, Status: "unavailable", UTC: time.Now().UTC(), Mono: time.Since(origin).Nanoseconds()}
	if !s.Verified {
		t.Errors = []string{"unverified"}
		return t
	}
	dir := filepath.Join(c.Dir(), s.Point)
	if os.Mkdir(dir, 0700) != nil {
		t.Errors = []string{"no_storage"}
		return t
	}
	add := func(path string, start, duration float64) {
		p, e := inspect(path, start)
		if e != nil {
			t.Errors = append(t.Errors, "probe_error")
			return
		}
		// With reset_timestamps=0 the muxed duration may include earlier segments.
		if duration > 0 {
			p.End = start + duration
		}
		t.Segments = append(t.Segments, p)
	}
	if s.Kind == "file" {
		path := filepath.Join(dir, "000000"+filepath.Ext(s.File))
		if copyFile(ctx, s.File, path) != nil {
			t.Errors = []string{"copy_error"}
			return t
		}
		add(path, *s.Offset, 0)
	} else {
		for attempt := 0; ctx.Err() == nil && attempt < 4; attempt++ {
			if attempt > 0 {
				select {
				case <-ctx.Done():
					break
				case <-time.After(time.Second << uint(attempt-1)):
				}
				if ctx.Err() != nil {
					break
				}
			}
			prefix := strconv.Itoa(attempt) + "-"
			args := []string{"-nostdin", "-v", "error", "-n", "-progress", "pipe:1"}
			if s.Kind == "relay" {
				args = append(args, "-rw_timeout", "5000000", "-i", os.Getenv(s.EndpointEnv), "-map", "0:v?", "-map", "0:a?", "-c", "copy")
			} else {
				args = append(args, "-f", "avfoundation", "-framerate", s.FPS, "-video_size", s.Format, "-i", s.Device, "-map", "0:v?", "-map", "0:a?", "-c:v", "libx264", "-preset", "veryfast", "-fps_mode", "passthrough", "-c:a", "pcm_s16le")
			}
			list := prefix + "segments.csv"
			args = append(args, "-f", "segment", "-segment_time", strconv.Itoa(c.Segment), "-segment_list", list, "-segment_list_type", "csv", "-reset_timestamps", "0", prefix+"%06d.mkv")
			cmd := exec.CommandContext(ctx, "ffmpeg", args...)
			cmd.Dir = dir
			cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
			cmd.WaitDelay = 5 * time.Second
			output, _ := cmd.StdoutPipe()
			start := time.Now()
			if e := cmd.Start(); e != nil {
				t.Errors = append(t.Errors, "start_failed")
				break
			}
			scan := bufio.NewScanner(output)
			stats := map[string]any{}
			for scan.Scan() {
				k, v, _ := strings.Cut(scan.Text(), "=")
				v = strings.TrimSpace(v)
				switch k {
				case "drop_frames", "dup_frames", "frame", "out_time_us":
					stats[k] = v
				case "progress":
					stats["utc"] = time.Now().UTC()
					stats["attempt"] = attempt
					save(filepath.Join(dir, "progress.json"), stats)
				}
			}
			err := cmd.Wait()
			if n, _ := strconv.Atoi(fmt.Sprint(stats["drop_frames"])); n > 0 {
				t.Errors = append(t.Errors, "dropped_frames")
			}
			file, e := os.Open(filepath.Join(dir, list))
			if e == nil {
				rows, _ := csv.NewReader(file).ReadAll()
				file.Close()
				for _, r := range rows {
					if len(r) != 3 || filepath.Base(r[0]) != r[0] {
						continue
					}
					off, e := strconv.ParseFloat(r[1], 64)
					end, endErr := strconv.ParseFloat(r[2], 64)
					if e == nil && endErr == nil && end > off && off >= 0 {
						add(filepath.Join(dir, r[0]), start.Sub(c.Start).Seconds()+off, end-off)
					} else {
						t.Errors = append(t.Errors, "segment_timing")
					}
				}
			}
			if ctx.Err() != nil {
				break
			}
			if err != nil || s.Kind == "relay" {
				t.Errors = append(t.Errors, "disconnected")
			} else {
				break
			}
		}
	}
	if len(t.Segments) > 0 {
		t.Status = "valid"
		if len(t.Errors) > 0 {
			t.Status = "partial"
		}
	}
	return t
}
func (c Config) Run(parent context.Context) error {
	if e := c.Validate(); e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if c.Mode == "LIVE" {
		var expire context.CancelFunc
		ctx, expire = context.WithDeadline(ctx, c.Until)
		defer expire()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(c.Start)):
	}
	dir := c.Dir()
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	now := time.Now()
	b := Bundle{Config: c, Tracks: make([]Track, len(c.Sources))}
	b.Root = ""
	b.Sources = nil
	var wg sync.WaitGroup
	for i, s := range c.Sources {
		wg.Add(1)
		go func(i int, s Source) { defer wg.Done(); b.Tracks[i] = c.capture(ctx, now, s) }(i, s)
	}
	wg.Wait()
	b.Ended = time.Now().UTC()
	version, _ := exec.Command("ffmpeg", "-version").Output()
	fmt.Sscanf(string(version), "ffmpeg version %s", &b.Version)
	manifest := filepath.Join(dir, "media.json")
	if e := save(manifest, b); e != nil {
		return e
	}
	sha, e := hash(manifest)
	if e != nil {
		return e
	}
	return save(filepath.Join(dir, "checksums.json"), map[string]string{"media.json": sha})
}
