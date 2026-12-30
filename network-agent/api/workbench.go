package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/media"
)

type Workbench struct {
	lab              Lab
	importMu         sync.Mutex
	selected         func(string) bool
	archive, reviews string
	mu               sync.Mutex
	current          *job
	jobs             map[string]*job
	runs             map[string]*diagnosis
	active           int
	cancel           context.CancelFunc
	ctx              context.Context
	wg               sync.WaitGroup
	closed           bool
}

func NewWorkbench(archive, reviews string) *Workbench {
	ctx, cancel := context.WithCancel(context.Background())
	return &Workbench{archive: archive, reviews: reviews, jobs: make(map[string]*job), runs: make(map[string]*diagnosis), ctx: ctx, cancel: cancel}
}
func (b *Workbench) Close() { b.mu.Lock(); b.closed = true; b.cancel(); b.mu.Unlock(); b.wg.Wait() }

type diagnosis struct {
	ID      string          `json:"run_id"`
	Trial   string          `json:"trial_id"`
	Status  string          `json:"status"`
	Failure int             `json:"failure_status,omitempty"`
	Report  json.RawMessage `json:"report,omitempty"`
	Created time.Time       `json:"created_at"`
	Reviews []review        `json:"reviews,omitempty"`
}
type review struct {
	Decision string `json:"decision"`
	Operator string `json:"operator"`
	Note     string `json:"note"`
}
type input struct {
	Trial    string   `json:"trial_id"`
	Kind     string   `json:"kind"`
	Start    *float64 `json:"start_s"`
	End      *float64 `json:"end_s"`
	Method   string   `json:"method"`
	Budget   *int     `json:"query_budget"`
	Hide     []string `json:"hide"`
	Question string   `json:"question"`
}

// Fixed budgets keep closed-set experiments separate from legacy B2–B4.
var protocols = map[string]struct {
	kind   string
	budget int
}{
	"e1_strict": {"E1", 3}, "e1_bayes": {"E1", 3}, "e1_pyrca": {"E1", 3},
	"e1_pair_12": {"E1", 2}, "e1_pair_13": {"E1", 2}, "e1_pair_23": {"E1", 2},
	"e1_branch": {"E1", 2}, "e1_gain": {"E1", 2}, "e1_plan": {"E1", 2},
	"e2_intent": {"E2", 1}, "e3_window_1": {"E3", 1}, "e3_window_2": {"E3", 2},
}
var legacyMethod = regexp.MustCompile("^(B[0-4]|full|adaptive|agent)$")
var trialID = regexp.MustCompile(`^T[0-9]{1,30}$`)
var simpleID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

func decodeRequest(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

// The privileged client is built from a fixed loopback destination by proxy.
// Keep response bodies bounded even for internally initiated lookups.
type response struct {
	bytes.Buffer
	code int
}

func (r *response) Header() http.Header  { return http.Header{} }
func (r *response) WriteHeader(code int) { r.code = code }
func lookup(ctx context.Context, tid, route string, q url.Values, timeout time.Duration) *response {
	local, _ := http.NewRequestWithContext(ctx, "GET", "http://localhost/api/v1/trials/"+tid+"/"+route+"?"+q.Encode(), nil)
	out := &response{}
	client := *evidenceClient
	client.Timeout = timeout
	proxy(out, local, &client)
	return out
}
func (b *Workbench) clip(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "read only", 405)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/media/"), "/")
	tid := r.URL.Query().Get("trial_id")
	if b.archive == "" || len(parts) != 2 || parts[1] != "clip" || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(parts[0]) || !trialID.MatchString(tid) {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	catalog := lookup(r.Context(), tid, "alignments", nil, 3*time.Second)
	var data struct{ Clips []struct{ ID string } }
	ok := false
	if catalog.code == 200 && json.Unmarshal(catalog.Bytes(), &data) == nil {
		for _, clip := range data.Clips {
			if clip.ID == id {
				ok = true
				break
			}
		}
	}
	if !ok {
		http.Error(w, "clip unavailable", 403)
		return
	}
	root, e := os.OpenRoot(b.archive)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	f, e := root.Open(filepath.Join(tid, "previews", id+".mp4"))
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > 256<<20 {
		http.Error(w, "invalid preview", 413)
		return
	}
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil || fmt.Sprintf("%x", h.Sum(nil)) != id {
		http.Error(w, "preview changed", 409)
		return
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		http.Error(w, "seek failed", 503)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, "clip.mp4", st.ModTime(), f)
}

func (b *Workbench) diagnoses(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/diagnoses")
	if path == "" && r.Method == "POST" {
		var in input
		if !decodeRequest(w, r, &in) || !trialID.MatchString(in.Trial) || in.Start == nil || in.End == nil || *in.Start < 0 || *in.End <= *in.Start || *in.End-*in.Start > 600 || len(in.Question) > 600 {
			http.Error(w, "invalid trial window", 400)
			return
		}
		if in.Kind == "" {
			switch {
			case strings.Contains(in.Question, "延时") || strings.Contains(in.Question, "延迟"):
				in.Kind = "E3"
			case strings.Contains(in.Question, "画面") || strings.Contains(in.Question, "视频"):
				in.Kind = "E2"
			case strings.Contains(in.Question, "声音") || strings.Contains(in.Question, "人声") || strings.Contains(in.Question, "音频"):
				in.Kind = "E1"
			}
		}
		if in.Method == "" {
			in.Method = "adaptive"
		}
		if protocol, ok := protocols[in.Method]; ok {
			if in.Kind != protocol.kind || (in.Budget != nil && *in.Budget != protocol.budget) {
				http.Error(w, "invalid diagnosis protocol", 400)
				return
			}
			in.Budget = &protocol.budget
		} else if !regexp.MustCompile("^E[123]$").MatchString(in.Kind) || !legacyMethod.MatchString(in.Method) || in.Budget != nil && (*in.Budget < 0 || *in.Budget > 8) {
			http.Error(w, "invalid diagnosis options", 400)
			return
		}
		for _, p := range in.Hide {
			if !regexp.MustCompile("^(A[1-3]|P[1-3]|V[0-2]|D1|N1)$").MatchString(p) {
				http.Error(w, "invalid point", 400)
				return
			}
		}
		q := url.Values{"start_s": {fmt.Sprint(*in.Start)}, "end_s": {fmt.Sprint(*in.End)}, "kind": {in.Kind}, "method": {in.Method}}
		if in.Budget != nil {
			q.Set("budget", strconv.Itoa(*in.Budget))
		}
		if len(in.Hide) > 0 {
			q.Set("hide", strings.Join(in.Hide, ","))
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.closed || b.active >= 2 {
			http.Error(w, "busy", 429)
			return
		}
		now := time.Now().UTC()
		for key, v := range b.runs {
			if now.Sub(v.Created) > 30*time.Minute {
				delete(b.runs, key)
			}
		}
		if len(b.runs) >= 128 {
			var oldest *diagnosis
			for _, v := range b.runs {
				if v.Status != "running" && (oldest == nil || v.Created.Before(oldest.Created)) {
					oldest = v
				}
			}
			if oldest != nil {
				delete(b.runs, oldest.ID)
			}
		}
		id := fmt.Sprintf("R%d", now.UnixNano())
		run := &diagnosis{ID: id, Trial: in.Trial, Created: now, Status: "running"}
		b.runs[id] = run
		b.active++
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			result := lookup(b.ctx, in.Trial, "assessment", q, 50*time.Second)
			b.mu.Lock()
			defer b.mu.Unlock()
			b.active--
			if result.code == 200 {
				run.Status = "completed"
				run.Report = result.Bytes()
			} else {
				run.Status = "failed"
				run.Failure = result.code
			}
		}()
		writeJSON(w, 202, run)
		return
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	b.mu.Lock()
	defer b.mu.Unlock()
	run := b.runs[parts[0]]
	if run == nil || time.Since(run.Created) > 30*time.Minute {
		http.NotFound(w, r)
		return
	}
	if run.Status == "completed" {
		// Recheck access even for cached reports after an index switch or grant expiry.
		var previous, current struct {
			SHA     string `json:"sha256"`
			Context string `json:"context_sha256"`
		}
		b.mu.Unlock()
		check := lookup(r.Context(), run.Trial, "alignments", nil, 3*time.Second)
		b.mu.Lock()
		if b.runs[run.ID] != run || check.code != 200 || json.Unmarshal(check.Bytes(), &current) != nil || json.Unmarshal(run.Report, &previous) != nil || previous.SHA == "" || previous.SHA != current.SHA || previous.Context != current.Context {
			http.Error(w, "report expired", 403)
			return
		}
	}
	if len(parts) == 1 && r.Method == "GET" {
		writeJSON(w, 200, run)
		return
	}
	if len(parts) == 2 && parts[1] == "review" && r.Method == "POST" && run.Status == "completed" {
		var v review
		if !decodeRequest(w, r, &v) || !simpleID.MatchString(v.Operator) || len(v.Note) > 1200 || !regexp.MustCompile("^(confirm|reject|retest)$").MatchString(v.Decision) || len(run.Reviews) >= 32 {
			http.Error(w, "invalid review", 400)
			return
		}
		if b.reviews != "" {
			f, e := os.OpenFile(b.reviews, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if e != nil {
				http.Error(w, "review unavailable", 503)
				return
			}
			defer f.Close()
			if json.NewEncoder(f).Encode(map[string]any{"run_id": run.ID, "trial_id": run.Trial, "utc": time.Now().UTC(), "review": v, "report": run.Report}) != nil || f.Sync() != nil {
				http.Error(w, "review write failed", 503)
				return
			}
		}
		run.Reviews = append(run.Reviews, v)
		writeJSON(w, 200, map[string]any{"review": v, "persisted": b.reviews != ""})
		return
	}
	http.Error(w, "method not allowed", 405)
}

type job struct {
	profile Profile
	ID      string            `json:"trial_id"`
	Phase   string            `json:"phase"`
	A       *collector.Config `json:"-"`
	B       *media.Config     `json:"-"`
	stop    context.CancelFunc
	agent   *collector.Manager
}
