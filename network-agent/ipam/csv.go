package ipam

import (
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

var columns = []string{"device_id", "device_name", "port_id", "scope_id", "subnet_id", "mode", "ip", "locked"}

func CSV(plan Plan) (string, error) {
	var b strings.Builder
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	w.UseCRLF = true
	scopes := map[string]string{}
	for _, s := range plan.Subnets {
		scopes[s.ID] = s.Scope
	}
	if err := w.Write(columns); err != nil {
		return "", err
	}
	for _, a := range plan.Ports {
		row := []string{a.Device, a.Name, a.ID, scopes[a.Subnet], a.Subnet, a.Mode, a.IP, strconv.FormatBool(a.Locked)}
		for _, s := range row {
			if strings.HasPrefix(s, "=") || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "@") {
				return "", fmt.Errorf("不安全的表格字段")
			}
		}
		if err := w.Write(row); err != nil {
			return "", err
		}
	}
	w.Flush()
	return b.String(), w.Error()
}

// MergeCSV stages changes by (device_id,port_id), retaining evidence and source links.
func MergeCSV(plan Plan, data string) (Plan, Report) {
	r := Report{Valid: true, Issues: []Issue{}, Statistics: []Capacity{}}
	rd := csv.NewReader(strings.NewReader(strings.TrimPrefix(data, "\ufeff")))
	header, err := rd.Read()
	if err != nil || !slices.Equal(header, columns) {
		r.fail("", "csv", "BAD_HEADER", "表头应为 "+strings.Join(columns, ","))
		return plan, r
	}
	next := plan
	next.Ports = slices.Clone(plan.Ports)
	scopes := map[string]string{}
	for _, s := range plan.Subnets {
		scopes[s.ID] = s.Scope
	}
	index, rows := map[string]int{}, map[string]int{}
	for i, p := range plan.Ports {
		index[p.Key()] = i
	}
	for {
		row, e := rd.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			r.fail("", "csv", "BAD_ROW", e.Error())
			if pe, ok := e.(*csv.ParseError); ok {
				r.Issues[0].Row = pe.Line
			}
			return plan, r
		}
		n, _ := rd.FieldPos(0)
		for j := range row {
			row[j] = strings.TrimSpace(row[j])
		}
		a := Port{Device: row[0], Name: row[1], ID: row[2], Subnet: row[4], Mode: row[5], IP: row[6]}
		k := a.Key()
		fail := func(msg string) {
			r.Valid = false
			r.Issues = append(r.Issues, Issue{Ref: k, Row: n, Code: "BAD_ROW", Field: "csv", Message: msg})
		}
		if len(rows) >= 10000 {
			fail("最多导入 10000 行")
			return plan, r
		}
		if rows[k] != 0 {
			fail(fmt.Sprintf("与第 %d 行接口重复", rows[k]))
			continue
		}
		rows[k] = n
		if !idPattern.MatchString(a.Device) || !idPattern.MatchString(a.ID) || !textOK(a.Name) {
			fail("设备编号、名称或接口编号无效")
			continue
		}
		if a.Mode == "none" && (a.Subnet != "" || row[3] != "" || a.IP != "") {
			fail("无 IP 设备的地址域、子网和 IP 请留空")
			continue
		}
		if a.Mode != "none" && (scopes[a.Subnet] == "" || scopes[a.Subnet] != row[3]) {
			fail("子网不存在或与地址域不匹配")
			continue
		}
		if row[7] != "" {
			val, err := strconv.ParseBool(row[7])
			if err != nil {
				fail("locked 仅接受 true 或 false")
				continue
			}
			a.Locked = val
		}
		if i, ok := index[k]; ok {
			old := next.Ports[i]
			if old.Locked && (a.Subnet != old.Subnet || a.IP != old.IP || a.Mode != old.Mode || !a.Locked) {
				fail("请先在台账中解锁此接口")
				continue
			}
			a.Observed = old.Observed
			a.ObservedAt = old.ObservedAt
			a.Sources = old.Sources
			next.Ports[i] = a
		} else {
			next.Ports = append(next.Ports, a)
		}
	}
	if !r.Valid {
		return plan, r
	}
	r = Validate(next)
	for i := range r.Issues {
		item := &r.Issues[i]
		item.Row = rows[item.Ref]
		item.RelatedRow = rows[item.Related]
		if item.Row == 0 && item.RelatedRow != 0 {
			item.Ref, item.Related = item.Related, item.Ref
			item.Row, item.RelatedRow = item.RelatedRow, 0
			item.Message = "地址 " + next.Ports[index[item.Ref]].IP + " 与 " + item.Related + " 重复"
		}
	}
	if !r.OnlyPending() {
		return plan, r
	}
	return next, r
}

func Configuration(v *Version, devices []Device) (string, error) {
	var b strings.Builder
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	w.UseCRLF = true
	w.Write([]string{"活动", "活动编号", "版本", "设备编号", "设备", "网口", "用途", "地址方式", "规划 IP", "掩码", "网关", "实际 IP", "核对时间", "来源", "地址域", "实测掩码", "实测网关", "实测地址域", "核对状态"})
	nets := map[string]Subnet{}
	for _, s := range v.Plan.Subnets {
		nets[s.ID] = s
	}
	byID := map[string]Device{}
	for _, d := range devices {
		byID[d.ID] = d
	}
	ports := PortIndex(devices)
	for _, p := range v.Plan.Ports {
		d, j, s := byID[p.Device], ports[p.Key()], nets[p.Subnet]
		mask := ""
		if n, e := block(s.CIDR); e == nil {
			mask = address((1 << 32) - n.size())
		}
		mode := map[string]string{"static": "静态", "dhcp": "DHCP 自动获取", "gateway": "网关", "none": "无 IP"}[p.Mode]
		use := j.Use
		if use == "" {
			use = d.Use
		}
		status := "待核实"
		switch {
		case p.Mode == "none":
			status = "无 IP"
		case j.Observed == "":
		case len(j.Differences(p, s)) > 0:
			status = "不一致"
		case d.Placeholder:
			status = "身份待确认"
		case p.Mode == "dhcp":
			status = "租约待核实"
		case j.Observed == p.IP:
			status = "IP 一致"
		}
		domain := ""
		if s.ID != "" {
			domain = s.domain()
		}
		w.Write([]string{v.Activity.Name, v.Activity.ID, strconv.FormatUint(v.Revision, 10), p.Device, p.Name, p.ID, use, mode, p.IP, mask, s.Gateway, j.Observed, j.At, j.Source, domain, j.Mask, j.Gateway, j.Scope, status})
	}
	w.Flush()
	return b.String(), w.Error()
}
