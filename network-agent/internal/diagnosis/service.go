package diagnosis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sync"
	"time"
)

type Run struct {
	ID      string          `json:"run_id"`
	Trial   string          `json:"trial_id"`
	Status  string          `json:"status"`
	Failure int             `json:"failure_status,omitempty"`
	Report  json.RawMessage `json:"report,omitempty"`
	Created time.Time       `json:"created_at"`
	Reviews []Review        `json:"reviews,omitempty"`
}

type Review struct {
	Decision string `json:"decision"`
	Operator string `json:"operator"`
	Note     string `json:"note"`
}

var (
	ErrBusy          = errors.New("busy")
	ErrExpired       = errors.New("report expired")
	ErrMissing       = errors.New("unknown run")
	ErrInvalidReview = errors.New("invalid review")
	ErrReviewStore   = errors.New("review write failed")
	ErrIncomplete    = errors.New("run incomplete")
)

type Evidence interface {
	Assess(context.Context, string, url.Values) (json.RawMessage, int)
	Alignment(context.Context, string) (json.RawMessage, error)
}

type Journal interface{ Append(Run, Review) error }

type Service struct {
	ctx     context.Context
	reader  Evidence
	journal Journal
	now     func() time.Time
	mu      sync.Mutex
	wg      sync.WaitGroup
	runs    map[string]*Run
	active  int
	last    int64
	closed  bool
}

func New(ctx context.Context, reader Evidence, journal Journal, now func() time.Time) *Service {
	return &Service{ctx: ctx, reader: reader, journal: journal, now: now, runs: make(map[string]*Run)}
}

func (b *Service) Wait() { b.wg.Wait() }

func (b *Service) Close() { b.mu.Lock(); b.closed = true; b.mu.Unlock(); b.Wait() }

func (b *Service) Start(in Input) (Run, error) {
	q, err := in.Query()
	if err != nil {
		return Run{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.active >= 2 {
		return Run{}, ErrBusy
	}
	now := b.now().UTC()
	for key, v := range b.runs {
		if now.Sub(v.Created) > 30*time.Minute {
			delete(b.runs, key)
		}
	}
	if len(b.runs) >= 128 {
		var oldest *Run
		for _, v := range b.runs {
			if v.Status != "running" && (oldest == nil || v.Created.Before(oldest.Created)) {
				oldest = v
			}
		}
		if oldest != nil {
			delete(b.runs, oldest.ID)
		}
	}
	n := now.UnixNano()
	if n <= b.last {
		n = b.last + 1
	}
	b.last = n
	id := fmt.Sprintf("R%d", n)
	run := &Run{ID: id, Trial: in.Trial, Created: now, Status: "running"}
	b.runs[id] = run
	b.active++
	snapshot := *run
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		data, code := b.reader.Assess(b.ctx, in.Trial, q)
		b.mu.Lock()
		defer b.mu.Unlock()
		b.active--
		if code == 200 {
			run.Status = "completed"
			run.Report = data
		} else {
			run.Status = "failed"
			run.Failure = code
		}
	}()

	return snapshot, nil
}

func (b *Service) current(id string) *Run {
	r := b.runs[id]
	if r == nil || b.now().Sub(r.Created) > 30*time.Minute {
		return nil
	}
	return r
}

// Read a snapshot without holding the scheduler lock across the evidence request.
func (b *Service) Get(ctx context.Context, id string) (Run, error) {
	b.mu.Lock()
	run := b.current(id)
	if run == nil {
		b.mu.Unlock()
		return Run{}, ErrMissing
	}
	view := *run
	view.Reviews = slices.Clone(run.Reviews)
	view.Report = slices.Clone(run.Report)
	b.mu.Unlock()
	if view.Status == "completed" {
		var previous, current struct {
			SHA     string `json:"sha256"`
			Context string `json:"context_sha256"`
		}
		data, err := b.reader.Alignment(ctx, view.Trial)
		b.mu.Lock()
		valid := b.current(id) == run
		b.mu.Unlock()
		if !valid || err != nil || json.Unmarshal(data, &current) != nil || json.Unmarshal(view.Report, &previous) != nil || previous.SHA == "" || previous.SHA != current.SHA || previous.Context != current.Context {
			return Run{}, ErrExpired
		}
	}
	return view, nil
}

func (b *Service) Review(ctx context.Context, id string, v Review) (bool, error) {
	view, err := b.Get(ctx, id)
	if err != nil {
		return false, err
	}
	if view.Status != "completed" {
		return false, ErrIncomplete
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	run := b.current(id)
	if run == nil || b.closed {
		return false, ErrExpired
	}
	if !simpleID.MatchString(v.Operator) || len(v.Note) > 1200 || !regexp.MustCompile("^(confirm|reject|retest)$").MatchString(v.Decision) || len(run.Reviews) >= 32 {
		return false, ErrInvalidReview
	}
	if b.journal != nil && b.journal.Append(view, v) != nil {
		return false, ErrReviewStore
	}
	run.Reviews = append(run.Reviews, v)
	return b.journal != nil, nil
}
