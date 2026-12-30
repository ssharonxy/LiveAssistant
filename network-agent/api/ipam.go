package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/liveassistant/network-agent/internal/planning"
	"github.com/liveassistant/network-agent/ipam"
)

func planningError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func (s *Server) planningAddresses() ([]string, error) {
	items, err := s.selectedAddresses()
	if err != nil {
		return nil, err
	}
	var local []string
	for _, a := range items {
		local = append(local, a.IP)
	}
	return local, nil
}

func (s *Server) planning(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/ipam/")
	methods := map[string]string{"tools": "POST", "plan": "GET", "history": "GET", "export": "GET", "preview": "POST", "import-preview": "POST", "draft": "PUT", "confirm": "POST"}
	if (path == "inventory" || path == "links") && (r.Method == "GET" || r.Method == "PUT") {
		methods[path] = r.Method
	}
	if methods[path] == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != methods[path] {
		planningError(w, 405, "请求方式错误")
		return
	}
	var db ipam.State
	var store *ipam.Store
	var err error
	id := r.URL.Query().Get("activity_id")
	switch {
	case id != "":
		store, err = s.IPAM.ForActivity(id)
		if errors.Is(err, os.ErrNotExist) {
			planningError(w, 404, "活动已失效，请重新选择")
			return
		}
		if err != nil {
			planningError(w, 503, "无法读取活动名单")
			return
		}
	case path == "plan" && r.URL.Query().Get("legacy") == "1":
		store = s.IPAM
	case path != "preview" && path != "tools":
		planningError(w, 400, "请先选择活动场次")
		return
	}
	if store != nil && path != "confirm" && path != "draft" {
		db, err = store.Read()
		if err != nil {
			planningError(w, 503, "无法读取台账，请检查文件与权限。未覆盖原文件。")
			return
		}
	}
	if path == "links" {
		s.links(w, r, store, db)
		return
	}
	if r.Method == "GET" {
		var local []string
		if path == "plan" {
			local, _ = s.planningAddresses()
		}
		servePlan(w, r, path, db, local)
		return
	}
	var in planning.Request
	data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if e != nil {
		planningError(w, 413, "请求过大")
		return
	}
	if ipam.Decode(data, &in) != nil {
		planningError(w, 400, "规划字段或 JSON 格式无效")
		return
	}
	if path == "inventory" {
		if in.Base == nil {
			planningError(w, 400, "缺少基础修订号")
			return
		}
		state, e := store.SaveInventory(*in.Base, in.Devices)
		if errors.Is(e, ipam.ErrConflict) {
			planningError(w, 409, e.Error())
			return
		}
		if e != nil {
			planningError(w, 422, e.Error())
			return
		}
		s.audit(id, "设备清单", strconv.Itoa(len(state.Devices()))+" 台", "", state.Revision)
		planResponse(w, state, state.Report(state.Working(), nil))
		return
	}
	if in.Keys != nil && (path != "preview" || in.Action != "allocate_selected" && in.Action != "plan_devices") {
		planningError(w, 400, "指定网口须使用 allocate_selected")
		return
	}
	service := planning.Service{Local: s.planningAddresses}
	if path == "confirm" || path == "draft" {
		state, report, e := service.Save(store, path == "confirm", in)
		switch {
		case errors.Is(e, planning.ErrInvalidRequest):
			planningError(w, 400, e.Error())
		case errors.Is(e, planning.ErrAddresses):
			planningError(w, 503, e.Error())
		case errors.Is(e, ipam.ErrConflict), errors.Is(e, ipam.ErrNoDraft):
			planningError(w, 409, e.Error())
		case errors.Is(e, ipam.ErrLarge):
			planningError(w, 413, e.Error())
		case errors.Is(e, ipam.ErrInvalid):
			writeJSON(w, 422, map[string]any{"error": e.Error(), "report": report})
		case e != nil:
			planningError(w, 503, "保存失败，请检查存储权限与容量")
		default:
			s.audit(id, map[string]string{"confirm": "规划确认", "draft": "规划草案"}[path], in.Reason, in.Author, state.Revision)
			planResponse(w, state, report)
		}
		return
	}
	if path == "tools" {
		plan, err := in.Input(db, store != nil)
		if err != nil {
			if errors.Is(err, ipam.ErrConflict) {
				planningError(w, 409, err.Error())
			} else {
				planningError(w, 400, err.Error())
			}
			return
		}

		s.planningTool(w, plan, in, db.Revision)
		return
	}
	result, err := service.Preview(db, store != nil, path, in)
	if err != nil {
		if errors.Is(err, ipam.ErrConflict) {
			planningError(w, 409, err.Error())
		} else if errors.Is(err, planning.ErrAddresses) {
			planningError(w, 503, err.Error())
		} else {
			planningError(w, 400, err.Error())
		}
		return
	}
	writeJSON(w, 200, result)
}

func planResponse(w http.ResponseWriter, db ipam.State, report ipam.Report) {
	response := map[string]any{"revision": db.Revision, "devices": db.Devices(), "draft": db.Draft, "current": db.Current(), "report": report}
	if db.Draft != nil {
		plan := ipam.Empty()
		if v := db.Current(); v != nil {
			plan = v.Plan
		}
		response["confirmed_report"] = db.Report(plan, nil)
	}
	writeJSON(w, 200, response)
}

func servePlan(w http.ResponseWriter, r *http.Request, path string, db ipam.State, local []string) {
	if path == "plan" || path == "inventory" {
		planResponse(w, db, db.Report(db.Working(), local))
		return
	}
	q := r.URL.Query()
	if path == "history" && !q.Has("revision") {
		cursor, limit := 0, 25
		var e error
		if q.Has("cursor") {
			cursor, e = strconv.Atoi(q.Get("cursor"))
		}
		if e == nil && q.Has("limit") {
			limit, e = strconv.Atoi(q.Get("limit"))
		}
		if e != nil || cursor < 0 || cursor > len(db.History) || limit <= 0 || limit > 100 {
			planningError(w, 400, "分页参数无效")
			return
		}
		items := []map[string]any{}
		for i := len(db.History) - 1 - cursor; i >= 0 && len(items) < limit; i-- {
			v := db.History[i]
			items = append(items, map[string]any{"revision": v.Revision, "updated_at": v.At, "author": v.Author, "reason": v.Reason, "subnets": len(v.Plan.Subnets), "ports": len(v.Plan.Ports)})
		}
		writeJSON(w, 200, map[string]any{"items": items, "total": len(db.History)})
		return
	}
	v := db.Current()
	if q.Has("revision") {
		rev, err := strconv.ParseUint(q.Get("revision"), 10, 64)
		if err != nil {
			planningError(w, 400, "版本号无效")
			return
		}
		v = nil
		for i := range db.History {
			if db.History[i].Revision == rev {
				v = &db.History[i]
				break
			}
		}
	}
	if v == nil {
		planningError(w, 404, "尚无该确认版本")
		return
	}
	if path == "history" {
		writeJSON(w, 200, v)
		return
	}
	format := q.Get("format")
	switch format {
	case "csv", "config":
		b, err := ipam.CSV(v.Plan)
		if format == "config" {
			devices := v.Devices
			if db.Current() == v {
				devices = db.Devices()
			}
			b, err = ipam.Configuration(v, devices)
		}
		if err != nil {
			planningError(w, 422, "导出失败")
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=interfaces.csv")
		io.WriteString(w, b)
	case "json", "":
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", "attachment; filename=plan.json")
		json.NewEncoder(w).Encode(v.Plan)
	default:
		planningError(w, 400, "请选择 CSV 或 JSON")
	}
}
