package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/liveassistant/network-agent/ipam"
)

type planRequest struct {
	Studio   *ipam.StudioForm `json:"studio"`
	Devices  []ipam.Device    `json:"devices"`
	Keys     []string         `json:"port_keys"`
	Form     *ipam.Division   `json:"form"`
	Added    []ipam.Port      `json:"added_ports"`
	Base     *uint64          `json:"base_revision"`
	Plan     *ipam.Plan       `json:"plan"`
	Action   string           `json:"action"`
	Subnet   string           `json:"subnet_id"`
	Division ipam.Division    `json:"division"`
	Author   string           `json:"author"`
	Reason   string           `json:"reason"`
	CSV      *string          `json:"csv"`
}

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
	var in planRequest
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
	if path == "confirm" || path == "draft" {
		if in.Base == nil || (path == "draft") != (in.Plan != nil) || path == "confirm" && (in.Devices != nil || in.Studio != nil || in.Form != nil || in.Added != nil) {
			planningError(w, 400, "请提供正确的草案和版本号")
			return
		}
		local, err := s.planningAddresses()
		if err != nil && path == "confirm" {
			planningError(w, 503, "无法核实本机地址")
			return
		}
		state, report, e := store.SavePlan(*in.Base, in.Plan, in.Form, in.Devices, in.Studio, in.Author, in.Reason, local)
		switch {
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
	if store == nil && (in.Base != nil || in.Plan == nil && in.Action != "get_network_interfaces") {
		planningError(w, 400, "未选活动时仅可使用独立示例或查看网卡")
		return
	}
	if in.Base != nil && *in.Base != db.Revision {
		planningError(w, 409, ipam.ErrConflict.Error())
		return
	}
	// The preview routes only accept data. They never update storage or contact devices.
	plan := db.Working()
	if in.Plan != nil {
		plan = *in.Plan
	}
	if e := plan.CheckShape(); e != nil {
		planningError(w, 400, e.Error())
		return
	}
	var report ipam.Report
	var local []string
	if store != nil && path != "tools" {
		local, err = s.planningAddresses()
		if err != nil && (in.Action == "plan_devices" || in.Action == "allocate" || in.Action == "allocate_selected") {
			planningError(w, 503, "无法核实本机地址")
			return
		}
	}
	switch path {
	case "tools":
		s.planningTool(w, plan, in, db.Revision)
		return
	case "import-preview":
		if in.CSV != nil {
			plan, report = ipam.MergeCSV(plan, *in.CSV)
		} else if in.Plan != nil {
			if len(plan.Subnets) == 0 && len(plan.Ports) == 0 {
				planningError(w, 400, "导入的规划为空，请检查 JSON 文件")
				return
			}
			report = db.Report(plan, local)
		} else {
			planningError(w, 400, "请选择 CSV 或 JSON")
			return
		}
	case "preview":
		switch in.Action {
		case "", "validate":
			report = db.Report(plan, local)
		case "plan_devices":
			if store == nil || in.Plan == nil || in.Base == nil || in.Subnet == "" || len(in.Keys) == 0 {
				planningError(w, 400, "请选择活动、现场网段和网口，并核对修订号")
				return
			}
			if len(plan.Subnets) == 1 && len(plan.Subnets[0].Static) == 0 {
				planningError(w, 400, "请先确认静态授权区间")
				return
			}
			plan, report = db.PlanDevices(plan, in.Devices, in.Subnet, in.Keys, local)
		case "guided":
			if in.Plan == nil || store != nil && in.Base == nil {
				planningError(w, 400, "请提供完整规划和基础修订号")
				return
			}
			plan, report = ipam.Guided(plan, in.Division, in.Added)
		case "allocate_selected":
			if in.Plan == nil || in.Base == nil || in.Subnet == "" || len(in.Keys) == 0 {
				planningError(w, 400, "请提供完整规划、基础修订号、子网和勾选的网口")
				return
			}
			plan, report = db.Allocate(plan, in.Subnet, in.Keys, local)
		case "allocate":
			plan, report = db.Allocate(plan, in.Subnet, nil, local)
		case "split":
			plan, report = ipam.Split(plan, in.Division)
		default:
			planningError(w, 400, "不支持的规划动作")
			return
		}
	}
	if report.OnlyPending() && (in.Action == "guided" || in.Action == "split" || in.CSV != nil) {
		report = db.Report(plan, local)
	}
	if in.Base != nil {
		if !report.CheckLocks(db.Working(), plan) && (in.Action == "guided" || in.Action == "allocate_selected") {
			plan = *in.Plan
		}
	}
	writeJSON(w, 200, map[string]any{"plan": plan, "report": report, "revision": db.Revision, "applicable": report.OnlyPending()})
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
