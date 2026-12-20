package api

import (
	"net/http"

	"github.com/brightcolor/spng/internal/auth"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/store"
)

// listTrash answers with everything in the trash and with the days it stays there (0: until deleted by hand).
func (s *server) listTrash(w http.ResponseWriter, r *http.Request, _ auth.User) {
	entries, err := s.Store.ListTrash(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	for i, e := range entries {
		if e.Kind == store.TrashKindCheck {
			entries[i].Name = config.CheckLabel(e.CheckKind, e.Settings, e.Address)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "keepDays": s.Settings.Current().Int("trash.keep_days")})
}

// restoreTarget takes a folder or host out of the trash. It answers with the item, whose name carries a number when
// another one has taken it meanwhile.
func (s *server) restoreTarget(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	entries, err := s.Store.ListTrash(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	for _, e := range entries {
		if e.ID == id && e.Kind != store.TrashKindCheck {
			if err := s.roomForChecks(r.Context(), e.Address, e.Checks); err != nil {
				writeError(w, r, err)
				return
			}
		}
	}
	t, err := s.Store.RestoreTarget(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"target": t})
}

// restoreCheck takes a check out of the trash, switched on or off as it was.
func (s *server) restoreCheck(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	deleted, err := s.Store.DeletedCheck(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	// The host may itself be in the trash; then the store names it.
	address := ""
	if host, err := s.Store.GetTarget(r.Context(), deleted.TargetID); err == nil {
		address = host.Address
	}
	if err := s.roomForChecks(r.Context(), address, 1); err != nil {
		writeError(w, r, err)
		return
	}
	c, err := s.Store.RestoreCheck(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"check": s.view(r.Context(), c, address)})
}

// purge deletes one entry of the trash for good.
func (s *server) purge(remove func(*http.Request, int64) error) func(http.ResponseWriter, *http.Request, auth.User) {
	return func(w http.ResponseWriter, r *http.Request, _ auth.User) {
		id, err := parseID(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if err := remove(r, id); err != nil {
			writeError(w, r, err)
			return
		}
		s.reloadScheduler(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}
}

// emptyTrash deletes everything in the trash for good.
func (s *server) emptyTrash(w http.ResponseWriter, r *http.Request, _ auth.User) {
	removed, err := s.Store.PurgeTrash(r.Context(), s.Now())
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusOK, map[string]int{"removed": removed})
}
