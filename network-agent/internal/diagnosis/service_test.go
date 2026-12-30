package diagnosis

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"
	"time"
)

type blocked chan struct{}

func (ch blocked) Assess(context.Context, string, url.Values) (json.RawMessage, int) {
	<-ch
	return json.RawMessage(`{"sha256":"a"}`), 200
}

func (ch blocked) Alignment(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(`{"sha256":"a"}`), nil
}

func TestConcurrentRunsAndSnapshotIsolation(t *testing.T) {
	ch := make(blocked)
	now := time.Now()
	s := New(t.Context(), ch, nil, func() time.Time { return now })
	defer s.Close()
	start, end := 0., 3.
	in := Input{Trial: "T1", Start: &start, End: &end, Method: "e1_pyrca", Kind: "E1"}
	a, e := s.Start(in)
	b, f := s.Start(in)
	_, busy := s.Start(in)
	close(ch)
	s.Wait()
	if e != nil || f != nil || busy != ErrBusy || a.ID == b.ID {
		t.Fatal(e, f, busy)
	}
	r, e := s.Get(t.Context(), a.ID)
	if e != nil {
		t.Fatal(e)
	}
	r.Report[0] = 0
	if _, e = s.Get(t.Context(), a.ID); e != nil {
		t.Fatal(e)
	}
	now = now.Add(time.Hour)
	if _, e = s.Get(t.Context(), a.ID); e != ErrMissing {
		t.Fatal(e)
	}
}
