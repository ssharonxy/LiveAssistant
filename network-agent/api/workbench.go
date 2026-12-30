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
	"strings"
	"sync"
	"time"

	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/internal/diagnosis"
	"github.com/liveassistant/network-agent/media"
)

type Workbench struct {
	lab       Lab
	importMu  sync.Mutex
	selected  func(string) bool
	archive   string
	client    *http.Client
	diagnosis *diagnosis.Service
	now       func() time.Time
	mu        sync.Mutex
	current   *job
	jobs      map[string]*job
	cancel    context.CancelFunc
	ctx       context.Context
	wg        sync.WaitGroup
	closed    bool
}

func NewWorkbench(archive, reviews string) *Workbench {
	ctx, cancel := context.WithCancel(context.Background())
	b := &Workbench{archive: archive, client: newEvidenceClient(), jobs: make(map[string]*job), ctx: ctx, cancel: cancel, now: time.Now}
	var journal diagnosis.Journal
	if reviews != "" {
		journal = reviewFile(reviews)
	}
	b.diagnosis = diagnosis.New(ctx, b, journal, func() time.Time { return b.now() })
	return b
}

func (b *Workbench) Close() {
	b.mu.Lock()
	b.closed = true
	b.cancel()
	b.mu.Unlock()
	b.diagnosis.Close()
	b.wg.Wait()
	b.client.CloseIdleConnections()
}

var trialID = regexp.MustCompile(`^T[0-9]{1,30}$`)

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

func (r *response) Header() http.Header { return http.Header{} }

func (r *response) WriteHeader(code int) { r.code = code }

func (b *Workbench) lookup(ctx context.Context, tid, route string, q url.Values, timeout time.Duration) *response {
	local, _ := http.NewRequestWithContext(ctx, "GET", "http://localhost/api/v1/trials/"+tid+"/"+route+"?"+q.Encode(), nil)
	out := &response{}
	client := *b.client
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
	catalog := b.lookup(r.Context(), tid, "alignments", nil, 3*time.Second)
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

type job struct {
	profile Profile
	ID      string            `json:"trial_id"`
	Phase   string            `json:"phase"`
	A       *collector.Config `json:"-"`
	B       *media.Config     `json:"-"`
	stop    context.CancelFunc
	agent   *collector.Manager
}
