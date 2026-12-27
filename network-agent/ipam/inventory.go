package ipam

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Device and Jack describe the field inventory. Assignments live only in Plan.
type Device struct {
	ID          string `json:"device_id"`
	Name        string `json:"name"`
	Use         string `json:"use"`
	Model       string `json:"model,omitempty"`
	Role        string `json:"role,omitempty"`
	Peer        string `json:"peer,omitempty"`
	Critical    bool   `json:"critical,omitempty"`
	Placeholder bool   `json:"placeholder,omitempty"`
	Group       string `json:"group,omitempty"`
	Ports       []Jack `json:"ports"`
}
type Jack struct {
	ID       string `json:"port_id"`
	Mode     string `json:"mode"`
	Use      string `json:"use,omitempty"`
	Observed string `json:"observed_ip,omitempty"`
	At       string `json:"observed_at,omitempty"`
	Source   string `json:"source,omitempty"`
	Mask     string `json:"observed_mask,omitempty"`
	Gateway  string `json:"observed_gateway,omitempty"`
	Scope    string `json:"observed_domain,omitempty"`
}

func PortIndex(devices []Device) map[string]Jack {
	m := map[string]Jack{}
	for _, d := range devices {
		for _, p := range d.Ports {
			m[d.ID+":"+p.ID] = p
		}
	}
	return m
}

func checkDevices(devices []Device) error {
	if devices == nil || len(devices) > 10000 {
		return fmt.Errorf("请提供设备清单，最多 10000 台")
	}
	ids := map[string]bool{}
	ports := map[string]bool{}
	for _, d := range devices {
		if !idPattern.MatchString(d.ID) || ids[d.ID] || !textOK(d.Name) || !textOK(d.Use) {
			return fmt.Errorf("设备编号重复或名称、用途无效 %s", d.ID)
		}
		ids[d.ID] = true
		for _, v := range []string{d.Role, d.Model, d.Group} {
			if v != "" && !textOK(v) {
				return fmt.Errorf("请核实设备信息 %s", d.Name)
			}
		}
		for _, p := range d.Ports {
			k := d.ID + ":" + p.ID
			if !idPattern.MatchString(p.ID) || ports[k] || len(ports) >= 10000 || !slices.Contains([]string{"static", "dhcp", "gateway", "none"}, p.Mode) || p.Use != "" && !textOK(p.Use) {
				return fmt.Errorf("网口无效、重复或数量超限 %s", k)
			}
			ports[k] = true
			if p.Observed != "" {
				if p.Mask != "" {
					n, ok := ipv4(p.Mask)
					if !ok || n == 0 || (n|(n-1)) != (1<<32)-1 {
						return fmt.Errorf("请核实 %s 的实测掩码", k)
					}
				}
				if _, ok := ipv4(p.Gateway); p.Gateway != "" && !ok {
					return fmt.Errorf("请核实 %s 的实测网关", k)
				}
				if p.Scope != "" {
					site, scope, _ := strings.Cut(p.Scope, ":")
					if !idPattern.MatchString(site) || !idPattern.MatchString(scope) {
						return fmt.Errorf("实测地址域请使用 场地:地址域")
					}
				}
				t, e := time.Parse(time.RFC3339, p.At)
				if _, ok := ipv4(p.Observed); !ok || p.Mode == "none" || e != nil || t.IsZero() || !textOK(p.Source) {
					return fmt.Errorf("请核对 %s 的实际 IP、时间和来源", k)
				}
			} else if p.Source != "" || p.At != "" || p.Scope != "" || p.Mask != "" || p.Gateway != "" {
				return fmt.Errorf("%s 缺少实际 IP", k)
			}
		}
	}
	for _, d := range devices {
		if d.Peer != "" && (!ids[d.Peer] || d.Peer == d.ID) {
			return fmt.Errorf("请核实主备设备 %s", d.Name)
		}
	}
	return nil
}

// Merge by stable identifiers only. Existing inventory wins over old snapshots,
// including an explicitly cleared measurement.
func mergeDevices(current, added []Device, plan Plan) []Device {
	devices := []Device{}
	byID := map[string]int{}
	seen := map[string]int{}
	add := func(d Device) {
		i, ok := byID[d.ID]
		if !ok {
			i = len(devices)
			byID[d.ID] = i
			devices = append(devices, d)
			devices[i].Ports = []Jack{}
		}
		for _, j := range d.Ports {
			k := d.ID + ":" + j.ID
			if _, exists := seen[k]; !exists {
				seen[k] = len(devices[i].Ports)
				devices[i].Ports = append(devices[i].Ports, j)
			}
		}
	}
	for _, d := range current {
		add(d)
	}
	for _, d := range added {
		add(d)
	}
	for _, p := range plan.Ports {
		j := Jack{ID: p.ID, Mode: p.Mode, Observed: p.Observed, At: p.ObservedAt}
		if j.Observed != "" {
			j.Source = "原台账"
		}
		add(Device{ID: p.Device, Name: p.Name, Use: "待补全", Ports: []Jack{j}})
		d := &devices[byID[p.Device]]
		d.Ports[seen[p.Key()]].Mode = p.Mode
	}
	return devices
}

func (db State) Devices() []Device {
	if db.Inventory != nil {
		return db.Inventory
	}
	if v := db.Current(); v != nil {
		return mergeDevices(nil, v.Devices, v.Plan)
	}
	return []Device{}
}

func (db State) WithEvidence(plan Plan) Plan {
	plan.Ports = slices.Clone(plan.Ports)
	ports := PortIndex(db.Devices())
	for i, p := range plan.Ports {
		if j, ok := ports[p.Key()]; ok {
			plan.Ports[i].Observed = j.Observed
			plan.Ports[i].ObservedAt = j.At
		}
	}
	return plan
}

func (db State) Report(plan Plan, local []string) Report {
	r, _ := inspectField(db.WithEvidence(plan), db.Devices(), local)
	return r
}

// Rebase only draft additions onto current inventory. A deleted device or
// jack from the old inventory must never be reintroduced by confirmation.
func rebaseDraft(draft *Version, before, after []Device) {
	known := map[string]bool{}
	for _, d := range before {
		known[d.ID] = true
	}
	prior := PortIndex(before)
	var additions []Device
	for _, d := range draft.Devices {
		if known[d.ID] {
			var ports []Jack
			for _, j := range d.Ports {
				if _, existed := prior[d.ID+":"+j.ID]; !existed {
					ports = append(ports, j)
				}
			}
			if len(ports) == 0 {
				continue
			}
			d.Ports = ports
		}
		additions = append(additions, d)
	}
	draft.Devices = mergeDevices(after, additions, draft.Plan)
}

func (s *Store) SaveInventory(base uint64, devices []Device) (State, error) {
	return s.edit(base, func(db *State) error {
		if err := checkDevices(devices); err != nil {
			return err
		}
		ports := PortIndex(devices)
		for key, p := range ports {
			if p.At != "" {
				verified, _ := time.Parse(time.RFC3339, p.At)
				if verified.After(time.Now().Add(time.Minute)) {
					return fmt.Errorf("核对时间不能晚于当前时间 %s", key)
				}
			}
		}
		before := PortIndex(db.Devices())
		for _, v := range []*Version{db.Current(), db.Draft} {
			if v == nil {
				continue
			}
			for _, p := range v.Plan.Ports {
				if _, existed := before[p.Key()]; !existed {
					continue
				}
				if j, ok := ports[p.Key()]; !ok || p.Locked && p.Mode != j.Mode {
					return fmt.Errorf("%s 已被规划引用或锁定，请先在规划中处理", p.Key())
				}
			}
		}
		if e := db.Field.checkRefs(ports); e != nil {
			return e
		}
		if db.Draft != nil {
			rebaseDraft(db.Draft, db.Devices(), devices)
			if e := checkDevices(db.Draft.Devices); e != nil {
				return e
			}
		}
		db.Inventory = devices
		return nil
	})
}

// Differences compares only measured fields. An omitted field is unknown.
func (j Jack) Differences(p Port, subnet Subnet) []string {
	var changes []string
	compare := func(label, actual, expected string) {
		if actual != "" && actual != expected {
			if expected == "" {
				expected = "未登记"
			}
			changes = append(changes, label+"规划 "+expected+"，实测 "+actual)
		}
	}
	if p.IP != "" {
		compare("", j.Observed, p.IP)
	}
	if net, err := block(subnet.CIDR); err == nil {
		compare("掩码", j.Mask, address(1<<32-net.size()))
		compare("网关", j.Gateway, subnet.Gateway)
		compare("地址域", j.Scope, subnet.domain())
	}
	return changes
}
