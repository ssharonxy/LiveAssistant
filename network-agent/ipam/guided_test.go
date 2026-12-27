package ipam

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func studio() Division {
	return Division{Parent: "192.168.10.0/24", Site: "local", Scope: "main", Needs: []Need{
		{"m", "设备管理网", 20, 8, 6, 4, true}, {"v", "视频传输网", 6, 0, 2, 2, true}, {"r", "返看网络", 4, 10, 2, 3, true},
	}}
}

func TestGuidedRoundTrip(t *testing.T) {
	d := studio()
	p, r := Guided(Empty(), d, nil)
	if !r.Valid || len(p.Subnets) != 3 || r.Statistics[0].Available != 47 || r.Statistics[0].Candidate != "192.168.10.8" {
		t.Fatal(p, r)
	}
	for i, want := range []string{"192.168.10.0/26", "192.168.10.64/27", "192.168.10.96/28"} {
		if p.Subnets[i].CIDR != want {
			t.Fatal(p.Subnets)
		}
	}
	var ports []Port
	var keys []string
	for i := 19; i >= 0; i-- {
		a := port(fmt.Sprintf("dev%02d", i), "")
		keys = append(keys, a.Key())
		ports = append(ports, a)
	}
	p, r = Guided(p, d, ports)
	if !r.OnlyPending() || r.Valid {
		t.Fatal(r)
	}
	p, r = AllocateSelected(p, "m", keys)
	if !r.Valid || r.Statistics[0].Available != 27 || p.Ports[19].IP != "192.168.10.8" || p.Ports[0].IP != "192.168.10.27" {
		t.Fatal(r, p.Ports)
	}
	d.Needs[2].Name = "舞台返看网"
	d.Needs[2].Static = 8
	p.Ports[0].Locked = true
	q, r := Guided(p, d, nil)
	if !r.Valid || len(q.Subnets) != 3 || q.Subnets[1].Name != "舞台返看网" || p.Subnets[1].Name != "返看网络" || !reflect.DeepEqual(q.Ports, p.Ports) {
		t.Fatal(q, r)
	}
	d.Needs[2].Static = 99
	if bad, r := Guided(p, d, nil); !issue(r, "EXPAND") || !reflect.DeepEqual(bad, p) {
		t.Fatal(r)
	}
	d = studio()
	d.Parent = "192.168.10.0/26"
	if bad, r := Guided(Empty(), d, nil); !issue(r, "NO_BLOCK") || len(bad.Subnets) > 0 {
		t.Fatal(r)
	}
	d = studio()
	d.Needs[0].Name = d.Needs[1].Name
	if _, r := Guided(Empty(), d, nil); !issue(r, "BAD_NEED") {
		t.Fatal(r)
	}
	d = studio()
	d.Needs[0].Static = 19
	if _, r := Guided(p, d, nil); !issue(r, "PORT_COUNT") {
		t.Fatal(r)
	}
}

func TestSelectedExcludesAllOccupiedAndRollsBack(t *testing.T) {
	p := Empty()
	p.Subnets = []Subnet{{ID: "m", Site: "s", Scope: "d", Name: "管理", CIDR: "10.0.0.0/29", Gateway: "10.0.0.1", Ranges: []Range{{"dhcp", "10.0.0.6", "10.0.0.6"}}},
		{ID: "v", Site: "s", Scope: "d", Name: "视频", CIDR: "10.0.0.8/29"}}
	p.Ports = []Port{port("a", ""), port("b", ""), port("c", ""), port("fixed", "10.0.0.3"), port("external", "")}
	p.Ports[3].Locked = true
	p.Ports[4].Subnet = "v"
	p.Ports[4].Observed = "10.0.0.2"
	p.Ports[4].ObservedAt = "2026-09-02T01:02:03Z"
	c := Validate(p).Statistics[0]
	if len(c.Intervals) != 1 || c.Intervals[0].First != "10.0.0.4" || c.Intervals[0].Last != "10.0.0.5" {
		t.Fatal(c)
	}
	q, r := AllocateSelected(p, "m", []string{"a:eth0"})
	if !r.OnlyPending() || q.Ports[0].IP != "10.0.0.4" || !reflect.DeepEqual(q.Ports[1:], p.Ports[1:]) {
		t.Fatal(q, r)
	}
	for _, keys := range [][]string{nil, {}, {"a:eth0", "a:eth0"}, {"x:eth0"}, {"fixed:eth0"}, {"external:eth0"}, {"a:eth0", "b:eth0", "c:eth0"}} {
		if q, r := AllocateSelected(p, "m", keys); r.OnlyPending() || !reflect.DeepEqual(q, p) {
			t.Fatal(keys, q, r)
		}
	}
}

func TestActivityVersionsAndLegacy(t *testing.T) {
	registry := &Store{Path: filepath.Join(t.TempDir(), "ipam-plan.json")}
	create := func() (Activity, *Store) {
		a, e := registry.SaveActivity("", "发布会", false)
		if e != nil {
			t.Fatal(e)
		}
		s, e := registry.ForActivity(a.ID)
		if e != nil {
			t.Fatal(e)
		}
		return a, s
	}
	a, am := create()
	b, pm := create()
	if am.Path == pm.Path || a.ID == b.ID {
		t.Fatal(a, b)
	}
	for i, s := range []*Store{am, pm} {
		d := studio()
		d.Needs[2].Static = 4 + i*4
		p, r := Guided(Empty(), d, nil)
		if !r.Valid {
			t.Fatal(r)
		}
		if _, _, e := s.UpdateForm(0, &p, &d, "", ""); e != nil {
			t.Fatal(e)
		}
		if _, _, e := s.UpdateForm(0, &p, &d, "", ""); !errors.Is(e, ErrConflict) {
			t.Fatal(e)
		}
		d.Needs[0].Static = 999
		if _, _, e := s.UpdateForm(1, &p, &d, "", ""); !errors.Is(e, ErrInvalid) {
			t.Fatal(e)
		}
		db, _, e := s.Update(1, nil, "用户", "保存")
		if e != nil || db.Current().Form.Needs[2].Static != 4+i*4 || db.Current().Activity.ID != s.activity.ID {
			t.Fatal(db, e)
		}
	}
	if _, err := registry.SaveActivity(b.ID, "下午场", false); err != nil {
		t.Fatal(err)
	}
	pm, _ = registry.ForActivity(b.ID)
	if db, err := pm.Read(); err != nil || db.Current().Activity.Name != "发布会" || db.Current().Form.Needs[2].Static != 8 {
		t.Fatal(db, err)
	}
	if db, err := am.Read(); err != nil || db.Current().Form.Needs[2].Static != 4 {
		t.Fatal(db, err)
	}
	p := example()
	if _, _, e := registry.Update(0, &p, "", ""); e != nil {
		t.Fatal(e)
	}
	if _, _, e := registry.Update(1, nil, "用户", "旧版"); e != nil {
		t.Fatal(e)
	}
	if _, e := registry.SaveActivity(a.ID, "", true); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	c, legacy := create()
	if _, e := registry.SaveActivity(c.ID, "", true); e != nil {
		t.Fatal(e)
	}
	if _, _, e := legacy.Update(0, &p, "", ""); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if db, _, e := legacy.Update(2, &p, "", ""); e != nil || db.Current().Activity.ID != c.ID {
		t.Fatal(db, e)
	}
	if db, e := registry.Read(); e != nil || db.Revision != 2 {
		t.Fatal(db, e)
	}
	other, _ := create()
	if _, e := registry.SaveActivity(other.ID, "", true); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if _, e := registry.ForActivity("../other"); !errors.Is(e, os.ErrNotExist) {
		t.Fatal(e)
	}
}
