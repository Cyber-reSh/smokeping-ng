package probe

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

type jmapProbe struct{ loginState }

// NewJMAP returns the probe of JMAP sign-in checks. Every request of a round opens a new HTTPS connection and asks
// for the JMAP session resource with the credentials of the check; with OpenMailbox it then asks the API for the
// mailboxes of the mail account (Mailbox/get). Its time runs from the start of the connection to the end of the last
// answer. 401 and 403 count as a refused sign-in, which ends the round and pauses the check for PauseAfterRefusal.
// The credentials go only to the host of the check: a redirect or an apiUrl on another host is not followed.
func NewJMAP() Probe { return newJMAP(time.Now) }

func newJMAP(now func() time.Time) *jmapProbe { return &jmapProbe{loginState{now: now}} }

// Run implements Probe.
func (p *jmapProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	m := o.Mail
	if m == nil {
		return Result{}, apperr.New("no_mail_login", "The JMAP check has no sign-in to run.", "Open the check and save it again.")
	}
	if m.Port < 1 || m.Port > 65535 {
		return Result{}, apperr.New("invalid_port", "The JMAP check has no valid port.", "Use a port from 1 to 65535.")
	}
	if !strings.HasPrefix(m.Path, "/") {
		return Result{}, apperr.New("invalid_setting", "The JMAP check has no valid path.", "Enter the path of the session resource, for example /.well-known/jmap.")
	}
	if m.Auth != "basic" && m.Auth != "bearer" {
		return Result{}, apperr.New("invalid_setting", "The JMAP check has no valid sign-in method.", "Choose basic or bearer in the check.")
	}
	return p.run(ctx, "jmap", address, o, func(ctx context.Context, d *net.Dialer) attempt {
		s := &jmapSession{address: address, m: m, dialer: d, timeout: o.Timeout, excludeLookup: o.ExcludeLookup}
		return s.signIn(ctx)
	})
}

// jmapSession holds what every sign-in of a round shares.
type jmapSession struct {
	address string
	m       *MailLogin
	dialer  *net.Dialer
	timeout time.Duration
	// excludeLookup leaves the name lookup out of the measured time.
	excludeLookup bool
	// user, pass and noAuth are the credentials of the sign-in being made: those of the check, wrong ones for a
	// check of the depth reject, none at all for the depth ready.
	user, pass string
	noAuth     bool
}

// jmapSessionResource is the part of the JMAP session (RFC 8620, section 2) the check looks at.
type jmapSessionResource struct {
	Accounts        map[string]json.RawMessage `json:"accounts"`
	PrimaryAccounts map[string]string          `json:"primaryAccounts"`
	APIURL          string                     `json:"apiUrl"`
}

const jmapMailCapability = "urn:ietf:params:jmap:mail"

func (s *jmapSession) authorization() string {
	switch {
	case s.noAuth:
		return ""
	case s.m.Auth == "bearer":
		return "Bearer " + s.pass
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(s.user+":"+s.pass))
}

// pin points u at the address of the check and returns the Host header to send. It reports false when u names
// another host than the one of the check (or its server name) or another port than the check: whatever answers
// there must not get the credentials.
func (s *jmapSession) pin(u *url.URL) (string, bool) {
	hostname, header := u.Hostname(), ""
	switch {
	case strings.EqualFold(hostname, s.address):
		if isIP(s.address) && s.m.ServerName != "" {
			header = s.m.ServerName
		}
	case s.m.ServerName != "" && strings.EqualFold(hostname, s.m.ServerName):
		header = u.Host
	default:
		return "", false
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	if port != strconv.Itoa(s.m.Port) {
		return "", false
	}
	u.Host = net.JoinHostPort(s.address, port)
	return header, true
}

// signIn runs one sign-in on a new connection.
func (s *jmapSession) signIn(ctx context.Context) (a attempt) {
	s.user, s.pass, _ = s.m.credentials()
	s.noAuth = s.m.depth() == DepthReady
	rctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	rec := newRecorder()
	rctx = rec.context(rctx)
	transport := &http.Transport{
		DialContext:         s.dialer.DialContext,
		TLSClientConfig:     mailTLSConfig(s.address, s.m),
		TLSHandshakeTimeout: s.timeout,
	}
	defer transport.CloseIdleConnections() // the next sign-in shows the full way again, connection and TLS included
	client := &http.Client{Transport: transport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme != "https" {
			return apperr.New("redirect_without_tls", "The server redirected to an address without TLS, so the check did not follow it.", "Enter the HTTPS address in the check.")
		}
		header, ok := s.pin(next.URL)
		if !ok {
			return apperr.New("redirect_to_other_host",
				fmt.Sprintf("The server redirected to another host or port (%s). The check sends the password only to the host and port of the check.", next.URL.Host),
				"Enter that host and port in the check.")
		}
		if header != "" {
			next.Host = header
		}
		if auth := s.authorization(); auth != "" {
			next.Header.Set("Authorization", auth)
		}
		switch {
		case s.m.FollowRedirects <= 0:
			return http.ErrUseLastResponse
		case len(via) > s.m.FollowRedirects:
			return tooManyRedirects{s.m.FollowRedirects}
		}
		return nil
	}}

	target := &url.URL{Scheme: "https", Host: net.JoinHostPort(s.address, strconv.Itoa(s.m.Port)), Path: s.m.Path}
	if path, query, ok := strings.Cut(s.m.Path, "?"); ok {
		target.Path, target.RawQuery = path, query
	}
	start := time.Now()
	resp, body, err := s.send(rctx, client, http.MethodGet, target, nil)
	if err != nil {
		a.dialErr, a.note = err, s.describe(err)
		return a
	}
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		a.expires = resp.TLS.PeerCertificates[0].NotAfter
	}
	denied := resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden
	if s.noAuth && denied {
		// A server that wants credentials answers the request without them with 401: it is ready.
		rec.rest(StageWork, time.Since(start))
		a.stages = rec.timings()
		a.took = s.exclude(time.Since(start), a.stages)
		return a
	}
	switch {
	case denied && s.m.depth() == DepthReject:
		rec.rest(StageLogin, time.Since(start))
		a.stages = rec.timings()
		a.took = s.exclude(time.Since(start), a.stages)
		return a
	case denied:
		a.refused, a.note = true, refusedNote(s.signInName(), fmt.Sprintf("status %d", resp.StatusCode), s.pass)
		return a
	case s.m.depth() == DepthReject:
		a.note = fmt.Sprintf("The server accepted the sign-in of %s, which should have failed. Check that the server refuses unknown users and wrong passwords.", s.user)
		return a
	case resp.StatusCode != http.StatusOK:
		a.note = fmt.Sprintf("The session resource answered with status %d.", resp.StatusCode)
		return a
	case body == nil:
		a.note = s.tooLarge()
		return a
	}
	var session jmapSessionResource
	switch {
	case json.Unmarshal(body, &session) != nil:
		a.note = "The answer is not a JMAP session: it is not valid JSON. Check the path of the check."
		return a
	case len(session.Accounts) == 0:
		a.note = "The JMAP session has no account for this user."
		return a
	case session.APIURL == "":
		a.note = "The JMAP session names no apiUrl."
		return a
	}
	took := time.Since(start)
	rec.rest(StageLogin, took) // after the lookup, the connection and TLS the server answers the sign-in
	if s.noAuth {
		rec.rest(StageWork, took)
	}

	if s.m.OpenMailbox && !s.noAuth {
		first := took
		took, a.note, a.refused = s.mailboxGet(rctx, client, resp.Request.URL, session, start)
		if a.note != "" {
			return a
		}
		rec.add(StageWork, took-first)
	}
	a.stages = rec.timings()
	a.took = s.exclude(took, a.stages)
	return a
}

// mailboxGet asks the API for the mailboxes of the mail account and returns the time since start.
func (s *jmapSession) mailboxGet(ctx context.Context, client *http.Client, base *url.URL, session jmapSessionResource, start time.Time) (time.Duration, string, bool) {
	account := session.PrimaryAccounts[jmapMailCapability]
	if account == "" {
		return 0, "The JMAP session names no mail account (" + jmapMailCapability + "), so the mailboxes cannot be opened.", false
	}
	ref, err := url.Parse(session.APIURL)
	if err != nil {
		return 0, "The JMAP session names an apiUrl that is not an address.", false
	}
	api := base.ResolveReference(ref)
	if api.Scheme != "https" {
		return 0, "The JMAP session names an apiUrl without TLS, so the check does not send the password there.", false
	}
	if _, ok := s.pin(api); !ok {
		return 0, fmt.Sprintf("The JMAP session names an apiUrl on another host (%s). The check sends the password only to the host of the check.", api.Hostname()), false
	}
	call, _ := json.Marshal(map[string]any{
		"using":       []string{"urn:ietf:params:jmap:core", jmapMailCapability},
		"methodCalls": []any{[]any{"Mailbox/get", map[string]any{"accountId": account, "properties": []string{"id"}}, "0"}},
	})
	resp, body, err := s.send(ctx, client, http.MethodPost, api, call)
	if err != nil {
		return 0, s.describe(err), false
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return 0, refusedNote(s.signInName(), fmt.Sprintf("status %d from the API", resp.StatusCode), s.pass), true
	case resp.StatusCode != http.StatusOK:
		return 0, fmt.Sprintf("The JMAP API answered Mailbox/get with status %d.", resp.StatusCode), false
	case body == nil:
		return 0, s.tooLarge(), false
	}
	var answer struct {
		MethodResponses [][]json.RawMessage `json:"methodResponses"`
	}
	if json.Unmarshal(body, &answer) != nil || len(answer.MethodResponses) == 0 || len(answer.MethodResponses[0]) < 2 {
		return 0, "The JMAP API sent no answer to Mailbox/get.", false
	}
	var name string
	_ = json.Unmarshal(answer.MethodResponses[0][0], &name)
	switch name {
	case "Mailbox/get":
		return time.Since(start), "", false
	case "error":
		var problem struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(answer.MethodResponses[0][1], &problem)
		return 0, fmt.Sprintf("The JMAP API answered Mailbox/get with the error %s.", serverWords(problem.Type, s.m.Password)), false
	}
	return 0, fmt.Sprintf("The JMAP API answered Mailbox/get with %s.", serverWords(name, s.m.Password)), false
}

// send makes one request with the credentials and reads the answer up to MaxBodyBytes. body is nil when the answer
// is larger.
func (s *jmapSession) send(ctx context.Context, client *http.Client, method string, target *url.URL, payload []byte) (*http.Response, []byte, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return nil, nil, err
	}
	if header, _ := s.pin(req.URL); header != "" {
		req.Host = header
	}
	if auth := s.authorization(); auth != "" {
		req.Header.Set("Authorization", auth)
	}
	req.Header.Set("Accept", "application/json")
	if s.m.UserAgent != "" {
		req.Header.Set("User-Agent", s.m.UserAgent)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	limit := s.m.MaxBodyBytes
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > limit {
		return resp, nil, nil
	}
	return resp, data, nil
}

// exclude takes the lookup out of the time when the check leaves it out.
func (s *jmapSession) exclude(took time.Duration, t Timings) time.Duration {
	return Options{ExcludeLookup: s.excludeLookup}.total(took, t)
}

func (s *jmapSession) signInName() string {
	if s.user != "" {
		return s.user
	}
	return "the token of the check"
}

func (s *jmapSession) tooLarge() string {
	size := fmt.Sprintf("%d bytes", s.m.MaxBodyBytes)
	if s.m.MaxBodyBytes >= 1024 && s.m.MaxBodyBytes%1024 == 0 {
		size = fmt.Sprintf("%d KB", s.m.MaxBodyBytes/1024)
	}
	return fmt.Sprintf("The answer is larger than %s, the most a check reads. Raise the setting probe.http.max_body_kb.", size)
}

func (s *jmapSession) describe(err error) string {
	if note := describeTLSError(err); note != "" {
		return note
	}
	return serverWords(describeHTTPError(err, s.timeout), s.m.Password)
}
