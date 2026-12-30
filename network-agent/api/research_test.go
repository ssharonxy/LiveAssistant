package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liveassistant/network-agent/internal/diagnosis"
)

func TestResearchProtocol(t *testing.T) {
	protocols := diagnosis.Catalog()
	s := newTestServer(t)
	b := NewWorkbench(t.TempDir(), "")
	s.Workbench = b

	defer b.Close()
	var changed, timeout bool
	b.client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if timeout {
			return nil, context.DeadlineExceeded
		}
		q := r.URL.Query()
		body := `{"sha256":"digest","context_sha256":"v1"}`
		if strings.HasSuffix(r.URL.Path, "/assessment") {
			if q.Get("budget") != fmt.Sprint(protocols[q.Get("method")].Budget) || q.Get("kind") != protocols[q.Get("method")].Kind || q.Get("hide") != "A2" || q.Has("question") {
				t.Errorf("unexpected arguments: %s", q)
			}
		} else if changed {
			body = `{"sha256":"digest","context_sha256":"v2"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	const prefix = `{"trial_id":"T1","start_s":30,"end_s":40,`
	for _, bad := range []string{`"method":"e1_gain","kind":"E3"}`, `"method":"e1_gain","query_budget":3,"kind":"E1"}`, `"method":"e1_pyrca","kind":"E1","variant":"flip_A2"}`} {
		if w := call(s, "POST", "diagnoses", prefix+bad); w.Code != 400 {
			t.Fatal(w)
		}
	}
	submit := func(m string) string {
		w := call(s, "POST", "diagnoses", prefix+`"kind":"`+protocols[m].Kind+`","question":"人声","hide":["A2"],"method":"`+m+`"}`)
		var d diagnosis.Run
		if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &d) != nil {
			t.Fatal(w)
		}
		b.diagnosis.Wait()
		return "diagnoses/" + d.ID
	}
	for method := range protocols {
		path := submit(method)
		if w := call(s, "GET", path, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "completed") {
			t.Fatal(w)
		}
		changed = true
		if w := call(s, "POST", path+"/review", `{"operator":"demo","decision":"confirm"}`); w.Code != 403 {
			t.Fatal(w)
		}
		changed = false
	}
	timeout = true
	if w := call(s, "GET", submit("e1_plan"), ""); !strings.Contains(w.Body.String(), `"failure_status":504`) {
		t.Fatal(w)
	}
}

// Run the actual Python query and SQLite code using an in-process HTTP transport.
// No ports, system services or real workspaces are needed.
func TestResearchCrossLanguage(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 required")
	}
	research, err := filepath.Abs("../../research")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "mock.db")
	run := func(script string, args ...string) ([]byte, error) {
		cmd := exec.Command("python3", append([]string{"-B", "-c", script, db}, args...)...)
		cmd.Dir = research
		return cmd.CombinedOutput()
	}
	out, err := run(`import demo,evidence,sys
from pathlib import Path
db=Path(sys.argv[1])
root=db.parent/"trial"
demo.trial(root,dict(session_id="S001",trial_id="T1031",scene="speech",material_id="M1",split="development"),"A02")
evidence.ingest(db,root)`)
	if err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	s := newTestServer(t)
	log := filepath.Join(dir, "reviews.jsonl")
	b := NewWorkbench(dir, log)
	s.Workbench = b

	defer b.Close()
	b.client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		out, err := run(`import benchmark,evidence,json,sys
from pathlib import Path
code,data=evidence.query(benchmark.connect(Path(sys.argv[1])),sys.argv[2])
assert code==200
print(json.dumps(data))`, r.URL.RequestURI())
		if err != nil {
			t.Errorf("%s: %v", out, err)
			return nil, err
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(out))}, nil
	})}
	w := call(s, "POST", "diagnoses", `{"trial_id":"T1031","method":"e1_plan","question":"人声缺失吗","start_s":30,"end_s":40}`)
	var d diagnosis.Run
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &d) != nil {
		t.Fatal(w)
	}
	b.diagnosis.Wait()
	path := "diagnoses/" + d.ID
	for _, decision := range []string{"confirm", "reject", "retest"} {
		if w := call(s, "POST", path+"/review", `{"operator":"r1","decision":"`+decision+`"}`); w.Code != 200 {
			t.Fatal(w)
		}
	}
	w = call(s, "GET", path, "")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &d) != nil || len(d.Reviews) != 3 {
		t.Fatal(w)
	}
	var report struct {
		Causes []string
		Count  int `json:"query_count"`
	}
	if json.Unmarshal(d.Report, &report) != nil || strings.Join(report.Causes, ",") != "A02" || report.Count != 2 {
		t.Fatal(string(d.Report))
	}
	data, err := os.ReadFile(log)
	if err != nil || bytes.Count(data, []byte("\n")) != 3 {
		t.Fatal(err)
	}
	if os.Getenv("TEST_REAL_PYRCA") == "1" {
		t.Run("PyRCA", func(t *testing.T) {
			w := call(s, "POST", "diagnoses", `{"trial_id":"T1031","method":"e1_pyrca","question":"人声缺失吗","start_s":30,"end_s":40}`)
			var job diagnosis.Run
			if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &job) != nil || job.Status != "running" {
				t.Fatal(w)
			}
			b.diagnosis.Wait()
			w = call(s, "GET", "diagnoses/"+job.ID, "")
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &job) != nil || job.Status != "completed" {
				t.Fatal(w)
			}
			var result struct {
				Actual   string `json:"actual_method"`
				Executed bool   `json:"model_executed"`
				Count    int    `json:"query_count"`
				Fallback string
				Causes   []string
				Scores   map[string]float64
			}
			if json.Unmarshal(job.Report, &result) != nil || result.Actual != "e1_pyrca" || !result.Executed ||
				result.Fallback != "" || result.Count != 3 || len(result.Scores) != 4 ||
				strings.Join(result.Causes, ",") != "A02" || result.Scores["A02"] <= 0.8 {
				t.Fatal(string(job.Report))
			}
			t.Logf("T1031: %s, reads=%d, scores=%v", result.Actual, result.Count, result.Scores)
		})
	}
}

func TestLabMockLifecycle(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 required")
	}
	s := newTestServer(t)
	dir := t.TempDir()
	b := NewWorkbench(filepath.Join(dir, "archives"), "")
	defer b.Close()
	s.Workbench = b
	research, _ := filepath.Abs("../../research")
	write := func(name string, value any) string {
		dest := filepath.Join(dir, name)
		data, e := json.Marshal(value)
		if e != nil || os.WriteFile(dest, data, 0600) != nil {
			t.Fatal(name)
		}
		return dest
	}
	start := time.Now().UTC().Truncate(time.Second)
	config := func(name string) map[string]any {
		data, e := os.ReadFile(name)
		var val map[string]any
		if e != nil || json.Unmarshal(data, &val) != nil {
			t.Fatal(name)
		}
		val["trial_id"] = "T101"
		val["mode"] = "MOCK"
		val["trial_start_utc"] = start
		val["clock_error_ms"] = 10
		return val
	}
	agent := config("../config/mock.json")
	agent["output_dir"] = filepath.Join(dir, "raw")
	assembly := config(filepath.Join(research, "examples/study.json"))
	profile := Profile{Trial: "T101", Agent: write("mock.json", agent), Config: write("study.json", assembly)}
	lab := Lab{DB: filepath.Join(dir, "mock.db"), Research: research, Profiles: []Profile{profile}}
	if err := b.Configure(write("lab.json", lab), nil, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	action := func(path string, code int) {
		w := call(s, "POST", "trials"+path, `{"trial_id":"T101"}`)
		if w.Code != code {
			t.Fatal(path, w)
		}
	}
	action("", 200)
	action("", 200)
	action("/T101/start", 200)
	action("/T101/start", 409)
	action("/T101/import", 409)
	deadline := time.Now().Add(4 * time.Second)
	for b.jobs["T101"].agent.Status().Sources[0].Samples == 0 {
		if time.Now().After(deadline) {
			t.Fatal("mock collector did not start")
		}
		time.Sleep(time.Millisecond * 5)
	}
	action("/T101/stop", 200)
	action("/T101/stop", 200)
	b.wg.Wait()
	if phase := b.jobs["T101"].Phase; phase != "sealed" {
		t.Fatal(phase)
	}
	action("/T101/import", 200)
	b.wg.Wait()
	if phase := b.jobs["T101"].Phase; phase != "indexed" {
		t.Fatal(phase)
	}
	action("/T101/import", 200)
}
