// Package planning coordinates offline previews and revision-checked writes.
// It has no HTTP, file system or device transport dependencies.
package planning

import (
	"errors"

	"github.com/liveassistant/network-agent/ipam"
)

type Ledger interface {
	SaveDraft(uint64, ipam.DraftInput, []string) (ipam.State, ipam.Report, error)
	Confirm(uint64, string, string, []string) (ipam.State, ipam.Report, error)
}

type Service struct{ Local func() ([]string, error) }

var ErrAddresses = errors.New("无法核实本机地址")
var ErrInvalidRequest = errors.New("请提供正确的草案和版本号")

type Request struct {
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

func (s Service) Save(store Ledger, confirm bool, in Request) (ipam.State, ipam.Report, error) {
	if in.Base == nil || confirm != (in.Plan == nil) || confirm && (in.Devices != nil || in.Studio != nil || in.Form != nil || in.Added != nil) {
		return ipam.State{}, ipam.Report{}, ErrInvalidRequest
	}
	local, err := s.Local()
	if confirm {
		if err != nil {
			return ipam.State{}, ipam.Report{}, ErrAddresses
		}
		return store.Confirm(*in.Base, in.Author, in.Reason, local)
	}
	return store.SaveDraft(*in.Base, ipam.DraftInput{Plan: *in.Plan, Form: in.Form, Studio: in.Studio, Devices: in.Devices, Author: in.Author, Reason: in.Reason}, local)
}

func (in Request) Input(db ipam.State, bound bool) (ipam.Plan, error) {
	if !bound && (in.Base != nil || in.Plan == nil && in.Action != "get_network_interfaces") {
		return ipam.Plan{}, errors.New("未选活动时仅可使用独立示例或查看网卡")
	}
	if in.Base != nil && *in.Base != db.Revision {
		return ipam.Plan{}, ipam.ErrConflict
	}
	plan := db.Working()
	if in.Plan != nil {
		plan = *in.Plan
	}
	return plan, plan.CheckShape()
}

type Result struct {
	Plan       ipam.Plan   `json:"plan"`
	Report     ipam.Report `json:"report"`
	Revision   uint64      `json:"revision"`
	Applicable bool        `json:"applicable"`
}

func (s Service) Preview(db ipam.State, bound bool, path string, in Request) (Result, error) {
	plan, err := in.Input(db, bound)
	if err != nil {
		return Result{}, err
	}
	var local []string
	var report ipam.Report
	if bound {
		var err error
		local, err = s.Local()
		if err != nil && (in.Action == "plan_devices" || in.Action == "allocate" || in.Action == "allocate_selected") {
			return Result{}, ErrAddresses
		}
	}
	switch path {
	case "import-preview":
		if in.CSV != nil {
			plan, report = ipam.MergeCSV(plan, *in.CSV)
		} else if in.Plan != nil {
			if len(plan.Subnets) == 0 && len(plan.Ports) == 0 {
				return Result{}, errors.New("导入的规划为空，请检查 JSON 文件")
			}
			report = db.Report(plan, local)
		} else {
			return Result{}, errors.New("请选择 CSV 或 JSON")
		}
	case "preview":
		switch in.Action {
		case "", "validate":
			report = db.Report(plan, local)
		case "plan_devices":
			if !bound || in.Plan == nil || in.Base == nil || in.Subnet == "" || len(in.Keys) == 0 {
				return Result{}, errors.New("请选择活动、现场网段和网口，并核对修订号")
			}
			if len(plan.Subnets) == 1 && len(plan.Subnets[0].Static) == 0 {
				return Result{}, errors.New("请先确认静态授权区间")
			}
			plan, report = db.PlanDevices(plan, in.Devices, in.Subnet, in.Keys, local)
		case "guided":
			if in.Plan == nil || bound && in.Base == nil {
				return Result{}, errors.New("请提供完整规划和基础修订号")
			}
			plan, report = ipam.Guided(plan, in.Division, in.Added)
		case "allocate_selected":
			if in.Plan == nil || in.Base == nil || in.Subnet == "" || len(in.Keys) == 0 {
				return Result{}, errors.New("请提供完整规划、基础修订号、子网和勾选的网口")
			}
			plan, report = db.Allocate(plan, in.Subnet, in.Keys, local)
		case "allocate":
			plan, report = db.Allocate(plan, in.Subnet, nil, local)
		case "split":
			plan, report = ipam.Split(plan, in.Division)
		default:
			return Result{}, errors.New("不支持的规划动作")
		}
	default:
		return Result{}, ErrInvalidRequest
	}
	if report.OnlyPending() && (in.Action == "guided" || in.Action == "split" || in.CSV != nil) {
		report = db.Report(plan, local)
	}
	if in.Base != nil && in.Plan != nil {
		if !report.CheckLocks(db.Working(), plan) && (in.Action == "guided" || in.Action == "allocate_selected") {
			plan = *in.Plan
		}
	}
	return Result{plan, report, db.Revision, report.OnlyPending()}, nil
}
