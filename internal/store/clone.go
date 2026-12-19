package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/config"
)

// CloneHost creates a new host from an existing one in one transaction: the host with t.ParentID, t.Name and
// t.Address, a copy of every check (step, switch and own settings, sealed headers included) and a copy of every alert
// rule that names the source host. Measurements, alarms and traces stay with the source. An own DNS name or HTTP
// server name equal to the address of the source points at the new address.
func (s *Store) CloneHost(ctx context.Context, sourceID int64, t Target) (Target, []Check, []AlertRule, error) {
	name, err := cleanName(t.Name)
	if err != nil {
		return Target{}, nil, nil, err
	}
	address := strings.TrimSpace(t.Address)
	if address == "" {
		return Target{}, nil, nil, apperr.New("invalid_address", "A host needs an address.", "Enter a host name or IP address.")
	}
	source, err := s.GetTarget(ctx, sourceID)
	if err != nil {
		return Target{}, nil, nil, err
	}
	if source.Kind != KindHost {
		return Target{}, nil, nil, apperr.New("target_not_host", fmt.Sprintf("%q is a folder; only hosts can be cloned.", source.Name), "Open a host and clone it.")
	}
	if err := s.requireFolder(ctx, t.ParentID); err != nil {
		return Target{}, nil, nil, err
	}
	checks, err := s.ListChecksForTarget(ctx, sourceID)
	if err != nil {
		return Target{}, nil, nil, err
	}
	rules, err := s.ListAlertRules(ctx)
	if err != nil {
		return Target{}, nil, nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Target{}, nil, nil, err
	}
	defer tx.Rollback()

	now := time.Now().UTC().Truncate(time.Millisecond)
	host := Target{ParentID: t.ParentID, Kind: KindHost, Name: name, Address: address, CreatedAt: now, Selection: source.Selection}
	hostSel, err := selectionText(host.Selection)
	if err != nil {
		return Target{}, nil, nil, err
	}
	res, pid, err := insertTarget(func(pid string) (sql.Result, error) {
		return tx.ExecContext(ctx, "INSERT INTO targets (public_id, parent_id, kind, name, address, created_at, selection, position) VALUES (?, ?, ?, ?, ?, ?, ?, "+nextPosition+")",
			pid, nullID(host.ParentID), host.Kind, host.Name, host.Address, now.UnixMilli(), hostSel, nullID(host.ParentID))
	})
	host.PublicID = pid
	if isUnique(err) {
		return Target{}, nil, nil, duplicateName(host.Name)
	}
	if err != nil {
		return Target{}, nil, nil, err
	}
	host.ID, _ = res.LastInsertId()

	madeChecks := make([]Check, 0, len(checks))
	for _, c := range checks {
		if c.ParentID != 0 || c.SourceID != 0 {
			continue // path rows and inherited rows are made again by SyncChecks
		}
		c.TargetID = host.ID
		c.Settings = retarget(c.Settings, source.Address, address)
		text := []byte("{}")
		if c.Settings != nil {
			if text, err = json.Marshal(c.Settings); err != nil {
				return Target{}, nil, nil, err
			}
		}
		sel, err := selectionText(c.Selection)
		if err != nil {
			return Target{}, nil, nil, err
		}
		res, err := tx.ExecContext(ctx, "INSERT INTO checks (target_id, kind, step_seconds, enabled, settings, path_id, selection) VALUES (?, ?, ?, ?, ?, ?, ?)",
			c.TargetID, c.Kind, c.StepSeconds, c.Enabled, string(text), ServerPathID, sel)
		if err != nil {
			return Target{}, nil, nil, err
		}
		c.ID, _ = res.LastInsertId()
		madeChecks = append(madeChecks, c)
	}

	var madeRules []AlertRule
	for _, r := range rules {
		if r.TargetID != sourceID {
			continue
		}
		r.TargetID, r.CreatedAt = host.ID, now
		res, err := tx.ExecContext(ctx,
			"INSERT INTO alert_rules (name, target_id, metric, raise_above, raise_rounds, clear_below, clear_rounds, enabled, check_kind, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			r.Name, r.TargetID, r.Metric, r.RaiseAbove, r.RaiseRounds, r.ClearBelow, r.ClearRounds, boolInt(r.Enabled), r.CheckKind, now.UnixMilli())
		if err != nil {
			return Target{}, nil, nil, err
		}
		r.ID, _ = res.LastInsertId()
		madeRules = append(madeRules, r)
	}
	if err := tx.Commit(); err != nil {
		return Target{}, nil, nil, err
	}
	if err := s.SyncChecks(ctx); err != nil {
		return Target{}, nil, nil, err
	}
	return host, madeChecks, madeRules, nil
}

// retarget returns a copy of own settings in which a DNS name or HTTP server name equal to the old address names the
// new address.
func retarget(own map[string]any, oldAddress, newAddress string) map[string]any {
	if own == nil {
		return nil
	}
	out := make(map[string]any, len(own))
	for k, v := range own {
		out[k] = v
	}
	for _, key := range []string{config.CheckName, config.CheckServerName} {
		if v, ok := out[key].(string); ok && strings.EqualFold(v, oldAddress) {
			out[key] = newAddress
		}
	}
	return out
}
