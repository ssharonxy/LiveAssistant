package ipam

import (
	"fmt"
	"slices"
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
// Ranges outside the approved static space are stored as reserved on the subnet.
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
	r, pools := inspect(plan)
	if !r.OnlyPending() {
		return original, r
	}
	q := pools[subnet]
	selected := map[string]bool{}
	for _, k := range keys {
		selected[k] = true
	}
	all := mergeDevices(db.Devices(), devices, plan)
	uses := map[string]string{}
	busy := map[uint64]bool{}
	observed := map[uint64]string{}
	mark := func(n uint64, owner string) {
		if prior := observed[n]; prior != "" && prior != owner {
			owner = "多个来源"
		}
		observed[n] = owner
		busy[n] = true
	}
	for _, d := range all {
		for _, p := range d.Ports {
			use := d.Use
			if p.Use != "" {
				use = p.Use
			}
			uses[d.ID+":"+p.ID] = use
			if n, ok := ipv4(p.Observed); ok {
				mark(n, d.ID+":"+p.ID)
			}
		}
	}
	for _, ip := range local {
		if n, ok := ipv4(ip); ok {
			mark(n, "本机网卡")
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
		if !selected[p.Key()] && exists && (p.IP != old.IP || p.Mode != old.Mode || p.Subnet != old.Subnet || p.Locked != old.Locked) {
			return fail("未选网口不能更改，请核实勾选范围")
		}
		if n, ok := ipv4(p.IP); ok && p.IP != old.IP && observed[n] != "" && observed[n] != p.Key() {
			return fail("候选地址 " + p.IP + " 已由 " + observed[n] + " 使用")
		}
	}
	for n, owner := range observed {
		if q.network.hosts().has(n) {
			q.observed[n] = owner
		}
	}
	if len(observed) > 0 {
		q.capacity()
	}
	slices.SortFunc(order, func(a, b int) int { return strings.Compare(plan.Ports[a].Key(), plan.Ports[b].Key()) })
	// A cursor per band keeps allocation linear even on large private prefixes.
	cursors := map[span]uint64{}
	take := func(b span) string {
		for _, gap := range q.free {
			for n := max(gap.lo, b.lo, cursors[b]); n < min(gap.hi, b.hi); n++ {
				cursors[b] = n + 1
				if !busy[n] {
					busy[n] = true
					return address(n)
				}
			}
		}
		return ""
	}
	var pending []int
	for _, i := range order {
		p := &plan.Ports[i]
		if q.network.size() == 256 {
			pref := preference(uses[p.Key()])
			p.IP = take(span{q.network.lo + pref.lo, q.network.lo + pref.hi})
		}
		if p.IP == "" {
			pending = append(pending, i)
		}
	}
	general := q.network.hosts()
	if q.network.size() == 256 {
		general = span{q.network.lo + 60, q.network.lo + 80}
	}
	missing := 0
	for _, i := range pending {
		plan.Ports[i].IP = take(general)
		if plan.Ports[i].IP == "" {
			missing++
		}
	}
	if missing > 0 {
		return fail(fmt.Sprintf("需要 %d 个地址，可用 %d 个，还缺 %d 个，未更改任何接口。请核实授权区间或使用专家版", len(order), len(order)-missing, missing))
	}
	r, final := inspect(plan)
	if len(observed) > 0 && final[subnet] != nil {
		pool := final[subnet]
		for n, owner := range observed {
			if pool.network.hosts().has(n) {
				pool.observed[n] = owner
			}
		}
		r.Statistics[0] = pool.capacity()
	}
	if !r.OnlyPending() || !r.CheckLocks(db.Working(), plan) {
		return original, r
	}
	if q.network.size() == 256 {
		for _, i := range pending {
			r.add(plan.Ports[i].Key(), "ip", "FALLBACK", "同类区间不足，已使用通用静态区", true)
		}
	}
	return plan, r
}
