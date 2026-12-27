package ipam

import (
	"fmt"
	"slices"
)

// The form records requested capacity, including ports not yet inventoried.
// It is separate from the version-1 plan used by imports and exports.
func validNeeds(d Division, r *Report) bool {
	if _, err := block(d.Parent); err != nil || !idPattern.MatchString(d.Site) || !idPattern.MatchString(d.Scope) || len(d.Needs) == 0 || len(d.Needs) > 512 {
		r.fail("", "parent", "INVALID_PARENT", "请核对场地、地址域、私有网段（含前缀长度）及用途清单")
		return false
	}
	names, ids := map[string]bool{}, map[string]bool{}
	for _, n := range d.Needs {
		if !idPattern.MatchString(n.ID) || !textOK(n.Name) || names[n.Name] || ids[n.ID] {
			r.fail(n.ID, "name", "BAD_NEED", "请填写不重复的用途名称和编号")
			return false
		}
		names[n.Name], ids[n.ID] = true, true
		if min(n.Static, n.Dynamic, n.Reserved, n.Growth) < 0 || max(n.Static, n.Dynamic, n.Reserved, n.Growth) > 1<<24 || n.Static+n.Dynamic == 0 {
			r.fail(n.ID, "static", "BAD_COUNT", "请填写非负整数，固定网口与动态池合计至少为 1")
			return false
		}
	}
	return true
}

func poolsMatch(s Subnet, n Need) bool {
	counts := map[string]int{}
	for _, x := range s.Ranges {
		lo, _ := ipv4(x.First)
		hi, _ := ipv4(x.Last)
		counts[x.Kind] += int(hi - lo + 1)
	}
	return counts["dhcp"] == n.Dynamic && counts["reserved"] == n.Reserved && (s.Gateway != "") == n.Gateway
}

func checkForm(p Plan, d Division, r *Report) bool {
	if !validNeeds(d, r) || !r.OnlyPending() {
		return false
	}
	nets := map[string]Subnet{}
	stats := map[string]Capacity{}
	counts := map[string]int{}
	for _, s := range p.Subnets {
		nets[s.ID] = s
	}
	for _, c := range r.Statistics {
		stats[c.ID] = c
	}
	for _, a := range p.Ports {
		if a.Mode == "static" {
			counts[a.Subnet]++
		}
	}
	parent, _ := block(d.Parent)
	for _, n := range d.Needs {
		s, c := nets[n.ID], stats[n.ID]
		net, err := block(s.CIDR)
		switch {
		case err != nil || !parent.contains(net) || s.Site != d.Site || s.Scope != d.Scope || s.Name != n.Name || !poolsMatch(s, n):
			r.fail(n.ID, "needs", "FORM_MISMATCH", n.Name+" 与网段或地址池不一致，请核对后重新规划")
		case counts[n.ID] > n.Static:
			r.fail(n.ID, "static", "PORT_COUNT", fmt.Sprintf("%s 已登记 %d 个固定网口，请增加数量或先迁移网口", n.Name, counts[n.ID]))
		case n.Static+n.Growth > int(c.Free)+c.Assigned:
			r.fail(n.ID, "static", "EXPAND", fmt.Sprintf("%s 含扩容还差 %d 个地址，请在专家版扩容或减少需求", n.Name, n.Static+n.Growth-int(c.Free)-c.Assigned))
		case n.Static > int(c.Available)+c.Assigned:
			r.fail(n.ID, "static", "NO_SPACE", fmt.Sprintf("%s 排除已登记的实测地址后还缺 %d 个候选，请核对现场占用", n.Name, n.Static-int(c.Available)-c.Assigned))
		}
	}
	return r.OnlyPending()
}

// Guided preserves existing allocations and custom pool positions. Only
// missing IDs go to Split. Newly entered interfaces are validated together
// once their target networks exist.
func Guided(plan Plan, d Division, added []Port) (Plan, Report) {
	r := Validate(plan)
	if !r.OnlyPending() || !validNeeds(d, &r) {
		return plan, r
	}
	out := plan
	out.Subnets = slices.Clone(plan.Subnets)
	idx := map[string]int{}
	for i, s := range plan.Subnets {
		idx[s.ID] = i
	}
	missing := d
	missing.Needs = nil
	parent, _ := block(d.Parent)
	for _, n := range d.Needs {
		i, exists := idx[n.ID]
		if !exists {
			missing.Needs = append(missing.Needs, n)
			continue
		}
		s := &out.Subnets[i]
		net, _ := block(s.CIDR)
		if !parent.contains(net) || s.Site != d.Site || s.Scope != d.Scope {
			r.fail(n.ID, "parent", "OUTSIDE_PARENT", n.Name+" 已登记，请选择覆盖原网段的范围，迁移请使用专家版")
			return plan, r
		}
		s.Name = n.Name
		s.Parent = d.Parent
		total := n.Static + n.Dynamic + n.Reserved + n.Growth
		if n.Gateway {
			total++
		}
		if total > int(net.hosts().size()) {
			r.fail(n.ID, "static", "EXPAND", fmt.Sprintf("%s 还差 %d 个地址，请在专家版扩容或减少需求", n.Name, total-int(net.hosts().size())))
			return plan, r
		}
		if !poolsMatch(*s, n) {
			setPools(s, net, n)
		}
	}
	if len(missing.Needs) > 0 {
		out, r = Split(out, missing)
		if !r.OnlyPending() {
			return plan, r
		}
	}
	for _, p := range added {
		if p.Mode != "static" || p.IP != "" || p.Locked || !slices.ContainsFunc(d.Needs, func(n Need) bool { return n.ID == p.Subnet }) {
			r.fail(p.Key(), "ports", "BAD_TARGET", "新增网口须为本次用途下待分配的静态网口")
			return plan, r
		}
	}
	out.Ports = slices.Concat(plan.Ports, added)
	if out.Ports == nil {
		out.Ports = []Port{}
	}
	r = Validate(out)
	if !checkForm(out, d, &r) {
		return plan, r
	}
	return out, r
}
