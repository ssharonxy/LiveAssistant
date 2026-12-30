package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/liveassistant/network-agent/internal/diagnosis"
)

type reviewFile string

func (path reviewFile) Append(run diagnosis.Run, v diagnosis.Review) error {
	f, e := os.OpenFile(string(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if err := json.NewEncoder(f).Encode(map[string]any{"run_id": run.ID, "trial_id": run.Trial, "utc": time.Now().UTC(), "review": v, "report": run.Report}); err != nil {
		return err
	}
	return f.Sync()
}

func (b *Workbench) Assess(ctx context.Context, trial string, q url.Values) (json.RawMessage, int) {
	res := b.lookup(ctx, trial, "assessment", q, 50*time.Second)
	return res.Bytes(), res.code
}

func (b *Workbench) Alignment(ctx context.Context, trial string) (json.RawMessage, error) {
	res := b.lookup(ctx, trial, "alignments", nil, 3*time.Second)
	if res.code != 200 {
		return nil, diagnosis.ErrExpired
	}
	return res.Bytes(), nil
}

func (b *Workbench) diagnoses(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/diagnoses")
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	var err error
	switch {
	case path == "" && r.Method == "POST":
		var in diagnosis.Input
		if !decodeRequest(w, r, &in) {
			http.Error(w, "invalid trial window", 400)
			return
		}
		var run diagnosis.Run
		run, err = b.diagnosis.Start(in)
		if err == nil {
			writeJSON(w, 202, run)
			return
		}
	case len(parts) == 1 && r.Method == "GET":
		var run diagnosis.Run
		run, err = b.diagnosis.Get(r.Context(), parts[0])
		if err == nil {
			writeJSON(w, 200, run)
			return
		}
	case len(parts) == 2 && parts[1] == "review" && r.Method == "POST":
		var v diagnosis.Review
		if !decodeRequest(w, r, &v) {
			http.Error(w, "invalid review", 400)
			return
		}
		var persisted bool
		persisted, err = b.diagnosis.Review(r.Context(), parts[0], v)
		if err == nil {
			writeJSON(w, 200, map[string]any{"review": v, "persisted": persisted})
			return
		}
	default:
		http.Error(w, "method not allowed", 405)
		return
	}
	code := map[error]int{diagnosis.ErrBusy: 429, diagnosis.ErrMissing: 404, diagnosis.ErrExpired: 403, diagnosis.ErrIncomplete: 405, diagnosis.ErrReviewStore: 503}[err]
	if errors.Is(err, diagnosis.ErrMissing) {
		http.NotFound(w, r)
		return
	}
	if code == 0 {
		code = 400
	}
	http.Error(w, err.Error(), code)
}
