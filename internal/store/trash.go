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

// The trash holds what a person deleted: a folder, a host or a check. It is measured no more and keeps its
// measurements until it is deleted for good. Only the deleted item carries the mark (deleted_at); what lies inside a
// deleted folder or host is hidden through it and comes back with it.

// TrashKindCheck is the kind of a check in the trash, next to KindFolder and KindHost.
const TrashKindCheck = "check"

// TrashEntry is one item a person deleted.
type TrashEntry struct {
	Kind      string    `json:"kind"` // folder, host or check
	ID        int64     `json:"id"`
	Name      string    `json:"name"` // of a check: filled by the caller from CheckKind, Settings and Address
	Address   string    `json:"address,omitempty"`
	CheckKind string    `json:"checkKind,omitempty"`
	DeletedAt time.Time `json:"deletedAt"`
	// Location names the folders, and for a check the host, the item lies in; empty at the top level.
	Location []string `json:"location"`
	// Folders, Hosts and Checks count what comes back with a folder or host.
	Folders int `json:"folders,omitempty"`
	Hosts   int `json:"hosts,omitempty"`
	Checks  int `json:"checks,omitempty"`
	// BlockedBy is the folder or host around the item that is in the trash too and has to be restored first.
	BlockedBy string         `json:"blockedBy,omitempty"`
	Settings  map[string]any `json:"-"`
}

type trashTarget struct {
	id, parent, deletedAt int64
	kind, name, address   string
}

// DeleteTarget puts a folder or host into the trash, with everything below it.
func (s *Store) DeleteTarget(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx,
		"UPDATE targets SET deleted_at = ? WHERE id = ? AND id IN (SELECT id FROM live_targets)", time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("item", id)
	}
	return s.SyncChecks(ctx)
}

// DiscardTarget removes a folder or host at once and without the trash, for one whose creation failed halfway.
func (s *Store) DiscardTarget(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM targets WHERE id = ?", id); err != nil {
		return err
	}
	return s.SyncChecks(ctx)
}

// DeleteCheck puts a check into the trash. A check a folder brings is deleted at that folder.
func (s *Store) DeleteCheck(ctx context.Context, id int64) error {
	if c, err := s.GetCheck(ctx, id); err == nil && c.SourceID != 0 {
		active, err := s.InheritedActive(ctx, c)
		if err != nil {
			return err
		}
		if active {
			return s.inheritedError(ctx, c, "Delete it at the folder %s, or switch it off here.")
		}
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE checks SET deleted_at = ? WHERE id = ? AND id IN (SELECT id FROM live_checks)", time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.New("check_not_found", fmt.Sprintf("There is no check with the number %d.", id), "Reload the page; the check may have been deleted.")
	}
	return s.SyncChecks(ctx)
}

func notInTrash(what string, id int64) error {
	return apperr.New("not_in_trash", fmt.Sprintf("The trash holds no %s with the number %d.", what, id),
		"Reload the page; it may have been restored or deleted for good.")
}

// allTargets returns every folder and host, deleted ones too, by ID.
func (s *Store) allTargets(ctx context.Context) (map[int64]trashTarget, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, COALESCE(parent_id, 0), kind, name, address, deleted_at FROM targets")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]trashTarget{}
	for rows.Next() {
		var t trashTarget
		if err := rows.Scan(&t.id, &t.parent, &t.kind, &t.name, &t.address, &t.deletedAt); err != nil {
			return nil, err
		}
		out[t.id] = t
	}
	return out, rows.Err()
}

// around returns the names of id and the folders above it, the outermost first, and the name of the nearest of them
// that is in the trash.
func around(all map[int64]trashTarget, id int64) (names []string, deleted string) {
	names = []string{}
	seen := map[int64]bool{}
	for cur := id; cur != 0 && !seen[cur]; cur = all[cur].parent {
		seen[cur] = true
		t, ok := all[cur]
		if !ok {
			break
		}
		names = append([]string{t.name}, names...)
		if t.deletedAt != 0 && deleted == "" {
			deleted = t.name
		}
	}
	return names, deleted
}

// ListTrash returns everything a person deleted, the newest first.
func (s *Store) ListTrash(ctx context.Context) ([]TrashEntry, error) {
	all, err := s.allTargets(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, target_id, kind, settings, deleted_at, COALESCE(source_id, 0) FROM checks WHERE parent_id IS NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []TrashEntry{}
	own := map[int64]int{} // item → its checks that come back with it
	for rows.Next() {
		var id, target, deletedAt, source int64
		var kind, raw string
		if err := rows.Scan(&id, &target, &kind, &raw, &deletedAt, &source); err != nil {
			return nil, err
		}
		if deletedAt == 0 {
			if source == 0 {
				own[target]++
			}
			continue
		}
		e := TrashEntry{Kind: TrashKindCheck, ID: id, CheckKind: kind, Address: all[target].address,
			DeletedAt: time.UnixMilli(deletedAt).UTC()}
		e.Location, e.BlockedBy = around(all, target)
		if err := json.Unmarshal([]byte(raw), &e.Settings); err != nil {
			return nil, fmt.Errorf("check %d has unreadable settings: %w", id, err)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	children := map[int64][]int64{}
	for _, t := range all {
		children[t.parent] = append(children[t.parent], t.id)
	}
	for _, t := range all {
		if t.deletedAt == 0 {
			continue
		}
		e := TrashEntry{Kind: t.kind, ID: t.id, Name: t.name, Address: t.address, DeletedAt: time.UnixMilli(t.deletedAt).UTC()}
		e.Location, e.BlockedBy = around(all, t.parent)
		for queue := []int64{t.id}; len(queue) > 0; queue = queue[1:] {
			e.Checks += own[queue[0]]
			for _, child := range children[queue[0]] {
				c := all[child]
				if c.deletedAt != 0 {
					continue // has its own entry
				}
				if c.kind == KindFolder {
					e.Folders++
				} else {
					e.Hosts++
				}
				queue = append(queue, child)
			}
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if !a.DeletedAt.Equal(b.DeletedAt) {
			return a.DeletedAt.After(b.DeletedAt)
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID < b.ID
	})
	return entries, nil
}

// freeName returns name, or name with a number when the folder already has an item of that name.
func freeName(ctx context.Context, tx *sql.Tx, parent, id int64, name string) (string, error) {
	for n := 1; ; n++ {
		candidate := name
		if n > 1 {
			suffix := fmt.Sprintf(" (%d)", n)
			runes := []rune(name)
			if len(runes)+len(suffix) > maxNameLength {
				runes = runes[:maxNameLength-len(suffix)]
			}
			candidate = strings.TrimSpace(string(runes)) + suffix
		}
		var taken int
		err := tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM targets WHERE parent_id IS ? AND id <> ? AND deleted_at = 0 AND name = ? COLLATE NOCASE",
			nullID(parent), id, candidate).Scan(&taken)
		if err != nil || taken == 0 {
			return candidate, err
		}
	}
}

func inTrashAround(name, around string) error {
	return apperr.New("restore_blocked", fmt.Sprintf("%q lies in %q, which is in the trash too.", name, around),
		fmt.Sprintf("Restore %q first.", around))
}

// RestoreTarget takes a folder or host out of the trash, back to its folder and its place there. When another item
// has taken its name in the meantime, it returns with a number behind the name.
func (s *Store) RestoreTarget(ctx context.Context, id int64) (Target, error) {
	all, err := s.allTargets(ctx)
	if err != nil {
		return Target{}, err
	}
	t, ok := all[id]
	if !ok || t.deletedAt == 0 {
		return Target{}, notInTrash("item", id)
	}
	if _, blocked := around(all, t.parent); blocked != "" {
		return Target{}, inTrashAround(t.name, blocked)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Target{}, err
	}
	defer tx.Rollback()
	var position int
	if err := tx.QueryRowContext(ctx, "SELECT position FROM targets WHERE id = ?", id).Scan(&position); err != nil {
		return Target{}, err
	}
	name, err := freeName(ctx, tx, t.parent, id, t.name)
	if err != nil {
		return Target{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE targets SET deleted_at = 0, name = ? WHERE id = ?", name, id); err != nil {
		return Target{}, err
	}
	if err := renumber(ctx, tx, id, t.parent, position); err != nil {
		return Target{}, err
	}
	if err := tx.Commit(); err != nil {
		return Target{}, err
	}
	if err := s.SyncChecks(ctx); err != nil {
		return Target{}, err
	}
	return s.GetTarget(ctx, id)
}

// DeletedCheck returns a check in the trash.
func (s *Store) DeletedCheck(ctx context.Context, id int64) (Check, error) {
	c, err := scanCheck(s.db.QueryRowContext(ctx,
		"SELECT "+checkColumns+" FROM checks WHERE id = ? AND parent_id IS NULL AND deleted_at > 0", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Check{}, notInTrash("check", id)
	}
	return c, err
}

// RestoreCheck takes a check out of the trash, switched on or off as it was, and returns it.
func (s *Store) RestoreCheck(ctx context.Context, id int64) (Check, error) {
	c, err := s.DeletedCheck(ctx, id)
	if err != nil {
		return Check{}, err
	}
	all, err := s.allTargets(ctx)
	if err != nil {
		return Check{}, err
	}
	if _, blocked := around(all, c.TargetID); blocked != "" {
		return Check{}, inTrashAround("This check", blocked)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE checks SET deleted_at = 0 WHERE id = ?", id); err != nil {
		if isUnique(err) {
			return Check{}, apperr.New("restore_replaced", fmt.Sprintf("The host %q has this check from its folder again.", all[c.TargetID].name),
				"Keep the one that runs now, and delete this one for good when you no longer need its measurements.")
		}
		return Check{}, err
	}
	if err := s.SyncChecks(ctx); err != nil {
		return Check{}, err
	}
	return s.GetCheck(ctx, id)
}

// PurgeTarget deletes a folder or host in the trash for good: subfolders, hosts, checks and measurements.
func (s *Store) PurgeTarget(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM targets WHERE id = ? AND deleted_at > 0", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notInTrash("item", id)
	}
	return s.SyncChecks(ctx)
}

// PurgeCheck deletes a check in the trash for good, with its measurements.
func (s *Store) PurgeCheck(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM checks WHERE id = ? AND parent_id IS NULL AND deleted_at > 0", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notInTrash("check", id)
	}
	return s.SyncChecks(ctx)
}

// PurgeTrash deletes for good what was deleted before the given time and returns the number of entries.
func (s *Store) PurgeTrash(ctx context.Context, before time.Time) (int, error) {
	removed := 0
	// Checks first: the entry of a check inside a deleted folder would otherwise vanish uncounted with the folder.
	for _, table := range []string{"checks", "targets"} {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE deleted_at > 0 AND deleted_at <= ?", before.UnixMilli()).Scan(&n); err != nil {
			return removed, err
		}
		if n == 0 {
			continue
		}
		if _, err := s.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE deleted_at > 0 AND deleted_at <= ?", before.UnixMilli()); err != nil {
			return removed, err
		}
		removed += n
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, s.SyncChecks(ctx)
}
