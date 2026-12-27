package api

import (
	"slices"
	"strings"
	"time"

	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/ipam"
)

const (
	good     = "检查正常"
	unknown  = "待核实"
	trouble  = "需处理"
	excluded = "未纳入"
	// Operator observations are valid for one shift; telemetry has its own TTL.
	manualTTL = 8 * time.Hour
)

var severity = map[string]int{excluded: 0, good: 1, unknown: 2, trouble: 3}

type finding struct {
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
type deviceStatus struct {
	ID     string `json:"device_id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}
type summary struct {
	Revision   uint64         `json:"revision"`
	Version    uint64         `json:"version"`
	Programs   []ipam.Program `json:"programs"`
	Devices    []deviceStatus `json:"devices"`
	Findings   []finding      `json:"findings"`
	Counts     map[string]int `json:"counts"`
	Pending    int            `json:"unplanned"`
	Unverified int            `json:"unverified"`
	At         time.Time      `json:"at"`
	Last       *record        `json:"last_check,omitempty"`
	History    []record       `json:"history,omitempty"`
}

func (f *finding) set(status, reason, advice string) {
	f.Status = status
	f.Reason = reason
	f.Advice = advice
}
func addressFinding(f finding, j ipam.Jack, p ipam.Port, subnet ipam.Subnet, now time.Time) finding {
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
		f.set(excluded, "无 IP 接口", "按现场登记核实信号连接")
	case p.ID == "":
		f.set(unknown, "尚无确认地址", "核对网络后确认规划")
	case j.Mode != p.Mode:
		f.set(unknown, "地址方式与确认版不同", "请核对网口和确认版本")
	case j.Observed == "" || err != nil || j.Source == "":
		f.set(unknown, "缺少实际 IP", "核对身份和接口后登记实际 IP")
	case t.After(now) || now.Sub(t) > manualTTL:
		f.set(unknown, "人工核对记录已过期", "请重新核对地址和时间")
	case len(differences) > 0:
		f.set(trouble, strings.Join(differences, "；"), "核实设备和网口，修正现场配置或另建规划草案")
	case p.Mode == "dhcp":
		f.set(unknown, "动态地址 "+j.Observed+"，租约待核实", "核对 DHCP 租约与地址池")
	default:
		f.set(good, "地址一致 · "+p.IP, "仅核对地址，不能证明业务正常")
	}
	return f
}
func sourceFinding(f finding, b ipam.Binding, agents []collector.Status, now time.Time) finding {
	f.Stage = b.Stage
	f.ID = f.Port + "/" + strings.Join([]string{b.Stage, b.Session, b.Trial, b.Collector, b.Source, b.Graph}, "/")
	f.Source = strings.Join([]string{b.Session, b.Trial, b.Collector, b.Source, b.Graph}, " / ")
	f.set(unknown, "来源未接入或归属不符", "核对采集任务、节目与来源绑定")
	a, src, ok := findSource(agents, b)
	if !ok {
		return f
	}
	f.At = src.LastValid
	r := src.Latest
	switch {
	case now.Before(b.Start) || !now.Before(b.Until) || !now.Before(a.Until) || !src.Verified || src.Kind == "file" || src.Kind == "mock":
		f.set(unknown, "授权已过期或来源未核实", "在采集管理中核对授权和来源")
		return f
	case a.Phase != "running" && a.Phase != "degraded":
		f.set(unknown, "任务未在采集", "查看任务状态与最近心跳")
		return f
	case r.ID != "" && (r.ID != b.Source || r.Collector != b.Collector || r.Trial != b.Trial || r.Session != b.Session):
		return f
	case r.Binding == "route_unverified":
		f.set(unknown, "路由未核实，实际发送出口待核实", "检查发送主机的应用绑定记录")
		return f
	case r.Status != "valid" || r.Observed.Before(b.Start) || r.Observed.After(now) || now.Sub(r.Observed) > 3*time.Duration(src.Interval)*time.Second:
		f.set(unknown, "记录缺失、失败或过期", "检查采集心跳、来源时钟和授权")
		return f
	}
	f.Values = r.Values
	f.At = &r.Observed
	f.set(unknown, "业务证据不足", "核对该节目对应的信号来源")
	flag := func(k string) (bool, bool) { v, ok := r.Values[k].(bool); return v, ok && r.Missing[k] == "" }
	if up, ok := flag("interface_up"); ok && !up {
		f.set(trouble, "登记接口未连接", "检查接口、线缆和交换端口")
		return f
	}
	if b.Stage == "encoding" {
		active, has := flag("outputActive")
		retry, _ := flag("outputReconnecting")
		switch {
		case b.Expected != "" && r.ApplicationInterface != "" && r.ApplicationInterface != b.Expected:
			f.set(trouble, "发送出口不符，预期 "+b.Expected+"，应用实际使用 "+r.ApplicationInterface, "核对发送主机推流软件的网卡绑定和现场接线，观众端影响仍需返看")
		case retry:
			f.set(trouble, "编码端正在重连", "检查编码器发送设置及上行链路")
		case has && !active:
			f.set(trouble, "编码端未发送", "检查节目是否应处于推流中")
		case b.Expected != "" && r.ApplicationInterface == "" || src.Kind == "network" || src.Kind == "gateway":
			f.set(unknown, "实际发送出口待核实", "获取发送主机应用绑定，路由和网卡总流量不能证明推流出口")
		case has && active:
			f.set(good, "正在发送", "仅代表本次发送记录，另查观众返看")
		}
	} else {
		video, vok := flag("video_ok")
		audio, aok := flag("audio_ok")
		switch {
		case vok && !video:
			f.set(trouble, "视频异常", "核实本段信号和上游视频输入")
		case aok && !audio:
			f.set(trouble, "音频异常", "核实音频输入、静音及混音设置")
		case vok && aok:
			f.set(good, "音视频均有有效记录", "仅代表当前观测点")
		case vok:
			f.set(unknown, "视频正常，音频待核实", "补充同一节目的声音记录")
		case aok:
			f.set(unknown, "音频正常，视频待核实", "补充同一节目的视频记录")
		case r.Values["frame"] != nil:
			f.set(unknown, "已取得采录帧，音视频内容待核实", "核实画面与声音，帧数不能证明节目正常")
		}
	}
	if len(r.Missing) > 0 && f.Status == good {
		f.set(unknown, "部分指标缺测", "核实缺少的采集指标")
	}
	return f
}
func evaluate(db ipam.State, program string, agents []collector.Status, now time.Time) summary {
	v := db.Relations()
	out := summary{At: now, Revision: db.Revision, Programs: v.Programs, Devices: []deviceStatus{}, Findings: []finding{}, Counts: map[string]int{good: 0, trouble: 0, unknown: 0, excluded: 0}}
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
		state := deviceStatus{d.ID, d.Name, excluded}
		add := func(f finding) {
			if f.Status == excluded {
				return
			}
			if f.Status == good && d.Placeholder {
				f.set(unknown, "设备身份待确认", "请核实占位设备并补全档案")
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
			f := finding{Device: d.ID, Name: d.Name, Port: d.ID + ":" + j.ID, Critical: d.Critical}
			p := planned[f.Port]
			if p.ID == "" && j.Mode != "none" {
				out.Pending++
			}
			address := addressFinding(f, j, p, subnets[p.Subnet], now)
			if address.Status == unknown {
				out.Unverified++
			}
			add(address)
			for _, b := range bindings[f.Port] {
				add(sourceFinding(f, b, agents, now))
			}
			if i == 0 && !hasProgramSource && (d.Use == "编码" || d.Use == "返看" || d.Use == "制作") {
				f.ID = f.Port + "/missing"
				f.Stage = "source"
				f.set(unknown, "未绑定节目来源", "在采集管理中核实对应来源")
				add(f)
			}
		}
		out.Devices = append(out.Devices, state)
		out.Counts[state.Status]++
	}
	slices.SortStableFunc(out.Findings, func(a, b finding) int {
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
