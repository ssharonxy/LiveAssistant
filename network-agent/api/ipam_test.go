package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/liveassistant/network-agent/ipam"
)

const testIPPlan = `{"schema_version":1,"subnets":[{"id":"mgmt","name":"管理","site_id":"site","scope_id":"prod","cidr":"10.0.0.0/24","gateway":"10.0.0.1","interface_id":"en1"}],"ports":[]}`

func TestPlanningAPI(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest("GET", "http://127.0.0.1/api/v1/ipam/plan", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatal(w)
	}
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "plan", "", 200},
		{"GET", "export", "", 404},
		{"GET", "draft", "", 405},
		{"POST", "preview", `{"plan":` + testIPPlan + `,"path":"other"}`, 400},
		{"PUT", "draft", `{"plan":` + testIPPlan + `}`, 400},
		{"PUT", "draft", `{"plan":` + testIPPlan + `,"base_revision":0}`, 200},
		{"POST", "confirm", `{"base_revision":0}`, 409},
		{"POST", "confirm", `{"base_revision":1}`, 422},
		{"POST", "preview", `{"base_revision":0}`, 409},
		{"POST", "import-preview", `{"plan":{"schema_version":1,"ports":[],"subnets":[]}}`, 400},
		{"POST", "confirm", `{"base_revision":1,"plan":` + testIPPlan + `}`, 400},
		{"POST", "confirm", `{"base_revision":1,"author":"op","reason":"initial"}`, 200},
		{"POST", "confirm", `{"base_revision":2}`, 409},
		{"GET", "history?cursor=-1", "", 400},
		{"GET", "history?revision=1", "", 404},
		{"GET", "history?revision=2", "", 200},
		{"GET", "export?format=csv", "", 200},
		{"GET", "export?format=json&revision=2", "", 200},
		{"POST", "import-preview", `{"csv":"bad header"}`, 200},
	} {
		w := call(s, tc.method, "ipam/"+tc.path, tc.body)
		if w.Code != tc.status {
			t.Fatalf("%s %s got %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
	if w := call(s, "GET", "ipam/export?format=json", ""); !strings.Contains(w.Body.String(), "10.0.0.0/24") {
		t.Fatal(w)
	}
	if _, err := os.Stat(s.Store.Path); !os.IsNotExist(err) {
		t.Fatal("changed interface settings", err)
	}
}
func TestPlanningToolsReadOnly(t *testing.T) {
	s := newTestServer(t)
	for _, tool := range []string{"get_device_inventory", "get_network_interfaces", "get_subnet_plan", "calculate_subnets", "preview_network_plan", "check_ip_conflicts", "compare_network_plan", "validate_subnet_plan", "suggest_ip_address"} {
		body := `{"action":"` + tool + `","plan":` + testIPPlan + `,"subnet_id":"mgmt","division":{"site_id":"site","scope_id":"prod","parent":"10.0.0.0/16","needs":[{"id":"more","name":"extra","static":5}]}}`
		w := call(s, "POST", "ipam/tools", body)
		if w.Code != 200 || !json.Valid(w.Body.Bytes()) {
			t.Fatal(tool, w)
		}
		if tool == "suggest_ip_address" && !strings.Contains(w.Body.String(), "10.0.0.2") {
			t.Fatal(w)
		}
		if tool == "compare_network_plan" && !strings.Contains(w.Body.String(), "en1") {
			t.Fatal(w)
		}
	}
	if call(s, "POST", "ipam/tools", `{"action":"confirm"}`).Code != 400 {
		t.Fatal("write tool accepted")
	}
	if _, err := os.Stat(s.IPAM.Path); !os.IsNotExist(err) {
		t.Fatal("preview wrote storage", err)
	}
}
func TestSameSubnetWarning(t *testing.T) {
	items := []localAddress{{ID: "en1", CIDR: "10.0.0.0/24"}, {ID: "en0", CIDR: "10.0.0.0/24"}}
	if len(compareInterfaces(ipam.Empty(), items)) != 1 {
		t.Fatal("missing multi-NIC warning")
	}
}
