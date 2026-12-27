package ipam

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

func preference(use string) span {
	switch use {
	case "网络基础":
		return span{2, 10}
	case "管理":
		return span{10, 20}
	case "制作":
		return span{20, 30}
	case "摄像机":
		return span{30, 40}
	case "编码":
		return span{40, 50}
	case "返看":
		return span{50, 60}
	}
	return span{60, 80}
}

// PlanDevices uses all registered occupancy even when only one port is selected.
// A /24 without a custom policy uses only the standard studio bands.
func (db State) PlanDevices(plan Plan, devices []Device, subnet string, keys []string, local []string) (Plan, Report) {
	original := plan
	fail := func(msg string) (Plan, Report) {
		r := Validate(original)
		r.fail(subnet, "port_keys", "DEVICE_PLAN", msg)
		return original, r
	}
	if len(plan.Subnets) != 1 || plan.Subnets[0].ID != subnet {
		return fail("请核实单个现场网段，多网段请切换专家版")
	}
	if previous := db.Working().Subnets; len(previous) > 0 {
		old, next := previous[0], plan.Subnets[0]
		if len(previous) != 1 || old.ID != next.ID || old.domain() != next.domain() || old.CIDR != next.CIDR || old.VLAN != next.VLAN {
			return fail("现场网段或地址域已变化，请在专家版核实")
		}
	}
	if len(keys) == 0 {
		return fail("请勾选本次规划的网口")
	}
	if devices != nil {
		if err := checkDevices(devices); err != nil {
			return fail(err.Error())
		}
	}
	plan = db.WithEvidence(plan)
	net, _ := block(plan.Subnets[0].CIDR)
	if net.size() == 256 && len(plan.Subnets[0].Static) == 0 {
		plan.Subnets = slices.Clone(plan.Subnets)
		plan.Subnets[0].Static = []Interval{{address(net.lo + 2), address(net.lo + 79)}}
	}
	all := mergeDevices(db.Devices(), devices, plan)
	r, pools := inspectField(plan, all, local)
	if !r.OnlyPending() {
		return original, r
	}
	q := pools[subnet]
	selected := map[string]bool{}
	for _, k := range keys {
		selected[k] = true
	}
	uses := map[string]string{}
	for _, d := range all {
		for _, p := range d.Ports {
			use := d.Use
			if p.Use != "" {
				use = p.Use
			}
			uses[d.ID+":"+p.ID] = use
		}
	}
	var order []int
	index := map[string]Port{}
	matched := 0
	for i, p := range plan.Ports {
		index[p.Key()] = p
		if !selected[p.Key()] {
			continue
		}
		matched++
		if p.Mode == "static" && p.IP == "" && !p.Locked {
			order = append(order, i)
		}
	}
	if matched != len(selected) || matched != len(keys) {
		return fail("所选网口不存在或重复")
	}
	prior := map[string]Port{}
	for _, p := range db.Working().Ports {
		prior[p.Key()] = p
		v, ok := index[p.Key()]
		if !ok || p.IP != "" && (v.IP != p.IP || v.Subnet != p.Subnet || v.Mode != p.Mode) {
			return fail("已有分配不能自动更改，请在专家版调整并保存")
		}
	}
	for _, p := range plan.Ports {
		old, exists := prior[p.Key()]
		changed := p.IP != old.IP || p.Locked != old.Locked || exists && (p.Mode != old.Mode || p.Subnet != old.Subnet)
		if !selected[p.Key()] && changed {
			return fail("未选网口不能更改，请核实勾选范围")
		}
	}
	slices.SortFunc(order, func(a, b int) int { return strings.Compare(plan.Ports[a].Key(), plan.Ports[b].Key()) })
	// Intersect the allowed space with each type band. Reserve every
	// preferred assignment before using the common space.
	free := q.free
	take := func(b span, after uint64) string {
		start := max(b.lo, after)
		i := sort.Search(len(free), func(i int) bool { return free[i].hi > start })
		if i < len(free) && max(free[i].lo, start) < b.hi {
			return address(max(free[i].lo, start))
		}
		return ""
	}
	cursors := map[span]uint64{}
	assign := func(b span) string {
		ip := take(b, cursors[b])
		if n, ok := ipv4(ip); ok {
			cursors[b] = n + 1
		}
		return ip
	}
	var pending []int
	for _, i := range order {
		p := &plan.Ports[i]
		if q.network.size() == 256 && preference(uses[p.Key()]).lo < 60 {
			pref := preference(uses[p.Key()])
			p.IP = assign(span{q.network.lo + pref.lo, q.network.lo + pref.hi})
		}
		if p.IP == "" {
			pending = append(pending, i)
		}
	}
	general := q.network.hosts()
	if q.network.size() == 256 {
		general = span{q.network.lo + 60, q.network.hosts().hi}
	}
	missing := 0
	for _, i := range pending {
		plan.Ports[i].IP = assign(general)
		if plan.Ports[i].IP == "" {
			missing++
		}
	}
	if missing > 0 {
		return fail(fmt.Sprintf("需要 %d 个地址，可用 %d 个，还缺 %d 个，未更改任何接口。请核实授权区间或使用专家版", len(order), len(order)-missing, missing))
	}
	r, final := inspectField(plan, all, local)
	if !r.OnlyPending() || !r.CheckLocks(db.Working(), plan) {
		return original, r
	}
	free = final[subnet].free
	r.Next = map[string]string{}
	for _, p := range plan.Ports {
		if !selected[p.Key()] || p.Mode != "static" || p.Locked || prior[p.Key()].IP != "" {
			continue
		}
		n, _ := ipv4(p.IP)
		if q.network.size() == 256 {
			pref := preference(uses[p.Key()])
			if pref.lo < 60 {
				band := span{q.network.lo + pref.lo, q.network.lo + pref.hi}
				if ip := take(band, n+1); ip != "" {
					r.Next[p.Key()] = ip
					continue
				}
				if general.has(n) {
					r.add(p.Key(), "ip", "FALLBACK", "使用通用静态区补位，已跳过同类区间或该区间无可用地址", true)
				}
			}
		}
		if ip := take(general, n+1); ip != "" {
			r.Next[p.Key()] = ip
		}
	}
	return plan, r
}

// StudioForm retains the editable grouped input separately from the expanded
// inventory. IDs are stable when counts change or a draft is reopened.
type StudioForm struct {
	Batch    string      `json:"batch"`
	Rows     []StudioRow `json:"rows"`
	Selected []string    `json:"selected"`
	NoDHCP   bool        `json:"no_dhcp"`
}
type StudioRow struct {
	Group string `json:"group"`
	Name  string `json:"name"`
	Use   string `json:"use"`
	Port  string `json:"port"`
	Mode  string `json:"mode"`
	Count int    `json:"count"`
	Index int    `json:"index"`
}

func (s StudioForm) valid() bool {
	if !idPattern.MatchString(s.Batch) || len(s.Rows) > 500 || len(s.Selected) > 10000 {
		return false
	}
	total := 0
	for i, row := range s.Rows {
		total += row.Count
		if row.Index != i || row.Count < 0 || row.Count > 500 || total > 10000 || !textOK(row.Group) || !textOK(row.Name) || !textOK(row.Use) || !idPattern.MatchString(row.Port) || !slices.Contains([]string{"static", "none", "dhcp", "gateway"}, row.Mode) {
			return false
		}
	}
	for _, key := range s.Selected {
		d, p, _ := strings.Cut(key, ":")
		if !idPattern.MatchString(d) || !idPattern.MatchString(p) {
			return false
		}
	}
	return true
}
