// Package field evaluates a programme against a confirmed ledger and time-bound observations.
package field

import (
	"slices"
	"strings"
	"time"

	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/ipam"
)

const (
	Good     = "检查正常"
	Unknown  = "待核实"
	Trouble  = "需处理"
	Excluded = "未纳入"
	// Operator observations are valid for one shift; telemetry has its own TTL.
	manualTTL = 8 * time.Hour
)

var severity = map[string]int{Excluded: 0, Good: 1, Unknown: 2, Trouble: 3}

type Finding struct {
	ID       string         `json:"issue_id"`
	Device   string         `json:"device_id"`
	Name     string         `json:"name"`
	Port     string         `json:"port"`
	Stage    string         `json:"stage"`
	Status   string         `json:"status"`
	Reason   string         `json:"reason"`
	Advice   string         `json:"advice"`
	Source   string         `json:"source"`
	At       *time.Time     `json:"observed_at,omitempty"`
	Values   map[string]any `json:"values,omitempty"`
	Critical bool           `json:"critical"`
}

type DeviceStatus struct {
	ID     string `json:"device_id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type Summary struct {
	Revision   uint64         `json:"revision"`
	Version    uint64         `json:"version"`
	Programs   []ipam.Program `json:"programs"`
	Devices    []DeviceStatus `json:"devices"`
	Findings   []Finding      `json:"findings"`
	Counts     map[string]int `json:"counts"`
	Pending    int            `json:"unplanned"`
	Unverified int            `json:"unverified"`
	At         time.Time      `json:"at"`
	Last       *Record        `json:"last_check,omitempty"`
	History    []Record       `json:"history,omitempty"`
}

func (f *Finding) set(status, reason, advice string) {
	f.Status = status
	f.Reason = reason
	f.Advice = advice
}

func addressFinding(f Finding, j ipam.Jack, p ipam.Port, subnet ipam.Subnet, now time.Time) Finding {
	f.Stage = "address"
	f.ID = f.Port + "/address"
	f.Source = j.Source
	differences := j.Differences(p, subnet)
	t, err := time.Parse(time.RFC3339, j.At)
	if err == nil {
		f.At = &t
	}
	switch {
	case j.Mode == "none":
		f.set(Excluded, "无 IP 接口", "按现场登记核实信号连接")
	case p.ID == "":
		f.set(Unknown, "尚无确认地址", "核对网络后确认规划")
	case j.Mode != p.Mode:
		f.set(Unknown, "地址方式与确认版不同", "请核对网口和确认版本")
	case j.Observed == "" || err != nil || j.Source == "":
		f.set(Unknown, "缺少实际 IP", "核对身份和接口后登记实际 IP")
	case t.After(now) || now.Sub(t) > manualTTL:
		f.set(Unknown, "人工核对记录已过期", "请重新核对地址和时间")
	case len(differences) > 0:
		f.set(Trouble, strings.Join(differences, "；"), "核实设备和网口，修正现场配置或另建规划草案")
	case p.Mode == "dhcp":
		f.set(Unknown, "动态地址 "+j.Observed+"，租约待核实", "核对 DHCP 租约与地址池")
	default:
		f.set(Good, "地址一致 · "+p.IP, "仅核对地址，不能证明业务正常")
	}
	return f
}

func sourceFinding(f Finding, b ipam.Binding, agents []collector.Status, now time.Time) Finding {
	f.Stage = b.Stage
	f.ID = f.Port + "/" + strings.Join([]string{b.Stage, b.Session, b.Trial, b.Collector, b.Source, b.Graph}, "/")
	f.Source = strings.Join([]string{b.Session, b.Trial, b.Collector, b.Source, b.Graph}, " / ")
	f.set(Unknown, "来源未接入或归属不符", "核对采集任务、节目与来源绑定")
	a, src, ok := FindSource(agents, b)
	if !ok {
		return f
	}
	f.At = src.LastValid
	r := src.Latest
	switch {
	case now.Before(b.Start) || !now.Before(b.Until) || !now.Before(a.Until) || !src.Verified || src.Kind == "file" || src.Kind == "mock":
		f.set(Unknown, "授权已过期或来源未核实", "在采集管理中核对授权和来源")
		return f
	case a.Phase != "running" && a.Phase != "degraded":
		f.set(Unknown, "任务未在采集", "查看任务状态与最近心跳")
		return f
	case r.ID != "" && (r.ID != b.Source || r.Collector != b.Collector || r.Trial != b.Trial || r.Session != b.Session):
		return f
	case r.Binding == "route_unverified":
		f.set(Unknown, "路由未核实，实际发送出口待核实", "检查发送主机的应用绑定记录")
		return f
	case r.Status != "valid" || r.Observed.Before(b.Start) || r.Observed.After(now) || now.Sub(r.Observed) > 3*time.Duration(src.Interval)*time.Second:
		f.set(Unknown, "记录缺失、失败或过期", "检查采集心跳、来源时钟和授权")
		return f
	}
	f.Values = r.Values
	f.At = &r.Observed
	f.set(Unknown, "业务证据不足", "核对该节目对应的信号来源")
	flag := func(k string) (bool, bool) { v, ok := r.Values[k].(bool); return v, ok && r.Missing[k] == "" }
	if up, ok := flag("interface_up"); ok && !up {
		f.set(Trouble, "登记接口未连接", "检查接口、线缆和交换端口")
		return f
	}
	if b.Stage == "encoding" {
		active, has := flag("outputActive")
		retry, _ := flag("outputReconnecting")
		switch {
		case b.Expected != "" && r.ApplicationInterface != "" && r.ApplicationInterface != b.Expected:
			f.set(Trouble, "发送出口不符，预期 "+b.Expected+"，应用实际使用 "+r.ApplicationInterface, "核对发送主机推流软件的网卡绑定和现场接线，观众端影响仍需返看")
		case retry:
			f.set(Trouble, "编码端正在重连", "检查编码器发送设置及上行链路")
		case has && !active:
			f.set(Trouble, "编码端未发送", "检查节目是否应处于推流中")
		case b.Expected != "" && r.ApplicationInterface == "" || src.Kind == "network" || src.Kind == "gateway":
			f.set(Unknown, "实际发送出口待核实", "获取发送主机应用绑定，路由和网卡总流量不能证明推流出口")
		case has && active:
			f.set(Good, "正在发送", "仅代表本次发送记录，另查观众返看")
		}
	} else {
		video, vok := flag("video_ok")
		audio, aok := flag("audio_ok")
		switch {
		case vok && !video:
			f.set(Trouble, "视频异常", "核实本段信号和上游视频输入")
		case aok && !audio:
			f.set(Trouble, "音频异常", "核实音频输入、静音及混音设置")
		case vok && aok:
			f.set(Good, "音视频均有有效记录", "仅代表当前观测点")
		case vok:
			f.set(Unknown, "视频正常，音频待核实", "补充同一节目的声音记录")
		case aok:
			f.set(Unknown, "音频正常，视频待核实", "补充同一节目的视频记录")
		case r.Values["frame"] != nil:
			f.set(Unknown, "已取得采录帧，音视频内容待核实", "核实画面与声音，帧数不能证明节目正常")
		}
	}
	if len(r.Missing) > 0 && f.Status == Good {
		f.set(Unknown, "部分指标缺测", "核实缺少的采集指标")
	}
	return f
}

func Evaluate(db ipam.State, program string, agents []collector.Status, now time.Time) Summary {
	v := db.Relations()
	out := Summary{At: now, Revision: db.Revision, Programs: v.Programs, Devices: []DeviceStatus{}, Findings: []Finding{}, Counts: map[string]int{Good: 0, Trouble: 0, Unknown: 0, Excluded: 0}}
	planned := map[string]ipam.Port{}
	subnets := map[string]ipam.Subnet{}
	if cur := db.Current(); cur != nil {
		out.Version = cur.Revision
		for _, s := range cur.Plan.Subnets {
			subnets[s.ID] = s
		}
		for _, p := range cur.Plan.Ports {
			planned[p.Key()] = p
		}
	}
	bindings := map[string][]ipam.Binding{}
	for _, b := range v.Bindings {
		if b.Program == program {
			bindings[b.Port] = append(bindings[b.Port], b)
		}
	}
	for _, d := range db.Devices() {
		state := DeviceStatus{d.ID, d.Name, Excluded}
		add := func(f Finding) {
			if f.Status == Excluded {
				return
			}
			if f.Status == Good && d.Placeholder {
				f.set(Unknown, "设备身份待确认", "请核实占位设备并补全档案")
			}
			if severity[f.Status] > severity[state.Status] {
				state.Status = f.Status
			}
			out.Findings = append(out.Findings, f)
		}
		hasProgramSource := false
		for _, j := range d.Ports {
			if len(bindings[d.ID+":"+j.ID]) != 0 {
				hasProgramSource = true
			}
		}
		for i, j := range d.Ports {
			f := Finding{Device: d.ID, Name: d.Name, Port: d.ID + ":" + j.ID, Critical: d.Critical}
			p := planned[f.Port]
			if p.ID == "" && j.Mode != "none" {
				out.Pending++
			}
			address := addressFinding(f, j, p, subnets[p.Subnet], now)
			if address.Status == Unknown {
				out.Unverified++
			}
			add(address)
			for _, b := range bindings[f.Port] {
				add(sourceFinding(f, b, agents, now))
			}
			if i == 0 && !hasProgramSource && (d.Use == "编码" || d.Use == "返看" || d.Use == "制作") {
				f.ID = f.Port + "/missing"
				f.Stage = "source"
				f.set(Unknown, "未绑定节目来源", "在采集管理中核实对应来源")
				add(f)
			}
		}
		out.Devices = append(out.Devices, state)
		out.Counts[state.Status]++
	}
	slices.SortStableFunc(out.Findings, func(a, b Finding) int {
		if a.Status != b.Status {
			return severity[b.Status] - severity[a.Status]
		}
		if a.Critical != b.Critical {
			if a.Critical {
				return -1
			}
			return 1
		}
		return 0
	})
	return out
}

func Matches(a collector.Status, b ipam.Binding) bool {
	return a.Purpose == "field" && a.Mode == "LIVE" && a.Session == b.Session && a.Trial == b.Trial && a.ID == b.Collector && a.Graph == b.Graph
}

func FindSource(agents []collector.Status, b ipam.Binding) (collector.Status, collector.State, bool) {
	for _, a := range agents {
		if Matches(a, b) {
			for _, src := range a.Sources {
				if src.ID == b.Source {
					return a, src, true
				}
			}
		}
	}
	return collector.Status{}, collector.State{}, false
}
