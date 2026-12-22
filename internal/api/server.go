// Package api is the HTTP layer: the REST API under /api/v1, the health check and the web interface.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/auth"
	"github.com/brightcolor/spng/internal/detect"
	"github.com/brightcolor/spng/internal/notify"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/secret"
	"github.com/brightcolor/spng/internal/settings"
	"github.com/brightcolor/spng/internal/store"
)

// Scheduler is the part of the scheduler the API uses.
type Scheduler interface {
	Reload(ctx context.Context) error
	LastError(checkID int64) (string, bool)
	Health() scheduler.Health
	Hints(checkID int64) scheduler.Hints
	Test(ctx context.Context, kind, address string, settings map[string]any) (scheduler.TestResult, error)
	TestFrom(ctx context.Context, kind, address string, settings map[string]any, source string) (scheduler.TestResult, error)
}

// Alerts is the part of the alert engine the API uses: it reads rules and targets again after a change.
type Alerts interface {
	Reload(ctx context.Context) error
}

// Notifier is the part of the notification service the API uses: it manages channels and sends test messages.
type Notifier interface {
	List(ctx context.Context) ([]notify.ChannelView, error)
	Save(ctx context.Context, id int64, in notify.ChannelInput) (notify.ChannelView, error)
	Remove(ctx context.Context, id int64) error
	Test(ctx context.Context, id int64, raw string) (notify.TestResult, error)
	Schemes() []string
}

// Deps are the parts the server is built from.
type Deps struct {
	Store     *store.Store
	Auth      *auth.Service
	Settings  *settings.Manager
	Scheduler Scheduler
	Alerts    Alerts            // nil when alarms are not wired, for example in tests
	Notify    Notifier          // nil when notifications are not wired; the channel paths then answer with a readable error
	Trace     Tracing           // nil when path traces are not wired; the trace paths then answer trace_disabled
	Agents    AgentHub          // nil when agents are not wired; the agent paths then answer agents_disabled
	Sealer    *secret.Cipher    // seals the header values of HTTP checks; nil refuses to save headers
	Probe     probe.Probe       // used for the test pings when an endpoint is added
	Resolver  detect.Resolver   // nil means the system resolver
	Ports     detect.PortProber // nil means a real TCP connection attempt per port
	Web       fs.FS             // the built web interface (index.html and assets/); nil serves a plain notice
	Version   string
	Now       func() time.Time // nil means time.Now
}

type server struct {
	Deps
	setupDone atomic.Bool
	actions   *actionLimiter // tests, traces and port searches per account
	files     assetFiles     // the compressed files of the interface
	proxyNote sync.Once      // the hint about an ignored X-Forwarded-For is said once
}

// knownPaths lists the shapes of the API paths, so that a wrong method can be told from an unknown path.
var knownPaths = []*regexp.Regexp{
	regexp.MustCompile(`^/api/v1/(status|setup|session|health|detect|targets|series|settings|alerts|alert-rules|notification-channels|notification-tests|imports|paths|path-groups|trash)$`),
	regexp.MustCompile(`^/api/v1/trash/(targets|checks)/\d+(/restore)?$`),
	regexp.MustCompile(`^/api/v1/account/totp(/setup|/enable|/disable|/recovery-codes)?$`),
	regexp.MustCompile(`^/api/v1/paths/(\d+|test)$`),
	regexp.MustCompile(`^/api/v1/paths/\d+/token$`),
	regexp.MustCompile(`^/api/v1/agent/(jobs|results|traces)$`),
	regexp.MustCompile(`^/api/v1/path-groups/[^/]+$`),
	regexp.MustCompile(`^/api/v1/imports/(preview|rrd|rrd/match)$`),
	regexp.MustCompile(`^/api/v1/checks/(\d+|test)$`),
	regexp.MustCompile(`^/api/v1/checks/\d+/stages$`),
	regexp.MustCompile(`^/api/v1/targets/[^/]+/checks$`),
	regexp.MustCompile(`^/api/v1/targets/[^/]+/clone$`),
	regexp.MustCompile(`^/api/v1/alert-rules/[^/]+$`),
	regexp.MustCompile(`^/api/v1/notification-channels/[^/]+$`),
	regexp.MustCompile(`^/api/v1/targets/[^/]+$`),
	regexp.MustCompile(`^/api/v1/targets/[^/]+/series$`),
	regexp.MustCompile(`^/api/v1/targets/[^/]+/traces$`),
	regexp.MustCompile(`^/api/v1/traces/[^/]+$`),
	regexp.MustCompile(`^/api/v1/settings/[^/]+$`),
}

// NewServer builds the HTTP handler.
func NewServer(d Deps) http.Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Resolver == nil {
		d.Resolver = detect.DefaultResolver
	}
	if d.Ports == nil {
		d.Ports = detect.TCPProber{}
	}
	s := &server{Deps: d, actions: newActionLimiter()}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/v1/status", s.status)
	mux.HandleFunc("POST /api/v1/setup", s.setup)
	mux.HandleFunc("GET /api/v1/session", s.authed(s.whoami))
	mux.HandleFunc("POST /api/v1/session", s.login)
	mux.HandleFunc("DELETE /api/v1/session", s.logout)
	mux.HandleFunc("GET /api/v1/account/totp", s.authed(s.twoFactorState))
	mux.HandleFunc("POST /api/v1/account/totp/setup", s.authed(s.beginTwoFactor))
	mux.HandleFunc("POST /api/v1/account/totp/enable", s.authed(s.enableTwoFactor))
	mux.HandleFunc("POST /api/v1/account/totp/disable", s.authed(s.disableTwoFactor))
	mux.HandleFunc("POST /api/v1/account/totp/recovery-codes", s.authed(s.newRecoveryCodes))
	mux.HandleFunc("GET /api/v1/health", s.authed(s.measuring))
	mux.HandleFunc("GET /api/v1/targets", s.authed(s.listTargets))
	mux.HandleFunc("POST /api/v1/targets", s.authed(s.createTarget))
	mux.HandleFunc("PATCH /api/v1/targets/{id}", s.authed(s.patchTarget))
	mux.HandleFunc("DELETE /api/v1/targets/{id}", s.authed(s.deleteTarget))
	mux.HandleFunc("POST /api/v1/targets/{id}/checks", s.authed(s.addCheck))
	mux.HandleFunc("POST /api/v1/targets/{id}/clone", s.authed(s.cloneTarget))
	mux.HandleFunc("PATCH /api/v1/checks/{id}", s.authed(s.patchCheck))
	mux.HandleFunc("DELETE /api/v1/checks/{id}", s.authed(s.deleteCheck))
	mux.HandleFunc("POST /api/v1/checks/test", s.authed(s.throttled(s.testCheck)))
	mux.HandleFunc("GET /api/v1/targets/{id}/series", s.authed(s.series))
	mux.HandleFunc("GET /api/v1/series", s.authed(s.seriesMany))
	mux.HandleFunc("GET /api/v1/checks/{id}/stages", s.authed(s.checkStages))
	mux.HandleFunc("POST /api/v1/targets/{id}/traces", s.authed(s.throttled(s.traceTarget)))
	mux.HandleFunc("GET /api/v1/targets/{id}/traces", s.authed(s.listTraces))
	mux.HandleFunc("GET /api/v1/traces/{id}", s.authed(s.getTrace))
	mux.HandleFunc("POST /api/v1/detect", s.authed(s.throttled(s.detect)))
	mux.HandleFunc("POST /api/v1/imports/preview", s.authed(s.previewImport))
	mux.HandleFunc("POST /api/v1/imports", s.authed(s.runImport))
	mux.HandleFunc("POST /api/v1/imports/rrd/match", s.authed(s.matchRRD))
	mux.HandleFunc("POST /api/v1/imports/rrd", s.authed(s.importRRD))
	mux.HandleFunc("GET /api/v1/trash", s.authed(s.listTrash))
	mux.HandleFunc("DELETE /api/v1/trash", s.authed(s.emptyTrash))
	mux.HandleFunc("POST /api/v1/trash/targets/{id}/restore", s.authed(s.restoreTarget))
	mux.HandleFunc("DELETE /api/v1/trash/targets/{id}", s.authed(s.purge(func(r *http.Request, id int64) error { return s.Store.PurgeTarget(r.Context(), id) })))
	mux.HandleFunc("POST /api/v1/trash/checks/{id}/restore", s.authed(s.restoreCheck))
	mux.HandleFunc("DELETE /api/v1/trash/checks/{id}", s.authed(s.purge(func(r *http.Request, id int64) error { return s.Store.PurgeCheck(r.Context(), id) })))
	mux.HandleFunc("GET /api/v1/settings", s.authed(s.listSettings))
	mux.HandleFunc("PUT /api/v1/settings/{key}", s.authed(s.putSetting))
	mux.HandleFunc("DELETE /api/v1/settings/{key}", s.authed(s.resetSetting))
	mux.HandleFunc("GET /api/v1/alerts", s.authed(s.listAlerts))
	mux.HandleFunc("GET /api/v1/alert-rules", s.authed(s.listAlertRules))
	mux.HandleFunc("POST /api/v1/alert-rules", s.authed(s.createAlertRule))
	mux.HandleFunc("PATCH /api/v1/alert-rules/{id}", s.authed(s.patchAlertRule))
	mux.HandleFunc("DELETE /api/v1/alert-rules/{id}", s.authed(s.deleteAlertRule))
	mux.HandleFunc("GET /api/v1/notification-channels", s.authed(s.listChannels))
	mux.HandleFunc("POST /api/v1/notification-channels", s.authed(s.createChannel))
	mux.HandleFunc("PATCH /api/v1/notification-channels/{id}", s.authed(s.patchChannel))
	mux.HandleFunc("DELETE /api/v1/notification-channels/{id}", s.authed(s.deleteChannel))
	mux.HandleFunc("POST /api/v1/notification-tests", s.authed(s.throttled(s.testChannel)))
	mux.HandleFunc("GET /api/v1/paths", s.authed(s.listPaths))
	mux.HandleFunc("POST /api/v1/paths", s.authed(s.createPath))
	mux.HandleFunc("POST /api/v1/paths/test", s.authed(s.throttled(s.testPath)))
	mux.HandleFunc("PATCH /api/v1/paths/{id}", s.authed(s.patchPath))
	mux.HandleFunc("DELETE /api/v1/paths/{id}", s.authed(s.deletePath))
	mux.HandleFunc("POST /api/v1/paths/{id}/token", s.authed(s.issueToken))
	mux.HandleFunc("DELETE /api/v1/paths/{id}/token", s.authed(s.revokeToken))
	mux.HandleFunc("GET /api/v1/agent/jobs", s.agentAuthed(s.agentJobs))
	mux.HandleFunc("POST /api/v1/agent/results", s.agentAuthed(s.agentResults))
	mux.HandleFunc("POST /api/v1/agent/traces", s.agentAuthed(s.agentTraces))
	mux.HandleFunc("GET /api/v1/path-groups", s.authed(s.listPathGroups))
	mux.HandleFunc("POST /api/v1/path-groups", s.authed(s.createPathGroup))
	mux.HandleFunc("PATCH /api/v1/path-groups/{id}", s.authed(s.patchPathGroup))
	mux.HandleFunc("DELETE /api/v1/path-groups/{id}", s.authed(s.deletePathGroup))
	mux.HandleFunc("/api/", s.apiFallback)
	// Pages and assets take every method and refuse the wrong ones themselves; this keeps them from
	// clashing with the method-less /api/ fallback in the mux.
	mux.HandleFunc("/assets/", s.assets)
	mux.HandleFunc("/setup", s.index)
	mux.HandleFunc("/", s.index)

	return s.protect(s.compress(s.recoverPanics(s.setupGate(s.requireJSON(mux)))))
}

// protect adds the headers that tell a browser what a page of Smokeping-ng may load and who may embed it. The
// values come from the settings server.content_security_policy, server.frame_options and server.referrer_policy;
// an empty one leaves its header out, for a proxy that sets it.
func (s *server) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, h := s.Settings.Current(), w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		for header, key := range map[string]string{
			"Content-Security-Policy": "server.content_security_policy",
			"X-Frame-Options":         "server.frame_options",
			"Referrer-Policy":         "server.referrer_policy",
		} {
			if value := v.String(key); value != "" {
				h.Set(header, value)
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic while handling a request", "method", r.Method, "path", r.URL.Path, "panic", fmt.Sprint(rec))
				writeError(w, r, fmt.Errorf("panic: %v", rec))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// needsSetup reports whether the first-run setup is still open. Once it is closed it never reopens,
// so the answer is remembered.
func (s *server) needsSetup(ctx context.Context) bool {
	if s.setupDone.Load() {
		return false
	}
	need, err := s.Auth.NeedsSetup(ctx)
	if err != nil {
		return false
	}
	if !need {
		s.setupDone.Store(true)
	}
	return need
}

// setupGate sends every page to /setup while no administrator exists and hides /setup afterwards.
// Health, API and asset paths stay reachable at all times.
func (s *server) setupGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		exempt := p == "/healthz" || strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/assets/")
		need := s.needsSetup(r.Context())
		switch {
		case p == "/setup" && !need:
			http.Error(w, "This page does not exist.", http.StatusNotFound)
		case need && !exempt && p != "/setup":
			http.Redirect(w, r, "/setup", http.StatusFound)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// requireJSON refuses API requests that change something and do not carry the JSON content type, with or without
// a body. A form on another site, a neighbouring subdomain included, cannot send that type, and a script there
// would need the permission of this server, which it never gives. DELETE needs that permission anyway. The upload
// of an RRD file is the one exception: it carries the file itself as application/octet-stream, which a form
// cannot send either.
func (s *server) requireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) &&
			!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") &&
			!(r.URL.Path == "/api/v1/imports/rrd" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/octet-stream")) {
			writeError(w, r, apperr.New("unsupported_media_type", "The request must be sent as JSON.",
				"Send the header Content-Type: application/json, also when the request has no body."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) apiFallback(w http.ResponseWriter, r *http.Request) {
	for _, re := range knownPaths {
		if re.MatchString(r.URL.Path) {
			writeError(w, r, apperr.New("method_not_allowed",
				fmt.Sprintf("The method %s is not available for %s.", r.Method, r.URL.Path), "Check the API description for the methods of this address."))
			return
		}
	}
	writeError(w, r, notFound(fmt.Sprintf("There is no API endpoint at %s.", r.URL.Path)))
}

// maxBodyBytes is the largest JSON request body the API reads: 1 MiB.
const maxBodyBytes = 1 << 20

// decode reads a JSON request body of at most maxBodyBytes.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return apperr.New("request_too_large", "The request is larger than 1 MB.", "Send less data per request, for example split a long import list into several parts.")
		}
		return apperr.New("invalid_json", "The request body is not valid JSON.",
			"Send a JSON object, for example {\"name\": \"Router\"}, with the header Content-Type: application/json.")
	}
	return nil
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DB().PingContext(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, errorBody{apperr.New("database_unavailable",
			"The database does not answer.", "Check the data folder and the server log.")})
		return
	}
	// The address answers 200 also while the measuring has a problem: a proxy that takes an unhealthy server out would
	// hide the interface that explains it. A monitor reads the status; the details need a sign-in.
	status := "ok"
	if len(s.Scheduler.Health().Problems) > 0 {
		status = "degraded"
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"setupRequired": s.needsSetup(r.Context()),
		"version":       s.Version,
		"language":      s.Settings.Current().String("ui.default_language"),
		// The setup page names the password rule before anyone types; the length is no secret.
		"passwordMinLength": s.Settings.Current().Int("auth.password_min_length"),
	})
}

// authed wraps a handler that needs a signed-in user.
func (s *server) authed(h func(http.ResponseWriter, *http.Request, auth.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(s.Auth.CookieName())
		if err != nil {
			writeError(w, r, auth.ErrUnauthenticated)
			return
		}
		u, err := s.Auth.Session(r.Context(), c.Value)
		if err != nil {
			writeError(w, r, err)
			return
		}
		h(w, r, u)
	}
}

func (s *server) setSessionCookie(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	http.SetCookie(w, &http.Cookie{
		Name: s.Auth.CookieName(), Value: sess.ID, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure:  r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		Expires: sess.ExpiresAt, MaxAge: int(time.Until(sess.ExpiresAt).Seconds()),
	})
}

func (s *server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: s.Auth.CookieName(), Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: -1,
	})
}

// onlyRead answers false and writes the error when the request is neither GET nor HEAD.
func onlyRead(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	writeError(w, r, apperr.New("method_not_allowed", fmt.Sprintf("The method %s is not available for %s.", r.Method, r.URL.Path),
		"Open this address in the browser with a normal page request."))
	return false
}

func (s *server) index(w http.ResponseWriter, r *http.Request) {
	if !onlyRead(w, r) {
		return
	}
	if s.Web == nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "Smokeping-ng is running. The web interface is not part of this build; the API is available under /api/v1.")
		return
	}
	body, err := fs.ReadFile(s.Web, "index.html")
	if err != nil {
		writeError(w, r, fmt.Errorf("index.html missing: %w", err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(body)
}

func parseID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, notFound(fmt.Sprintf("There is no item %q.", r.PathValue("id")))
	}
	return id, nil
}

func (s *server) reloadScheduler(ctx context.Context) {
	if err := s.Scheduler.Reload(ctx); err != nil {
		slog.Error("the scheduler could not reload the checks", "problem", err.Error())
	}
	s.reloadAlerts(ctx)
}

// reloadAlerts lets the alert engine read rules, targets and checks again.
func (s *server) reloadAlerts(ctx context.Context) {
	if s.Alerts == nil {
		return
	}
	if err := s.Alerts.Reload(ctx); err != nil {
		slog.Error("the alert engine could not reload the rules", "problem", err.Error())
	}
}
