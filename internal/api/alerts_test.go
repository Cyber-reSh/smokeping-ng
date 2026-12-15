package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/store"
)

func (h *harness) host(name string) (int64, int64) {
	h.t.Helper()
	tg, err := h.st.CreateTarget(context.Background(), store.Target{Kind: store.KindHost, Name: name, Address: "192.0.2.5"})
	if err != nil {
		h.t.Fatal(err)
	}
	c, err := h.st.CreateCheck(context.Background(), store.Check{TargetID: tg.ID, Kind: "icmp", Enabled: true})
	if err != nil {
		h.t.Fatal(err)
	}
	return tg.ID, c.ID
}

func TestAlertRulesNeedASignedInUser(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("DELETE", "/api/v1/session", nil)
	for _, p := range []string{"/api/v1/alerts", "/api/v1/alert-rules"} {
		if resp, _ := h.call("GET", p, nil); resp.StatusCode != 401 {
			t.Errorf("GET %s signed out = %d, want 401", p, resp.StatusCode)
		}
	}
}

func TestCreateAlertRuleFillsInTheDefaultsFromTheSettings(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("PUT", "/api/v1/settings/alerts.default_raise_rounds", map[string]any{"value": "7"})
	h.call("PUT", "/api/v1/settings/alerts.default_clear_rounds", map[string]any{"value": "4"})
	before := h.alerts.reloads.Load()
	resp, out := h.call("POST", "/api/v1/alert-rules", map[string]any{"metric": "loss", "raiseAbove": 12.5})
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, body %v", resp.StatusCode, out)
	}
	rule := out["rule"].(map[string]any)
	if rule["raiseRounds"] != float64(7) || rule["clearRounds"] != float64(4) || rule["clearBelow"] != 12.5 || rule["enabled"] != true {
		t.Errorf("rule = %v, want the rounds from the settings and the ending value equal to the starting value", rule)
	}
	if rule["name"] != "Loss above 12.5 %" {
		t.Errorf("name = %v, want a name made from the limit", rule["name"])
	}
	if s, _ := rule["sentence"].(string); !strings.Contains(s, "7 rounds in a row") {
		t.Errorf("sentence = %q", s)
	}
	if h.alerts.reloads.Load() != before+1 {
		t.Errorf("alert engine reloads = %d, want %d after creating a rule", h.alerts.reloads.Load(), before+1)
	}
}

func TestListAlertRulesShowsRulesAndDefaults(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("POST", "/api/v1/alert-rules", map[string]any{"name": "Down", "metric": "loss", "raiseAbove": 99, "clearBelow": 10})
	resp, out := h.call("GET", "/api/v1/alert-rules", nil)
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, out)
	}
	if rules := out["rules"].([]any); len(rules) != 1 {
		t.Fatalf("rules = %v", rules)
	}
	d := out["defaults"].(map[string]any)
	if d["raiseRounds"] != float64(3) || d["maxRounds"] != float64(100) {
		t.Errorf("defaults = %v", d)
	}
}

func TestCreateAlertRuleRefusesBadInputWithReadableMessages(t *testing.T) {
	h := newHarness(t)
	h.setup()
	before := h.alerts.reloads.Load()
	cases := []struct {
		name string
		body map[string]any
		code int
		want string
	}{
		{"missing metric", map[string]any{"raiseAbove": 5}, 422, "needs a metric"},
		{"loss above 100", map[string]any{"metric": "loss", "raiseAbove": 150}, 422, "between 0 and 100"},
		{"clear above raise", map[string]any{"metric": "loss", "raiseAbove": 10, "clearBelow": 20}, 422, "end at once"},
		{"too many rounds", map[string]any{"metric": "loss", "raiseAbove": 10, "raiseRounds": 101}, 422, "alerts.max_rounds"},
		{"unknown target", map[string]any{"metric": "loss", "raiseAbove": 10, "targetId": 9999}, 404, "9999"},
	}
	for _, c := range cases {
		resp, out := h.call("POST", "/api/v1/alert-rules", c.body)
		if resp.StatusCode != c.code || !strings.Contains(errMessage(out), c.want) {
			t.Errorf("%s: status %d, message %q; want %d and %q", c.name, resp.StatusCode, errMessage(out), c.code, c.want)
		}
	}
	if h.alerts.reloads.Load() != before {
		t.Error("a refused rule must not reload the engine")
	}
}

func TestMaxRoundsFollowsTheSetting(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("PUT", "/api/v1/settings/alerts.max_rounds", map[string]any{"value": "5"})
	if resp, out := h.call("POST", "/api/v1/alert-rules", map[string]any{"metric": "loss", "raiseAbove": 10, "raiseRounds": 6}); resp.StatusCode != 422 {
		t.Errorf("6 rounds with max 5: status %d %v", resp.StatusCode, out)
	}
	if resp, out := h.call("POST", "/api/v1/alert-rules", map[string]any{"metric": "loss", "raiseAbove": 10, "raiseRounds": 5}); resp.StatusCode != 201 {
		t.Errorf("5 rounds with max 5: status %d %v", resp.StatusCode, out)
	}
}

func TestPatchAndDeleteAlertRule(t *testing.T) {
	h := newHarness(t)
	h.setup()
	before := h.alerts.reloads.Load()
	_, out := h.call("POST", "/api/v1/alert-rules", map[string]any{"metric": "median", "raiseAbove": 100, "clearBelow": 80})
	id := int64(out["rule"].(map[string]any)["id"].(float64))
	path := "/api/v1/alert-rules/" + itoa(id)

	resp, out := h.call("PATCH", path, map[string]any{"raiseAbove": 150, "enabled": false})
	rule := out["rule"].(map[string]any)
	if resp.StatusCode != 200 || rule["raiseAbove"] != float64(150) || rule["enabled"] != false || rule["clearBelow"] != float64(80) {
		t.Fatalf("patch: %d %v, want only the sent fields changed", resp.StatusCode, out)
	}
	if resp, out := h.call("PATCH", path, map[string]any{"clearBelow": 500}); resp.StatusCode != 422 || !strings.Contains(errMessage(out), "end at once") {
		t.Errorf("an ending value above the starting value: %d %v", resp.StatusCode, out)
	}
	if resp, _ := h.call("PATCH", "/api/v1/alert-rules/9999", map[string]any{"enabled": true}); resp.StatusCode != 404 {
		t.Errorf("unknown rule: %d, want 404", resp.StatusCode)
	}
	if resp, _ := h.call("DELETE", path, nil); resp.StatusCode != 204 {
		t.Errorf("delete: %d", resp.StatusCode)
	}
	if resp, _ := h.call("DELETE", path, nil); resp.StatusCode != 404 {
		t.Errorf("second delete: %d, want 404", resp.StatusCode)
	}
	if got := h.alerts.reloads.Load() - before; got != 3 {
		t.Errorf("reloads = %d, want 3 (create, patch, delete)", got)
	}
}

func TestAlertsShowActiveAlarmsAndHistoryWithNames(t *testing.T) {
	h := newHarness(t)
	h.setup()
	tid, cid := h.host("router")
	rule, err := h.st.CreateAlertRule(context.Background(), store.AlertRule{Name: "Loss", Metric: store.MetricLoss, RaiseAbove: 20, RaiseRounds: 3, ClearBelow: 5, ClearRounds: 3, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	ev := store.AlertEvent{At: at, Kind: store.EventRaised, RuleID: rule.ID, RuleName: "Loss", TargetID: tid, TargetName: "router", Value: 50, Message: "Loss on \"router\" is 50 %."}
	if _, err := h.st.RaiseAlert(context.Background(), store.AlertState{RuleID: rule.ID, CheckID: cid, Since: at, Value: 50, Message: ev.Message}, ev); err != nil {
		t.Fatal(err)
	}
	resp, out := h.call("GET", "/api/v1/alerts", nil)
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, out)
	}
	active := out["active"].([]any)
	if len(active) != 1 {
		t.Fatalf("active = %v", active)
	}
	a := active[0].(map[string]any)
	if a["ruleName"] != "Loss" || a["targetName"] != "router" || a["targetId"] != float64(tid) {
		t.Errorf("active entry = %v, want the names of rule and endpoint", a)
	}
	if events := out["events"].([]any); len(events) != 1 {
		t.Errorf("events = %v", events)
	}
}

func TestAlertsHistoryPageSizeFollowsTheSettingAndLimitIsChecked(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("PUT", "/api/v1/settings/alerts.history_page_size", map[string]any{"value": "2"})
	for i := 0; i < 5; i++ {
		ev := store.AlertEvent{At: time.Date(2026, 12, 14, 12, i, 0, 0, time.UTC), Kind: store.EventCleared, RuleID: 1, RuleName: "r", TargetID: 1, TargetName: "t", Message: "m"}
		tx := h.st.DB()
		if _, err := tx.Exec("INSERT INTO alert_events (at, kind, rule_id, rule_name, target_id, target_name, value, message) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
			ev.At.UnixMilli(), ev.Kind, ev.RuleID, ev.RuleName, ev.TargetID, ev.TargetName, ev.Value, ev.Message); err != nil {
			t.Fatal(err)
		}
	}
	_, out := h.call("GET", "/api/v1/alerts", nil)
	events := out["events"].([]any)
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2 (the page size)", len(events))
	}
	if first := events[0].(map[string]any)["at"].(string); !strings.Contains(first, "12:04") {
		t.Errorf("first = %s, want the newest entry first", first)
	}
	if resp, out := h.call("GET", "/api/v1/alerts?limit=3", nil); resp.StatusCode != 422 || !strings.Contains(errMessage(out), "alerts.history_page_size") {
		t.Errorf("limit above the page size: %d %v", resp.StatusCode, out)
	}
	if resp, out := h.call("GET", "/api/v1/alerts?limit=1", nil); resp.StatusCode != 200 || len(out["events"].([]any)) != 1 {
		t.Errorf("limit=1: %d %v", resp.StatusCode, out)
	}
}

func TestChangingTargetsReloadsTheAlertEngine(t *testing.T) {
	h := newHarness(t)
	h.setup()
	before := h.alerts.reloads.Load()
	h.call("POST", "/api/v1/targets", map[string]any{"kind": "folder", "name": "Berlin"})
	if h.alerts.reloads.Load() != before+1 {
		t.Errorf("reloads = %d, want one more after creating a target", h.alerts.reloads.Load())
	}
}

func TestNewRulesTakeTheDefaultKindFromTheSetting(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("PUT", "/api/v1/settings/alerts.default_check_kind", map[string]any{"value": "http"})
	resp, out := h.call("POST", "/api/v1/alert-rules", map[string]any{"metric": "loss", "raiseAbove": 20})
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %v", resp.StatusCode, out)
	}
	if rule := out["rule"].(map[string]any); rule["checkKind"] != "http" {
		t.Errorf("rule = %v, want the kind of the setting", rule)
	}
	_, out = h.call("POST", "/api/v1/alert-rules", map[string]any{"metric": "loss", "raiseAbove": 20, "checkKind": ""})
	if rule := out["rule"].(map[string]any); rule["checkKind"] != "" {
		t.Errorf("rule = %v, an explicit empty kind means every kind", rule)
	}
}

func TestRuleRejectsAnUnknownKind(t *testing.T) {
	h := newHarness(t)
	h.setup()
	resp, out := h.call("POST", "/api/v1/alert-rules", map[string]any{"metric": "loss", "raiseAbove": 20, "checkKind": "ftp"})
	if resp.StatusCode != 422 || !strings.Contains(errMessage(out), "icmp, tcp, http, dns") {
		t.Errorf("%d %q, want a refusal that lists the kinds", resp.StatusCode, errMessage(out))
	}
}

func TestListRulesShowsTheDefaultKind(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.call("PUT", "/api/v1/settings/alerts.default_check_kind", map[string]any{"value": "tcp"})
	_, out := h.call("GET", "/api/v1/alert-rules", nil)
	if d := out["defaults"].(map[string]any); d["checkKind"] != "tcp" {
		t.Errorf("defaults = %v, want checkKind tcp", d)
	}
}

func TestRuleSentenceNamesTheScope(t *testing.T) {
	h := newHarness(t)
	h.setup()
	_, out := h.call("POST", "/api/v1/alert-rules", map[string]any{"metric": "loss", "raiseAbove": 20, "checkKind": "dns"})
	if s, _ := out["rule"].(map[string]any)["sentence"].(string); !strings.HasSuffix(s, "It looks at DNS checks only.") {
		t.Errorf("sentence = %q", s)
	}
}
