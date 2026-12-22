package api

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"sort"
	"strings"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/auth"
	"github.com/brightcolor/spng/internal/detect"
	"github.com/brightcolor/spng/internal/status"
	"github.com/brightcolor/spng/internal/store"
)

// pathView is a path with the number of checks that measure over it.
type pathView struct {
	store.Path
	Usage int `json:"usage"`
	// Warning says that the source address does not belong to this machine at the moment.
	Warning *notice `json:"warning,omitempty"`
}

// pathState is one path of a check as the interface shows it: its row, whether it measures and why not.
type pathState struct {
	PathID  int64  `json:"pathId"`
	Name    string `json:"name"`
	CheckID int64  `json:"checkId"`
	Enabled bool   `json:"enabled"`
	Note    string `json:"note,omitempty"`
	// Notice says what is wrong around the latest round although it ran, for example that the name server is silent.
	Notice string `json:"notice,omitempty"`
	// Status says how the row is doing right now. Only the list of targets fills it.
	Status *status.Status `json:"status,omitempty"`
}

// pathContext holds what the views of checks need to name their paths and folders.
type pathContext struct {
	paths     map[int64]store.Path
	groups    []store.PathGroup
	rows      map[int64][]store.Check // parent → path rows
	checks    map[int64]store.Check
	targets   map[int64]store.Target
	effective map[int64]*store.PathSelection // check on a host → the selection it measures over
}

// within reports whether target id lies below the folder.
func (pc pathContext) within(id, folder int64) bool {
	seen := map[int64]bool{}
	for cur := pc.targets[id].ParentID; cur != 0 && !seen[cur]; cur = pc.targets[cur].ParentID {
		if cur == folder {
			return true
		}
		seen[cur] = true
	}
	return false
}

// folderSelection is the selection a check on a folder hands down: its own, else the one of the folder or the
// nearest folder above that has one.
func (pc pathContext) folderSelection(c store.Check) *store.PathSelection {
	if c.Selection != nil {
		return c.Selection
	}
	seen := map[int64]bool{}
	for cur := c.TargetID; cur != 0 && !seen[cur]; cur = pc.targets[cur].ParentID {
		if sel := pc.targets[cur].Selection; sel != nil {
			return sel
		}
		seen[cur] = true
	}
	return nil
}

func (s *server) loadPathContext(ctx context.Context, checks []store.Check) (pathContext, error) {
	paths, err := s.Store.ListPaths(ctx)
	if err != nil {
		return pathContext{}, err
	}
	groups, err := s.Store.ListPathGroups(ctx)
	if err != nil {
		return pathContext{}, err
	}
	if checks == nil {
		if checks, err = s.Store.ListChecks(ctx); err != nil {
			return pathContext{}, err
		}
	}
	targets, err := s.Store.ListTargets(ctx)
	if err != nil {
		return pathContext{}, err
	}
	pc := pathContext{paths: map[int64]store.Path{}, groups: groups, rows: map[int64][]store.Check{},
		checks: map[int64]store.Check{}, targets: map[int64]store.Target{}, effective: store.EffectiveSelections(checks, targets)}
	for _, p := range paths {
		pc.paths[p.ID] = p
	}
	for _, t := range targets {
		pc.targets[t.ID] = t
	}
	for _, c := range checks {
		pc.checks[c.ID] = c
		if c.ParentID != 0 {
			pc.rows[c.ParentID] = append(pc.rows[c.ParentID], c)
		}
	}
	return pc, nil
}

// statesOf lists the paths a check measures over: the path Server first when chosen, then the switched-on path
// rows by the name of their path.
func (s *server) statesOf(c store.Check, pc pathContext) []pathState {
	out := []pathState{}
	if sel, onHost := pc.effective[c.ID]; !onHost {
		return out // a check on a folder measures nothing itself
	} else if store.ServerSelected(sel, pc.groups) {
		note, _ := s.Scheduler.LastError(c.ID)
		out = append(out, pathState{PathID: store.ServerPathID, Name: pc.paths[store.ServerPathID].Name, CheckID: c.ID, Enabled: c.Enabled, Note: note, Notice: s.Scheduler.Hints(c.ID).Notice})
	}
	var rows []pathState
	for _, row := range pc.rows[c.ID] {
		if !row.Enabled {
			continue
		}
		note, _ := s.Scheduler.LastError(row.ID)
		if p := pc.paths[row.PathID]; p.Kind == store.PathAgent {
			note = ""
			if s.Agents != nil {
				note = s.agentNote(row, p, s.Now())
			}
		}
		notice := s.noticeOf(row, pc.paths[row.PathID].Kind)
		rows = append(rows, pathState{PathID: row.PathID, Name: pc.paths[row.PathID].Name, CheckID: row.ID, Enabled: c.Enabled, Note: note, Notice: notice})
	}
	sort.Slice(rows, func(i, j int) bool { return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name) })
	return append(out, rows...)
}

// noticeOf says what is wrong around the latest round of a row although it ran, from the place that measures it.
func (s *server) noticeOf(row store.Check, kind string) string {
	if kind != store.PathAgent {
		return s.Scheduler.Hints(row.ID).Notice
	}
	if s.Agents == nil {
		return ""
	}
	return s.Agents.Notice(row.ID)
}

func (s *server) listPaths(w http.ResponseWriter, r *http.Request, _ auth.User) {
	paths, err := s.Store.ListPaths(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	views := make([]pathView, 0, len(paths))
	for _, p := range paths {
		n, err := s.Store.PathUsage(r.Context(), p.ID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		views = append(views, viewPath(p, n))
	}
	groups, err := s.Store.ListPathGroups(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	if groups == nil {
		groups = []store.PathGroup{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"paths": views, "groups": groups})
}

// sourceAddress checks the source address of a path: empty or an IP address of this machine.
func sourceAddress(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if _, err := netip.ParseAddr(v); err != nil {
		return "", apperr.New("invalid_source_address", fmt.Sprintf("%q is not an IP address.", v),
			"Enter an IPv4 or IPv6 address of this machine, for example 192.0.2.10, or leave the field empty.")
	}
	return v, nil
}

type pathRequest struct {
	Name             *string `json:"name"`
	Kind             *string `json:"kind"`
	SourceAddress    *string `json:"sourceAddress"`
	AllowCredentials *bool   `json:"allowCredentials"`
}

var errAgentSource = apperr.New("invalid_source_address", "A satellite leaves from its own address and takes no source address.",
	"Leave the source address empty, or add an uplink for another connection of this server.")

func (s *server) createPath(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req pathRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	p := store.Path{Kind: store.PathServer}
	if req.Name != nil {
		p.Name = *req.Name
	}
	if req.Kind != nil {
		p.Kind = *req.Kind
	}
	if p.Kind == store.PathAgent && req.SourceAddress != nil && strings.TrimSpace(*req.SourceAddress) != "" {
		writeError(w, r, errAgentSource)
		return
	}
	if req.SourceAddress != nil {
		src, err := sourceAddress(*req.SourceAddress)
		if err != nil {
			writeError(w, r, err)
			return
		}
		p.SourceAddress = src
	}
	made, err := s.Store.CreatePath(r.Context(), p)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if made.Kind == store.PathAgent {
		if req.AllowCredentials != nil && *req.AllowCredentials {
			if err := s.Store.SetAgentCredentials(r.Context(), made.ID, true); err != nil {
				writeError(w, r, err)
				return
			}
		}
		token, err := s.Store.IssueAgentToken(r.Context(), made.ID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		made, _ = s.Store.GetPath(r.Context(), made.ID)
		writeJSON(w, http.StatusCreated, map[string]any{"path": pathView{Path: made}, "token": token, "setup": s.setupFor(r, token)})
		return
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusCreated, map[string]any{"path": viewPath(made, 0)})
}

func (s *server) patchPath(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req pathRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	p, err := s.Store.GetPath(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if req.Name != nil {
		p.Name = *req.Name
	}
	if req.AllowCredentials != nil {
		if err := s.Store.SetAgentCredentials(r.Context(), id, *req.AllowCredentials); err != nil {
			writeError(w, r, err)
			return
		}
	}
	if p.Kind == store.PathAgent && req.SourceAddress != nil && strings.TrimSpace(*req.SourceAddress) != "" {
		writeError(w, r, errAgentSource)
		return
	}
	if req.SourceAddress != nil {
		if p.SourceAddress, err = sourceAddress(*req.SourceAddress); err != nil {
			writeError(w, r, err)
			return
		}
	}
	if err := s.Store.UpdatePath(r.Context(), p); err != nil {
		writeError(w, r, err)
		return
	}
	p, _ = s.Store.GetPath(r.Context(), id)
	n, _ := s.Store.PathUsage(r.Context(), id)
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"path": viewPath(p, n)})
}

// deletePath removes a path. A path that still measures checks is deleted only with ?confirm=true, because its
// measurements go with it.
func (s *server) deletePath(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	p, err := s.Store.GetPath(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if id != store.ServerPathID && r.URL.Query().Get("confirm") != "true" {
		n, err := s.Store.PathUsage(r.Context(), id)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if n > 0 {
			writeError(w, r, apperr.New("path_in_use", fmt.Sprintf("The place %s measures %d checks.", p.Name, n),
				"Delete it again with ?confirm=true to delete these measurements too."))
			return
		}
	}
	if err := s.Store.DeletePath(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

type pathTestRequest struct {
	SourceAddress string `json:"sourceAddress"`
	Address       string `json:"address"`
}

// testPath measures one ping round from the source address of a path, so a new uplink can be tried before it is
// saved. Without an address it measures the address of the setting uplink.test_address.
func (s *server) testPath(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req pathTestRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	src, err := sourceAddress(req.SourceAddress)
	if err != nil {
		writeError(w, r, err)
		return
	}
	address := strings.TrimSpace(req.Address)
	if address == "" {
		address = s.Settings.Current().String("uplink.test_address")
	}
	if address, err = detect.Normalize(address); err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.Scheduler.TestFrom(r.Context(), "icmp", address, nil, src)
	if err != nil {
		writeError(w, r, err)
		return
	}
	rtts := res.RTTs
	if rtts == nil {
		rtts = []float64{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
		"address": address, "sent": res.Sent, "rtts": rtts, "lossPercent": math.Round(res.LossPercent*10) / 10, "note": res.Note,
	}})
}

func (s *server) listPathGroups(w http.ResponseWriter, r *http.Request, _ auth.User) {
	groups, err := s.Store.ListPathGroups(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	if groups == nil {
		groups = []store.PathGroup{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

type pathGroupRequest struct {
	Name    *string  `json:"name"`
	Members *[]int64 `json:"members"`
}

func (s *server) createPathGroup(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req pathGroupRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	g := store.PathGroup{}
	if req.Name != nil {
		g.Name = *req.Name
	}
	if req.Members != nil {
		g.Members = *req.Members
	}
	made, err := s.Store.CreatePathGroup(r.Context(), g)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusCreated, map[string]any{"group": made})
}

func (s *server) patchPathGroup(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req pathGroupRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	groups, err := s.Store.ListPathGroups(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	var g *store.PathGroup
	for i := range groups {
		if groups[i].ID == id {
			g = &groups[i]
		}
	}
	if g == nil {
		writeError(w, r, apperr.New("path_group_not_found", fmt.Sprintf("There is no group with the number %d.", id), "Reload the page; the group may have been deleted."))
		return
	}
	if req.Name != nil {
		g.Name = *req.Name
	}
	if req.Members != nil {
		g.Members = *req.Members
	}
	if err := s.Store.UpdatePathGroup(r.Context(), *g); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"group": g})
}

func (s *server) deletePathGroup(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.Store.DeletePathGroup(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// pathRowError refuses a change of a path row: it follows its check.
func pathRowError() error {
	return apperr.New("path_check_readonly", "This row belongs to a place of another check.", "Change the check it belongs to.")
}
