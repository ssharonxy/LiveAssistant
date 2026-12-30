package api

import (
	"net/http"
	"net/netip"
	"time"

	"github.com/liveassistant/network-agent/internal/planning"
	"github.com/liveassistant/network-agent/ipam"
)

// tools is an allow-list for a future model host. Dispatch only this function
// from the host. Never hand a model the HTTP session or a free-form URL.
func (s *Server) planningTool(w http.ResponseWriter, plan ipam.Plan, in planning.Request, revision uint64) {
	var result any
	switch in.Action {
	case "get_network_interfaces":
		items, err := s.selectedAddresses()
		if err != nil {
			planningError(w, 503, "无法读取本机接口")
			return
		}
		result = map[string]any{"interfaces": items, "captured_at": time.Now().UTC()}
	case "get_device_inventory":
		result = plan.Ports
	case "get_subnet_plan":
		result = plan.Subnets
	case "validate_subnet_plan", "check_ip_conflicts":
		result = ipam.Validate(plan)
	case "compare_network_plan":
		items, err := s.selectedAddresses()
		if err != nil {
			planningError(w, 503, "无法读取本机接口")
			return
		}
		result = map[string]any{"interfaces": items, "captured_at": time.Now().UTC(), "issues": compareInterfaces(plan, items), "report": ipam.Validate(plan)}
	case "calculate_subnets", "preview_network_plan":
		var report ipam.Report
		if in.Action == "calculate_subnets" {
			plan, report = ipam.Split(plan, in.Division)
		} else {
			plan, report = ipam.Allocate(plan, in.Subnet)
		}
		result = map[string]any{"plan": plan, "report": report}
	case "suggest_ip_address":
		report := ipam.Validate(plan)
		if !report.OnlyPending() {
			planningError(w, 422, "请先解决台账冲突")
			return
		}
		for _, c := range report.Statistics {
			if c.ID == in.Subnet {
				result = c
				break
			}
		}
		if result == nil {
			planningError(w, 404, "子网不存在")
			return
		}
	default:
		planningError(w, 400, "该规划工具不可用")
		return
	}
	writeJSON(w, 200, map[string]any{"revision": revision, "action": in.Action, "data": result})
}

type localAddress struct {
	ID     string `json:"id"`
	IP     string `json:"address"`
	Prefix int    `json:"prefix_length"`
	CIDR   string `json:"cidr"`
	Status string `json:"status"`
}

func (s *Server) selectedAddresses() ([]localAddress, error) {
	items, err := s.Interfaces.GetInterfaces()
	if err != nil {
		return nil, err
	}
	rows := []localAddress{}
	for _, item := range items {
		if !s.Selected(item.ID) {
			continue
		}
		for _, a := range item.IPv4 {
			ip, err := netip.ParseAddr(a.Address)
			if err != nil || !ip.Is4() || a.PrefixLength < 0 || a.PrefixLength > 32 {
				continue
			}
			rows = append(rows, localAddress{item.ID, a.Address, a.PrefixLength, netip.PrefixFrom(ip, a.PrefixLength).Masked().String(), item.Status})
		}
	}
	return rows, nil
}

func compareInterfaces(plan ipam.Plan, items []localAddress) []string {
	warnings := []string{}
	seen := map[string]string{}
	for _, item := range items {
		if other := seen[item.CIDR]; other != "" && other != item.ID {
			warnings = append(warnings, other+" 与 "+item.ID+" 共用前缀 "+item.CIDR+"，请核实实际出口")
		} else {
			seen[item.CIDR] = item.ID
		}
	}
	for _, n := range plan.Subnets {
		if n.Interface == "" {
			continue
		}
		found, same := false, false
		for _, item := range items {
			if item.ID != n.Interface {
				continue
			}
			found = true
			if item.CIDR == n.CIDR {
				same = true
			}
		}
		if !found {
			warnings = append(warnings, n.Name+" 的预期出口 "+n.Interface+" 未选中或未取得 IPv4")
		}
		if found && !same {
			warnings = append(warnings, n.Name+" 与 "+n.Interface+" 的直连前缀不同，请核实路由")
		}
	}
	return warnings
}
