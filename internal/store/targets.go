package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// Target kinds.
const (
	KindFolder = "folder"
	KindHost   = "host"
)

const maxNameLength = 200

// Target is a node of the target tree: a folder or a host. ParentID 0 means the root.
type Target struct {
	ID int64 `json:"id"`
	// PublicID is the short random ID in the address of the item's page in the browser.
	PublicID  string    `json:"publicId"`
	ParentID  int64     `json:"parentId"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Address   string    `json:"address,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// Position is the place of the item among the items of its folder, counted from 0.
	Position int `json:"position"`
	// Selection holds the paths the checks of a host, or of every host in a folder, measure over; nil follows the
	// folder above.
	Selection *PathSelection `json:"selection,omitempty"`
}

const targetColumns = "id, public_id, COALESCE(parent_id, 0), kind, name, address, created_at, selection, position"

func scanTarget(row rowScanner) (Target, error) {
	var t Target
	var ms int64
	var sel string
	if err := row.Scan(&t.ID, &t.PublicID, &t.ParentID, &t.Kind, &t.Name, &t.Address, &ms, &sel, &t.Position); err != nil {
		return Target{}, err
	}
	t.CreatedAt = time.UnixMilli(ms).UTC()
	var err error
	if t.Selection, err = parseSelection(sel); err != nil {
		return Target{}, fmt.Errorf("item %d has an unreadable path selection: %w", t.ID, err)
	}
	return t, nil
}

func notFound(what string, id int64) error {
	return apperr.New(ErrNotFound.Code, fmt.Sprintf("The %s with the number %d does not exist.", what, id), ErrNotFound.Hint)
}

func duplicateName(name string) error {
	return apperr.New(ErrDuplicateName.Code, fmt.Sprintf("An item named %q already exists in this folder.", name), ErrDuplicateName.Hint)
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", apperr.New("invalid_name", "The name is empty.", "Enter a name.")
	}
	if len([]rune(name)) > maxNameLength {
		return "", apperr.New("invalid_name", fmt.Sprintf("The name is longer than %d characters.", maxNameLength), "Use a shorter name.")
	}
	return name, nil
}

// kindOf returns the kind of target id, or ErrNotFound.
func (s *Store) kindOf(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64) (string, error) {
	var kind string
	err := q.QueryRowContext(ctx, "SELECT kind FROM targets WHERE id = ?", id).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", notFound("item", id)
	}
	return kind, err
}

// requireFolder checks that parent is the root or an existing folder.
func (s *Store) requireFolder(ctx context.Context, parent int64) error {
	if parent == 0 {
		return nil
	}
	kind, err := s.kindOf(ctx, s.db, parent)
	if err != nil {
		return err
	}
	if kind != KindFolder {
		return apperr.New("parent_not_folder", "Only folders can contain other items.", "Choose a folder as the destination.")
	}
	return nil
}

// CreateTarget adds a folder or host below t.ParentID and returns it with its ID.
func (s *Store) CreateTarget(ctx context.Context, t Target) (Target, error) {
	name, err := cleanName(t.Name)
	if err != nil {
		return Target{}, err
	}
	t.Name = name
	switch t.Kind {
	case KindFolder:
		t.Address = ""
	case KindHost:
		t.Address = strings.TrimSpace(t.Address)
		if t.Address == "" {
			return Target{}, apperr.New("invalid_address", "A host needs an address.", "Enter a host name or IP address.")
		}
	default:
		return Target{}, apperr.New("invalid_kind", fmt.Sprintf("The kind %q is unknown.", t.Kind), "Use folder or host.")
	}
	if err := s.requireFolder(ctx, t.ParentID); err != nil {
		return Target{}, err
	}
	t.CreatedAt = time.Now().UTC().Truncate(time.Millisecond)
	// A new item comes last in its folder.
	res, pid, err := insertTarget(func(pid string) (sql.Result, error) {
		return s.db.ExecContext(ctx,
			"INSERT INTO targets (public_id, parent_id, kind, name, address, created_at, position) VALUES (?, ?, ?, ?, ?, ?, "+nextPosition+")",
			pid, nullID(t.ParentID), t.Kind, t.Name, t.Address, t.CreatedAt.UnixMilli(), nullID(t.ParentID))
	})
	t.PublicID = pid
	if isUnique(err) {
		return Target{}, duplicateName(t.Name)
	}
	if err != nil {
		return Target{}, err
	}
	t.ID, _ = res.LastInsertId()
	if err := s.db.QueryRowContext(ctx, "SELECT position FROM targets WHERE id = ?", t.ID).Scan(&t.Position); err != nil {
		return Target{}, err
	}
	if t.Kind == KindHost {
		return t, s.SyncChecks(ctx)
	}
	return t, nil
}

// ListTargets returns every target ordered by parent and by its place in the folder.
func (s *Store) ListTargets(ctx context.Context) ([]Target, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+targetColumns+" FROM targets ORDER BY COALESCE(parent_id, 0), position, name COLLATE NOCASE, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Target
	for rows.Next() {
		t, err := scanTarget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetTarget returns one target or ErrNotFound.
func (s *Store) GetTarget(ctx context.Context, id int64) (Target, error) {
	t, err := scanTarget(s.db.QueryRowContext(ctx, "SELECT "+targetColumns+" FROM targets WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Target{}, notFound("item", id)
	}
	return t, err
}

// RenameTarget changes the name of a target.
func (s *Store) RenameTarget(ctx context.Context, id int64, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, "UPDATE targets SET name = ? WHERE id = ?", name, id)
	if isUnique(err) {
		return duplicateName(name)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("item", id)
	}
	return nil
}

// nextPosition is the SQL expression for the place after the last item of the folder bound to its one parameter.
const nextPosition = "(SELECT COALESCE(MAX(position) + 1, 0) FROM targets WHERE parent_id IS ?)"

// placeAtEnd asks place to put the item last in a new folder and to keep its place in its own folder.
const placeAtEnd = -1

// MoveTarget moves a target below newParent (0 for the root), as the last item there. Moving a folder into itself
// or one of its subfolders returns ErrCycle and changes nothing.
func (s *Store) MoveTarget(ctx context.Context, id, newParent int64) error {
	return s.place(ctx, id, newParent, placeAtEnd)
}

// PlaceTarget puts a target at index among the items of parent (0 for the root), counted from 0; an index past the
// end puts it last. The items after it move one place down. A parent other than the current one moves the target.
func (s *Store) PlaceTarget(ctx context.Context, id, parent int64, index int) error {
	if index < 0 {
		return apperr.New("invalid_index", fmt.Sprintf("The place %d is below 0.", index), "Count the places in a folder from 0.")
	}
	return s.place(ctx, id, parent, index)
}

func (s *Store) place(ctx context.Context, id, newParent int64, index int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := s.kindOf(ctx, tx, id); err != nil {
		return err
	}
	if newParent != 0 {
		kind, err := s.kindOf(ctx, tx, newParent)
		if err != nil {
			return err
		}
		if kind != KindFolder {
			return apperr.New("parent_not_folder", "Only folders can contain other items.", "Choose a folder as the destination.")
		}
		// Walk up from the destination: meeting id means the destination lies inside the moved item.
		for cur := newParent; cur != 0; {
			if cur == id {
				return apperr.New(ErrCycle.Code, "A folder cannot be moved into itself or one of its subfolders.", ErrCycle.Hint)
			}
			var parent sql.NullInt64
			if err := tx.QueryRowContext(ctx, "SELECT parent_id FROM targets WHERE id = ?", cur).Scan(&parent); err != nil {
				return err
			}
			cur = parent.Int64
		}
	}
	var name string
	var oldParent sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT name, parent_id FROM targets WHERE id = ?", id).Scan(&name, &oldParent); err != nil {
		return err
	}
	moved := oldParent.Int64 != newParent
	if moved {
		_, err = tx.ExecContext(ctx, "UPDATE targets SET parent_id = ? WHERE id = ?", nullID(newParent), id)
		if isUnique(err) {
			return duplicateName(name)
		}
		if err != nil {
			return err
		}
	}
	if index != placeAtEnd || moved {
		if err := renumber(ctx, tx, id, newParent, index); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if moved {
		return s.SyncChecks(ctx)
	}
	return nil
}

// renumber gives the items of parent the places 0, 1, 2 … in their current order, with id at index (last for
// placeAtEnd or an index past the end).
func renumber(ctx context.Context, tx *sql.Tx, id, parent int64, index int) error {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM targets WHERE parent_id IS ? AND id <> ? ORDER BY position, name COLLATE NOCASE, id", nullID(parent), id)
	if err != nil {
		return err
	}
	var order []int64
	for rows.Next() {
		var sib int64
		if err := rows.Scan(&sib); err != nil {
			rows.Close()
			return err
		}
		order = append(order, sib)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if index == placeAtEnd || index > len(order) {
		index = len(order)
	}
	order = append(order[:index], append([]int64{id}, order[index:]...)...)
	for pos, item := range order {
		if _, err := tx.ExecContext(ctx, "UPDATE targets SET position = ? WHERE id = ? AND position <> ?", pos, item, pos); err != nil {
			return err
		}
	}
	return nil
}

// DeleteTarget deletes a target with everything below it: subfolders, hosts, checks and rounds.
func (s *Store) DeleteTarget(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM targets WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("item", id)
	}
	return s.SyncChecks(ctx)
}

// SetTargetSelection stores the paths the checks of a host, or of every host in a folder, measure over; nil follows
// the folder above.
func (s *Store) SetTargetSelection(ctx context.Context, id int64, sel *PathSelection) error {
	if _, err := s.kindOf(ctx, s.db, id); err != nil {
		return err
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
	if _, err := s.db.ExecContext(ctx, "UPDATE targets SET selection = ? WHERE id = ?", text, id); err != nil {
		return err
	}
	return s.SyncChecks(ctx)
}
