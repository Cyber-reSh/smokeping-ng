package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
)

// A check on a folder is a template: it measures nothing itself, and every host in the folder, also in subfolders,
// gets a row that copies its kind, step and settings (SourceID). The row holds the measurements of that host, so
// scheduler, alarms and graphs treat it like an own check. A host keeps its own check of the same kind and label,
// and a nearer folder wins over a farther one.

// SyncChecks brings every derived row in line with what it is derived from: first the inherited rows of the hosts,
// then the path rows of every check.
func (s *Store) SyncChecks(ctx context.Context) error {
	if err := s.syncInherited(ctx); err != nil {
		return err
	}
	return s.syncPathRows(ctx)
}

// ancestors returns the folders above a target, the nearest first.
func ancestors(id int64, byID map[int64]Target) []Target {
	var out []Target
	seen := map[int64]bool{}
	for cur := byID[id].ParentID; cur != 0 && !seen[cur]; cur = byID[cur].ParentID {
		seen[cur] = true
		t, ok := byID[cur]
		if !ok {
			break
		}
		out = append(out, t)
	}
	return out
}

// EffectiveSelections returns the selection every check on a host measures over: its own (for an inherited row, the
// one of its folder check), else the one of the host, else the one of the nearest folder that has one. A nil value
// stands for the path Server. Checks on folders and path rows are left out.
func EffectiveSelections(checks []Check, targets []Target) map[int64]*PathSelection {
	byID := make(map[int64]Target, len(targets))
	for _, t := range targets {
		byID[t.ID] = t
	}
	checkByID := make(map[int64]Check, len(checks))
	for _, c := range checks {
		checkByID[c.ID] = c
	}
	out := map[int64]*PathSelection{}
	for _, c := range checks {
		host, ok := byID[c.TargetID]
		if c.ParentID != 0 || !ok || host.Kind != KindHost {
			continue
		}
		sel := c.Selection
		if c.SourceID != 0 {
			sel = nil
			if source, ok := checkByID[c.SourceID]; ok {
				sel = source.Selection
			}
		}
		if sel == nil {
			sel = host.Selection
		}
		if sel == nil {
			for _, f := range ancestors(host.ID, byID) {
				if f.Selection != nil {
					sel = f.Selection
					break
				}
			}
		}
		out[c.ID] = sel
	}
	return out
}

// labelKey tells two checks of one host apart the way the interface names them: kind and label.
func labelKey(c Check, address string) string {
	return c.Kind + "\x00" + config.CheckLabel(c.Kind, c.Settings, address)
}

// syncInherited creates, updates and switches the inherited rows of every host.
func (s *Store) syncInherited(ctx context.Context) error {
	checks, err := s.ListChecks(ctx)
	if err != nil {
		return err
	}
	targets, err := s.ListTargets(ctx)
	if err != nil {
		return err
	}
	byID := make(map[int64]Target, len(targets))
	for _, t := range targets {
		byID[t.ID] = t
	}
	templates := map[int64][]Check{} // folder → its checks
	own := map[int64][]Check{}       // host → its own checks
	rows := map[int64]map[int64]Check{}
	for _, c := range checks {
		t, ok := byID[c.TargetID]
		if c.ParentID != 0 || !ok {
			continue
		}
		switch {
		case t.Kind == KindFolder:
			templates[t.ID] = append(templates[t.ID], c)
		case c.SourceID != 0:
			if rows[t.ID] == nil {
				rows[t.ID] = map[int64]Check{}
			}
			rows[t.ID][c.SourceID] = c
		default:
			own[t.ID] = append(own[t.ID], c)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, host := range targets {
		if host.Kind != KindHost {
			continue
		}
		taken := map[string]bool{}
		for _, c := range own[host.ID] {
			taken[labelKey(c, host.Address)] = true
		}
		inChain := map[int64]bool{}
		for _, folder := range ancestors(host.ID, byID) {
			for _, tpl := range templates[folder.ID] { // ordered by ID, so the oldest of equal checks wins
				inChain[tpl.ID] = true
				key := labelKey(tpl, host.Address)
				wins := !taken[key]
				taken[key] = true
				row, exists := rows[host.ID][tpl.ID]
				enabled := tpl.Enabled && wins && !(exists && row.OptOut)
				if !exists {
					settings, err := settingsText(tpl.Settings)
					if err != nil {
						return err
					}
					if _, err := tx.ExecContext(ctx,
						"INSERT OR IGNORE INTO checks (target_id, kind, step_seconds, enabled, settings, path_id, selection, source_id) VALUES (?, ?, ?, ?, ?, ?, '', ?)",
						host.ID, tpl.Kind, tpl.StepSeconds, enabled, settings, ServerPathID, tpl.ID); err != nil {
						return err
					}
					continue
				}
				if row.Enabled == enabled && row.StepSeconds == tpl.StepSeconds && row.Kind == tpl.Kind && sameSettings(row.Settings, tpl.Settings) {
					continue
				}
				settings, err := settingsText(tpl.Settings)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, "UPDATE checks SET kind = ?, step_seconds = ?, enabled = ?, settings = ? WHERE id = ?",
					tpl.Kind, tpl.StepSeconds, enabled, settings, row.ID); err != nil {
					return err
				}
			}
		}
		for source, row := range rows[host.ID] {
			if !inChain[source] && row.Enabled {
				if _, err := tx.ExecContext(ctx, "UPDATE checks SET enabled = 0 WHERE id = ?", row.ID); err != nil {
					return err
				}
			}
		}
	}
	return tx.Commit()
}

func settingsText(settings map[string]any) (string, error) {
	if len(settings) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(settings)
	return string(b), err
}

func sameSettings(a, b map[string]any) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

// InheritedActive reports whether an inherited row still comes from its folder: the folder check exists and the
// host lies in that folder.
func (s *Store) InheritedActive(ctx context.Context, c Check) (bool, error) {
	if c.SourceID == 0 {
		return false, nil
	}
	source, err := s.GetCheck(ctx, c.SourceID)
	var missing *apperr.Error
	if errors.As(err, &missing) && missing.Code == "check_not_found" {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	targets, err := s.ListTargets(ctx)
	if err != nil {
		return false, err
	}
	byID := make(map[int64]Target, len(targets))
	for _, t := range targets {
		byID[t.ID] = t
	}
	for _, f := range ancestors(c.TargetID, byID) {
		if f.ID == source.TargetID {
			return true, nil
		}
	}
	return false, nil
}

// switchInherited applies a change to an inherited row: the host may only switch it off or on again.
func (s *Store) switchInherited(ctx context.Context, c Check, u CheckUpdate) (Check, error) {
	if u.StepSeconds != nil || u.Settings != nil {
		return Check{}, s.inheritedError(ctx, c, "Change it at the folder %s, or switch it off here.")
	}
	if u.Enabled != nil {
		if _, err := s.db.ExecContext(ctx, "UPDATE checks SET opt_out = ? WHERE id = ?", !*u.Enabled, c.ID); err != nil {
			return Check{}, err
		}
		if err := s.SyncChecks(ctx); err != nil {
			return Check{}, err
		}
	}
	return s.GetCheck(ctx, c.ID)
}

// inheritedError names the folder an inherited row comes from; hint holds %s for its name.
func (s *Store) inheritedError(ctx context.Context, c Check, hint string) error {
	folder := "it comes from"
	if source, err := s.GetCheck(ctx, c.SourceID); err == nil {
		if t, err := s.GetTarget(ctx, source.TargetID); err == nil {
			folder = fmt.Sprintf("%q", t.Name)
		}
	}
	return apperr.New("check_inherited", fmt.Sprintf("This check comes from the folder %s.", folder), fmt.Sprintf(hint, folder))
}
