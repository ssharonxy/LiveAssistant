// Package ipam plans private IPv4 LANs. It performs no discovery or device I/O.
package ipam

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
)

const Schema = 1

type Plan struct {
	SchemaVersion int      `json:"schema_version"`
	Subnets       []Subnet `json:"subnets"`
	Ports         []Port   `json:"ports"`
}

func Empty() Plan { return Plan{Schema, []Subnet{}, []Port{}} }

type Subnet struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Site      string     `json:"site_id"`
	Scope     string     `json:"scope_id"`
	CIDR      string     `json:"cidr"`
	Parent    string     `json:"parent,omitempty"`
	Gateway   string     `json:"gateway,omitempty"`
	VLAN      int        `json:"vlan,omitempty"`
	Interface string     `json:"interface_id,omitempty"`
	Static    []Interval `json:"static_ranges,omitempty"`
	Ranges    []Range    `json:"ranges,omitempty"`
}
type Range struct {
	Kind  string `json:"kind"`
	First string `json:"first"`
	Last  string `json:"last"`
}
type Port struct {
	Device     string   `json:"device_id"`
	Name       string   `json:"device_name"`
	ID         string   `json:"port_id"`
	Subnet     string   `json:"subnet_id"`
	Mode       string   `json:"mode"`
	IP         string   `json:"ip"`
	Locked     bool     `json:"locked"`
	Observed   string   `json:"observed_ip,omitempty"`
	ObservedAt string   `json:"observed_at,omitempty"`
	Sources    []string `json:"source_refs,omitempty"`
}

func (p Port) Key() string      { return p.Device + ":" + p.ID }
func (s Subnet) domain() string { return s.Site + ":" + s.Scope }

type Issue struct {
	Normalized string `json:"normalized_cidr,omitempty"`
	Code       string `json:"code"`
	Field      string `json:"field"`
	Ref        string `json:"ref"`
	Message    string `json:"message"`
	Row        int    `json:"row,omitempty"`
	Related    string `json:"related_port_id,omitempty"`
	RelatedRow int    `json:"related_row,omitempty"`
	Candidate  string `json:"candidate,omitempty"`
	Warning    bool   `json:"warning,omitempty"`
}
type Interval struct {
	First string `json:"first"`
	Last  string `json:"last"`
}
type Capacity struct {
	Intervals []Interval `json:"available_ranges,omitempty"`
	ID        string     `json:"subnet_id"`
	Network   string     `json:"network"`
	Broadcast string     `json:"broadcast"`
	Usable    uint64     `json:"usable"`
	Assigned  int        `json:"assigned"`
	Reserved  uint64     `json:"reserved"`
	DHCP      uint64     `json:"dhcp"`
	Free      uint64     `json:"free"`
	Available uint64     `json:"available"`
	Candidate string     `json:"candidate,omitempty"`
}
type Report struct {
	Next       map[string]string `json:"next_ip,omitempty"`
	Issues     []Issue           `json:"issues"`
	Statistics []Capacity        `json:"statistics"`
	Valid      bool              `json:"valid"`
}

func (r *Report) add(ref, field, code, msg string, warn bool) {
	if !warn {
		r.Valid = false
	}
	r.Issues = append(r.Issues, Issue{Ref: ref, Field: field, Code: code, Message: msg, Warning: warn})
}
func (r *Report) fail(ref, field, code, msg string) { r.add(ref, field, code, msg, false) }
func (r *Report) OnlyPending() bool {
	for _, i := range r.Issues {
		if !i.Warning && i.Code != "PENDING" {
			return false
		}
	}
	return true
}

var idPattern = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}._-]{0,63}$`)

func textOK(s string) bool {
	return len(s) > 0 && len(s) <= 200 && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n\t") && !strings.ContainsRune("=+-@", rune(s[0]))
}
func number(ip netip.Addr) uint64 {
	b := ip.As4()
	return uint64(binary.BigEndian.Uint32(b[:]))
}
func address(n uint64) string {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(n))
	return netip.AddrFrom4(b).String()
}
func ipv4(s string) (uint64, bool) {
	ip, e := netip.ParseAddr(s)
	if e != nil || !ip.Is4() {
		return 0, false
	}
	return number(ip), true
}

// Half-open bounds use uint64 so advancing past the last IP cannot wrap.
type span struct{ lo, hi uint64 }

func (s span) size() uint64         { return s.hi - s.lo }
func (s span) has(n uint64) bool    { return s.lo <= n && n < s.hi }
func (s span) contains(t span) bool { return s.lo <= t.lo && s.hi >= t.hi }
func (s span) overlaps(t span) bool { return s.lo < t.hi && t.lo < s.hi }
func (s span) hosts() span          { return span{s.lo + 1, s.hi - 1} }
func block(value string) (span, error) {
	p, e := netip.ParsePrefix(value)
	if e != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() > 30 {
		return span{}, fmt.Errorf("请填写私有 IPv4 局域网前缀，最长 /30")
	}
	if p != p.Masked() {
		return span{}, fmt.Errorf("请确认规范网段 %s", p.Masked())
	}
	lo := number(p.Addr())
	hi := lo + (uint64(1) << (32 - p.Bits()))
	last, _ := netip.ParseAddr(address(hi - 1))
	if !last.IsPrivate() {
		return span{}, fmt.Errorf("网段超出私有地址范围")
	}
	return span{lo, hi}, nil
}
func gaps(whole span, used []span) []span {
	slices.SortFunc(used, func(a, b span) int { return int(int64(a.lo) - int64(b.lo)) })
	out := []span{}
	start := whole.lo
	for _, u := range used {
		if u.lo >= whole.hi {
			break
		}
		if u.lo > start {
			out = append(out, span{start, u.lo})
		}
		start = max(start, u.hi)
	}
	if start < whole.hi {
		out = append(out, span{start, whole.hi})
	}
	return out
}
func count(ss []span) (n uint64) {
	for _, s := range ss {
		n += s.size()
	}
	return
}

type pool struct {
	subnet      Subnet
	network     span
	special     []span
	assigned    map[uint64]string
	observed    map[uint64]string
	gatewayPort string
	free        []span
}

func (p *pool) reserve(s span) bool {
	if !p.network.hosts().contains(s) {
		return false
	}
	for _, x := range p.special {
		if x.overlaps(s) {
			return false
		}
	}
	p.special = append(p.special, s)
	return true
}
func (p *pool) capacity() Capacity {
	used := slices.Clone(p.special)
	c := Capacity{ID: p.subnet.ID, Network: address(p.network.lo), Broadcast: address(p.network.hi - 1), Usable: p.network.hosts().size(), Assigned: len(p.assigned)}
	for n := range p.assigned {
		used = append(used, span{n, n + 1})
	}
	c.Free = count(gaps(p.network.hosts(), used))
	c.Reserved = c.Usable - c.Free - uint64(c.Assigned)
	for _, x := range p.subnet.Ranges {
		a, ok := ipv4(x.First)
		b, end := ipv4(x.Last)
		if x.Kind == "dhcp" && ok && end && b >= a && p.network.hosts().has(a) && p.network.hosts().has(b) {
			c.DHCP += b - a + 1
		}
	}
	for n := range p.observed {
		used = append(used, span{n, n + 1})
	}
	p.free = gaps(p.network.hosts(), used)
	c.Available = count(p.free)
	for _, g := range p.free {
		c.Intervals = append(c.Intervals, Interval{address(g.lo), address(g.hi - 1)})
	}
	if len(p.free) > 0 {
		c.Candidate = address(p.free[0].lo)
	}
	return c
}

// Structural errors must be fixed before a draft can be stored. Address
// conflicts, on the other hand, may be kept in drafts but never confirmed.
func (p Plan) CheckShape() error {
	if p.SchemaVersion != Schema || p.Subnets == nil || p.Ports == nil || len(p.Subnets) > 512 || len(p.Ports) > 10000 {
		return fmt.Errorf("台账格式无效，最多 512 个子网、10000 个接口")
	}
	ids := map[string]bool{}
	for i, s := range p.Subnets {
		if !idPattern.MatchString(s.ID) || !idPattern.MatchString(s.Site) || !idPattern.MatchString(s.Scope) || !textOK(s.Name) || ids[s.ID] || len(s.Ranges) > 128 || len(s.Static) > 128 {
			return fmt.Errorf("第 %d 个子网的名称、编号、场地、地址域或区间数量无效，编号不能重复", i+1)
		}
		if len(s.CIDR) > 18 || len(s.Parent) > 18 || len(s.Gateway) > 15 || (s.Interface != "" && !textOK(s.Interface)) {
			return fmt.Errorf("子网 %s 的前缀、网关或接口格式无效", s.ID)
		}
		for _, x := range s.Static {
			if len(x.First) > 15 || len(x.Last) > 15 {
				return fmt.Errorf("子网 %s 的静态授权区间格式无效", s.ID)
			}
		}
		for _, x := range s.Ranges {
			if len(x.Kind) > 16 || len(x.First) > 15 || len(x.Last) > 15 {
				return fmt.Errorf("子网 %s 的地址区间格式无效", s.ID)
			}
		}
		ids[s.ID] = true
	}
	devices := map[string]string{}
	for i, a := range p.Ports {
		if !idPattern.MatchString(a.Device) || !idPattern.MatchString(a.ID) || !textOK(a.Name) || ids[a.Key()] || len(a.Sources) > 64 {
			return fmt.Errorf("第 %d 个设备接口的名称或编号无效，设备与接口组合不得重复", i+1)
		}
		if len(a.Mode) > 16 || len(a.IP) > 15 || len(a.Observed) > 15 || len(a.ObservedAt) > 48 || (a.Subnet != "" && !idPattern.MatchString(a.Subnet)) {
			return fmt.Errorf("第 %d 个设备接口的地址、类型或子网格式无效", i+1)
		}
		if name := devices[a.Device]; name != "" && name != a.Name {
			return fmt.Errorf("设备 %s 的名称不一致", a.Device)
		}
		for _, src := range a.Sources {
			if !textOK(src) {
				return fmt.Errorf("来源标识无效")
			}
		}
		devices[a.Device] = a.Name
		ids[a.Key()] = true
	}
	return nil
}

func Validate(plan Plan) Report { r, _ := inspect(plan); return r }
func inspect(plan Plan) (Report, map[string]*pool) {
	return inspectField(plan, nil, nil)
}

func inspectField(plan Plan, devices []Device, local []string) (Report, map[string]*pool) {
	r := Report{Valid: true, Issues: []Issue{}, Statistics: []Capacity{}}
	pools := map[string]*pool{}
	if e := plan.CheckShape(); e != nil {
		r.fail("", "plan", "INVALID_PLAN", e.Error())
		return r, pools
	}
	for i, s := range plan.Subnets {
		net, e := block(s.CIDR)
		if e != nil {
			r.fail(s.ID, "cidr", "BAD_PREFIX", e.Error())
			if prefix, err := netip.ParsePrefix(s.CIDR); err == nil && prefix != prefix.Masked() {
				normalized := prefix.Masked().String()
				if _, err = block(normalized); err == nil {
					r.Issues[len(r.Issues)-1].Normalized = normalized
				}
			}
			continue
		}
		if s.Parent != "" {
			parent, e := block(s.Parent)
			if e != nil || !parent.contains(net) {
				r.fail(s.ID, "parent", "OUTSIDE_PARENT", "子网超出父地址块或父块无效")
			}
		}
		if s.VLAN < 0 || s.VLAN > 4094 {
			r.fail(s.ID, "vlan", "BAD_VLAN", "VLAN 范围为 1–4094，0 表示未指定")
		}
		for _, prev := range plan.Subnets[:i] {
			if q := pools[prev.ID]; q != nil && s.domain() == prev.domain() && q.network.overlaps(net) {
				r.fail(s.ID, "cidr", "OVERLAP", "与同地址域的 "+prev.Name+" ("+prev.CIDR+") 重叠")
				break
			}
		}
		q := &pool{subnet: s, network: net, assigned: map[uint64]string{}, observed: map[uint64]string{}}
		pools[s.ID] = q
		if s.Gateway != "" {
			n, ok := ipv4(s.Gateway)
			if !ok || !q.reserve(span{n, n + 1}) {
				r.fail(s.ID, "gateway", "BAD_GATEWAY", "网关必须为子网内有效主机地址")
			}
		}
		for j, x := range s.Ranges {
			a, ok := ipv4(x.First)
			b, end := ipv4(x.Last)
			if !ok || !end || a > b || x.Kind != "reserved" && x.Kind != "dhcp" || !q.reserve(span{a, b + 1}) {
				r.fail(s.ID, "ranges", "BAD_RANGE", fmt.Sprintf("第 %d 个地址段无效、越界或与网关及其他区间重叠", j+1))
			}
		}
		// Static authorization is an allowlist. Gateway, DHCP and reservations
		// still take precedence inside it. Legacy expert plans omit the list.
		if len(s.Static) > 0 {
			var allowed []span
			for _, interval := range s.Static {
				a, ok := ipv4(interval.First)
				b, end := ipv4(interval.Last)
				slot := span{a, b + 1}
				if !ok || !end || a > b || !net.hosts().contains(slot) || slices.ContainsFunc(allowed, slot.overlaps) {
					r.fail(s.ID, "static_ranges", "BAD_STATIC", "静态授权区间须位于主机范围内，且不能相互重叠")
					continue
				}
				allowed = append(allowed, slot)
			}
			q.special = append(q.special, gaps(net.hosts(), allowed)...)
		}
	}
	type measurement struct {
		value uint64
		port  string
	}
	measurements := map[string][]measurement{}
	observed := map[string]string{}
	candidateFor := map[int]string{}
	fieldPorts := PortIndex(devices)
	for _, a := range plan.Ports {
		k := a.Key()
		jack := fieldPorts[k]
		delete(fieldPorts, k)
		if a.Mode == "none" && a.Subnet == "" && a.IP == "" && a.Observed == "" && !a.Locked {
			continue
		}
		q := pools[a.Subnet]
		if q == nil {
			r.fail(k, "subnet_id", "NO_SUBNET", "关联子网不存在或前缀无效")
			continue
		}
		if a.Observed != "" {
			v, ok := ipv4(a.Observed)
			_, e := time.Parse(time.RFC3339, a.ObservedAt)
			if !ok || e != nil {
				r.fail(k, "observed_ip", "BAD_OBSERVATION", "实测地址需为 IPv4 且有核实时间")
			} else {
				domain := q.subnet.domain()
				if jack.Scope != "" {
					domain = jack.Scope
				}
				key := domain + ":" + a.Observed
				if owner := observed[key]; owner != "" {
					r.add(k, "observed_ip", "OBSERVED_DUPLICATE", "实测 IP 与 "+owner+" 相同，请核实时间及租约", true)
				}
				observed[key] = k
				measurements[domain] = append(measurements[domain], measurement{v, k})
				if !q.network.hosts().has(v) {
					r.add(k, "observed_ip", "OBSERVED_OUTSIDE", "实测地址不在规划主机范围内", true)
				}
				if a.IP != "" && a.IP != a.Observed {
					r.add(k, "observed_ip", "DRIFT", "规划与实测地址不同，请复核", true)
				}
			}
		}
		switch a.Mode {
		case "dhcp":
			if a.IP != "" || a.Locked {
				r.fail(k, "ip", "DYNAMIC_IP", "动态接口不可指定或锁定静态 IP")
			}
			if !slices.ContainsFunc(q.subnet.Ranges, func(x Range) bool { return x.Kind == "dhcp" }) {
				r.add(k, "mode", "UNKNOWN_DHCP", "未登记 DHCP 池，需核实", true)
			}
		case "gateway":
			if a.IP == "" || a.IP != q.subnet.Gateway || q.gatewayPort != "" {
				r.fail(k, "ip", "GATEWAY_OWNER", "网关地址必须与子网网关一致且只登记一次")
			} else {
				q.gatewayPort = k
			}
		case "static":
			if a.IP == "" && !a.Locked {
				r.fail(k, "ip", "PENDING", "静态地址待分配")
				continue
			}
			n, ok := ipv4(a.IP)
			switch {
			case !ok || !q.network.hosts().has(n):
				r.fail(k, "ip", "OUTSIDE", "须使用网段内的主机地址，不能使用网络或广播地址")
			case slices.ContainsFunc(q.special, func(s span) bool { return s.has(n) }):
				r.fail(k, "ip", "RESERVED", "不在静态授权范围内，或与网关、预留段、DHCP 池冲突")
			case q.assigned[n] != "":
				r.fail(k, "ip", "DUPLICATE_IP", "地址 "+a.IP+" 与 "+q.assigned[n]+" 重复")
				r.Issues[len(r.Issues)-1].Related = q.assigned[n]
				candidateFor[len(r.Issues)-1] = a.Subnet
			default:
				q.assigned[n] = k
			}
		default:
			r.fail(k, "mode", "BAD_MODE", "请选择静态、DHCP、网关或无 IP 接口")
		}
	}
	// Unplanned jacks have no subnet association. Treat their addresses
	// conservatively across overlapping networks unless a scope is known.
	var extra []measurement
	for key, j := range fieldPorts {
		if n, ok := ipv4(j.Observed); ok {
			if j.Scope != "" {
				measurements[j.Scope] = append(measurements[j.Scope], measurement{n, key})
			} else {
				extra = append(extra, measurement{n, key})
			}
		}
	}
	for _, ip := range local {
		if n, ok := ipv4(ip); ok {
			extra = append(extra, measurement{n, "本机网卡"})
		}
	}
	for _, s := range plan.Subnets {
		if q := pools[s.ID]; q != nil {
			for _, observation := range slices.Concat(measurements[s.domain()], extra) {
				n, a := observation.value, observation.port
				if q.network.hosts().has(n) {
					q.observed[n] = a
					if owner := q.assigned[n]; owner != "" && owner != a {
						r.fail(owner, "ip", "OBSERVED_USED", address(n)+" 已由 "+a+" 实测占用，请核实归属后调整")
					}
				}
			}
			r.Statistics = append(r.Statistics, q.capacity())
		}
	}
	for i, id := range candidateFor {
		if free := pools[id].free; len(free) > 0 {
			r.Issues[i].Candidate = address(free[0].lo)
		}
	}
	return r, pools
}

// Allocate fills only unassigned static ports, in stable order, atomically.
func Allocate(plan Plan, subnet string) (Plan, Report) {
	return allocateField(plan, subnet, nil, nil, nil)
}

// AllocateSelected restricts only the targets, never the occupancy data.
func AllocateSelected(plan Plan, subnet string, keys []string) (Plan, Report) {
	if keys == nil {
		keys = []string{}
	}
	return (State{}).Allocate(plan, subnet, keys, nil)
}

// Allocate uses the latest inventory and local addresses, including observations
// outside the selected ports. A nil key list requests the whole subnet.
func (db State) Allocate(plan Plan, subnet string, keys []string, local []string) (Plan, Report) {
	var selected map[string]bool
	if keys != nil {
		selected = map[string]bool{}
		for _, key := range keys {
			selected[key] = true
		}
		if subnet == "" || len(keys) == 0 || len(selected) != len(keys) {
			r := db.Report(plan, local)
			r.fail(subnet, "port_keys", "BAD_TARGET", "请勾选同一子网中不重复的待分配网口")
			return plan, r
		}
	}
	return allocateField(db.WithEvidence(plan), subnet, selected, db.Devices(), local)
}
func allocateField(plan Plan, subnet string, selected map[string]bool, devices []Device, local []string) (Plan, Report) {
	r, pools := inspectField(plan, devices, local)
	if !r.OnlyPending() {
		return plan, r
	}
	if subnet != "" && pools[subnet] == nil {
		r.fail(subnet, "subnet_id", "UNKNOWN", "请选择已有子网")
		return plan, r
	}
	out := plan
	out.Ports = slices.Clone(plan.Ports)
	var order []int
	needed := map[string]int{}
	for i, a := range plan.Ports {
		if a.Mode == "static" && !a.Locked && a.IP == "" && (subnet == "" || a.Subnet == subnet) && (selected == nil || selected[a.Key()]) {
			order = append(order, i)
			needed[a.Subnet]++
		}
	}
	if selected != nil && len(order) != len(selected) {
		r.fail(subnet, "port_keys", "BAD_TARGET", "网口不存在、属于其他子网、已锁定或不再待分配，请重新勾选")
		return plan, r
	}
	for _, c := range r.Statistics {
		if missing := needed[c.ID] - int(c.Available); missing > 0 {
			r.fail(c.ID, "ip", "NO_SPACE", fmt.Sprintf("需要 %d 个候选地址，还缺 %d 个，未更改任何接口", needed[c.ID], missing))
		}
	}
	if !r.OnlyPending() {
		return plan, r
	}
	slices.SortFunc(order, func(i, j int) int { return strings.Compare(plan.Ports[i].Key(), plan.Ports[j].Key()) })
	for _, i := range order {
		q := pools[plan.Ports[i].Subnet]
		out.Ports[i].IP = address(q.free[0].lo)
		q.free[0].lo++
		if q.free[0].size() == 0 {
			q.free = q.free[1:]
		}
	}
	r, _ = inspectField(out, devices, local)
	return out, r
}
