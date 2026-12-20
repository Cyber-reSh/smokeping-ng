package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// ServerPathID is the built-in path: the server itself, without an own source address unless one is set.
const ServerPathID int64 = 1

// Path kinds.
const (
	PathServer = "server"
	PathAgent  = "agent"
)

// Path is one way a check measures its host: from the server (optionally with its own source address, that is over
// one uplink) or from an agent at another place.
type Path struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	Kind          string    `json:"kind"`
	SourceAddress string    `json:"sourceAddress"`
	CreatedAt     time.Time `json:"createdAt"`

	// The fields below belong to agents. The hash of the token never leaves the store.
	HasToken         bool      `json:"hasToken,omitempty"`
	AllowCredentials bool      `json:"allowCredentials,omitempty"`
	LastSeen         time.Time `json:"lastSeen,omitzero"`
	AgentVersion     string    `json:"agentVersion,omitempty"`
	AgentProblem     string    `json:"agentProblem,omitempty"`
	Offline          bool      `json:"offline,omitempty"`
}

const pathColumns = "id, name, kind, source_address, created_at, token_hash <> '', allow_credentials, last_seen, agent_version, agent_problem, offline"

func scanPath(row rowScanner) (Path, error) {
	var p Path
	var at, seen int64
	if err := row.Scan(&p.ID, &p.Name, &p.Kind, &p.SourceAddress, &at, &p.HasToken, &p.AllowCredentials, &seen, &p.AgentVersion, &p.AgentProblem, &p.Offline); err != nil {
		return Path{}, err
	}
	p.CreatedAt = time.UnixMilli(at).UTC()
	if seen > 0 {
		p.LastSeen = time.UnixMilli(seen).UTC()
	}
	return p, nil
}

// PathGroup bundles paths; a check that chooses the group measures over every member, new members included.
type PathGroup struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Members []int64 `json:"members"`
}

// PathSelection is what a check measures over: single paths and groups.
type PathSelection struct {
	Paths  []int64 `json:"paths"`
	Groups []int64 `json:"groups"`
}

func pathNotFound(id int64) error {
	return apperr.New("path_not_found", fmt.Sprintf("There is no path with the number %d.", id), "Reload the page; the path may have been deleted.")
}

func groupNotFound(id int64) error {
	return apperr.New("path_group_not_found", fmt.Sprintf("There is no path group with the number %d.", id), "Reload the page; the group may have been deleted.")
}

func selectionText(sel *PathSelection) (string, error) {
	if sel == nil {
		return "", nil
	}
	b, err := json.Marshal(PathSelection{Paths: orEmpty(sel.Paths), Groups: orEmpty(sel.Groups)})
	return string(b), err
}

func orEmpty(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// ListPaths returns every path, the path Server first.
func (s *Store) ListPaths(ctx context.Context) ([]Path, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+pathColumns+" FROM paths ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Path
	for rows.Next() {
		p, err := scanPath(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPath returns one path.
func (s *Store) GetPath(ctx context.Context, id int64) (Path, error) {
	p, err := scanPath(s.db.QueryRowContext(ctx, "SELECT "+pathColumns+" FROM paths WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Path{}, pathNotFound(id)
	}
	return p, err
}

func validPathKind(kind string) error {
	if kind != PathServer && kind != PathAgent {
		return apperr.New("invalid_path_kind", fmt.Sprintf("The path kind %q is unknown.", kind), "Use server or agent.")
	}
	return nil
}

// CreatePath adds a path.
func (s *Store) CreatePath(ctx context.Context, p Path) (Path, error) {
	name, err := cleanName(p.Name)
	if err != nil {
		return Path{}, err
	}
	if err := validPathKind(p.Kind); err != nil {
		return Path{}, err
	}
	p.Name, p.SourceAddress = name, strings.TrimSpace(p.SourceAddress)
	p.CreatedAt = time.Now().UTC().Truncate(time.Millisecond)
	res, err := s.db.ExecContext(ctx, "INSERT INTO paths (name, kind, source_address, created_at) VALUES (?, ?, ?, ?)",
		p.Name, p.Kind, p.SourceAddress, p.CreatedAt.UnixMilli())
	if isUnique(err) {
		return Path{}, duplicateName(p.Name)
	}
	if err != nil {
		return Path{}, err
	}
	p.ID, _ = res.LastInsertId()
	return p, nil
}

// UpdatePath changes name and source address of a path; its kind stays.
func (s *Store) UpdatePath(ctx context.Context, p Path) error {
	name, err := cleanName(p.Name)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, "UPDATE paths SET name = ?, source_address = ? WHERE id = ?", name, strings.TrimSpace(p.SourceAddress), p.ID)
	if isUnique(err) {
		return duplicateName(name)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return pathNotFound(p.ID)
	}
	return nil
}

// PathUsage counts the enabled rows that measure over a path. For the path Server it counts the checks.
func (s *Store) PathUsage(ctx context.Context, id int64) (int, error) {
	var n int
	q := "SELECT COUNT(*) FROM live_checks WHERE path_id = ? AND parent_id IS NOT NULL AND enabled = 1"
	if id == ServerPathID {
		q = "SELECT COUNT(*) FROM live_checks WHERE parent_id IS NULL"
	}
	err := s.db.QueryRowContext(ctx, q, id).Scan(&n)
	return n, err
}

// DeletePath removes a path, its rows with their measurements, and its place in groups and selections.
func (s *Store) DeletePath(ctx context.Context, id int64) error {
	if id == ServerPathID {
		return apperr.New("path_builtin", "The path Server belongs to Smokeping-ng and cannot be deleted.", "Rename it or stop using it in the checks.")
	}
	if _, err := s.GetPath(ctx, id); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM checks WHERE path_id = ? AND parent_id IS NOT NULL", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM paths WHERE id = ?", id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := s.dropFromSelections(ctx, func(sel *PathSelection) { sel.Paths = without(sel.Paths, id) }); err != nil {
		return err
	}
	return s.SyncChecks(ctx)
}

// ListPathGroups returns every group with its members.
func (s *Store) ListPathGroups(ctx context.Context) ([]PathGroup, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name FROM path_groups ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	var out []PathGroup
	for rows.Next() {
		var g PathGroup
		if err := rows.Scan(&g.ID, &g.Name); err != nil {
			rows.Close()
			return nil, err
		}
		g.Members = []int64{}
		out = append(out, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	members, err := s.db.QueryContext(ctx, "SELECT group_id, path_id FROM path_group_members ORDER BY path_id")
	if err != nil {
		return nil, err
	}
	defer members.Close()
	index := map[int64]int{}
	for i, g := range out {
		index[g.ID] = i
	}
	for members.Next() {
		var gid, pid int64
		if err := members.Scan(&gid, &pid); err != nil {
			return nil, err
		}
		if i, ok := index[gid]; ok {
			out[i].Members = append(out[i].Members, pid)
		}
	}
	return out, members.Err()
}

func (s *Store) requirePaths(ctx context.Context, ids []int64) error {
	for _, id := range ids {
		if _, err := s.GetPath(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) writeMembers(ctx context.Context, tx *sql.Tx, group int64, members []int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM path_group_members WHERE group_id = ?", group); err != nil {
		return err
	}
	for _, m := range members {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO path_group_members (group_id, path_id) VALUES (?, ?)", group, m); err != nil {
			return err
		}
	}
	return nil
}

// CreatePathGroup adds a group with its members.
func (s *Store) CreatePathGroup(ctx context.Context, g PathGroup) (PathGroup, error) {
	name, err := cleanName(g.Name)
	if err != nil {
		return PathGroup{}, err
	}
	if err := s.requirePaths(ctx, g.Members); err != nil {
		return PathGroup{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PathGroup{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "INSERT INTO path_groups (name, created_at) VALUES (?, ?)", name, time.Now().UnixMilli())
	if isUnique(err) {
		return PathGroup{}, duplicateName(name)
	}
	if err != nil {
		return PathGroup{}, err
	}
	g.ID, _ = res.LastInsertId()
	g.Name, g.Members = name, orEmpty(g.Members)
	if err := s.writeMembers(ctx, tx, g.ID, g.Members); err != nil {
		return PathGroup{}, err
	}
	if err := tx.Commit(); err != nil {
		return PathGroup{}, err
	}
	return g, s.SyncChecks(ctx)
}

// UpdatePathGroup replaces name and members of a group; every check that chose the group follows.
func (s *Store) UpdatePathGroup(ctx context.Context, g PathGroup) error {
	name, err := cleanName(g.Name)
	if err != nil {
		return err
	}
	if err := s.requirePaths(ctx, g.Members); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE path_groups SET name = ? WHERE id = ?", name, g.ID)
	if isUnique(err) {
		return duplicateName(name)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return groupNotFound(g.ID)
	}
	if err := s.writeMembers(ctx, tx, g.ID, g.Members); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.SyncChecks(ctx)
}

// DeletePathGroup removes a group; checks that chose it keep their single paths.
func (s *Store) DeletePathGroup(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM path_groups WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return groupNotFound(id)
	}
	if err := s.dropFromSelections(ctx, func(sel *PathSelection) { sel.Groups = without(sel.Groups, id) }); err != nil {
		return err
	}
	return s.SyncChecks(ctx)
}

func without(ids []int64, id int64) []int64 {
	out := ids[:0:0]
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

// dropFromSelections rewrites every stored selection with change, those of items in the trash as well, so that a
// restored item never chooses a path or group that is gone.
func (s *Store) dropFromSelections(ctx context.Context, change func(*PathSelection)) error {
	for _, table := range []string{"checks", "targets"} {
		stored, err := s.storedSelections(ctx, table)
		if err != nil {
			return err
		}
		for id, sel := range stored {
			change(sel)
			text, err := selectionText(sel)
			if err != nil {
				return err
			}
			if _, err := s.db.ExecContext(ctx, "UPDATE "+table+" SET selection = ? WHERE id = ?", text, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// storedSelections returns the own selection of every row of table that has one.
func (s *Store) storedSelections(ctx context.Context, table string) (map[int64]*PathSelection, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, selection FROM "+table+" WHERE selection != ''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*PathSelection{}
	for rows.Next() {
		var id int64
		var text string
		if err := rows.Scan(&id, &text); err != nil {
			return nil, err
		}
		sel, err := parseSelection(text)
		if err != nil {
			return nil, fmt.Errorf("item %d has an unreadable path selection: %w", id, err)
		}
		if sel != nil {
			out[id] = sel
		}
	}
	return out, rows.Err()
}

// SetCheckSelection stores the paths and groups a check measures over and makes its path rows match.
func (s *Store) SetCheckSelection(ctx context.Context, checkID int64, sel PathSelection) error {
	return s.storeCheckSelection(ctx, checkID, &sel)
}

// ClearCheckSelection lets a check follow the paths of its host and folders again.
func (s *Store) ClearCheckSelection(ctx context.Context, checkID int64) error {
	return s.storeCheckSelection(ctx, checkID, nil)
}

func (s *Store) storeCheckSelection(ctx context.Context, checkID int64, sel *PathSelection) error {
	c, err := s.GetCheck(ctx, checkID)
	if err != nil {
		return err
	}
	if c.ParentID != 0 {
		return apperr.New("path_check_readonly", "This row belongs to a path of another check.", "Change the check it belongs to.")
	}
	if c.SourceID != 0 {
		return s.inheritedError(ctx, c, "Choose its paths at the folder %s.")
	}
	if sel != nil {
		if err := s.validSelection(ctx, *sel); err != nil {
			return err
		}
	}
	text, err := selectionText(sel)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE checks SET selection = ? WHERE id = ?", text, checkID); err != nil {
		return err
	}
	return s.SyncChecks(ctx)
}

// validSelection makes sure every path and group of sel exists.
func (s *Store) validSelection(ctx context.Context, sel PathSelection) error {
	if err := s.requirePaths(ctx, sel.Paths); err != nil {
		return err
	}
	groups, err := s.ListPathGroups(ctx)
	if err != nil {
		return err
	}
	for _, id := range sel.Groups {
		if !hasGroup(groups, id) {
			return groupNotFound(id)
		}
	}
	return nil
}

func hasGroup(groups []PathGroup, id int64) bool {
	for _, g := range groups {
		if g.ID == id {
			return true
		}
	}
	return false
}

// SelectedPaths returns the paths a selection measures over, single paths and group members together, sorted.
// A nil selection is the path Server.
func SelectedPaths(sel *PathSelection, groups []PathGroup) []int64 {
	if sel == nil {
		return []int64{ServerPathID}
	}
	set := map[int64]bool{}
	for _, id := range sel.Paths {
		set[id] = true
	}
	for _, g := range groups {
		for _, chosen := range sel.Groups {
			if g.ID == chosen {
				for _, m := range g.Members {
					set[m] = true
				}
			}
		}
	}
	out := make([]int64, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ServerSelected reports whether a selection measures from the server itself.
func ServerSelected(sel *PathSelection, groups []PathGroup) bool {
	for _, id := range SelectedPaths(sel, groups) {
		if id == ServerPathID {
			return true
		}
	}
	return false
}

// syncPathRows makes the path rows of every check on a host match its effective selection: a missing row is
// created, a row of a path that is no longer chosen is switched off and keeps its measurements, a chosen one is
// switched on.
func (s *Store) syncPathRows(ctx context.Context) error {
	s.pathSync.Lock()
	defer s.pathSync.Unlock()
	all, err := s.ListChecks(ctx)
	if err != nil {
		return err
	}
	targets, err := s.ListTargets(ctx)
	if err != nil {
		return err
	}
	effective := EffectiveSelections(all, targets)
	groups, err := s.ListPathGroups(ctx)
	if err != nil {
		return err
	}
	rows := map[int64]map[int64]Check{} // parent → path → row
	for _, c := range all {
		if c.ParentID != 0 {
			if rows[c.ParentID] == nil {
				rows[c.ParentID] = map[int64]Check{}
			}
			rows[c.ParentID][c.PathID] = c
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range all {
		sel, onHost := effective[c.ID]
		if c.ParentID != 0 || !onHost {
			continue
		}
		wanted := map[int64]bool{}
		for _, id := range SelectedPaths(sel, groups) {
			if id != ServerPathID {
				wanted[id] = true
			}
		}
		for id := range wanted {
			if row, ok := rows[c.ID][id]; ok {
				if !row.Enabled {
					if _, err := tx.ExecContext(ctx, "UPDATE checks SET enabled = 1 WHERE id = ?", row.ID); err != nil {
						return err
					}
				}
				continue
			}
			if _, err := tx.ExecContext(ctx,
				"INSERT INTO checks (target_id, kind, step_seconds, enabled, settings, parent_id, path_id) VALUES (?, ?, 0, 1, '{}', ?, ?)",
				c.TargetID, c.Kind, c.ID, id); err != nil {
				return err
			}
		}
		for id, row := range rows[c.ID] {
			if !wanted[id] && row.Enabled {
				if _, err := tx.ExecContext(ctx, "UPDATE checks SET enabled = 0 WHERE id = ?", row.ID); err != nil {
					return err
				}
			}
		}
	}
	return tx.Commit()
}
