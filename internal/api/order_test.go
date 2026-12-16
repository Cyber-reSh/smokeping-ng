package api

import (
	"strings"
	"testing"
)

// rootNames lists the names below parent in the order GET /api/v1/targets gives them.
func (h *harness) namesBelow(parent int64) []string {
	_, list := h.call("GET", "/api/v1/targets", nil)
	var out []string
	for _, tg := range list["targets"].([]any) {
		m := tg.(map[string]any)
		if num(m["parentId"]) == parent {
			out = append(out, m["name"].(string))
		}
	}
	return out
}

func TestPatchTargetIndexPlacesTheItem(t *testing.T) {
	h := newHarness(t)
	h.setup()
	ids := map[string]int64{}
	for _, name := range []string{"Office", "Shop", "Depot"} {
		_, out := h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": name})
		ids[name] = num(out["target"].(map[string]any)["id"])
	}
	if got := strings.Join(h.namesBelow(0), ","); got != "Office,Shop,Depot" {
		t.Fatalf("order of creation = %s", got)
	}

	resp, out := h.call("PATCH", "/api/v1/targets/"+itoa(ids["Depot"]), map[string]any{"index": 0})
	if resp.StatusCode != 200 || num(out["target"].(map[string]any)["position"]) != 0 {
		t.Fatalf("place Depot first = %d %v", resp.StatusCode, out)
	}
	if got := strings.Join(h.namesBelow(0), ","); got != "Depot,Office,Shop" {
		t.Errorf("after placing Depot first = %s", got)
	}

	// parentId and index together move into a folder at that place: a subfolder.
	resp, _ = h.call("PATCH", "/api/v1/targets/"+itoa(ids["Shop"]), map[string]any{"parentId": ids["Office"], "index": 0})
	if resp.StatusCode != 200 {
		t.Fatalf("move Shop into Office = %d", resp.StatusCode)
	}
	if got := strings.Join(h.namesBelow(ids["Office"]), ","); got != "Shop" {
		t.Errorf("Office holds %s", got)
	}

	resp, out = h.call("PATCH", "/api/v1/targets/"+itoa(ids["Depot"]), map[string]any{"index": -2})
	if resp.StatusCode != 400 || !strings.Contains(errMessage(out), "below 0") {
		t.Errorf("negative index = %d %q", resp.StatusCode, errMessage(out))
	}
}
