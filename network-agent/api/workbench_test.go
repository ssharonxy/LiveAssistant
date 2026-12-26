package api

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProfilesAndLimits(t *testing.T) {
	s := newTestServer(t)
	b := NewWorkbench(t.TempDir(), "")
	defer b.Close()
	s.Workbench = b
	b.jobs["T1"] = &job{ID: "T1", Phase: "configured"}
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"trials", `{"trial_id":"T1","path":"/tmp"}`, 400},
		{"trials", `{"trial_id":"T2"}`, 404},
		{"trials", `{"trial_id":"T1"}`, 200},
		{"trials", `{"trial_id":"T1"}`, 200},
		{"trials/T1/start", "", 409},
		{"trials/T1/stop", "", 200},
		{"diagnoses", `{"trial_id":"T1","start_s":0,"end_s":601,"kind":"E1"}`, 400},
		{"diagnoses", `{"trial_id":"T1","start_s":0,"end_s":60,"kind":"E1","hide":["truth"]}`, 400},
		{"diagnoses", `{"trial_id":"T1","start_s":0,"end_s":60,"kind":"E1","file":"path"}`, 400},
	} {
		if r := call(s, "POST", tc.path, tc.body); r.Code != tc.code {
			t.Fatalf("%s: %d %s", tc.path, r.Code, r.Body.String())
		}
	}
}

func TestDiagnosisReviewAndSealedPreview(t *testing.T) {
	s := newTestServer(t)
	dir := t.TempDir()
	log := filepath.Join(dir, "reviews")
	b := NewWorkbench(dir, log)
	s.Workbench = b
	old := evidenceClient
	defer func() { b.Close(); evidenceClient = old }()
	id := fmt.Sprintf("%x", sha256.Sum256([]byte("preview")))
	evidenceClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		body := `{"sha256":"digest","clips":[{"id":"` + id + `"}]}`
		if strings.HasSuffix(r.URL.Path, "/assessment") {
			if r.URL.Query().Get("kind") != "E1" || strings.Contains(r.URL.RawQuery, "question") {
				t.Error("unexpected planner request")
			}
			body = `{"sha256":"digest","status":"normal"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	w := call(s, "POST", "diagnoses", `{"trial_id":"T1","start_s":0,"end_s":60,"question":"人声缺失吗"}`)
	var d diagnosis
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &d) != nil {
		t.Fatal(w)
	}
	path := "diagnoses/" + d.ID
	b.wg.Wait()
	if r := call(s, "GET", path, ""); r.Code != 200 || !strings.Contains(r.Body.String(), "completed") {
		t.Fatal(r)
	}
	if call(s, "POST", path+"/review", `{"operator":"user1","decision":"retest"}`).Code != 200 {
		t.Fatal("review")
	}
	if st, e := os.Stat(log); e != nil || st.Size() == 0 {
		t.Fatal(e)
	}
	dst := filepath.Join(dir, "T1", "previews")
	if e := os.MkdirAll(dst, 0700); e != nil {
		t.Fatal(e)
	}
	for _, v := range []string{"preview", "changed"} {
		if e := os.WriteFile(filepath.Join(dst, id+".mp4"), []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
		r := call(s, "GET", "media/"+id+"/clip?trial_id=T1", "")
		if v == "preview" && r.Body.String() != v || v == "changed" && r.Code != 409 {
			t.Fatal(r)
		}
	}
	if call(s, "GET", "media/"+strings.Repeat("0", 64)+"/clip?trial_id=T1", "").Code != 403 {
		t.Fatal("unexpected media")
	}
	b.mu.Lock()
	b.runs[d.ID].Created = time.Now().Add(-time.Hour)
	b.mu.Unlock()
	if call(s, "GET", path, "").Code != 404 {
		t.Fatal("stale diagnosis")
	}
}
