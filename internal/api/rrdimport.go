package api

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/auth"
	"github.com/brightcolor/smokeping-ng/internal/importer"
	"github.com/brightcolor/smokeping-ng/internal/rrd"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

func (s *server) rrdOptions() importer.RRDOptions {
	vals := s.Settings.Current()
	return importer.RRDOptions{
		Function:     vals.String("import.rrd_function"),
		PingPrefix:   vals.String("import.rrd_ping_prefix"),
		LossSource:   vals.String("import.rrd_loss_source"),
		MedianSource: vals.String("import.rrd_median_source"),
	}
}

type rrdMatchRequest struct {
	Paths []string `json:"paths"`
}

type rrdMatch struct {
	Path     string `json:"path"`
	TargetID int64  `json:"targetId"` // 0 when no host fits
	HostPath string `json:"hostPath,omitempty"`
}

// matchRRD tells which host every RRD file belongs to, judged by the path of the file below the data folder of
// SmokePing. Files without a clear match come back with targetId 0, so the page can ask which host they belong to.
func (s *server) matchRRD(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req rrdMatchRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if len(req.Paths) == 0 {
		writeError(w, r, apperr.New("import_empty", "There are no files to match.", "Choose the folder with the RRD files of SmokePing."))
		return
	}
	if max := s.Settings.Current().Int("import.max_entries"); len(req.Paths) > max {
		writeError(w, r, apperr.New("too_many_entries",
			fmt.Sprintf("The selection holds %d files; one import may hold at most %d.", len(req.Paths), max),
			"Import the folders one after another, or raise the setting import.max_entries."))
		return
	}
	targets, err := s.Store.ListTargets(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	tr := newTree(targets)
	matches := make([]rrdMatch, 0, len(req.Paths))
	for _, p := range req.Paths {
		m := rrdMatch{Path: p}
		if host, ok := importer.MatchRRDPath(p, targets); ok {
			m.TargetID, m.HostPath = host.ID, tr.pathOf(host.ID)
		}
		matches = append(matches, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}

type rrdLevelResult struct {
	BucketSeconds int       `json:"bucketSeconds"`
	Found         int       `json:"found"` // buckets in the file
	Added         int       `json:"added"` // buckets that are new in the database
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
}

// importRRD takes over the measurements of one RRD file into the ping check of a host. The query holds the number
// of the host (target) and the path of the file for messages (file); the body is the file itself.
func (s *server) importRRD(w http.ResponseWriter, r *http.Request, _ auth.User) {
	ctx := r.Context()
	file := strings.TrimSpace(r.URL.Query().Get("file"))
	if file == "" {
		file = "the uploaded file"
	}
	targetID, err := strconv.ParseInt(r.URL.Query().Get("target"), 10, 64)
	if err != nil || targetID < 1 {
		writeError(w, r, apperr.New("target_required", "The request does not say which host the file belongs to.", "Choose the host for the file and send its number in the parameter target."))
		return
	}
	target, err := s.Store.GetTarget(ctx, targetID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if target.Kind != store.KindHost {
		writeError(w, r, apperr.New("target_not_host", fmt.Sprintf("%q is a folder; measurements belong to a host.", target.Name), "Choose a host."))
		return
	}
	checks, err := s.Store.ListChecks(ctx)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var check store.Check
	for _, c := range checks {
		if c.TargetID == targetID && c.Kind == "icmp" && c.ParentID == 0 {
			check = c
			break
		}
	}
	if check.ID == 0 {
		writeError(w, r, apperr.New("no_check", fmt.Sprintf("The host %q has no ping check that could take the measurements.", target.Name), "Add a ping check to the host first."))
		return
	}

	vals := s.Settings.Current()
	limit := int64(vals.Int("import.rrd_max_file_mb")) << 20
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, r, apperr.New("request_too_large",
				fmt.Sprintf("The file %s is larger than %d MB.", file, vals.Int("import.rrd_max_file_mb")),
				"Raise the setting import.rrd_max_file_mb, or check that the file really is an RRD file of SmokePing."))
			return
		}
		writeError(w, r, apperr.New("upload_interrupted", fmt.Sprintf("The upload of %s was interrupted.", file), "Try again."))
		return
	}
	parsed, err := rrd.Read(bytes.NewReader(body), int64(len(body)), file)
	if err != nil {
		writeError(w, r, err)
		return
	}
	data, err := importer.ConvertRRD(parsed, s.rrdOptions())
	if err != nil {
		writeError(w, r, err)
		return
	}
	levels, _ := store.ParseLevels(vals.List("retention.rollups"))
	ownSince, hasOwn, err := s.Store.FirstMeasuredAt(ctx, check.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !hasOwn {
		ownSince = time.Time{}
	}
	windowed := data.Window(ownSince, s.Now(), levels)

	results := make([]rrdLevelResult, 0, len(data.Levels))
	for _, lv := range data.Levels {
		res := rrdLevelResult{BucketSeconds: lv.BucketSeconds, Found: len(lv.Points)}
		for _, kept := range windowed.Levels {
			if kept.BucketSeconds != lv.BucketSeconds {
				continue
			}
			added, err := s.Store.ImportRollups(ctx, check.ID, kept.BucketSeconds, kept.Points)
			if err != nil {
				writeError(w, r, err)
				return
			}
			res.Added = added
			res.From = kept.Points[0].At
			res.To = kept.Points[len(kept.Points)-1].At.Add(time.Duration(kept.BucketSeconds) * time.Second)
		}
		results = append(results, res)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"targetId": targetID, "pings": data.Pings, "levels": results,
		"ownSince": ownSinceOrNil(ownSince),
	})
}

func ownSinceOrNil(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}
