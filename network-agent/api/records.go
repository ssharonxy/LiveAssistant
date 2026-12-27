package api

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/liveassistant/network-agent/ipam"
)

type record struct {
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Action   string    `json:"action"`
	Program  string    `json:"program_id,omitempty"`
	Version  uint64    `json:"version,omitempty"`
	Revision uint64    `json:"revision,omitempty"`
	Author   string    `json:"author,omitempty"`
	Note     string    `json:"note,omitempty"`
	Check    string    `json:"check_id,omitempty"`
	Issue    string    `json:"issue_id,omitempty"`
	Results  []finding `json:"results,omitempty"`
}

func (s *Server) logPath(id string) string {
	// id comes only from ForActivity, or is empty for global settings.
	if id == "" {
		id = "global"
	}
	return filepath.Join(filepath.Dir(s.IPAM.Path), "operations-"+id+".jsonl")
}
func (s *Server) appendRecord(id string, item *record) error {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	if item.At.IsZero() {
		item.At = time.Now().UTC()
	}
	item.ID = fmt.Sprintf("R%d", item.At.UnixNano())
	b, e := json.Marshal(item)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(s.IPAM.Path), 0700); e != nil {
		return e
	}
	f, e := os.OpenFile(s.logPath(id), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if _, e = f.Write(append(b, '\n')); e != nil {
		return e
	}
	return f.Sync()
}
func (s *Server) audit(id, action, note, author string, revision uint64) {
	if err := s.appendRecord(id, &record{Action: action, Note: note, Author: author, Revision: revision}); err != nil {
		s.Logger.Error("write operation record", "error", err)
	}
}
func (s *Server) readRecords(id string, visit func(record)) error {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	f, e := os.Open(s.logPath(id))
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, 64<<20)
	for scanner.Scan() {
		var item record
		if e = json.Unmarshal(scanner.Bytes(), &item); e != nil {
			return e
		}
		visit(item)
	}
	return scanner.Err()
}
func (s *Server) records(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		planningError(w, 405, "只读记录")
		return
	}
	q := r.URL.Query()
	id := q.Get("activity_id")
	if id != "" {
		if _, e := s.IPAM.ForActivity(id); e != nil {
			planningError(w, 404, "活动不存在")
			return
		}
	}
	offset, _ := strconv.Atoi(q.Get("cursor"))
	limit := 25
	if offset < 0 {
		planningError(w, 400, "分页参数无效")
		return
	}
	var from, to time.Time
	var err error
	if q.Has("from") {
		from, err = time.Parse(time.RFC3339, q.Get("from"))
	}
	if err == nil && q.Has("to") {
		to, err = time.Parse(time.RFC3339, q.Get("to"))
	}
	if err != nil {
		planningError(w, 400, "时间无效")
		return
	}
	items := []record{}
	err = s.readRecords(id, func(x record) {
		if !strings.Contains(x.Action, q.Get("action")) || x.At.Before(from) || !to.IsZero() && x.At.After(to) {
			return
		}
		x.Results = nil
		items = append(items, x)
	})
	if err != nil {
		planningError(w, 503, "运行记录读取失败")
		return
	}
	total := len(items)
	rows := []record{}
	for i := total - offset - 1; i >= 0 && len(rows) < limit; i-- {
		rows = append(rows, items[i])
	}
	writeJSON(w, 200, map[string]any{"items": rows, "total": total})
}

type checkInput struct {
	Base    *uint64  `json:"base_revision"`
	Version *uint64  `json:"version"`
	Keys    []string `json:"port_keys"`
	Check   string   `json:"check_id"`
	Issue   string   `json:"issue_id"`
	Author  string   `json:"author"`
	Note    string   `json:"note"`
}

func (s *Server) field(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, program := q.Get("activity_id"), q.Get("program_id")
	if program == "" {
		program = "main"
	}
	store, e := s.IPAM.ForActivity(id)
	if e != nil {
		planningError(w, 404, "请核实活动")
		return
	}
	db, e := store.Read()
	if e != nil {
		planningError(w, 503, "无法读取活动档案")
		return
	}
	if !db.Relations().Has(program) {
		planningError(w, 404, "节目不属于本场")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/field/")
	read := path == "summary" || path == "issues"
	if read && r.Method != "GET" || !read && (r.Method != "POST" || path != "checks" && path != "reviews") {
		planningError(w, 405, "请求方式无效")
		return
	}
	out := evaluate(db, program, s.fieldAgents(false), time.Now().UTC())
	var in checkInput
	if !read {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil || ipam.Decode(b, &in) != nil || in.Base == nil || in.Version == nil {
			planningError(w, 400, "请提供本场修订号和确认版本")
			return
		}
		if *in.Base != db.Revision || *in.Version != out.Version {
			planningError(w, 409, ipam.ErrConflict.Error())
			return
		}
	}
	target := q.Get("check_id")
	if path == "reviews" {
		target = in.Check
	}
	found := false
	err := s.readRecords(id, func(x record) {
		if x.Program != program || x.Action != "检查" && x.Action != "处理记录" {
			return
		}
		if x.Action == "检查" {
			if x.ID == target {
				for _, f := range x.Results {
					if path != "reviews" || x.Version == out.Version && f.ID == in.Issue && f.Status != good {
						found = true
					}
				}
			}
			if x.Version == out.Version {
				last := x
				last.Results = nil
				out.Last = &last
			}
		}
		if path == "issues" {
			out.History = append(out.History, x)
			if len(out.History) > 50 {
				if out.History[0].ID == target {
					out.History = append(out.History[:1], out.History[2:]...)
				} else {
					out.History = out.History[1:]
				}
			}
		}
	})
	if err != nil {
		planningError(w, 503, "无法读取检查记录")
		return
	}
	if target != "" && !found {
		planningError(w, 404, "检查或问题不属于该节目")
		return
	}
	if !read {
		x := record{Program: program, At: out.At, Revision: db.Revision, Version: out.Version}
		if path == "checks" {
			wanted := map[string]bool{}
			for _, k := range in.Keys {
				wanted[k] = true
			}
			if in.Keys != nil && (len(wanted) == 0 || len(wanted) != len(in.Keys)) {
				planningError(w, 400, "检查范围为空或重复")
				return
			}
			seen := map[string]bool{}
			counts := map[string]int{}
			for _, f := range out.Findings {
				if in.Keys == nil || wanted[f.Port] {
					x.Results = append(x.Results, f)
					seen[f.Port] = true
					counts[f.Status]++
				}
			}
			if len(x.Results) == 0 || in.Keys != nil && len(seen) != len(wanted) {
				planningError(w, 422, "所选网口无适用检查项")
				return
			}
			x.Action = "检查"
			x.Note = fmt.Sprintf("%d 个网口，正常 %d 项，需处理 %d 项，待核实 %d 项", len(seen), counts[good], counts[trouble], counts[unknown])
		} else {
			if !found || strings.TrimSpace(in.Note) == "" || strings.TrimSpace(in.Author) == "" || len(in.Author) > 200 || len(in.Note) > 2400 {
				planningError(w, 422, "请核对问题、操作员和处理说明")
				return
			}
			x.Action = "处理记录"
			x.Check = in.Check
			x.Issue = in.Issue
			x.Note = in.Note
			x.Author = in.Author
		}
		if e = s.appendRecord(id, &x); e != nil {
			planningError(w, 503, "检查记录保存失败")
			return
		}
		if path == "checks" {
			out.Last = &x
		}
	}
	writeJSON(w, 200, out)
}
