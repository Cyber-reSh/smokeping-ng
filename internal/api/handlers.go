package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/auth"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/detect"
	"github.com/brightcolor/spng/internal/status"
	"github.com/brightcolor/spng/internal/store"
)

// ---- session and setup ----

type credentials struct {
	Code     string `json:"code"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *server) setup(w http.ResponseWriter, r *http.Request) {
	var req credentials
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	client := s.clientAddress(r)
	if err := s.Auth.CheckAddress(client); err != nil {
		writeError(w, r, err)
		return
	}
	sess, err := s.Auth.CreateFirstAdmin(r.Context(), req.Code, req.Username, req.Password)
	if err != nil {
		if errors.Is(err, auth.ErrBadSetupCode) {
			s.Auth.RecordFailure(client)
		}
		writeError(w, r, err)
		return
	}
	s.setupDone.Store(true)
	s.setSessionCookie(w, r, sess)
	writeJSON(w, http.StatusOK, map[string]any{"user": sess.User})
}

// loginRequest is a sign-in. Code is the code of the authenticator app or a recovery code; it is needed only when the
// account uses two-step sign-in, which the answer totp_required tells.
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	// Failed attempts count per client address as well, so that one address cannot keep guessing while the
	// administrator still gets in from elsewhere.
	client := s.clientAddress(r)
	if err := s.Auth.CheckAddress(client); err != nil {
		writeError(w, r, err)
		return
	}
	sess, err := s.Auth.SignIn(r.Context(), req.Username, req.Password, req.Code)
	if err != nil {
		if auth.IsSignInFailure(err) {
			s.Auth.RecordFailure(client)
		}
		writeError(w, r, err)
		return
	}
	s.setSessionCookie(w, r, sess)
	writeJSON(w, http.StatusOK, map[string]any{"user": sess.User})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.Auth.CookieName()); err == nil {
		_ = s.Auth.Logout(r.Context(), c.Value)
	}
	s.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) whoami(w http.ResponseWriter, _ *http.Request, u auth.User) {
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

// ---- targets ----

// measuring answers whether the scheduler keeps up with the checks: late or missed rounds and the load of the slots.
func (s *server) measuring(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	writeJSON(w, http.StatusOK, map[string]any{"health": s.Scheduler.Health()})
}

func (s *server) checkViews(r *http.Request) ([]checkView, error) {
	checks, err := s.Store.ListChecks(r.Context())
	if err != nil {
		return nil, err
	}
	targets, err := s.Store.ListTargets(r.Context())
	if err != nil {
		return nil, err
	}
	address := make(map[int64]string, len(targets))
	for _, t := range targets {
		address[t.ID] = t.Address
	}
	pc, err := s.loadPathContext(r.Context(), checks)
	if err != nil {
		return nil, err
	}
	vals := s.Settings.Current()
	limits, now := status.LimitsFrom(vals), s.Now()
	defaultStep := vals.Duration("check.step_seconds")
	// stateOf reads the newest rounds of one row; a failed read leaves the state out rather than failing the list.
	stateOf := func(rowID int64, enabled bool, stepSeconds int) *status.Status {
		step := defaultStep
		if stepSeconds > 0 {
			step = time.Duration(stepSeconds) * time.Second
		}
		rounds, err := s.Store.LatestRounds(r.Context(), rowID, limits.Rounds)
		if err != nil {
			slog.Error("the newest rounds of a check could not be read", "check", rowID, "problem", err.Error())
			return nil
		}
		st := status.Of(rounds, enabled, now, step, limits)
		return &st
	}
	out := make([]checkView, 0, len(checks))
	for _, c := range checks {
		if c.ParentID != 0 { // a path row shows inside its check
			continue
		}
		v := s.viewIn(c, address[c.TargetID], pc)
		if c.TargetID != 0 && pc.targets[c.TargetID].Kind == store.KindHost {
			v.Status = stateOf(c.ID, c.Enabled, c.StepSeconds)
			for i := range v.Paths {
				if v.Paths[i].CheckID == c.ID {
					v.Paths[i].Status = v.Status
				} else {
					v.Paths[i].Status = stateOf(v.Paths[i].CheckID, v.Paths[i].Enabled, c.StepSeconds)
				}
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *server) listTargets(w http.ResponseWriter, r *http.Request, _ auth.User) {
	targets, err := s.Store.ListTargets(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	checks, err := s.checkViews(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if targets == nil {
		targets = []store.Target{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"targets": targets, "checks": checks})
}

type createTargetRequest struct {
	ParentID int64                  `json:"parentId"`
	Kind     string                 `json:"kind"`
	Name     string                 `json:"name"`
	Address  string                 `json:"address"`
	Checks   []detect.CheckProposal `json:"checks"`
}

func (s *server) createTarget(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req createTargetRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	t := store.Target{ParentID: req.ParentID, Kind: req.Kind, Name: req.Name}
	var checks []store.Check

	switch req.Kind {
	case store.KindFolder:
	case store.KindHost:
		host, err := detect.Normalize(req.Address)
		if err == nil {
			err = s.addressAllowed(host)
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		t.Address = host
		if strings.TrimSpace(t.Name) == "" {
			t.Name = host
		}
		proposals := req.Checks
		if len(proposals) == 0 {
			proposals = []detect.CheckProposal{{Kind: "icmp"}}
		}
		for _, p := range proposals {
			if !config.ValidCheckKind(p.Kind) {
				writeError(w, r, unknownKind(p.Kind))
				return
			}
			step, err := s.normalizeStep(p.StepSeconds)
			if err != nil {
				writeError(w, r, err)
				return
			}
			own, err := s.prepareSettings(p.Kind, host, p.Settings, nil, true)
			if err != nil {
				writeError(w, r, err)
				return
			}
			if err := s.checkRejectStep(p.Kind, own, step); err != nil {
				writeError(w, r, err)
				return
			}
			checks = append(checks, store.Check{Kind: p.Kind, StepSeconds: step, Enabled: true, Settings: own})
		}
	default:
		writeError(w, r, apperr.New("invalid_kind", fmt.Sprintf("The kind %q is unknown.", req.Kind), "Use folder or host."))
		return
	}

	if err := s.roomForChecks(r.Context(), t.Address, len(checks)); err != nil {
		writeError(w, r, err)
		return
	}
	created, err := s.Store.CreateTarget(r.Context(), t)
	if err != nil {
		writeError(w, r, err)
		return
	}
	brought, err := s.inheritedLabels(r.Context(), created)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var made []checkView
	for _, c := range checks {
		if brought[c.Kind+"\x00"+config.CheckLabel(c.Kind, c.Settings, created.Address)] {
			continue // the folder brings this check; an own one would switch it off on this host
		}
		c.TargetID = created.ID
		saved, err := s.Store.CreateCheck(r.Context(), c)
		if err != nil {
			_ = s.Store.DiscardTarget(r.Context(), created.ID) // leave nothing half-created behind
			writeError(w, r, err)
			return
		}
		made = append(made, s.view(r.Context(), saved, created.Address))
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusCreated, map[string]any{"target": created, "checks": made})
}

// addressAllowed refuses a host the settings target.allowed_networks and target.denied_networks forbid, for every way
// to make a host. A name passes here and is judged when it is measured.
func (s *server) addressAllowed(host string) error {
	v := s.Settings.Current()
	return detect.AddressRefusal(host, v.List("target.allowed_networks"), v.List("target.denied_networks"))
}

// inheritedLabels returns kind and label of every check a new host receives from its folders.
func (s *server) inheritedLabels(ctx context.Context, host store.Target) (map[string]bool, error) {
	checks, err := s.Store.ListChecksForTarget(ctx, host.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, c := range checks {
		if c.SourceID != 0 && c.ParentID == 0 {
			out[c.Kind+"\x00"+config.CheckLabel(c.Kind, c.Settings, host.Address)] = true
		}
	}
	return out, nil
}

type cloneTargetRequest struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	ParentID *int64 `json:"parentId"`
}

// cloneTarget creates a host from an existing one with copies of its checks and alert rules. The copy lands in the
// folder of the source unless parentId says otherwise; an empty name becomes the address.
func (s *server) cloneTarget(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req cloneTargetRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	source, err := s.hostTarget(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	address, err := detect.Normalize(req.Address)
	if err == nil {
		err = s.addressAllowed(address)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	t := store.Target{ParentID: source.ParentID, Name: req.Name, Address: address}
	if req.ParentID != nil {
		t.ParentID = *req.ParentID
	}
	if strings.TrimSpace(t.Name) == "" {
		t.Name = address
	}
	own, err := s.Store.ListChecksForTarget(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	copies := 0
	for _, c := range own {
		if c.ParentID == 0 && c.SourceID == 0 {
			copies++ // the clone copies the own checks; paths and folder rows are made again
		}
	}
	if err := s.roomForChecks(r.Context(), address, copies); err != nil {
		writeError(w, r, err)
		return
	}
	host, checks, rules, err := s.Store.CloneHost(r.Context(), id, t)
	if err != nil {
		writeError(w, r, err)
		return
	}
	views := make([]checkView, 0, len(checks))
	for _, c := range checks {
		views = append(views, s.view(r.Context(), c, host.Address))
	}
	if rules == nil {
		rules = []store.AlertRule{}
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusCreated, map[string]any{"target": host, "checks": views, "rules": rules})
}

type patchTargetRequest struct {
	Name     *string `json:"name"`
	ParentID *int64  `json:"parentId"`
	// Index puts the item at this place in its folder, or in parentId when given, counted from 0.
	Index *int `json:"index"`
	// Selection sets the paths the checks of a host, or of every host in a folder, measure over; null follows the
	// folder above.
	Selection json.RawMessage `json:"selection"`
}

func (s *server) patchTarget(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req patchTargetRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if req.Index != nil {
		parent := int64(0)
		if req.ParentID != nil {
			parent = *req.ParentID
		} else if cur, err := s.Store.GetTarget(r.Context(), id); err != nil {
			writeError(w, r, err)
			return
		} else {
			parent = cur.ParentID
		}
		if err := s.Store.PlaceTarget(r.Context(), id, parent, *req.Index); err != nil {
			writeError(w, r, err)
			return
		}
	} else if req.ParentID != nil {
		if err := s.Store.MoveTarget(r.Context(), id, *req.ParentID); err != nil {
			writeError(w, r, err)
			return
		}
	}
	if req.Name != nil {
		if err := s.Store.RenameTarget(r.Context(), id, *req.Name); err != nil {
			writeError(w, r, err)
			return
		}
	}
	if set, sel, err := parseSelectionField(req.Selection); err != nil {
		writeError(w, r, err)
		return
	} else if set {
		if err := s.Store.SetTargetSelection(r.Context(), id, sel); err != nil {
			writeError(w, r, err)
			return
		}
	}
	t, err := s.Store.GetTarget(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"target": t})
}

type patchCheckRequest struct {
	StepSeconds *int            `json:"stepSeconds"`
	Enabled     *bool           `json:"enabled"`
	Settings    *map[string]any `json:"settings"`
	// Selection replaces the paths and groups the check measures over; null lets it follow host and folders.
	Selection json.RawMessage `json:"selection"`
}

// parseSelectionField reads a selection field: absent is (false, nil), null is (true, nil), an object is
// (true, selection).
func parseSelectionField(raw json.RawMessage) (bool, *store.PathSelection, error) {
	if len(raw) == 0 {
		return false, nil, nil
	}
	if string(raw) == "null" {
		return true, nil, nil
	}
	var sel store.PathSelection
	if err := json.Unmarshal(raw, &sel); err != nil {
		return false, nil, apperr.New("invalid_selection", "The places of the check could not be read.", `Send "selection" as {"paths": [1, 2], "groups": [3]}, or null to follow the host and its folders.`)
	}
	return true, &sel, nil
}

// patchCheck changes the step, the switch or the own settings of a check. Settings replace the whole set
// of own settings; an empty object makes the check follow the global settings again.
func (s *server) patchCheck(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req patchCheckRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if existing, err := s.Store.GetCheck(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	} else if existing.ParentID != 0 {
		writeError(w, r, pathRowError())
		return
	}
	if set, sel, err := parseSelectionField(req.Selection); err != nil {
		writeError(w, r, err)
		return
	} else if set {
		if sel == nil {
			err = s.Store.ClearCheckSelection(r.Context(), id)
		} else {
			err = s.Store.SetCheckSelection(r.Context(), id, *sel)
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
	}
	update := store.CheckUpdate{Enabled: req.Enabled}
	var newOwn map[string]any
	if req.StepSeconds != nil {
		step, err := s.normalizeStep(*req.StepSeconds)
		if err != nil {
			writeError(w, r, err)
			return
		}
		update.StepSeconds = &step
	}
	if req.Settings != nil {
		existing, err := s.Store.GetCheck(r.Context(), id)
		if err != nil {
			writeError(w, r, err)
			return
		}
		host, err := s.Store.GetTarget(r.Context(), existing.TargetID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		own, err := s.prepareSettings(existing.Kind, host.Address, *req.Settings, existing.Settings, true)
		if err != nil {
			writeError(w, r, err)
			return
		}
		update.Settings = &own
		newOwn = own
	}
	if req.StepSeconds != nil || req.Settings != nil {
		current, err := s.Store.GetCheck(r.Context(), id)
		if err != nil {
			writeError(w, r, err)
			return
		}
		step, own := current.StepSeconds, current.Settings
		if update.StepSeconds != nil {
			step = *update.StepSeconds
		}
		if newOwn != nil {
			own = newOwn
		}
		if err := s.checkRejectStep(current.Kind, own, step); err != nil {
			writeError(w, r, err)
			return
		}
	}
	c, err := s.Store.UpdateCheck(r.Context(), id, update)
	if err != nil {
		writeError(w, r, err)
		return
	}
	host, err := s.Store.GetTarget(r.Context(), c.TargetID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if c, err = s.Store.GetCheck(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"check": s.view(r.Context(), c, host.Address)})
}

func (s *server) deleteTarget(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.Store.DeleteTarget(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) detect(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req struct {
		Input string `json:"input"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	sg, err := detect.Suggest(r.Context(), req.Input, s.Resolver, s.Probe, s.Ports, s.Settings.Current())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sg)
}

// ---- series ----

// parseTimeParam reads a time as RFC 3339 or as a duration relative to now such as -3h.
func parseTimeParam(name, value string, def, now time.Time) (time.Time, error) {
	if value == "" {
		return def, nil
	}
	if strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") {
		if d, err := time.ParseDuration(value); err == nil {
			return now.Add(d), nil
		}
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, apperr.New("invalid_time",
			fmt.Sprintf("The value %q for %s is not a time.", value, name),
			"Use a time like 2026-12-13T10:00:00Z, or a duration relative to now like -3h.")
	}
	return t, nil
}

// seriesRange reads the range and the number of points of a graph request: from, to and max_points, with the
// settings as the values of a request that names none.
func (s *server) seriesRange(r *http.Request, vals config.Values) (from, to time.Time, maxPoints int, err error) {
	now := s.Now().UTC()
	q := r.URL.Query()
	if to, err = parseTimeParam("to", q.Get("to"), now, now); err != nil {
		return from, to, 0, err
	}
	if from, err = parseTimeParam("from", q.Get("from"), to.Add(-vals.Duration("graph.default_range_hours")), now); err != nil {
		return from, to, 0, err
	}
	if !from.Before(to) {
		return from, to, 0, apperr.New("invalid_range", "The start of the range (from) must lie before its end (to).", "Swap the two values or choose a longer range.")
	}
	maxPoints = vals.Int("graph.default_points")
	if v := q.Get("max_points"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return from, to, 0, apperr.New("invalid_max_points", fmt.Sprintf("The value %q for max_points is not a positive whole number.", v), "Pass a number such as 800.")
		}
		maxPoints = n
	}
	if limit := vals.Int("api.max_series_points"); maxPoints > limit {
		maxPoints = limit
	}
	return from, to, maxPoints, nil
}

// seriesMany answers the graphs of several checks in one request, for a page that shows many small graphs. A
// check that does not exist is left out, so one that was deleted a moment ago does not cost the other graphs.
func (s *server) seriesMany(w http.ResponseWriter, r *http.Request, _ auth.User) {
	vals := s.Settings.Current()
	raw := strings.TrimSpace(r.URL.Query().Get("checks"))
	if raw == "" {
		writeError(w, r, apperr.New("checks_missing", "The request names no checks.", "Pass the numbers of the checks separated by commas, for example checks=4,7,9."))
		return
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id < 1 {
			writeError(w, r, apperr.New("invalid_checks_list", fmt.Sprintf("The value %q in checks is not the number of a check.", part), "Pass the numbers of the checks separated by commas, for example checks=4,7,9."))
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if limit := vals.Int("api.max_series_checks"); len(ids) > limit {
		writeError(w, r, apperr.New("too_many_series",
			fmt.Sprintf("The request names %d checks; one request may name %d (setting api.max_series_checks).", len(ids), limit),
			"Ask for the checks in several requests, or raise the setting api.max_series_checks."))
		return
	}
	from, to, maxPoints, err := s.seriesRange(r, vals)
	if err != nil {
		writeError(w, r, err)
		return
	}
	checks, err := s.Store.ListChecks(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	targetOf := make(map[int64]int64, len(checks))
	for _, c := range checks {
		targetOf[c.ID] = c.TargetID
	}
	list := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		target, ok := targetOf[id]
		if !ok {
			continue
		}
		series, err := s.Store.Series(r.Context(), id, from, to, maxPoints)
		if err != nil {
			writeError(w, r, err)
			return
		}
		roundPoints(series.Points)
		list = append(list, map[string]any{"checkId": id, "targetId": target, "bucketSeconds": series.BucketSeconds, "points": series.Points})
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "series": list})
}

func (s *server) series(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	t, err := s.Store.GetTarget(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if t.Kind != store.KindHost {
		writeError(w, r, apperr.New("target_not_host", fmt.Sprintf("%q is a folder; graphs exist for hosts.", t.Name), "Open a host inside the folder."))
		return
	}
	checks, err := s.Store.ListChecks(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	var chosen *store.Check
	if raw := r.URL.Query().Get("check"); raw != "" {
		want, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || want < 1 {
			writeError(w, r, apperr.New("invalid_check", fmt.Sprintf("The value %q for check is not the number of a check.", raw), "Pass the number of a check of this host."))
			return
		}
		for i := range checks {
			if checks[i].ID == want && checks[i].TargetID == id {
				chosen = &checks[i]
			}
		}
		if chosen == nil {
			writeError(w, r, apperr.New("check_not_found", fmt.Sprintf("The host %q has no check with the number %d.", t.Name, want), "Open the host again to see its checks."))
			return
		}
	}
	for i := range checks {
		if chosen == nil && checks[i].TargetID == id && checks[i].Enabled && checks[i].ParentID == 0 {
			chosen = &checks[i]
		}
	}
	if chosen == nil {
		writeError(w, r, apperr.New("no_check", fmt.Sprintf("The host %q has no active check.", t.Name), "Add a check to the host or enable it."))
		return
	}

	vals := s.Settings.Current()
	from, to, maxPoints, err := s.seriesRange(r, vals)
	if err != nil {
		writeError(w, r, err)
		return
	}

	series, err := s.Store.Series(r.Context(), chosen.ID, from, to, maxPoints)
	if err != nil {
		writeError(w, r, err)
		return
	}
	roundPoints(series.Points)
	lastErr, _ := s.Scheduler.LastError(chosen.ID)
	// A path row measures with the kind, settings and step of its check and the source address of its path.
	described, pathID := *chosen, store.ServerPathID
	if chosen.ParentID != 0 {
		pathID = chosen.PathID
		for _, c := range checks {
			if c.ID == chosen.ParentID {
				described = c
			}
		}
	}
	path, err := s.Store.GetPath(r.Context(), pathID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	step := described.StepSeconds
	if step <= 0 {
		step = vals.Int("check.step_seconds")
	}
	probe := probeView(described, vals, step, t.Address)
	if path.SourceAddress != "" {
		probe["sourceAddress"] = path.SourceAddress
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"targetId": id, "checkId": chosen.ID, "bucketSeconds": series.BucketSeconds,
		"from": from, "to": to, "points": series.Points, "lastError": lastErr, "path": path.Name,
		"notice": s.noticeOf(*chosen, path.Kind),
		// What the check measures, for the legend under the graph: "20 ICMP echo pings every 30 s".
		"probe": probe,
	})
}

// roundPoints cuts the times to microseconds and the loss to thousandths of a percent.
func roundPoints(points []store.Point) {
	for i := range points {
		p := &points[i]
		p.Loss = rounded(p.Loss, 5)
		if p.Median != nil {
			m := rounded(*p.Median, 3)
			p.Median = &m
		}
		for j, v := range p.Ranks {
			p.Ranks[j] = rounded(v, 3)
		}
	}
}

// probeView describes what a check measures: its own settings where it has them, the global ones otherwise.
func probeView(c store.Check, vals config.Values, step int, address string) map[string]any {
	if c.Kind != "icmp" {
		count := 0
		switch c.Kind {
		case "tcp":
			count = config.ResolveTCP(c.Settings, vals).Count
		case "http":
			count = config.ResolveHTTP(c.Settings, vals).Count
		case "dns":
			count = config.ResolveDNS(c.Settings, vals).Count
		case "imap", "jmap", "pop3", "smtp", "ftp", "ssh", "sftp", "redis", "postgres", "mysql", "ldap":
			count = config.ResolveMail(c.Kind, c.Settings, vals).Count
		case "ntp":
			count = config.ResolveNTP(c.Settings, vals).Count
		case "tls":
			count = config.ResolveTLS(c.Settings, vals).Count
		case "socket":
			count = config.ResolveSocket(c.Settings, vals).Count
		}
		view := map[string]any{
			"kind": c.Kind, "count": count, "stepSeconds": step, "label": config.CheckLabel(c.Kind, c.Settings, address),
		}
		if config.IsLoginKind(c.Kind) {
			view["depth"] = config.ResolveMail(c.Kind, c.Settings, vals).Depth
		}
		return view
	}
	eff := config.ParseCheckSettings(c.Settings).Resolve(vals)
	version := "auto"
	if eff.IPVersion != 0 {
		version = strconv.Itoa(eff.IPVersion)
	}
	return map[string]any{
		"kind": c.Kind, "count": eff.Count, "stepSeconds": step,
		"packetSize": eff.PacketSize, "ipVersion": version, "sourceAddress": eff.SourceAddress,
	}
}

// ---- settings ----

func (s *server) listSettings(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	items := s.Settings.Items()
	views := make([]settingView, 0, len(items))
	for _, it := range items {
		views = append(views, viewSetting(it))
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": views, "problems": s.Settings.Problems()})
}

func (s *server) itemFor(key string) (any, bool) {
	for _, it := range s.Settings.Items() {
		if it.Key == key {
			return viewSetting(it), true
		}
	}
	return nil, false
}

func (s *server) putSetting(w http.ResponseWriter, r *http.Request, _ auth.User) {
	key := r.PathValue("key")
	var req struct {
		Value string `json:"value"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.Settings.Set(r.Context(), key, req.Value); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	item, _ := s.itemFor(key)
	writeJSON(w, http.StatusOK, item)
}

func (s *server) resetSetting(w http.ResponseWriter, r *http.Request, _ auth.User) {
	key := r.PathValue("key")
	if err := s.Settings.Reset(r.Context(), key); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	item, _ := s.itemFor(key)
	writeJSON(w, http.StatusOK, item)
}
