package ipam

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudio(t *testing.T) {
	plan := Empty()
	plan.Subnets = []Subnet{{ID: "lan", Name: "现场", Site: "a", Scope: "b", CIDR: "192.168.10.0/24", Gateway: "192.168.10.1", Ranges: []Range{{"reserved", "192.168.10.80", "192.168.10.99"}, {"dhcp", "192.168.10.100", "192.168.10.199"}, {"reserved", "192.168.10.200", "192.168.10.254"}}}}
	var devices []Device
	var keys []string
	for i, use := range []string{"管理", "管理", "管理", "制作", "制作", "摄像机", "摄像机", "摄像机", "编码", "编码", "返看", "返看"} {
		id := fmt.Sprintf("D%02d", i)
		p := Port{Device: id, Name: id, ID: "LAN", Mode: "static", Subnet: "lan"}
		p.IP = map[int]string{0: "192.168.10.10", 3: "192.168.10.20", 4: "192.168.10.21"}[i]
		p.Locked = i == 0
		devices = append(devices, Device{ID: id, Name: id, Use: use, Ports: []Jack{{ID: "LAN", Mode: "static"}}})
		plan.Ports = append(plan.Ports, p)
		keys = append(keys, p.Key())
	}
	var db State
	next, r := db.PlanDevices(plan, devices, "lan", keys, nil)
	if !r.Valid || r.Statistics[0].Available != 66 || next.Ports[5].IP != "192.168.10.30" || next.Ports[9].IP != "192.168.10.41" || plan.Ports[5].IP != "" {
		t.Fatal(next, r)
	}
	store := Store{Path: filepath.Join(t.TempDir(), "data.json")}
	db, _, e := store.UpdateDevices(0, &next, nil, devices, "", "")
	if e != nil || len(db.Devices()) != 0 {
		t.Fatal(db, e)
	}
	db, _, e = store.Update(1, nil, "A", "init")
	if e != nil || len(db.Devices()) != 12 {
		t.Fatal(db, e)
	}
	if _, e = store.SaveInventory(1, devices); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	devices[0].Ports[0] = Jack{ID: "LAN", Mode: "static", Observed: "192.168.10.33", At: "2025-01-01T00:00:00Z", Source: "人工"}
	db, e = store.SaveInventory(2, devices)
	if e != nil {
		t.Fatal(e)
	}
	next.Ports = append(next.Ports, Port{Device: "D05", Name: "D05", ID: "SEND", Mode: "static", Subnet: "lan"})
	more, r := db.PlanDevices(next, devices, "lan", []string{"D05:SEND"}, nil)
	if !r.Valid || more.Ports[12].IP != "192.168.10.34" {
		t.Fatal(more, r)
	}
	_, _, e = store.Update(3, &more, "", "")
	if e != nil {
		t.Fatal(e)
	}
	db, _, e = store.Update(4, nil, "A", "increment")
	if e != nil || len(db.Devices()) != 12 || db.Devices()[0].Ports[0].Observed != "192.168.10.33" {
		t.Fatal(e, db)
	}
	plan.Subnets[0].Ranges = append(plan.Subnets[0].Ranges, Range{"reserved", "192.168.10.22", "192.168.10.79"})
	failed, r := (State{}).PlanDevices(plan, devices, "lan", keys, nil)
	if r.OnlyPending() || failed.Ports[1].IP != "" {
		t.Fatal(failed, r)
	}
}

func TestStudioBoundaryAndScope(t *testing.T) {
	plan := Empty()
	plan.Subnets = []Subnet{{ID: "small", Site: "site", Scope: "scope", Name: "小网", CIDR: "10.0.0.0/29", Gateway: "10.0.0.1", Ranges: []Range{{"dhcp", "10.0.0.5", "10.0.0.6"}}}}
	for i := range 5 {
		plan.Ports = append(plan.Ports, Port{Device: "A", Name: "A", ID: fmt.Sprintf("P%d", i), Mode: "static", Subnet: "small"})
	}
	db := State{}
	out, r := db.PlanDevices(plan, nil, "small", []string{"A:P3"}, []string{"10.0.0.2"})
	if !r.OnlyPending() || out.Ports[3].IP != "10.0.0.3" || out.Ports[0].IP != "" || r.Statistics[0].Available != 1 {
		t.Fatal(out, r)
	}
	out, r = db.PlanDevices(plan, nil, "small", []string{"A:P0", "A:P1", "A:P2", "A:P3", "A:P4"}, nil)
	if r.OnlyPending() || !strings.Contains(r.Issues[len(r.Issues)-1].Message, "还缺 2") || out.Ports[0].IP != "" {
		t.Fatal(out, r)
	}
	for _, keys := range [][]string{nil, {"A:P0", "A:P0"}, {"B:P1"}} {
		if _, r = db.PlanDevices(plan, nil, "small", keys, nil); r.OnlyPending() {
			t.Fatal(keys)
		}
	}
}

func TestStudioRecheckInventoryOnConfirm(t *testing.T) {
	store := Store{Path: filepath.Join(t.TempDir(), "db.json")}
	plan := Empty()
	plan.Subnets = []Subnet{{ID: "lan", Name: "现场", Site: "a", Scope: "b", CIDR: "192.168.10.0/24", Gateway: "192.168.10.1"}}
	plan.Ports = []Port{{Device: "A", Name: "A", ID: "LAN", Mode: "static", Subnet: "lan"}}
	devices := []Device{{ID: "A", Name: "A", Use: "摄像机", Ports: []Jack{{ID: "LAN", Mode: "static"}}}, {ID: "B", Name: "B", Use: "摄像机", Ports: []Jack{{ID: "LAN", Mode: "static"}}}}
	db, e := store.SaveInventory(0, devices)
	if e != nil {
		t.Fatal(e)
	}
	keys := []string{"A:LAN"}
	out, r := db.PlanDevices(plan, devices, "lan", keys, nil)
	if !r.Valid || r.Statistics[0].Available != 77 || r.Next[keys[0]] != "192.168.10.31" {
		t.Fatal(out, r)
	}
	bad := out
	bad.Ports = []Port{out.Ports[0]}
	bad.Ports[0].IP = "192.168.10.200"
	if _, r = db.PlanDevices(bad, devices, "lan", keys, nil); r.OnlyPending() {
		t.Fatal("unauthorized", r)
	}
	form := &StudioForm{Batch: "b", Selected: keys, NoDHCP: true}
	db, _, e = store.SavePlan(db.Revision, &out, nil, devices, form, "", "", nil)
	if e != nil {
		t.Fatal(e)
	}
	devices[1].Ports[0] = Jack{ID: "LAN", Mode: "static", Observed: out.Ports[0].IP, At: "2025-02-12T00:00:00Z", Source: "人工"}
	db, e = store.SaveInventory(db.Revision, devices)
	if e != nil {
		t.Fatal(e)
	}
	if _, r = db.PlanDevices(out, nil, "lan", keys, nil); r.OnlyPending() || !issue(r, "OBSERVED_USED") {
		t.Fatal(r)
	}
	if _, r, e = store.Update(db.Revision, nil, "op", "confirm"); !errors.Is(e, ErrInvalid) || !issue(r, "OBSERVED_USED") {
		t.Fatal(r, e)
	}
	db, e = store.SaveInventory(db.Revision, devices[:1])
	if e != nil {
		t.Fatal(e)
	}
	db, _, e = store.Update(db.Revision, nil, "op", "confirm")
	if e != nil || len(db.Devices()) != 1 || db.Current().Studio == nil || !db.Current().Studio.NoDHCP {
		t.Fatal(e, db)
	}
}

func TestStudioAuthorizedNext(t *testing.T) {
	plan := Empty()
	plan.Subnets = []Subnet{{ID: "lan", Name: "现场", Site: "a", Scope: "b", CIDR: "10.0.0.0/24", Static: []Interval{{"10.0.0.30", "10.0.0.32"}, {"10.0.0.200", "10.0.0.200"}}}}
	plan.Ports = []Port{{Device: "A", Name: "A", ID: "LAN", Mode: "static", Subnet: "lan"}}
	d := []Device{{ID: "A", Name: "A", Use: "摄像机", Ports: []Jack{{ID: "LAN", Mode: "static"}}}}
	db := State{}
	for _, want := range []string{"10.0.0.32", "10.0.0.200", ""} {
		out, r := db.PlanDevices(plan, d, "lan", []string{"A:LAN"}, []string{"10.0.0.31"})
		if !r.Valid || r.Next["A:LAN"] != want || r.Statistics[0].Available != 2 {
			t.Fatal(r)
		}
		plan = out
		plan.Ports[0].IP = want
	}
}

func TestExpertOccupancyAndStaticRanges(t *testing.T) {
	plan := Empty()
	plan.Subnets = []Subnet{{ID: "lan", Name: "现场", Site: "a", Scope: "b", CIDR: "10.0.0.0/24", Static: []Interval{{"10.0.0.30", "10.0.0.33"}}}}
	plan.Ports = []Port{{Device: "A", Name: "A", ID: "LAN", Mode: "static", Subnet: "lan"}}
	db := State{Inventory: []Device{{ID: "B", Name: "B", Use: "编码", Ports: []Jack{{ID: "MGMT", Mode: "static", Observed: "10.0.0.30", Source: "人工", At: "2026-01-01T00:00:00Z"}}}}}
	local := []string{"10.0.0.31"}
	for _, keys := range [][]string{nil, {"A:LAN"}} {
		result, r := db.Allocate(plan, "lan", keys, local)
		if !r.Valid || result.Ports[0].IP != "10.0.0.32" || r.Statistics[0].Available != 1 {
			t.Fatal(result, r)
		}
	}
	db.Inventory[0].Ports[0].Scope = "a:other"
	if r := db.Report(plan, local); r.Statistics[0].Available != 3 {
		t.Fatal(r)
	}
	plan.Subnets[0].Static = append(plan.Subnets[0].Static, Interval{"10.0.0.33", "10.0.0.34"})
	if r := Validate(plan); !issue(r, "BAD_STATIC") {
		t.Fatal(r)
	}
}
