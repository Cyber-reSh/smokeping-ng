package api

import (
	"fmt"
	"strings"

	"net/http"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/auth"
	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/detect"
	"github.com/brightcolor/smokeping-ng/internal/importer"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// Status of a previewed entry compared with what is monitored already.
const (
	importNew          = "new"
	importNameTaken    = "name_taken"
	importAddressKnown = "address_known"
)

type importRequest struct {
	Text     string `json:"text"`
	Format   string `json:"format"`
	ParentID int64  `json:"parentId"`
}

type previewEntry struct {
	importer.Entry
	Status string `json:"status"`
	// KnownAs names the existing host with the same address, with its folders.
	KnownAs string `json:"knownAs,omitempty"`
}

func (s *server) importOptions() importer.Options {
	vals := s.Settings.Current()
	return importer.Options{
		MaxEntries:      vals.Int("import.max_entries"),
		PingProbes:      vals.List("import.smokeping_ping_probes"),
		AllowedNetworks: vals.List("target.allowed_networks"),
		DeniedNetworks:  vals.List("target.denied_networks"),
	}
}

// tree is the folder tree held in memory while an import is checked or applied.
type tree struct {
	byID     map[int64]store.Target
	children map[int64]map[string]store.Target // parent id -> lower-case name -> child
}

func newTree(targets []store.Target) *tree {
	t := &tree{byID: map[int64]store.Target{}, children: map[int64]map[string]store.Target{}}
	for _, x := range targets {
		t.add(x)
	}
	return t
}

func (t *tree) add(x store.Target) {
	t.byID[x.ID] = x
	if t.children[x.ParentID] == nil {
		t.children[x.ParentID] = map[string]store.Target{}
	}
	t.children[x.ParentID][strings.ToLower(x.Name)] = x
}

func (t *tree) child(parent int64, name string) (store.Target, bool) {
	x, ok := t.children[parent][strings.ToLower(name)]
	return x, ok
}

func (t *tree) pathOf(id int64) string {
	var parts []string
	for cur, ok := t.byID[id]; ok; cur, ok = t.byID[cur.ParentID] {
		parts = append([]string{cur.Name}, parts...)
	}
	return strings.Join(parts, " / ")
}

func (s *server) previewImport(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req importRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	res, err := importer.Parse(req.Text, req.Format, s.importOptions())
	if err != nil {
		writeError(w, r, err)
		return
	}
	targets, err := s.Store.ListTargets(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	if req.ParentID != 0 {
		if parent, ok := newTree(targets).byID[req.ParentID]; !ok || parent.Kind != store.KindFolder {
			writeError(w, r, apperr.New("parent_not_folder", "The destination is not an existing folder.", "Choose a folder from the list or the top level."))
			return
		}
	}
	tr := newTree(targets)
	byAddress := map[string]store.Target{}
	for _, x := range targets {
		if x.Kind == store.KindHost {
			byAddress[x.Address] = x
		}
	}

	entries := make([]previewEntry, 0, len(res.Entries))
	counts := map[string]int{importNew: 0, importNameTaken: 0, importAddressKnown: 0}
	for _, e := range res.Entries {
		pe := previewEntry{Entry: e, Status: importNew}
		parent, found := req.ParentID, true
		for _, folder := range e.Path {
			c, ok := tr.child(parent, folder)
			if !ok || c.Kind != store.KindFolder {
				found = false
				break
			}
			parent = c.ID
		}
		if found {
			if _, taken := tr.child(parent, e.Name); taken {
				pe.Status = importNameTaken
			}
		}
		if known, ok := byAddress[e.Address]; ok && pe.Status == importNew {
			pe.Status, pe.KnownAs = importAddressKnown, tr.pathOf(known.ID)
		}
		counts[pe.Status]++
		entries = append(entries, pe)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"format": res.Format, "entries": entries, "issues": res.Issues, "notes": res.Notes, "counts": counts,
	})
}

type importRunRequest struct {
	ParentID int64 `json:"parentId"`
	Entries  []struct {
		Path    []string `json:"path"`
		Name    string   `json:"name"`
		Address string   `json:"address"`
	} `json:"entries"`
}

type importFailure struct {
	Name    string `json:"name"`
	Message string `json:"message"`
}

func (s *server) runImport(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req importRunRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	opts := s.importOptions()
	if len(req.Entries) == 0 {
		writeError(w, r, apperr.New("import_empty", "There is nothing to import: no host is selected.", "Select at least one host in the preview."))
		return
	}
	if len(req.Entries) > opts.MaxEntries {
		writeError(w, r, apperr.New("too_many_entries",
			fmt.Sprintf("The import holds %d hosts; one import may hold at most %d.", len(req.Entries), opts.MaxEntries),
			"Split the list into several imports, or raise the setting import.max_entries."))
		return
	}
	ctx := r.Context()
	targets, err := s.Store.ListTargets(ctx)
	if err != nil {
		writeError(w, r, err)
		return
	}
	tr := newTree(targets)
	if req.ParentID != 0 {
		if parent, ok := tr.byID[req.ParentID]; !ok || parent.Kind != store.KindFolder {
			writeError(w, r, apperr.New("parent_not_folder", "The destination is not an existing folder.", "Choose a folder from the list or the top level."))
			return
		}
	}

	var failed []importFailure
	hosts, folders := 0, 0
	for _, e := range req.Entries {
		fail := func(msg string) { failed = append(failed, importFailure{Name: e.Name, Message: msg}) }
		address, err := detect.Normalize(e.Address)
		if err != nil {
			fail(err.Error())
			continue
		}
		if err := detect.AddressRefusal(address, opts.AllowedNetworks, opts.DeniedNetworks); err != nil {
			fail(err.Error())
			continue
		}
		parent, problem := req.ParentID, ""
		for _, name := range e.Path {
			if c, ok := tr.child(parent, name); ok {
				if c.Kind != store.KindFolder {
					problem = fmt.Sprintf("A host named %q exists where the folder of this entry should be. Rename the folder or the host.", name)
					break
				}
				parent = c.ID
				continue
			}
			made, err := s.Store.CreateTarget(ctx, store.Target{ParentID: parent, Kind: store.KindFolder, Name: name})
			if err != nil {
				problem = err.Error()
				break
			}
			tr.add(made)
			folders++
			parent = made.ID
		}
		if problem != "" {
			fail(problem)
			continue
		}
		name := strings.TrimSpace(e.Name)
		if name == "" {
			name = address
		}
		if _, taken := tr.child(parent, name); taken {
			fail(fmt.Sprintf("An item named %q already exists in this folder. Choose another name or leave the entry out.", name))
			continue
		}
		if err := s.roomForChecks(ctx, address, 1); err != nil {
			fail(err.Error())
			continue
		}
		made, err := s.Store.CreateTarget(ctx, store.Target{ParentID: parent, Kind: store.KindHost, Name: name, Address: address})
		if err != nil {
			fail(err.Error())
			continue
		}
		brought, err := s.inheritedLabels(ctx, made)
		if err != nil {
			fail(err.Error())
			continue
		}
		ping := store.Check{TargetID: made.ID, Kind: "icmp", Enabled: true}
		if !brought[ping.Kind+"\x00"+config.CheckLabel(ping.Kind, nil, made.Address)] {
			if _, err := s.Store.CreateCheck(ctx, ping); err != nil {
				_ = s.Store.DeleteTarget(ctx, made.ID) // leave nothing half-created behind
				fail(err.Error())
				continue
			}
		}
		tr.add(made)
		hosts++
	}
	if hosts > 0 {
		s.reloadScheduler(ctx)
	}
	if failed == nil {
		failed = []importFailure{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"createdHosts": hosts, "createdFolders": folders, "failed": failed})
}
