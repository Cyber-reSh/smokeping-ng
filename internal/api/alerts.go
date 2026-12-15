package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/brightcolor/smokeping-ng/internal/alerts"
	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/auth"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// ruleView is an alert rule with its description in plain words.
type ruleView struct {
	store.AlertRule
	Sentence string `json:"sentence"`
}

func viewRule(r store.AlertRule) ruleView {
	return ruleView{AlertRule: r, Sentence: alerts.Sentence(r)}
}

// activeView is an alarm that is active now, with the names a person needs.
type activeView struct {
	store.AlertState
	RuleName   string `json:"ruleName"`
	TargetID   int64  `json:"targetId"`
	TargetName string `json:"targetName"`
}

// eventView is an entry of the alarm history with the number of the trace the alarm started (0 when it has none).
type eventView struct {
	store.AlertEvent
	TraceID int64 `json:"traceId"`
}

func (s *server) listAlerts(w http.ResponseWriter, r *http.Request, _ auth.User) {
	ctx := r.Context()
	vals := s.Settings.Current()
	states, err := s.Store.ListAlertStates(ctx)
	if err != nil {
		writeError(w, r, err)
		return
	}
	rules, err := s.Store.ListAlertRules(ctx)
	if err != nil {
		writeError(w, r, err)
		return
	}
	targets, err := s.Store.ListTargets(ctx)
	if err != nil {
		writeError(w, r, err)
		return
	}
	checks, err := s.Store.ListChecks(ctx)
	if err != nil {
		writeError(w, r, err)
		return
	}
	byTarget := make(map[int64]store.Target, len(targets))
	for _, t := range targets {
		byTarget[t.ID] = t
	}
	checkTarget := make(map[int64]int64, len(checks))
	for _, c := range checks {
		checkTarget[c.ID] = c.TargetID
	}
	ruleName := make(map[int64]string, len(rules))
	for _, ru := range rules {
		ruleName[ru.ID] = ru.Name
	}
	active := make([]activeView, 0, len(states))
	for _, st := range states {
		tid := checkTarget[st.CheckID]
		active = append(active, activeView{AlertState: st, RuleName: ruleName[st.RuleID], TargetID: tid, TargetName: alerts.TargetPath(byTarget, tid)})
	}

	limit := vals.Int("alerts.history_page_size")
	if q := r.URL.Query().Get("limit"); q != "" {
		var n int
		if _, err := fmt.Sscanf(q, "%d", &n); err != nil || n < 1 || n > limit {
			writeError(w, r, apperr.New("invalid_limit", fmt.Sprintf("The value %q for limit is not allowed.", q),
				fmt.Sprintf("Use a whole number from 1 to %d. The highest number is the setting alerts.history_page_size.", limit)))
			return
		}
		limit = n
	}
	events, err := s.Store.ListAlertEvents(ctx, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	ids := make([]int64, 0, len(events))
	for _, ev := range events {
		ids = append(ids, ev.ID)
	}
	traces, err := s.Store.TraceIDsForEvents(ctx, ids)
	if err != nil {
		writeError(w, r, err)
		return
	}
	history := make([]eventView, 0, len(events))
	for _, ev := range events {
		history = append(history, eventView{AlertEvent: ev, TraceID: traces[ev.ID]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": active, "events": history})
}

func (s *server) listAlertRules(w http.ResponseWriter, r *http.Request, _ auth.User) {
	rules, err := s.Store.ListAlertRules(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]ruleView, 0, len(rules))
	for _, ru := range rules {
		out = append(out, viewRule(ru))
	}
	vals := s.Settings.Current()
	writeJSON(w, http.StatusOK, map[string]any{
		"rules": out,
		"defaults": map[string]any{
			"raiseRounds": vals.Int("alerts.default_raise_rounds"),
			"clearRounds": vals.Int("alerts.default_clear_rounds"),
			"maxRounds":   vals.Int("alerts.max_rounds"),
			"checkKind":   vals.String("alerts.default_check_kind"),
		},
	})
}

type alertRuleRequest struct {
	Name        *string  `json:"name"`
	TargetID    *int64   `json:"targetId"`
	Metric      *string  `json:"metric"`
	RaiseAbove  *float64 `json:"raiseAbove"`
	RaiseRounds *int     `json:"raiseRounds"`
	ClearBelow  *float64 `json:"clearBelow"`
	ClearRounds *int     `json:"clearRounds"`
	Enabled     *bool    `json:"enabled"`
	CheckKind   *string  `json:"checkKind"`
}

// apply copies the fields that were sent onto the rule.
func (req alertRuleRequest) apply(r *store.AlertRule) {
	if req.Name != nil {
		r.Name = strings.TrimSpace(*req.Name)
	}
	if req.TargetID != nil {
		r.TargetID = *req.TargetID
	}
	if req.Metric != nil {
		r.Metric = *req.Metric
	}
	if req.RaiseAbove != nil {
		r.RaiseAbove = *req.RaiseAbove
	}
	if req.RaiseRounds != nil {
		r.RaiseRounds = *req.RaiseRounds
	}
	if req.ClearBelow != nil {
		r.ClearBelow = *req.ClearBelow
	}
	if req.ClearRounds != nil {
		r.ClearRounds = *req.ClearRounds
	}
	if req.Enabled != nil {
		r.Enabled = *req.Enabled
	}
	if req.CheckKind != nil {
		r.CheckKind = strings.TrimSpace(*req.CheckKind)
	}
}

func (s *server) checkRuleTarget(r *http.Request, rule store.AlertRule) error {
	if rule.TargetID == 0 {
		return nil
	}
	_, err := s.Store.GetTarget(r.Context(), rule.TargetID)
	return err
}

func (s *server) createAlertRule(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req alertRuleRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	vals := s.Settings.Current()
	if req.Metric == nil || req.RaiseAbove == nil {
		writeError(w, r, apperr.New("invalid_rule", "The rule needs a metric and the value that starts the alarm.",
			"Send metric (loss or median) and raiseAbove, for example {\"metric\": \"loss\", \"raiseAbove\": 20}."))
		return
	}
	rule := store.AlertRule{
		Enabled:     true,
		RaiseRounds: vals.Int("alerts.default_raise_rounds"),
		ClearRounds: vals.Int("alerts.default_clear_rounds"),
		CheckKind:   vals.String("alerts.default_check_kind"),
		ClearBelow:  *req.RaiseAbove, // without an own ending value the alarm ends as soon as the value is no longer above the limit
	}
	req.apply(&rule)
	if rule.Name == "" {
		rule.Name = autoName(rule)
	}
	if err := alerts.Validate(rule, vals); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.checkRuleTarget(r, rule); err != nil {
		writeError(w, r, err)
		return
	}
	saved, err := s.Store.CreateAlertRule(r.Context(), rule)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadAlerts(r.Context())
	writeJSON(w, http.StatusCreated, map[string]any{"rule": viewRule(saved)})
}

// autoName names a rule after its limit when the person gave no name.
func autoName(r store.AlertRule) string {
	if r.Metric == store.MetricLoss {
		return fmt.Sprintf("Loss above %v %%", r.RaiseAbove)
	}
	return fmt.Sprintf("Median above %v ms", r.RaiseAbove)
}

func (s *server) patchAlertRule(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req alertRuleRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	rule, err := s.Store.GetAlertRule(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	req.apply(&rule)
	if err := alerts.Validate(rule, s.Settings.Current()); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.checkRuleTarget(r, rule); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.Store.UpdateAlertRule(r.Context(), rule); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadAlerts(r.Context())
	saved, err := s.Store.GetAlertRule(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rule": viewRule(saved)})
}

func (s *server) deleteAlertRule(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.Store.DeleteAlertRule(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadAlerts(r.Context())
	w.WriteHeader(http.StatusNoContent)
}
