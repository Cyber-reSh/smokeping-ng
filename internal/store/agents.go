package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// tokenPrefix starts every agent token, so that a token is easy to recognise in a configuration file.
const tokenPrefix = "spng_"

// ErrAgentUnauthorized answers a request of an agent whose token is missing, unknown, revoked or replaced.
var ErrAgentUnauthorized = apperr.New("agent_unauthorized", "The token of this satellite is not valid.",
	"Issue a new token for the place on the page Satellites and give it to the satellite with spng satellite install.")

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Store) agentPath(ctx context.Context, id int64) (Path, error) {
	p, err := s.GetPath(ctx, id)
	if err != nil {
		return Path{}, err
	}
	if p.Kind != PathAgent {
		return Path{}, apperr.New("not_an_agent", fmt.Sprintf("The place %q measures from the server and has no satellite.", p.Name),
			"Add a satellite on the page Satellites to measure from a place outside the server.")
	}
	return p, nil
}

// IssueAgentToken makes a new token for an agent path and returns it. The token is never stored, only its hash,
// so this is the only time it can be read. A token issued before stops working.
func (s *Store) IssueAgentToken(ctx context.Context, id int64) (string, error) {
	if _, err := s.agentPath(ctx, id); err != nil {
		return "", err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	if _, err := s.db.ExecContext(ctx, "UPDATE paths SET token_hash = ? WHERE id = ?", hashToken(token), id); err != nil {
		return "", err
	}
	return token, nil
}

// RevokeAgentToken stops the token of an agent path; the agent gets no checks until it has a new one.
func (s *Store) RevokeAgentToken(ctx context.Context, id int64) error {
	if _, err := s.agentPath(ctx, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "UPDATE paths SET token_hash = '' WHERE id = ?", id)
	return err
}

// AgentByToken returns the agent path a token belongs to, or ErrAgentUnauthorized.
func (s *Store) AgentByToken(ctx context.Context, token string) (Path, error) {
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, tokenPrefix) {
		return Path{}, ErrAgentUnauthorized
	}
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT id FROM paths WHERE token_hash = ? AND kind = 'agent'", hashToken(token)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Path{}, ErrAgentUnauthorized
	}
	if err != nil {
		return Path{}, err
	}
	return s.GetPath(ctx, id)
}

// NoteAgentContact keeps when an agent was last heard of, its version and the reason of its latest problem;
// an empty problem clears it.
func (s *Store) NoteAgentContact(ctx context.Context, id int64, at time.Time, version, problem string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE paths SET last_seen = ?, agent_version = ?, agent_problem = ? WHERE id = ? AND kind = 'agent'",
		at.UnixMilli(), version, problem, id)
	return err
}

// NoteAgentProblem keeps the reason why the latest request of an agent was refused, without counting it as contact.
func (s *Store) NoteAgentProblem(ctx context.Context, id int64, problem string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE paths SET agent_problem = ? WHERE id = ? AND kind = 'agent'", problem, id)
	return err
}

// SetAgentCredentials decides whether an agent may run checks that send headers or a body.
func (s *Store) SetAgentCredentials(ctx context.Context, id int64, allow bool) error {
	if _, err := s.agentPath(ctx, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "UPDATE paths SET allow_credentials = ? WHERE id = ?", allow, id)
	return err
}

// SetAgentOffline keeps whether the message that an agent is offline was sent, so that a restart does not repeat it.
func (s *Store) SetAgentOffline(ctx context.Context, id int64, offline bool) error {
	_, err := s.db.ExecContext(ctx, "UPDATE paths SET offline = ? WHERE id = ? AND kind = 'agent'", offline, id)
	return err
}

// RecordAgentEvent saves the message that an agent went offline or came back and keeps the new state, both or
// neither. It returns the number of the history entry.
func (s *Store) RecordAgentEvent(ctx context.Context, id int64, offline bool, ev AlertEvent) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE paths SET offline = ? WHERE id = ? AND kind = 'agent'", offline, id); err != nil {
		return 0, err
	}
	n, err := insertEvent(ctx, tx, ev)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}
