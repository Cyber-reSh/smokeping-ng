package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"net/http"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/auth"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/secret"
	"github.com/brightcolor/spng/internal/status"
	"github.com/brightcolor/spng/internal/store"
)

// MaskedValue stands in for the value of a header wherever a check is shown. The interface sends it back unchanged
// to keep the saved value of that header, so a header value of exactly these characters cannot be saved. It lives
// here and in the web interface only; the stored value never leaves the server.
const MaskedValue = "••••••"

const unreadableHeaders = "The saved headers of this check cannot be read with the current key file."

const unreadablePassword = "The saved password of this check cannot be read with the current key file. Restore the key file the password was saved with, or enter the password of the check again."

// checkView is a check as the API shows it. Header values are masked; the sealed form never appears.
type checkView struct {
	store.Check
	Label       string     `json:"label"`
	LastError   string     `json:"lastError,omitempty"`
	Note        string     `json:"note,omitempty"`
	Notice      string     `json:"notice,omitempty"`
	CertExpires *time.Time `json:"certExpires,omitempty"`
	// Paths lists the paths the check measures over, with the row of each.
	Paths []pathState `json:"paths"`
	// EffectiveSelection is the selection the check measures over: its own, or the one it follows from host and
	// folders, or the path Server.
	EffectiveSelection *store.PathSelection `json:"effectiveSelection"`
	// InheritedFrom names the folder check an inherited row copies; InheritedEnded says that the folder check is
	// gone or the host left the folder, so the row keeps its measurements and measures no more.
	InheritedFrom  *inheritedFrom `json:"inheritedFrom,omitempty"`
	InheritedEnded bool           `json:"inheritedEnded,omitempty"`
	// Status says how the check's own row is doing right now. Only the list of targets fills it.
	Status *status.Status `json:"status,omitempty"`
	// Warning says that the own source address of the check does not belong to this machine at the moment.
	Warning *notice `json:"warning,omitempty"`
}

type inheritedFrom struct {
	CheckID  int64  `json:"checkId"`
	TargetID int64  `json:"targetId"`
	Name     string `json:"name"`
}

// view builds the answer for one check, reading the paths it needs.
func (s *server) view(ctx context.Context, c store.Check, address string) checkView {
	pc, err := s.loadPathContext(ctx, nil)
	if err != nil {
		slog.Error("the places of a check could not be read", "check", c.ID, "problem", err.Error())
	}
	return s.viewIn(c, address, pc)
}

// viewIn builds the answer for one check of the host with the given address. Every answer that holds a check runs
// through here, and maskSettings is the only place that reads the headers.
func (s *server) viewIn(c store.Check, address string, pc pathContext) checkView {
	label := config.CheckLabel(c.Kind, c.Settings, address)
	masked, unreadable := maskSettings(c, s.Sealer)
	v := checkView{Check: masked, Label: label, Warning: sourceNotice(config.ParseCheckSettings(c.Settings).SourceAddress)}
	v.LastError, _ = s.Scheduler.LastError(c.ID)
	v.Note = v.LastError
	if unreadable != "" {
		v.Note = unreadable
	}
	hints := s.Scheduler.Hints(c.ID)
	v.Notice = hints.Notice
	if end := hints.CertExpires; !end.IsZero() {
		v.CertExpires = &end
	}
	v.Paths = s.statesOf(c, pc)
	eff, onHost := pc.effective[c.ID]
	if !onHost {
		eff = pc.folderSelection(c)
	}
	if eff == nil {
		eff = &store.PathSelection{Paths: []int64{store.ServerPathID}, Groups: []int64{}}
	}
	v.EffectiveSelection = eff
	if c.SourceID != 0 {
		v.InheritedEnded = true
		if source, ok := pc.checks[c.SourceID]; ok {
			folder := pc.targets[source.TargetID]
			v.InheritedFrom = &inheritedFrom{CheckID: source.ID, TargetID: folder.ID, Name: folder.Name}
			v.InheritedEnded = !pc.within(c.TargetID, folder.ID)
		}
	}
	return v
}

// maskSettings returns the check with its secrets hidden: header values and the password of a mail sign-in. The
// second result says why a saved secret cannot be read.
func maskSettings(c store.Check, sealer *secret.Cipher) (store.Check, string) {
	c, problem := maskHeaders(c, sealer)
	c, passwordProblem := maskPassword(c, sealer)
	if problem == "" {
		problem = passwordProblem
	}
	return c, problem
}

// maskPassword shows a saved password as MaskedValue and never its sealed form.
func maskPassword(c store.Check, sealer *secret.Cipher) (store.Check, string) {
	sealed, _ := c.Settings[config.CheckPasswordSealed].(string)
	_, plain := c.Settings[config.CheckPassword]
	if sealed == "" && !plain {
		return c, ""
	}
	out := make(map[string]any, len(c.Settings))
	for k, v := range c.Settings {
		if k != config.CheckPasswordSealed && k != config.CheckPassword {
			out[k] = v
		}
	}
	out[config.CheckPassword] = MaskedValue
	problem := ""
	if sealed != "" {
		if sealer == nil {
			problem = unreadablePassword
		} else if _, err := sealer.Open(sealed); err != nil {
			problem = unreadablePassword
		}
	}
	c.Settings = out
	return c, problem
}

// maskHeaders returns the check with its header values hidden: the sealed headers are opened and shown as
// "Name: ••••••". When they cannot be opened the list is empty and the second result says why.
func maskHeaders(c store.Check, sealer *secret.Cipher) (store.Check, string) {
	sealed, _ := c.Settings[config.CheckHeadersSealed].(string)
	_, plain := c.Settings[config.CheckHeaders]
	if sealed == "" && !plain {
		return c, ""
	}
	out := make(map[string]any, len(c.Settings))
	for k, v := range c.Settings {
		if k != config.CheckHeadersSealed && k != config.CheckHeaders {
			out[k] = v
		}
	}
	var lines []string
	problem := ""
	if sealed != "" {
		var err error
		if lines, err = openHeaders(sealer, sealed); err != nil {
			lines, problem = nil, unreadableHeaders
		}
	}
	if plain { // never saved by this version, but a hand-edited database must not leak either
		if raw, ok := c.Settings[config.CheckHeaders].([]any); ok {
			for _, x := range raw {
				if line, ok := x.(string); ok {
					lines = append(lines, line)
				}
			}
		}
	}
	masked := make([]string, 0, len(lines))
	for _, line := range lines {
		name, _, _ := strings.Cut(line, ":")
		masked = append(masked, strings.TrimSpace(name)+": "+MaskedValue)
	}
	out[config.CheckHeaders] = masked
	c.Settings = out
	return c, problem
}

// openHeaders opens the sealed list of "Name: value" lines.
func openHeaders(sealer *secret.Cipher, sealed string) ([]string, error) {
	if sealer == nil {
		return nil, fmt.Errorf("no key")
	}
	text, err := sealer.Open(sealed)
	if err != nil {
		return nil, err
	}
	var lines []string
	if err := json.Unmarshal([]byte(text), &lines); err != nil {
		return nil, err
	}
	return lines, nil
}

// prepareSettings checks the own settings of a new or changed check and turns them into their stored form. stored
// holds the settings the check has now (nil for a new check); a header whose value is MaskedValue keeps the saved
// value of the header with the same name. With seal the headers are sealed for saving; without it they stay in plain
// form for a test run.
func (s *server) prepareSettings(kind, address string, in, stored map[string]any, seal bool) (map[string]any, error) {
	own, err := config.NormalizeCheckSettings(kind, in)
	if err != nil {
		return nil, err
	}
	if kind == "dns" && own[config.CheckName] == nil {
		if _, perr := netip.ParseAddr(address); perr == nil {
			return nil, apperr.New("invalid_dns_name", "A DNS check on an IP address needs the name to ask for.", "Enter the name in the field name.")
		}
	}
	if config.IsLoginKind(kind) {
		return s.preparePassword(own, stored, seal)
	}
	lines, _ := own[config.CheckHeaders].([]string)
	if len(lines) == 0 {
		return own, nil
	}
	var saved []string
	for _, line := range lines {
		if strings.HasSuffix(line, ": "+MaskedValue) {
			sealedStored, _ := stored[config.CheckHeadersSealed].(string)
			if sealedStored != "" {
				saved, _ = openHeaders(s.Sealer, sealedStored)
			}
			break
		}
	}
	resolved := make([]string, 0, len(lines))
	for _, line := range lines {
		name, value, _ := strings.Cut(line, ":")
		if strings.TrimSpace(value) != MaskedValue {
			resolved = append(resolved, line)
			continue
		}
		kept := ""
		for _, old := range saved {
			if oldName, _, _ := strings.Cut(old, ":"); strings.EqualFold(strings.TrimSpace(oldName), strings.TrimSpace(name)) {
				kept = old
				break
			}
		}
		if kept == "" {
			return nil, apperr.New("header_value_missing",
				fmt.Sprintf("The header %s has no saved value to keep.", strings.TrimSpace(name)), "Enter the value again.")
		}
		resolved = append(resolved, kept)
	}
	if !seal {
		own[config.CheckHeaders] = resolved
		return own, nil
	}
	if s.Sealer == nil {
		return nil, apperr.New("headers_unavailable", "Headers cannot be saved because no key file is loaded.", "Restart Smokeping-ng so that it creates its key file, then try again.")
	}
	text, err := json.Marshal(resolved)
	if err != nil {
		return nil, err
	}
	sealedText, err := s.Sealer.Seal(string(text))
	if err != nil {
		return nil, err
	}
	delete(own, config.CheckHeaders)
	own[config.CheckHeadersSealed] = sealedText
	return own, nil
}

// preparePassword turns the password of a mail sign-in into its stored form. MaskedValue keeps the saved password;
// with seal the password is sealed for saving, without it the plain password goes to a test run.
func (s *server) preparePassword(own, stored map[string]any, seal bool) (map[string]any, error) {
	password, has := own[config.CheckPassword].(string)
	if !has {
		return own, nil
	}
	if password == MaskedValue {
		saved, _ := stored[config.CheckPasswordSealed].(string)
		if saved == "" {
			return nil, apperr.New("password_missing", "The check has no saved password to keep.", "Enter the password again.")
		}
		if seal {
			delete(own, config.CheckPassword)
			own[config.CheckPasswordSealed] = saved
			return own, nil
		}
		if s.Sealer == nil {
			return nil, apperr.New("password_unreadable", unreadablePassword, "Enter the password again.")
		}
		plain, err := s.Sealer.Open(saved)
		if err != nil {
			return nil, apperr.New("password_unreadable", unreadablePassword, "Enter the password again.")
		}
		own[config.CheckPassword] = plain
		return own, nil
	}
	if !seal {
		return own, nil
	}
	if s.Sealer == nil {
		return nil, apperr.New("password_unavailable", "The password cannot be saved because no key file is loaded.", "Restart Smokeping-ng so that it creates its key file, then try again.")
	}
	sealed, err := s.Sealer.Seal(password)
	if err != nil {
		return nil, err
	}
	delete(own, config.CheckPassword)
	own[config.CheckPasswordSealed] = sealed
	return own, nil
}

// checkRejectStep refuses a check of the depth reject whose step is shorter than probe.login.reject_min_interval_seconds:
// every round is a failed login in the log of the server, and a server or a tool such as fail2ban may block this
// machine after a few. step is the step of the check in seconds, 0 for the step of the setting check.step_seconds.
func (s *server) checkRejectStep(kind string, own map[string]any, step int) error {
	if !config.IsLoginKind(kind) {
		return nil
	}
	if depth, _ := own[config.CheckDepth].(string); depth != config.DepthReject {
		return nil
	}
	vals := s.Settings.Current()
	least := vals.Int("probe.login.reject_min_interval_seconds")
	if step == 0 {
		step = vals.Int("check.step_seconds")
	}
	if least <= 0 || step >= least {
		return nil
	}
	return apperr.New("step_too_short",
		fmt.Sprintf("A check with wrong credentials needs a step of at least %d seconds, and this one has %d. Every round is a failed login at the server, and a server may block an address that fails too often.", least, step),
		fmt.Sprintf("Set the step of the check to %d seconds or more. The limit is the setting probe.login.reject_min_interval_seconds.", least))
}

// normalizeStep checks a step in seconds; a step equal to the setting is stored as 0 so the check keeps following it.
func (s *server) normalizeStep(step int) (int, error) {
	if step == 0 {
		return 0, nil
	}
	if err := config.Validate("check.step_seconds", strconv.Itoa(step)); err != nil {
		return 0, err
	}
	if step == s.Settings.Current().Int("check.step_seconds") {
		return 0, nil
	}
	return step, nil
}

func unknownKind(kind string) error {
	return apperr.New("unknown_check_kind", fmt.Sprintf("The check kind %q is not available.", kind),
		fmt.Sprintf("Use one of: %s.", strings.Join(config.CheckKinds, ", ")))
}

// hostTarget loads a target and makes sure it is a host.
func (s *server) hostTarget(ctx context.Context, id int64) (store.Target, error) {
	t, err := s.Store.GetTarget(ctx, id)
	if err != nil {
		return store.Target{}, err
	}
	if t.Kind != store.KindHost {
		return store.Target{}, apperr.New("target_not_host", fmt.Sprintf("%q is a folder; checks belong to hosts.", t.Name), "Choose a host inside the folder.")
	}
	return t, nil
}

type addCheckRequest struct {
	Kind        string         `json:"kind"`
	StepSeconds int            `json:"stepSeconds"`
	Enabled     *bool          `json:"enabled"`
	Settings    map[string]any `json:"settings"`
	CopyFrom    int64          `json:"copyFrom"` // a check whose saved header values fill in the masked ones
	// Selection holds the paths and groups the check measures over; empty means the path Server only.
	Selection *store.PathSelection `json:"selection"`
}

// apperrCode returns the code of a readable error, or "".
func apperrCode(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

// addCheck adds a check to an existing host.
func (s *server) addCheck(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req addCheckRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	host, err := s.Store.GetTarget(r.Context(), id) // a folder takes checks for every host inside
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !config.ValidCheckKind(req.Kind) {
		writeError(w, r, unknownKind(req.Kind))
		return
	}
	step, err := s.normalizeStep(req.StepSeconds)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var stored map[string]any
	if req.CopyFrom != 0 {
		source, err := s.Store.GetCheck(r.Context(), req.CopyFrom)
		if code := apperrCode(err); code == "check_not_found" {
			writeError(w, r, apperr.New("check_not_found", "The check to copy from no longer exists.", "Close the form and start again from an existing check."))
			return
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		if source.Kind != req.Kind {
			writeError(w, r, apperr.New("copy_kind_mismatch", "A copy keeps the kind of its check.",
				fmt.Sprintf("Choose the kind %s or add a new check instead.", source.Kind)))
			return
		}
		stored = source.Settings
	}
	own, err := s.prepareSettings(req.Kind, host.Address, req.Settings, stored, true)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.checkRejectStep(req.Kind, own, step); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.roomForChecks(r.Context(), host.Address, 1); err != nil {
		writeError(w, r, err)
		return
	}
	enabled := req.Enabled == nil || *req.Enabled
	c, err := s.Store.CreateCheck(r.Context(), store.Check{TargetID: id, Kind: req.Kind, StepSeconds: step, Enabled: enabled, Settings: own, Selection: req.Selection})
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	writeJSON(w, http.StatusCreated, map[string]any{"check": s.view(r.Context(), c, host.Address)})
}

// deleteCheck removes a check with its rounds.
func (s *server) deleteCheck(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if c, err := s.Store.GetCheck(r.Context(), id); err == nil && c.ParentID != 0 {
		writeError(w, r, pathRowError())
		return
	}
	if err := s.Store.DeleteCheck(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	s.reloadScheduler(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

type testCheckRequest struct {
	TargetID int64          `json:"targetId"`
	CheckID  int64          `json:"checkId"`
	Kind     string         `json:"kind"`
	Settings map[string]any `json:"settings"`
}

// testCheck measures one round of a check as it is typed in the form, without saving anything.
func (s *server) testCheck(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req testCheckRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	host, err := s.hostTarget(r.Context(), req.TargetID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !config.ValidCheckKind(req.Kind) {
		writeError(w, r, unknownKind(req.Kind))
		return
	}
	var stored map[string]any
	if req.CheckID != 0 {
		existing, err := s.Store.GetCheck(r.Context(), req.CheckID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		stored = existing.Settings
	}
	own, err := s.prepareSettings(req.Kind, host.Address, req.Settings, stored, false)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.Scheduler.Test(r.Context(), req.Kind, host.Address, own)
	if err != nil {
		writeError(w, r, err)
		return
	}
	rtts := res.RTTs
	if rtts == nil {
		rtts = []float64{}
	}
	result := map[string]any{
		"sent": res.Sent, "rtts": rtts, "lossPercent": math.Round(res.LossPercent*10) / 10, "note": res.Note,
	}
	if !res.CertExpires.IsZero() {
		result["certExpires"] = res.CertExpires.UTC().Format(time.RFC3339)
	}
	if len(res.Stages) > 0 {
		result["stages"] = res.Stages
	}
	if a := res.Answer; a != nil {
		result["answer"] = map[string]any{"protocol": a.Proto, "status": a.Status, "contentType": a.ContentType, "size": a.Size, "snippet": a.Snippet}
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

// roomForChecks refuses adding n checks when they would go beyond check.max_checks or, for a host with an address,
// beyond check.max_checks_per_address.
func (s *server) roomForChecks(ctx context.Context, address string, n int) error {
	if n <= 0 {
		return nil
	}
	vals := s.Settings.Current()
	if most := vals.Int("check.max_checks"); most > 0 {
		have, err := s.Store.CountChecks(ctx)
		if err != nil {
			return err
		}
		if have+n > most {
			return apperr.New("too_many_checks",
				fmt.Sprintf("Smokeping-ng holds %d checks, and %d more would go beyond %d, the limit of the setting check.max_checks.", have, n, most),
				"Remove checks you no longer need, or let an administrator raise check.max_checks.")
		}
	}
	if most := vals.Int("check.max_checks_per_address"); most > 0 && strings.TrimSpace(address) != "" {
		have, err := s.Store.CountChecksAt(ctx, address)
		if err != nil {
			return err
		}
		if have+n > most {
			return apperr.New("too_many_checks",
				fmt.Sprintf("The address %s has %d checks, and %d more would go beyond %d, the limit of the setting check.max_checks_per_address.", strings.TrimSpace(address), have, n, most),
				"Remove checks of this address you no longer need, or let an administrator raise check.max_checks_per_address.")
		}
	}
	return nil
}
