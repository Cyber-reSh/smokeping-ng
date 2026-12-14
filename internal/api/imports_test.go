package api

import (
	"strings"
	"testing"
)

func previewOf(t *testing.T, h *harness, text string, parent int64) map[string]any {
	t.Helper()
	resp, out := h.call("POST", "/api/v1/imports/preview", map[string]any{"text": text, "parentId": parent})
	if resp.StatusCode != 200 {
		t.Fatalf("preview: %d %v", resp.StatusCode, out)
	}
	return out
}

func entriesOf(out map[string]any) []map[string]any {
	var list []map[string]any
	for _, e := range out["entries"].([]any) {
		list = append(list, e.(map[string]any))
	}
	return list
}

func TestImportNeedsSignIn(t *testing.T) {
	anon := newHarness(t)
	anon.setup()
	anon.client.Jar = nil // the same server, without the cookie of the signed-in user
	for _, p := range []string{"/api/v1/imports/preview", "/api/v1/imports"} {
		if resp, _ := anon.call("POST", p, map[string]any{"text": "1.1.1.1"}); resp.StatusCode != 401 {
			t.Errorf("%s without sign-in: %d, want 401", p, resp.StatusCode)
		}
	}
}

func TestPreviewMarksNamesAndAddressesThatExist(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, folder := h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": "Offices"})
	folderID := num(folder["target"].(map[string]any)["id"])
	h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "name": "Gateway", "address": "10.1.0.1", "parentId": folderID})
	h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "name": "Old name", "address": "10.9.9.9"})

	out := previewOf(t, h, "Offices;gateway;10.1.0.50\nOffices;Switch;10.1.0.2\nOffices;Again;10.1.0.1\nNew folder;Host;10.5.5.5\nRenamed;10.9.9.9\n", 0)
	got := map[string]string{}
	for _, e := range entriesOf(out) {
		got[e["name"].(string)] = e["status"].(string)
	}
	want := map[string]string{"gateway": "name_taken", "Switch": "new", "Again": "address_known", "Host": "new", "Renamed": "address_known"}
	for name, status := range want {
		if got[name] != status {
			t.Errorf("%s: %q, want %q (all: %v)", name, got[name], status, got)
		}
	}
	counts := out["counts"].(map[string]any)
	if num(counts["new"]) != 2 || num(counts["name_taken"]) != 1 || num(counts["address_known"]) != 2 {
		t.Errorf("counts = %v", counts)
	}
	for _, e := range entriesOf(out) {
		if e["name"] == "Again" && e["knownAs"] != "Offices / Gateway" {
			t.Errorf("knownAs = %v", e["knownAs"])
		}
	}
}

func TestPreviewReadsSmokePingAndReportsLines(t *testing.T) {
	h := newHarness(t)
	h.setup()
	out := previewOf(t, h, "*** Targets ***\nprobe = FPing\n+ Net\nmenu = Network\n++ R1\nhost = 10.0.0.1\n+ Bad\nhost = no!way\n", 0)
	if out["format"] != "smokeping" {
		t.Fatalf("format = %v", out["format"])
	}
	es := entriesOf(out)
	if len(es) != 1 || es[0]["name"] != "R1" {
		t.Fatalf("entries = %v", es)
	}
	issues := out["issues"].([]any)
	if len(issues) != 1 || !strings.Contains(issues[0].(map[string]any)["text"].(string), "is not a host name") {
		t.Fatalf("issues = %v", issues)
	}
}

func TestImportCreatesFoldersHostsAndChecksAndReloadsOnce(t *testing.T) {
	h := newHarness(t)
	h.setup()
	before := h.sched.reloads.Load()
	resp, out := h.call("POST", "/api/v1/imports", map[string]any{"entries": []map[string]any{
		{"path": []string{"Offices", "Berlin"}, "name": "Gateway", "address": "10.1.0.1"},
		{"path": []string{"Offices", "Berlin"}, "name": "Switch", "address": "https://sw.example.org/x"},
		{"path": []string{"Offices"}, "name": "Hamburg", "address": "10.2.0.1"},
		{"name": "", "address": "1.1.1.1"},
	}})
	if resp.StatusCode != 200 {
		t.Fatalf("import: %d %v", resp.StatusCode, out)
	}
	if num(out["createdHosts"]) != 4 || num(out["createdFolders"]) != 2 || len(out["failed"].([]any)) != 0 {
		t.Fatalf("result = %v", out)
	}
	if got := h.sched.reloads.Load() - before; got != 1 {
		t.Errorf("scheduler reloaded %d times, want once for the whole import", got)
	}
	_, list := h.call("GET", "/api/v1/targets", nil)
	names := map[string]string{}
	for _, x := range list["targets"].([]any) {
		m := x.(map[string]any)
		addr, _ := m["address"].(string)
		names[m["name"].(string)] = addr
	}
	for name, addr := range map[string]string{"Gateway": "10.1.0.1", "Switch": "sw.example.org", "1.1.1.1": "1.1.1.1"} {
		if names[name] != addr {
			t.Errorf("host %s = %q, want %q (all: %v)", name, names[name], addr, names)
		}
	}
	if len(list["checks"].([]any)) != 4 {
		t.Errorf("every host gets a ping check, got %d checks", len(list["checks"].([]any)))
	}
}

func TestImportUsesAnExistingFolderAndTheChosenDestination(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, dest := h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": "Customers"})
	destID := num(dest["target"].(map[string]any)["id"])
	body := func(addr string) map[string]any {
		return map[string]any{"parentId": destID, "entries": []map[string]any{{"path": []string{"Acme"}, "name": "Router", "address": addr}}}
	}
	if _, out := h.call("POST", "/api/v1/imports", body("10.0.0.1")); num(out["createdFolders"]) != 1 {
		t.Fatalf("first import: %v", out)
	}
	_, second := h.call("POST", "/api/v1/imports", map[string]any{"parentId": destID, "entries": []map[string]any{{"path": []string{"Acme"}, "name": "Second", "address": "10.0.0.2"}}})
	if num(second["createdFolders"]) != 0 || num(second["createdHosts"]) != 1 {
		t.Fatalf("the folder Acme must be reused: %v", second)
	}
	_, list := h.call("GET", "/api/v1/targets", nil)
	acmes := 0
	for _, x := range list["targets"].([]any) {
		if x.(map[string]any)["name"] == "Acme" {
			acmes++
		}
	}
	if acmes != 1 {
		t.Errorf("%d folders named Acme, want 1", acmes)
	}
}

func TestImportReportsEachFailureAndKeepsTheOthers(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("POST", "/api/v1/targets", map[string]any{"kind": "host", "name": "Taken", "address": "10.0.0.9"})
	resp, out := h.call("POST", "/api/v1/imports", map[string]any{"entries": []map[string]any{
		{"name": "Taken", "address": "10.0.0.1"},
		{"name": "Fine", "address": "10.0.0.2"},
		{"name": "Broken", "address": "not a host!"},
		{"path": []string{"Taken"}, "name": "Inside", "address": "10.0.0.3"},
	}})
	if resp.StatusCode != 200 {
		t.Fatalf("import: %d %v", resp.StatusCode, out)
	}
	if num(out["createdHosts"]) != 1 {
		t.Fatalf("only Fine may be created: %v", out)
	}
	failed := out["failed"].([]any)
	if len(failed) != 3 {
		t.Fatalf("failed = %v", failed)
	}
	text := ""
	for _, f := range failed {
		text += f.(map[string]any)["name"].(string) + ": " + f.(map[string]any)["message"].(string) + "\n"
	}
	for _, part := range []string{"Taken: An item named \"Taken\" already exists", "Broken: \"not a host!\" is not a host name", "A host named \"Taken\" exists where the folder"} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %q in\n%s", part, text)
		}
	}
}

func TestImportRespectsTheSettings(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("PUT", "/api/v1/settings/import.max_entries", map[string]any{"value": "2"})
	h.call("PUT", "/api/v1/settings/target.allowed_networks", map[string]any{"value": "10.0.0.0/8"})

	resp, out := h.call("POST", "/api/v1/imports/preview", map[string]any{"text": "10.0.0.1\n10.0.0.2\n10.0.0.3\n"})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "at most 2") || !strings.Contains(errMessage(out), "import.max_entries") {
		t.Fatalf("preview over the limit: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/imports", map[string]any{"entries": []map[string]any{{"name": "a", "address": "10.0.0.1"}, {"name": "b", "address": "10.0.0.2"}, {"name": "c", "address": "10.0.0.3"}}})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "at most 2") {
		t.Fatalf("import over the limit: %d %v", resp.StatusCode, out)
	}
	resp, out = h.call("POST", "/api/v1/imports", map[string]any{"entries": []map[string]any{{"name": "ok", "address": "10.0.0.1"}, {"name": "outside", "address": "192.0.2.5"}}})
	if resp.StatusCode != 200 || num(out["createdHosts"]) != 1 {
		t.Fatalf("allowed networks: %d %v", resp.StatusCode, out)
	}
	if f := out["failed"].([]any); len(f) != 1 || !strings.Contains(f[0].(map[string]any)["message"].(string), "target.allowed_networks") {
		t.Fatalf("failed = %v", out["failed"])
	}

	h.call("PUT", "/api/v1/settings/import.max_entries", map[string]any{"value": "5"})
	h.call("PUT", "/api/v1/settings/import.smokeping_ping_probes", map[string]any{"value": "DNS"})
	out = previewOf(t, h, "*** Targets ***\nprobe = DNS\n+ Resolver\nhost = 10.7.7.7\n", 0)
	if len(entriesOf(out)) != 1 {
		t.Fatalf("the probe list of the setting decides which hosts are imported: %v", out)
	}
}

func TestImportRefusesBadInput(t *testing.T) {
	h := newHarness(t)
	h.setup()
	if resp, out := h.call("POST", "/api/v1/imports/preview", map[string]any{"text": "  "}); resp.StatusCode != 422 || !strings.Contains(errMessage(out), "nothing to import") {
		t.Errorf("empty text: %d %v", resp.StatusCode, out)
	}
	if resp, out := h.call("POST", "/api/v1/imports/preview", map[string]any{"text": "10.0.0.1", "format": "xml"}); resp.StatusCode != 422 || !strings.Contains(errMessage(out), "Use auto, list or smokeping") {
		t.Errorf("unknown format: %d %v", resp.StatusCode, out)
	}
	if resp, out := h.call("POST", "/api/v1/imports", map[string]any{"entries": []any{}}); resp.StatusCode != 422 || !strings.Contains(errMessage(out), "no host is selected") {
		t.Errorf("no entries: %d %v", resp.StatusCode, out)
	}
	if resp, out := h.call("POST", "/api/v1/imports", map[string]any{"parentId": 999, "entries": []map[string]any{{"name": "a", "address": "10.0.0.1"}}}); resp.StatusCode != 409 || !strings.Contains(errMessage(out), "not an existing folder") {
		t.Errorf("unknown destination: %d %v", resp.StatusCode, out)
	}
	big := strings.Repeat("10.0.0.1 # filler filler filler filler filler\n", 30000)
	if resp, out := h.call("POST", "/api/v1/imports/preview", map[string]any{"text": big}); resp.StatusCode != 413 || !strings.Contains(errMessage(out), "larger than 1 MB") {
		t.Errorf("large body: %d %v", resp.StatusCode, out)
	}
}
