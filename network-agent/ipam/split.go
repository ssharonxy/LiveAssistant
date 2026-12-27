package ipam

import (
	"fmt"
	"math/bits"
	"slices"
	"strings"
)

type Need struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Static   int    `json:"static"`
	Dynamic  int    `json:"dynamic"`
	Reserved int    `json:"reserved"`
	Growth   int    `json:"growth"`
	Gateway  bool   `json:"gateway"`
}

type Division struct {
	Parent string `json:"parent"`
	Site   string `json:"site_id"`
	Scope  string `json:"scope_id"`
	Needs  []Need `json:"needs"`
}

// Split uses aligned, largest-first placement without enumerating the parent block.
func Split(plan Plan, d Division) (Plan, Report) {
	r, pools := inspect(plan)
	if !r.OnlyPending() {
		return plan, r
	}
	parent, err := block(d.Parent)
	if err != nil || !idPattern.MatchString(d.Site) || !idPattern.MatchString(d.Scope) || len(d.Needs) == 0 || len(d.Needs)+len(plan.Subnets) > 512 {
		r.fail("", "parent", "INVALID_PARENT", "请检查场地、地址域、私有父块、需求清单及子网数量")
		return plan, r
	}
	var used []span
	for _, q := range pools {
		if q.subnet.Site == d.Site && q.subnet.Scope == d.Scope {
			used = append(used, q.network)
		}
	}
	type request struct {
		Need
		size uint64
	}
	var batch []request
	seen := map[string]bool{}
	for _, n := range d.Needs {
		total := 0
		for _, v := range []int{n.Static, n.Reserved, n.Dynamic, n.Growth} {
			if v < 0 || v > 1<<24 {
				r.fail(n.ID, "needs", "BAD_COUNT", "请填写非负且不超过私有地址空间的数量")
				return plan, r
			}
			total += v
		}
		if n.Gateway {
			total++
		}
		if total == 0 || !idPattern.MatchString(n.ID) || !textOK(n.Name) || seen[n.ID] || pools[n.ID] != nil {
			r.fail(n.ID, "needs", "BAD_NEED", "用途和编号必填，编号须唯一，需求总数须大于零")
			return plan, r
		}
		seen[n.ID] = true
		batch = append(batch, request{n, 1 << bits.Len(uint(total+1))})
	}
	slices.SortFunc(batch, func(a, b request) int {
		if a.size == b.size {
			return strings.Compare(a.ID, b.ID)
		}
		if a.size > b.size {
			return -1
		}
		return 1
	})
	out := plan
	out.Subnets = slices.Clone(plan.Subnets)
	for _, req := range batch {
		size := req.size
		var target span
		largest := uint64(0)
		for _, g := range gaps(parent, used) {
			align := func(n uint64) uint64 { return (g.lo + n - 1) &^ (n - 1) }
			if lo := align(size); lo+size <= g.hi {
				target = span{lo, lo + size}
				break
			}
			for n := uint64(1); align(n)+n <= g.hi; n *= 2 {
				largest = max(largest, n)
			}
		}
		if target.size() == 0 {
			r.fail(req.ID, "needs", "NO_BLOCK", fmt.Sprintf("%s 需要 %d 个连续且对齐的地址，最大可用块为 %d，未划分", req.Name, size, largest))
			return plan, r
		}
		used = append(used, target)
		s := Subnet{Site: d.Site, Scope: d.Scope, Name: req.Name, ID: req.ID, Parent: d.Parent,
			CIDR: fmt.Sprintf("%s/%d", address(target.lo), 32-bits.TrailingZeros64(size))}
		setPools(&s, target, req.Need)
		out.Subnets = append(out.Subnets, s)
	}
	return out, Validate(out)
}

func setPools(s *Subnet, network span, need Need) {
	s.Gateway = ""
	s.Ranges = nil
	pos := network.lo + 1
	if need.Gateway {
		s.Gateway = address(pos)
		pos++
	}
	if need.Reserved > 0 {
		s.Ranges = append(s.Ranges, Range{"reserved", address(pos), address(pos + uint64(need.Reserved) - 1)})
	}
	if need.Dynamic > 0 {
		s.Ranges = append(s.Ranges, Range{"dhcp", address(network.hi - 1 - uint64(need.Dynamic)), address(network.hi - 2)})
	}
}
