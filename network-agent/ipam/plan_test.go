package ipam

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func example() Plan {
	p := Empty()
	p.Subnets = append(p.Subnets, Subnet{ID: "m", Site: "8306", Scope: "main", Name: "管理网", CIDR: "10.83.6.0/26", Gateway: "10.83.6.1", Ranges: []Range{
		{"reserved", "10.83.6.2", "10.83.6.7"}, {"dhcp", "10.83.6.40", "10.83.6.47"},
	}})
	for i := 8; i < 28; i++ {
		p.Ports = append(p.Ports, port(fmt.Sprintf("host%d", i), fmt.Sprintf("10.83.6.%d", i)))
	}
	return p
}
func port(id, ip string) Port {
	return Port{Device: id, ID: "eth0", Name: "接入设备", Mode: "static", Subnet: "m", IP: ip}
}
func issue(r Report, code string) bool {
	return slices.ContainsFunc(r.Issues, func(i Issue) bool { return i.Code == code })
}

func TestPlanCapacityAndMasks(t *testing.T) {
	p := example()
	g := port("router", "10.83.6.1")
	g.Mode = "gateway"
	p.Ports = append(p.Ports, g)
	r := Validate(p)
	if !r.Valid || len(r.Statistics) != 1 {
		t.Fatal(r)
	}
	c := r.Statistics[0]
	if c.Usable != 62 || c.Assigned != 20 || c.Free != 27 || c.Candidate != "10.83.6.28" || c.Reserved != 15 || c.DHCP != 8 {
		t.Fatal(c)
	}
	for ip, code := range map[string]string{"10.83.6.0": "OUTSIDE", "10.83.6.63": "OUTSIDE", "10.83.6.64": "OUTSIDE", "10.83.6.1": "RESERVED", "10.83.6.7": "RESERVED", "10.83.6.40": "RESERVED", "10.83.6.47": "RESERVED", "10.83.6.8": "DUPLICATE_IP", "::1": "OUTSIDE", "": "PENDING"} {
		next := p
		next.Ports = append(slices.Clone(p.Ports), port("other", ip))
		if r := Validate(next); r.Valid || !issue(r, code) {
			t.Fatal(ip, r)
		}
	}
	for _, cidr := range []string{"10.83.6.9/26", "10.83.6.0/31", "192.168.1.0/32", "192.168.0.0/15", "172.0.0.0/8", "8.8.8.0/24", "fd00::/64", "10.0.0.0/0"} {
		if _, e := block(cidr); e == nil {
			t.Fatal(cidr)
		}
	}
}
func TestNormalizeAndLargeRanges(t *testing.T) {
	p := example()
	p.Subnets[0].CIDR = "10.83.6.8/26"
	r := Validate(p)
	if r.Valid || r.Issues[0].Normalized != "10.83.6.0/26" || p.Subnets[0].CIDR != "10.83.6.8/26" {
		t.Fatal(r)
	}
	p.Subnets[0].CIDR = "10.0.0.0/8"
	c := Validate(p).Statistics[0]
	if len(c.Intervals) != 3 || c.Intervals[0].First != "10.0.0.1" || c.Intervals[2].Last != "10.255.255.254" {
		t.Fatal(c)
	}
}

func TestScopeAndSourceIdentity(t *testing.T) {
	p := example()
	a := p.Subnets[0]
	a.ID = "b"
	a.VLAN = 21
	p.Subnets = append(p.Subnets, a)
	if !issue(Validate(p), "OVERLAP") {
		t.Fatal("VLAN does not prove separation")
	}
	p.Subnets[1].Scope = "isolated"
	x := p.Ports[0]
	x.ID = "OUT"
	x.Subnet = "b"
	p.Ports = append(p.Ports, x)
	p.Ports[0].Sources = []string{"S1/music/A1", "S1/music/A2"}
	if r := Validate(p); !r.Valid || r.Statistics[0].Assigned != 20 || r.Statistics[1].Assigned != 1 {
		t.Fatal(r)
	}
	p.Subnets[1] = Subnet{Site: "8306", Scope: "main", ID: "b", Name: "发送", CIDR: "10.83.6.64/26"}
	if r := Validate(p); issue(r, "OVERLAP") || !issue(r, "OUTSIDE") {
		t.Fatal(r)
	}
	p.Subnets[0].Ranges = append(p.Subnets[0].Ranges, Range{"reserved", "10.83.6.47", "10.83.6.50"})
	if !issue(Validate(p), "BAD_RANGE") {
		t.Fatal("overlapping DHCP and reserve")
	}
}

func TestObservedAndStableAllocation(t *testing.T) {
	p := example()
	p.Ports[0].Observed = "10.83.6.28"
	p.Ports[0].ObservedAt = "2026-01-01T12:00:00Z"
	p.Ports[0].Locked = true
	p.Ports = append(p.Ports, port("Z", ""), port("A", ""))
	next, r := Allocate(p, "m")
	if !r.Valid || !issue(r, "DRIFT") || next.Ports[20].IP != "10.83.6.30" || next.Ports[21].IP != "10.83.6.29" || next.Ports[0].IP != "10.83.6.8" || p.Ports[20].IP != "" {
		t.Fatal(r)
	}
	next.Ports[1].Observed = next.Ports[0].Observed
	next.Ports[1].ObservedAt = next.Ports[0].ObservedAt
	if !issue(Validate(next), "OBSERVED_DUPLICATE") {
		t.Fatal("missing duplicate warning")
	}
	for i := 0; i < 30; i++ {
		p.Ports = append(p.Ports, port(fmt.Sprintf("N%d", i), ""))
	}
	next, r = Allocate(p, "")
	if !issue(r, "NO_SPACE") || !reflect.DeepEqual(p, next) {
		t.Fatal("partial change")
	}
}
func TestSplitAndExhaustion(t *testing.T) {
	d := Division{Site: "8306", Scope: "main", Parent: "10.83.6.0/24",
		Needs: []Need{{"encoder", "编码", 6, 0, 2, 2, true}, {"mgmt", "管理", 20, 8, 6, 4, true}, {"return", "回看", 4, 10, 2, 3, true}}}
	p, r := Split(Empty(), d)
	if !r.Valid {
		t.Fatal(r)
	}
	for i, want := range []string{"10.83.6.0/26", "10.83.6.64/27", "10.83.6.96/28"} {
		if p.Subnets[i].CIDR != want {
			t.Fatal(p)
		}
	}
	d.Needs = []Need{{ID: "tiny", Name: "新增", Static: 2}}
	q, r := Split(p, d)
	if !r.Valid || q.Subnets[3].CIDR != "10.83.6.112/30" {
		t.Fatal(q, r)
	}
	d.Parent = "10.83.6.0/25"
	d.Needs[0].Static = 17
	q, r = Split(p, d)
	if !issue(r, "NO_BLOCK") || !reflect.DeepEqual(p, q) {
		t.Fatal(r)
	}
	d.Parent = "10.0.0.0/8"
	d.Needs[0].Static = 1<<24 - 2
	q, r = Split(Empty(), d)
	if !r.Valid || q.Subnets[0].CIDR != d.Parent {
		t.Fatal(q, r)
	}
}
func TestCSV(t *testing.T) {
	p := example()
	p.Ports[0].Name = "设备,01"
	p.Ports[0].Locked = true
	p.Ports[0].Sources = []string{"A1", "A2"}
	csv, err := CSV(p)
	if err != nil {
		t.Fatal(err)
	}
	same, r := MergeCSV(p, csv)
	if !r.Valid || !reflect.DeepEqual(p, same) {
		t.Fatal(r)
	}
	for _, bad := range []string{"id,x", strings.Replace(csv, "10.83.6.8", "10.83.6.29", 1), strings.Replace(csv, "10.83.6.9", "10.83.6.8", 1), strings.Replace(csv, "接入设备", "=1+1", 1), csv + strings.Split(csv, "\n")[1]} {
		next, r := MergeCSV(p, bad)
		if r.Valid || !reflect.DeepEqual(next, p) {
			t.Fatal(r)
		}
		if r.Issues[0].Code != "BAD_HEADER" && r.Issues[0].Row == 0 {
			t.Fatal("expected CSV row", r)
		}
	}
}
func BenchmarkValidate1000(b *testing.B) {
	p := Empty()
	for i := 0; i < 100; i++ {
		s := Subnet{ID: fmt.Sprint(i), Site: "lab", Scope: "test", CIDR: fmt.Sprintf("10.0.%d.0/24", i), Name: "管理网"}
		p.Subnets = append(p.Subnets, s)
		for j := 1; j <= 10; j++ {
			a := port(fmt.Sprintf("id%d", i*10+j), fmt.Sprintf("10.0.%d.%d", i, j))
			a.Subnet = s.ID
			a.Observed = a.IP
			a.ObservedAt = "2026-01-01T12:00:00Z"
			p.Ports = append(p.Ports, a)
		}
	}
	for b.Loop() {
		if r := Validate(p); !r.Valid {
			b.Fatal(r.Issues[0])
		}
	}
}

func TestCSVConflictReferences(t *testing.T) {
	p := example()
	header := strings.Join(columns, ",") + "\n"
	data := header + "host8,接入设备,eth0,main,m,static,10.83.6.9,false\n"
	next, r := MergeCSV(p, data)
	if !reflect.DeepEqual(next, p) || !issue(r, "DUPLICATE_IP") {
		t.Fatal(r)
	}
	conflict := r.Issues[0]
	if conflict.Row != 2 || conflict.Ref != "host8:eth0" || conflict.Related != "host9:eth0" || conflict.Candidate != "10.83.6.8" {
		t.Fatal(conflict)
	}
	_, r = MergeCSV(p, data+"host9,接入设备,eth0,main,m,static,10.83.6.9,false\n")
	if len(r.Issues) != 1 || r.Issues[0].Row != 3 || r.Issues[0].RelatedRow != 2 {
		t.Fatal(r)
	}
}

func TestImportExamples(t *testing.T) {
	data, err := os.ReadFile("example.json")
	var plan Plan
	if err != nil || Decode(data, &plan) != nil || !Validate(plan).Valid {
		t.Fatal("invalid JSON example", err)
	}
	csv, err := os.ReadFile("example.csv")
	if err != nil {
		t.Fatal(err)
	}
	next, report := MergeCSV(plan, string(csv))
	if !report.OnlyPending() || !issue(report, "PENDING") || len(next.Ports) != 5 {
		t.Fatal(report)
	}
	out, report := Allocate(next, "mgmt")
	if !report.Valid || out.Ports[2].IP != "10.83.6.9" || out.Ports[1].IP != "10.83.6.100" {
		t.Fatal(out, report)
	}
}

func TestLockScope(t *testing.T) {
	plan := example()
	plan.Ports[0].Locked = true
	next := plan
	next.Subnets = slices.Clone(plan.Subnets)
	next.Subnets[0].Scope = "other"
	r := Validate(next)
	if r.CheckLocks(plan, next) || !issue(r, "LOCKED") {
		t.Fatal(r)
	}
}
