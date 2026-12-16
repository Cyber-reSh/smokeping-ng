package api

import (
	"context"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/store"
)

// folderWithHost makes a folder with one host inside and a ping on the folder; it returns folder, host and the
// folder check.
func (h *harness) folderWithHost() (int64, int64, int64) {
	h.t.Helper()
	ctx := context.Background()
	f, err := h.st.CreateTarget(ctx, store.Target{Kind: store.KindFolder, Name: "Customers"})
	if err != nil {
		h.t.Fatal(err)
	}
	host, err := h.st.CreateTarget(ctx, store.Target{ParentID: f.ID, Kind: store.KindHost, Name: "shop", Address: "192.0.2.1"})
	if err != nil {
		h.t.Fatal(err)
	}
	resp, out := h.call("POST", "/api/v1/targets/"+itoa(f.ID)+"/checks", map[string]any{"kind": "icmp"})
	if resp.StatusCode != 201 {
		h.t.Fatalf("add a check to a folder: %d %v", resp.StatusCode, out)
	}
	return f.ID, host.ID, num(out["check"].(map[string]any)["id"])
}

// viewsOf returns the checks of the target list on one target.
func (h *harness) viewsOf(target int64) []map[string]any {
	h.t.Helper()
	_, out := h.call("GET", "/api/v1/targets", nil)
	var got []map[string]any
	for _, c := range out["checks"].([]any) {
		v := c.(map[string]any)
		if num(v["targetId"]) == target {
			got = append(got, v)
		}
	}
	return got
}

func TestAddCheckToAFolder(t *testing.T) {
	h := newHarness(t)
	h.setup()
	folder, _, check := h.folderWithHost()
	views := h.viewsOf(folder)
	if len(views) != 1 || num(views[0]["id"]) != check || views[0]["label"] != "Ping" {
		t.Fatalf("checks of the folder = %v", views)
	}
	if paths := views[0]["paths"].([]any); len(paths) != 0 {
		t.Errorf("a folder check measures nothing itself, paths = %v", paths)
	}
}

func TestInheritedCheckListedWithItsFolder(t *testing.T) {
	h := newHarness(t)
	h.setup()
	folder, host, check := h.folderWithHost()
	views := h.viewsOf(host)
	if len(views) != 1 {
		t.Fatalf("checks of the host = %v", views)
	}
	v := views[0]
	from, _ := v["inheritedFrom"].(map[string]any)
	if num(v["sourceId"]) != check || from == nil || num(from["checkId"]) != check || num(from["targetId"]) != folder || from["name"] != "Customers" {
		t.Errorf("inherited view = %v", v)
	}
	if v["inheritedEnded"] == true || v["enabled"] != true {
		t.Errorf("an active inherited check = %v", v)
	}
	if paths := v["paths"].([]any); len(paths) != 1 || num(paths[0].(map[string]any)["checkId"]) != num(v["id"]) {
		t.Errorf("paths of the inherited check = %v, want the server on its own row", paths)
	}
}

func TestInheritedCheckOnlySwitchesOff(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, host, _ := h.folderWithHost()
	row := num(h.viewsOf(host)[0]["id"])
	resp, out := h.call("PATCH", "/api/v1/checks/"+itoa(row), map[string]any{"stepSeconds": 30})
	if resp.StatusCode != 409 || !strings.Contains(errMessage(out), `This check comes from the folder "Customers".`) || !strings.Contains(errMessage(out), "switch it off here") {
		t.Errorf("changing an inherited check: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("PATCH", "/api/v1/checks/"+itoa(row), map[string]any{"enabled": false})
	if resp.StatusCode != 200 {
		t.Fatalf("switching it off: %d %v", resp.StatusCode, out)
	}
	if c := out["check"].(map[string]any); c["enabled"] != false || c["optOut"] != true {
		t.Errorf("after switching off: %v", c)
	}
}

func TestInheritedCheckRefusesDelete(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, host, _ := h.folderWithHost()
	row := num(h.viewsOf(host)[0]["id"])
	resp, out := h.call("DELETE", "/api/v1/checks/"+itoa(row), nil)
	if resp.StatusCode != 409 || !strings.Contains(errMessage(out), "Delete it at the folder") {
		t.Errorf("deleting an inherited check: %d %v", resp.StatusCode, out)
	}
}

func TestEndedInheritedCheckCanBeDeleted(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, host, check := h.folderWithHost()
	row := num(h.viewsOf(host)[0]["id"])
	if resp, out := h.call("PATCH", "/api/v1/targets/"+itoa(host), map[string]any{"parentId": 0}); resp.StatusCode != 200 {
		t.Fatalf("move: %d %v", resp.StatusCode, out)
	}
	v := h.viewsOf(host)[0]
	if v["inheritedEnded"] != true || v["enabled"] != false {
		t.Errorf("after leaving the folder: %v, want ended and off", v)
	}
	if resp, out := h.call("DELETE", "/api/v1/checks/"+itoa(row), nil); resp.StatusCode != 204 {
		t.Errorf("deleting an ended row: %d %v", resp.StatusCode, out)
	}
	if resp, _ := h.call("DELETE", "/api/v1/checks/"+itoa(check), nil); resp.StatusCode != 204 {
		t.Errorf("deleting the folder check: %d", resp.StatusCode)
	}
}

func TestTargetSelectionFollowsAndSets(t *testing.T) {
	h := newHarness(t)
	h.setup()
	folder, host, _ := h.folderWithHost()
	l1 := h.createPath("L1", "")
	resp, out := h.call("PATCH", "/api/v1/targets/"+itoa(folder), map[string]any{"selection": map[string]any{"paths": []int64{1, l1}}})
	if resp.StatusCode != 200 {
		t.Fatalf("set the paths of the folder: %d %v", resp.StatusCode, out)
	}
	if sel, _ := out["target"].(map[string]any)["selection"].(map[string]any); sel == nil || len(sel["paths"].([]any)) != 2 {
		t.Errorf("target after setting = %v", out["target"])
	}
	v := h.viewsOf(host)[0]
	if paths := v["paths"].([]any); len(paths) != 2 {
		t.Errorf("the host follows its folder: paths = %v", paths)
	}
	resp, out = h.call("PATCH", "/api/v1/targets/"+itoa(folder), map[string]any{"selection": nil})
	if resp.StatusCode != 200 || out["target"].(map[string]any)["selection"] != nil {
		t.Errorf("clearing the paths of the folder: %d %v", resp.StatusCode, out)
	}
	if paths := h.viewsOf(host)[0]["paths"].([]any); len(paths) != 1 {
		t.Errorf("after clearing: paths = %v, want the server only", paths)
	}
	resp, out = h.call("PATCH", "/api/v1/targets/"+itoa(folder), map[string]any{"selection": map[string]any{"paths": []int64{99}}})
	if resp.StatusCode != 404 {
		t.Errorf("an unknown path: %d %v", resp.StatusCode, out)
	}
}

func TestCheckSelectionNullFollows(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, check := h.pingAt("P", "192.0.2.2")
	l1 := h.createPath("L1", "")
	h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"selection": map[string]any{"paths": []int64{l1}}})
	resp, out := h.call("PATCH", "/api/v1/checks/"+itoa(check), map[string]any{"selection": nil})
	if resp.StatusCode != 200 {
		t.Fatalf("clear: %d %v", resp.StatusCode, out)
	}
	c := out["check"].(map[string]any)
	if c["selection"] != nil {
		t.Errorf("selection after clearing = %v", c["selection"])
	}
	if eff := c["effectiveSelection"].(map[string]any); len(eff["paths"].([]any)) != 1 || num(eff["paths"].([]any)[0]) != 1 {
		t.Errorf("effective selection after clearing = %v, want the path Server", eff)
	}
}

func TestANewHostTakesTheFolderPingInsteadOfItsOwn(t *testing.T) {
	h := newHarness(t)
	h.setup()
	folder, _, _ := h.folderWithHost()
	resp, out := h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "address": "192.0.2.9", "parentId": folder,
		"checks": []map[string]any{{"kind": "icmp"}, {"kind": "tcp", "settings": map[string]any{"port": 22}}}})
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %v", resp.StatusCode, out)
	}
	host := num(out["target"].(map[string]any)["id"])
	if made := out["checks"].([]any); len(made) != 1 || made[0].(map[string]any)["label"] != "TCP 22" {
		t.Errorf("own checks made = %v, want only TCP 22, since the folder brings the ping", made)
	}
	active := 0
	for _, v := range h.viewsOf(host) {
		if v["enabled"] == true {
			active++
		}
	}
	if active != 2 {
		t.Errorf("checks measuring on the new host = %d, want the folder ping and the own TCP 22", active)
	}
}

func TestImportedHostsTakeTheFolderPing(t *testing.T) {
	h := newHarness(t)
	h.setup()
	folder, _, _ := h.folderWithHost()
	resp, out := h.call("POST", "/api/v1/imports", map[string]any{"parentId": folder, "entries": []map[string]any{{"name": "gw", "address": "10.1.0.1"}}})
	if resp.StatusCode != 200 || num(out["createdHosts"]) != 1 {
		t.Fatalf("import: %d %v", resp.StatusCode, out)
	}
	for _, c := range h.rawChecks() {
		tg, _ := h.st.GetTarget(context.Background(), c.TargetID)
		if tg.Name == "gw" && c.SourceID == 0 {
			t.Errorf("the imported host got an own check %+v next to the folder ping", c)
		}
	}
}
