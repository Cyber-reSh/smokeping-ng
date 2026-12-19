package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"strings"
)

// publicIDAlphabet holds lower-case letters and digits without the ones that are easy to mix up (0, 1, i, l, o).
const publicIDAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// publicIDLength is the length of a public ID: 10 characters carry about 49 bits, which keeps a guess hopeless and
// a clash between two items practically impossible. The unique index catches the rest.
const publicIDLength = 10

// newPublicID returns a random public ID. It always starts with a letter, so it never looks like a number.
func newPublicID() (string, error) {
	raw := make([]byte, publicIDLength)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	letters := publicIDAlphabet[:strings.IndexByte(publicIDAlphabet, 'z')+1]
	b := make([]byte, publicIDLength)
	b[0] = letters[int(raw[0])%len(letters)]
	for i := 1; i < publicIDLength; i++ {
		b[i] = publicIDAlphabet[int(raw[i])%len(publicIDAlphabet)]
	}
	return string(b), nil
}

// isPublicIDClash reports whether err is a clash on the public ID, which a new random ID resolves.
func isPublicIDClash(err error) bool {
	return isUnique(err) && strings.Contains(err.Error(), "public_id")
}

// insertTarget runs insert with a fresh public ID and tries again with another one on the rare clash.
func insertTarget(insert func(publicID string) (sql.Result, error)) (sql.Result, string, error) {
	for {
		id, err := newPublicID()
		if err != nil {
			return nil, "", err
		}
		res, err := insert(id)
		if !isPublicIDClash(err) {
			return res, id, err
		}
	}
}

// fillPublicIDs gives every folder and host without a public ID one, for the rows from before migration 0016.
func (s *Store) fillPublicIDs(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM targets WHERE public_id = ''")
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if _, _, err := insertTarget(func(pid string) (sql.Result, error) {
			return s.db.ExecContext(ctx, "UPDATE targets SET public_id = ? WHERE id = ?", pid, id)
		}); err != nil {
			return err
		}
	}
	return nil
}
