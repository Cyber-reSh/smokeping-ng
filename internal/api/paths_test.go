package api

import (
	"context"
	"strings"
	"testing"

	"github.com/brightcolor/spng/internal/scheduler"
)

func (h *harness) createPath(name, source string) int64 {
	h.t.Helper()
	resp, out := h.call("POST", "/api/v1/paths", map[string]any{"name": name, "sourceAddress": source})
	if resp.StatusCode != 201 {
		h.t.Fatalf("create path: %d %v", resp.StatusCode, out)
	}
	return num(out["path"].(map[string]any)["id"])
}

// pingAt adds a host with a ping check and returns host and check.
func (h *harness) pingAt(name, addr string) (int64, int64) {
	h.t.Helper()
	host := h.hostAt(name, addr)
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(host)+"/checks", map[string]any{"kind": "icmp"})
	if resp.StatusCode != 201 {
		h.t.Fatalf("add: %d %v", resp.StatusCode, out)
	}
	return host, num(out["check"].(map[string]any)["id"])
}

func TestPathsCanBeCreatedListedAndRenamed(t *testing.T) {
	h := newHarness(t)
	h.setup()
	before := h.sched.reloads.Load()
	id := h.createPath("Uplink B", "192.0.2.7")
	if h.sched.reloads.Load() == before {
		t.Error("a new place reloads the scheduler")
	}
	resp, out := h.call("PATCH", "/api/v1/paths/"+itoa(id), map[string]any{"name": "Uplink 2"})
	if resp.StatusCode != 200 {
		t.Fatalf("patch: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("GET", "/api/v1/paths", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("list: %d %v", resp.StatusCode, out)
	}
	paths := out["paths"].([]any)
	if len(paths) != 2 {
		t.Fatalf("places = %v", paths)
	}
	server, second := paths[0].(map[string]any), paths[1].(map[string]any)
	if server["name"] != "Server" || server["kind"] != "server" {
		t.Errorf("first place = %v, want Server", server)
	}
	if second["name"] != "Uplink 2" || second["sourceAddress"] != "192.0.2.7" || num(second["usage"]) != 0 {
		t.Errorf("second place = %v, want the renamed place with its source address kept", second)
	}
	if groups, ok := out["groups"].([]any); !ok || len(groups) != 0 {
		t.Errorf("groups = %v, want an empty list", out["groups"])
	}
}

func TestPathSourceAddressIsChecked(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, out := h.call("POST", "/api/v1/paths", map[string]any{"name": "Bad", "sourceAddress": "eth0"})
	if resp.StatusCode != 400 || !strings.Contains(errMessage(out), `"eth0" is not an IP address`) {
		t.Errorf("bad source = %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/paths", map[string]any{"name": "server", "sourceAddress": ""})
	if resp.StatusCode != 409 {
		t.Errorf("duplicate name = %d %v, want 409", resp.StatusCode, out)
	}
}

func TestDeletingAPathInUseAsksForConfirmation(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, check := h.pingAt("H", "192.0.2.1")
	id := h.createPath("L1", "")
	resp, out := h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"selection": map[string]any{"paths": []int64{1, id}, "groups": []int64{}}})
	if resp.StatusCode != 200 {
		t.Fatalf("select: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("DELETE", "/api/v1/paths/"+itoa(id), nil)
	if resp.StatusCode != 409 || errMessage(out) != "The place L1 measures 1 checks. Delete it again with ?confirm=true to delete these measurements too." {
		t.Fatalf("delete in use = %d %q", resp.StatusCode, errMessage(out))
	}
	resp, _ = h.call("DELETE", "/api/v1/paths/"+itoa(id)+"?confirm=true", nil)
	if resp.StatusCode != 204 {
		t.Fatalf("confirmed delete = %d", resp.StatusCode)
	}
	resp, out = h.call("DELETE", "/api/v1/paths/1", nil)
	if resp.StatusCode != 409 || !strings.Contains(errMessage(out), "cannot be deleted") {
		t.Errorf("delete Server = %d %v", resp.StatusCode, out)
	}
	resp, _ = h.call("DELETE", "/api/v1/paths/99", nil)
	if resp.StatusCode != 404 {
		t.Errorf("delete unknown = %d, want 404", resp.StatusCode)
	}
}

func TestPathTestMeasuresFromTheSourceAddress(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.sched.testResult = scheduler.TestResult{Sent: 3, RTTs: []float64{1, 2, 3}}
	resp, out := h.call("POST", "/api/v1/paths/test", map[string]any{"sourceAddress": "192.0.2.7", "address": "192.0.2.9"})
	if resp.StatusCode != 200 || num(out["result"].(map[string]any)["sent"]) != 3 {
		t.Fatalf("test = %d %v", resp.StatusCode, out)
	}
	resp, _ = h.call("PUT", "/api/v1/settings/uplink.test_address", map[string]any{"value": "192.0.2.44"})
	if resp.StatusCode != 200 {
		t.Fatalf("setting = %d", resp.StatusCode)
	}
	h.call("POST", "/api/v1/paths/test", map[string]any{"sourceAddress": ""})
	calls := h.sched.tests
	if len(calls) != 2 {
		t.Fatalf("tests = %+v", calls)
	}
	if calls[0].Kind != "icmp" || calls[0].Address != "192.0.2.9" || calls[0].Source != "192.0.2.7" {
		t.Errorf("first test = %+v", calls[0])
	}
	if calls[1].Address != "192.0.2.44" || calls[1].Source != "" {
		t.Errorf("second test = %+v, want the address of the setting", calls[1])
	}
	resp, out = h.call("POST", "/api/v1/paths/test", map[string]any{"sourceAddress": "eth0"})
	if resp.StatusCode != 400 {
		t.Errorf("bad source = %d %v", resp.StatusCode, out)
	}
}

func TestPathGroupsCanBeManaged(t *testing.T) {
	h := newHarness(t)
	h.setup()
	l1, l2 := h.createPath("L1", ""), h.createPath("L2", "")
	resp, out := h.call("POST", "/api/v1/path-groups", map[string]any{"name": "Uplinks", "members": []int64{l1}})
	if resp.StatusCode != 201 {
		t.Fatalf("create group: %d %v", resp.StatusCode, out)
	}
	g := num(out["group"].(map[string]any)["id"])
	resp, out = h.call("PATCH", "/api/v1/path-groups/"+itoa(g), map[string]any{"members": []int64{l1, l2}})
	if resp.StatusCode != 200 {
		t.Fatalf("patch group: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("GET", "/api/v1/path-groups", nil)
	groups := out["groups"].([]any)
	if resp.StatusCode != 200 || len(groups) != 1 {
		t.Fatalf("groups = %d %v", resp.StatusCode, out)
	}
	got := groups[0].(map[string]any)
	if got["name"] != "Uplinks" || len(got["members"].([]any)) != 2 {
		t.Errorf("group = %v, want the name kept and two members", got)
	}
	resp, out = h.call("POST", "/api/v1/path-groups", map[string]any{"name": "Bad", "members": []int64{99}})
	if resp.StatusCode != 404 || !strings.Contains(errMessage(out), "no place with the number 99") {
		t.Errorf("unknown member = %d %v", resp.StatusCode, out)
	}
	resp, _ = h.call("DELETE", "/api/v1/path-groups/"+itoa(g), nil)
	if resp.StatusCode != 204 {
		t.Errorf("delete group = %d", resp.StatusCode)
	}
}

func TestTargetsListShowsOnlyChecksWithTheirPaths(t *testing.T) {
	h := newHarness(t)
	h.setup()
	host, check := h.pingAt("H", "192.0.2.1")
	zeta := h.createPath("Zeta", "")
	alpha := h.createPath("Alpha", "")
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(host)+"/checks", map[string]any{
		"kind": "tcp", "settings": map[string]any{"port": 22}, "selection": map[string]any{"paths": []int64{alpha}},
	})
	if resp.StatusCode != 201 {
		t.Fatalf("add with selection: %d %v", resp.StatusCode, out)
	}
	tcp := out["check"].(map[string]any)
	if paths := tcp["paths"].([]any); len(paths) != 1 || paths[0].(map[string]any)["name"] != "Alpha" {
		t.Errorf("places of the new check = %v, want Alpha only", tcp["paths"])
	}
	resp, out = h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"selection": map[string]any{"paths": []int64{1, alpha, zeta}}})
	if resp.StatusCode != 200 {
		t.Fatalf("select: %d %v", resp.StatusCode, out)
	}

	resp, out = h.call("GET", "/api/v1/targets", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("list: %d %v", resp.StatusCode, out)
	}
	checks := out["checks"].([]any)
	if len(checks) != 2 {
		t.Fatalf("checks = %d, want the two checks without their place rows", len(checks))
	}
	ping := checks[0].(map[string]any)
	paths := ping["paths"].([]any)
	names := []string{}
	for _, p := range paths {
		names = append(names, p.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "Server,Alpha,Zeta" {
		t.Errorf("place names = %v, want Server first, then by name", names)
	}
	first := paths[0].(map[string]any)
	if num(first["checkId"]) != check || first["enabled"] != true {
		t.Errorf("Server entry = %v, want the check itself", first)
	}
	if num(paths[1].(map[string]any)["checkId"]) == check {
		t.Error("a place row has its own number")
	}

	_, plain := h.pingAt("P", "192.0.2.2")
	_, out = h.call("GET", "/api/v1/targets", nil)
	for _, c := range out["checks"].([]any) {
		v := c.(map[string]any)
		if num(v["id"]) != plain {
			continue
		}
		if v["selection"] != nil {
			t.Errorf("selection of a check without one = %v, want none (it follows host and folder)", v["selection"])
		}
		sel := v["effectiveSelection"].(map[string]any)
		if p := sel["paths"].([]any); len(p) != 1 || num(p[0]) != 1 {
			t.Errorf("effective selection of a check without one = %v, want the place Server", sel)
		}
	}
}

func TestAPathRowCannotBeChangedOrDeleted(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, check := h.pingAt("H", "192.0.2.1")
	l1 := h.createPath("L1", "")
	_, out := h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"selection": map[string]any{"paths": []int64{l1}}})
	row := num(out["check"].(map[string]any)["paths"].([]any)[0].(map[string]any)["checkId"])
	resp, out := h.call("PATCH", "/api/v1/checks/"+itoa(row), map[string]any{"enabled": false})
	if resp.StatusCode != 409 || errMessage(out) != "This row belongs to a place of another check. Change the check it belongs to." {
		t.Errorf("patch row = %d %q", resp.StatusCode, errMessage(out))
	}
	resp, _ = h.call("DELETE", "/api/v1/checks/"+itoa(row), nil)
	if resp.StatusCode != 409 {
		t.Errorf("delete row = %d, want 409", resp.StatusCode)
	}
	resp, out = h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"selection": map[string]any{"groups": []int64{42}}})
	if resp.StatusCode != 404 {
		t.Errorf("unknown group = %d %v", resp.StatusCode, out)
	}
}

func TestSeriesOfAPathRowDescribesTheParent(t *testing.T) {
	h := newHarness(t)
	h.setup()
	host, check := h.pingAt("H", "192.0.2.1")
	resp, out := h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"settings": map[string]any{"count": 7}})
	if resp.StatusCode != 200 {
		t.Fatalf("settings: %d %v", resp.StatusCode, out)
	}
	l1 := h.createPath("Uplink B", "192.0.2.7")
	_, out = h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"selection": map[string]any{"paths": []int64{1, l1}}})
	row := num(out["check"].(map[string]any)["paths"].([]any)[1].(map[string]any)["checkId"])
	resp, out = h.call("GET", "/api/v1/targets/"+itoa(host)+"/series?check="+itoa(row), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("series: %d %v", resp.StatusCode, out)
	}
	if out["path"] != "Uplink B" || num(out["checkId"]) != row {
		t.Errorf("series = place %v check %v, want the row of Uplink B", out["path"], out["checkId"])
	}
	probe := out["probe"].(map[string]any)
	if num(probe["count"]) != 7 || probe["sourceAddress"] != "192.0.2.7" {
		t.Errorf("probe = %v, want the count 7 of the parent and the source of the place", probe)
	}
	_, out = h.call("GET", "/api/v1/targets/"+itoa(host)+"/series", nil)
	if num(out["checkId"]) != check || out["path"] != "Server" {
		t.Errorf("default series = check %v place %v, want the check itself on Server", out["checkId"], out["path"])
	}
}

func TestCloneKeepsTheSelectionOverTheAPI(t *testing.T) {
	h := newHarness(t)
	h.setup()
	host, check := h.pingAt("H", "192.0.2.1")
	l1 := h.createPath("L1", "")
	h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"selection": map[string]any{"paths": []int64{l1}}})
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(host)+"/clone", map[string]any{"address": "192.0.2.2"})
	if resp.StatusCode != 201 {
		t.Fatalf("clone: %d %v", resp.StatusCode, out)
	}
	checks := out["checks"].([]any)
	if len(checks) != 1 || len(checks[0].(map[string]any)["paths"].([]any)) != 1 {
		t.Errorf("cloned checks = %v, want one check measuring over L1", checks)
	}
	all, _ := h.st.ListChecks(context.Background())
	if len(all) != 4 {
		t.Errorf("rows = %d, want two checks and two place rows", len(all))
	}
}
