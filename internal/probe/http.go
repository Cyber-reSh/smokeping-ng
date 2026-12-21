package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

type httpProbe struct{}

// NewHTTP returns the probe of HTTP and HTTPS checks. A round sends Count requests one after the other. The time
// of a request runs from its start (name lookup, connection and TLS included) to the end of the answer header, so
// a slow body does not count. An answer counts when its status is accepted and, if the check asks for a text, the
// text occurs in the first MaxBodyBytes of the body; everything else is lost, with the reason in Result.Note.
func NewHTTP() Probe { return httpProbe{} }

// tooManyRedirects ends a request that was sent on more redirects than the check allows.
type tooManyRedirects struct{ limit int }

func (e tooManyRedirects) Error() string { return fmt.Sprintf("More than %d redirects.", e.limit) }

// Run implements Probe.
func (httpProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	req := o.HTTP
	if req == nil {
		return Result{}, apperr.New("no_http_request", "The HTTP check has no request to send.", "Open the check and save it again.")
	}
	if err := CheckSourceAddress(o.SourceAddress); err != nil {
		return Result{}, err
	}
	dialer, err := GuardedDialer(o.Guard, o.IPVersion, o.SourceAddress, o.Timeout)
	if err != nil {
		return Result{}, err
	}
	if req.Version == HTTP2 && req.Scheme != "https" {
		return Result{Sent: o.Count, Note: "HTTP/2 needs the scheme https. Choose https or HTTP/1.1."}, nil
	}
	tlsConf := &tls.Config{InsecureSkipVerify: !req.VerifyCertificate}
	if _, err := netip.ParseAddr(address); err == nil {
		tlsConf.ServerName = req.ServerName // an IP address carries no name for the certificate
	}
	transport := &http.Transport{
		DialContext:         dialer.DialContext,
		TLSClientConfig:     tlsConf,
		TLSHandshakeTimeout: o.Timeout,
		DisableKeepAlives:   true, // every request shows the full way, connection and TLS included
	}
	if req.Version == HTTP2 {
		transport.ForceAttemptHTTP2 = true // a transport with its own dialer and TLS settings speaks HTTP/1.1 otherwise
		tlsConf.NextProtos = []string{"h2", "http/1.1"}
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		// Once a chain of redirects has left the origin, nothing of the check goes along any more.
		for _, hop := range append(via[1:len(via):len(via)], next) {
			if !keepsCredentials(via[0].URL, hop.URL) {
				leaveCredentialsBehind(next)
				break
			}
		}
		switch {
		case req.FollowRedirects <= 0:
			return http.ErrUseLastResponse
		case len(via) > req.FollowRedirects:
			return tooManyRedirects{req.FollowRedirects}
		}
		return nil
	}}
	target := url.URL{Scheme: req.Scheme, Host: net.JoinHostPort(address, strconv.Itoa(req.Port)), Path: req.Path}
	if path, query, ok := strings.Cut(req.Path, "?"); ok {
		target.Path, target.RawQuery = path, query
	}

	res := Result{Sent: o.Count}
	var seen []Timings
	for i := 0; i < o.Count; i++ {
		if i > 0 {
			if err := sleep(ctx, o.PacketInterval); err != nil {
				return Result{}, err
			}
		}
		took, expires, why, stages, answer, err := oneRequest(ctx, client, target.String(), req, o.Timeout, o.Preview)
		if answer != nil {
			res.Answer = answer
		}
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if !expires.IsZero() {
			res.CertExpires = expires
		}
		switch {
		case err != nil && i == 0 && isUnresolvable(err):
			return Result{}, ErrHostUnresolvable
		case err != nil:
			res.Note = describeHTTPError(err, o.Timeout)
		case why != "":
			res.Note = why
		default:
			seen = append(seen, stages)
			res.RTTs = append(res.RTTs, o.total(took, stages))
		}
	}
	res.Stages = stageMedians(seen)
	return res, nil
}

// SameOrigin says whether two addresses lead to the same server: the same scheme, host name and port.
func SameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Hostname(), b.Hostname()) && originPort(a) == originPort(b)
}

// originPort returns the port of an HTTP or HTTPS address, the one of the scheme when none is written.
func originPort(u *url.URL) string {
	switch {
	case u.Port() != "":
		return u.Port()
	case strings.EqualFold(u.Scheme, "https"):
		return "443"
	}
	return "80"
}

// keepsCredentials says whether headers and body of a request to from may go along to to: within the same origin,
// and on the usual upgrade from http (port 80) to https (port 443) of the same host.
func keepsCredentials(from, to *url.URL) bool {
	upgrade := strings.EqualFold(from.Scheme, "http") && strings.EqualFold(to.Scheme, "https") &&
		strings.EqualFold(from.Hostname(), to.Hostname()) && originPort(from) == "80" && originPort(to) == "443"
	return upgrade || SameOrigin(from, to)
}

// leaveCredentialsBehind strips a redirected request down to the User-Agent and no body. The headers and the body
// of a check can carry credentials, and the client would otherwise copy them to the other origin (it drops only
// Authorization and Cookie by itself, and those only for another host name).
func leaveCredentialsBehind(r *http.Request) {
	for name := range r.Header {
		if !strings.EqualFold(name, "User-Agent") {
			r.Header.Del(name)
		}
	}
	if r.Body != nil && r.Body != http.NoBody {
		r.Body.Close()
	}
	r.Body, r.GetBody, r.ContentLength = http.NoBody, nil, 0
}

// oneRequest sends one request. It returns the time to the end of the header, the end of the server certificate, a
// readable reason when the answer is not accepted, where the time went, what the answer looked like (only when
// preview is set) or the error of the request.
func oneRequest(ctx context.Context, client *http.Client, address string, r *HTTPRequest, timeout time.Duration, preview bool) (took time.Duration, expires time.Time, why string, stages Timings, answer *Answer, err error) {
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	rec := newRecorder()
	rctx = rec.context(rctx)
	var body io.Reader
	if r.Body != "" {
		body = strings.NewReader(r.Body)
	}
	httpReq, err := http.NewRequestWithContext(rctx, r.Method, address, body)
	if err != nil {
		return 0, time.Time{}, "", nil, nil, err
	}
	httpReq.Header.Set("User-Agent", r.UserAgent)
	for _, line := range r.Headers {
		name, value, _ := strings.Cut(line, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if strings.EqualFold(name, "Host") {
			httpReq.Host = value
			continue
		}
		httpReq.Header.Add(name, value)
	}
	if r.Body != "" && httpReq.Header.Get("Content-Type") == "" {
		if ct := ContentTypeOf(r.BodyType); ct != "" {
			httpReq.Header.Set("Content-Type", ct)
		}
	}
	if r.ServerName != "" {
		httpReq.Host = r.ServerName
	}

	start := time.Now()
	resp, err := client.Do(httpReq)
	took = time.Since(start)
	if err != nil {
		return 0, time.Time{}, "", nil, nil, err
	}
	defer resp.Body.Close()
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		expires = resp.TLS.PeerCertificates[0].NotAfter
	}
	needsBody := r.ExpectText != "" || r.ExpectRegex != "" || len(r.ExpectJSON) > 0
	var text []byte
	var truncated bool
	var readErr error
	if needsBody || preview {
		limit := int64(r.MaxBodyBytes)
		if !needsBody {
			limit = answerSnippetBytes
		}
		text, readErr = io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if truncated = int64(len(text)) > limit; truncated {
			text = text[:limit]
		}
	}
	if preview {
		answer = &Answer{Proto: resp.Proto, Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type"), Snippet: snippetOf(text)}
		if resp.ContentLength >= 0 {
			answer.Size = resp.ContentLength
		} else {
			answer.Size = int64(len(text))
		}
	}
	if !StatusOK(r.OKStatus, resp.StatusCode) {
		return 0, expires, fmt.Sprintf("The answer had status %d, which is not in %s.", resp.StatusCode, describeRanges(r.OKStatus)), nil, answer, nil
	}
	if why := checkHeaders(r.ExpectHeader, resp.Header); why != "" {
		return 0, expires, why, nil, answer, nil
	}
	if needsBody {
		if readErr != nil && len(text) == 0 {
			return 0, expires, "", nil, answer, readErr
		}
		if why := checkBody(r, text, truncated); why != "" {
			return 0, expires, why, nil, answer, nil
		}
	}
	rec.rest(StageWork, took)
	return took, expires, "", rec.timings(), answer, nil
}

func describeRanges(list []StatusRange) string {
	parts := make([]string, 0, len(list))
	for _, r := range list {
		if r.Lo == r.Hi {
			parts = append(parts, strconv.Itoa(r.Lo))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", r.Lo, r.Hi))
		}
	}
	return strings.Join(parts, ", ")
}

// describeHTTPError says in words why a request failed. It never repeats the address, which may hold a token in its
// query.
func describeHTTPError(err error, timeout time.Duration) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var ae *apperr.Error
	var redirects tooManyRedirects
	var verify *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var ne net.Error
	switch {
	case errors.As(err, &ae):
		return ae.Message
	case errors.As(err, &redirects):
		return redirects.Error()
	case errors.As(err, &verify):
		return "The certificate is not valid: " + strings.TrimPrefix(verify.Err.Error(), "x509: ") + "."
	case errors.As(err, &unknown), errors.As(err, &hostname), errors.As(err, &invalid):
		return "The certificate is not valid: " + strings.TrimPrefix(err.Error(), "x509: ") + "."
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return fmt.Sprintf("No answer within %s.", seconds(timeout))
	case isRefused(err):
		return "The connection was refused."
	}
	return "The request failed: " + strings.TrimSuffix(err.Error(), ".") + "."
}
