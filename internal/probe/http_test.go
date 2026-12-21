package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func ok2xx() []StatusRange { return []StatusRange{{200, 399}} }

// target splits the address of a test server into host and port and builds options for one request.
func target(t *testing.T, srv *httptest.Server, change func(*HTTPRequest)) (string, Options) {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port := portOf(u.Host)
	req := &HTTPRequest{Scheme: u.Scheme, Port: port, Path: "/", Method: "GET", OKStatus: ok2xx(), FollowRedirects: 3, MaxBodyBytes: 64 * 1024, UserAgent: "spng-test"}
	if change != nil {
		change(req)
	}
	return u.Hostname(), Options{Count: 1, PacketInterval: time.Millisecond, Timeout: 2 * time.Second, HTTP: req}
}

func run(t *testing.T, host string, o Options) Result {
	t.Helper()
	res, err := NewHTTP().Run(context.Background(), host, o)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestHTTPMeasuresUntilTheEndOfTheHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		time.Sleep(500 * time.Millisecond) // the body comes late and must not count
		io.WriteString(w, "late")
	}))
	defer srv.Close()
	host, o := target(t, srv, nil)
	start := time.Now()
	res := run(t, host, o)
	if len(res.RTTs) != 1 || res.RTTs[0] < 50*time.Millisecond {
		t.Fatalf("result = %+v, want one value of at least 50 ms", res)
	}
	if time.Since(start) > 400*time.Millisecond {
		t.Errorf("the round waited for the body: %v", time.Since(start))
	}
}

func TestHTTPStatusOutsideTheListIsLost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	host, o := target(t, srv, nil)
	res := run(t, host, o)
	if len(res.RTTs) != 0 || res.Sent != 1 || !strings.Contains(res.Note, "503") {
		t.Errorf("result = %+v, want a lost request with the status in the note", res)
	}
	host, o = target(t, srv, func(r *HTTPRequest) { r.OKStatus = []StatusRange{{500, 599}} })
	if res := run(t, host, o); len(res.RTTs) != 1 {
		t.Errorf("503 inside the accepted list must count: %+v", res)
	}
}

func TestHTTPExpectedTextIsSearchedInTheFirstBytesOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Repeat("x", 70*1024)+"needle")
	}))
	defer srv.Close()
	host, o := target(t, srv, func(r *HTTPRequest) { r.ExpectText = "needle"; r.MaxBodyBytes = 64 * 1024 })
	if res := run(t, host, o); len(res.RTTs) != 0 || !strings.Contains(res.Note, "expected text") {
		t.Errorf("a text behind the limit must not be found: %+v", res)
	}
	host, o = target(t, srv, func(r *HTTPRequest) { r.ExpectText = "needle"; r.MaxBodyBytes = 128 * 1024 })
	if res := run(t, host, o); len(res.RTTs) != 1 {
		t.Errorf("the text lies inside the larger limit: %+v", res)
	}
}

func TestHTTPPostSendsBodyAndHeaders(t *testing.T) {
	var gotBody, gotToken, gotAgent, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody, gotToken, gotAgent, gotMethod = string(b), r.Header.Get("X-Token"), r.UserAgent(), r.Method
	}))
	defer srv.Close()
	host, o := target(t, srv, func(r *HTTPRequest) {
		r.Method, r.Body, r.Headers = "POST", `{"a":1}`, []string{"X-Token: abc", "Content-Type: application/json"}
	})
	if res := run(t, host, o); len(res.RTTs) != 1 {
		t.Fatalf("result = %+v", res)
	}
	if gotMethod != "POST" || gotBody != `{"a":1}` || gotToken != "abc" || gotAgent != "spng-test" {
		t.Errorf("server saw method %q body %q token %q satellite %q", gotMethod, gotBody, gotToken, gotAgent)
	}
}

func TestHTTPServerNameSetsTheHostHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "host="+r.Host) }))
	defer srv.Close()
	host, o := target(t, srv, func(r *HTTPRequest) { r.ServerName = "api.test"; r.ExpectText = "host=api.test" })
	if res := run(t, host, o); len(res.RTTs) != 1 {
		t.Errorf("the Host header must carry the server name: %+v", res)
	}
}

func redirectServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusFound) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/c", http.StatusFound) })
	mux.HandleFunc("/c", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "arrived") })
	return httptest.NewServer(mux)
}

func TestHTTPRedirectsAreFollowedUpToTheLimit(t *testing.T) {
	srv := redirectServer()
	defer srv.Close()
	host, o := target(t, srv, func(r *HTTPRequest) { r.Path = "/a"; r.ExpectText = "arrived" })
	if res := run(t, host, o); len(res.RTTs) != 1 {
		t.Errorf("two redirects within a limit of 3 must work: %+v", res)
	}
	host, o = target(t, srv, func(r *HTTPRequest) { r.Path = "/a"; r.FollowRedirects = 1 })
	if res := run(t, host, o); len(res.RTTs) != 0 || !strings.Contains(res.Note, "redirects") {
		t.Errorf("two redirects beyond a limit of 1 must be lost with the reason: %+v", res)
	}
	host, o = target(t, srv, func(r *HTTPRequest) { r.Path = "/a"; r.FollowRedirects = 0 })
	if res := run(t, host, o); len(res.RTTs) != 1 {
		t.Errorf("without following, the 302 itself is judged by the accepted statuses (200-399): %+v", res)
	}
}

func TestHTTPRedirectIntoAForbiddenNetworkIsRefused(t *testing.T) {
	var hitsB atomic.Int32
	lnB, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Skip("this system has no 127.0.0.2")
	}
	b := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hitsB.Add(1) }))
	b.Listener.Close()
	b.Listener = lnB
	b.Start()
	defer b.Close()
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, b.URL+"/", http.StatusFound)
	}))
	defer a.Close()
	host, o := target(t, a, nil)
	o.Guard, _ = NetworkGuard([]string{"127.0.0.1/32"})
	res := run(t, host, o)
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "outside the networks") {
		t.Errorf("result = %+v, want the redirect refused by the guard", res)
	}
	if hitsB.Load() != 0 {
		t.Errorf("the forbidden server was reached %d times", hitsB.Load())
	}
}

// A header can carry credentials. It goes along with a redirect inside the host and stays behind when the
// redirect leads to another host name.
func TestHTTPCustomHeadersStayBehindOnARedirectToAnotherHost(t *testing.T) {
	var atA, atB, bodyAtB atomic.Value
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ := io.ReadAll(r.Body)
		atB.Store(r.Header.Get("X-Api-Key") + "|" + r.Header.Get("Authorization"))
		bodyAtB.Store(string(got))
	}))
	defer b.Close()
	bu, _ := url.Parse(b.URL)
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/same" {
			atA.Store(r.Header.Get("X-Api-Key"))
			return
		}
		http.Redirect(w, r, "http://localhost:"+bu.Port()+"/", http.StatusTemporaryRedirect)
	}))
	defer a.Close()
	headers := []string{"X-Api-Key: secret-key", "Authorization: Bearer secret-token"}

	host, o := target(t, a, func(r *HTTPRequest) { r.Method, r.Body, r.Headers = "POST", `{"secret":"body"}`, headers })
	if res := run(t, host, o); len(res.RTTs) != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got, _ := atB.Load().(string); got != "|" {
		t.Errorf("the other host received the headers %q, want none", got)
	}
	if got, _ := bodyAtB.Load().(string); got != "" {
		t.Errorf("the other host received the body %q, want none", got)
	}

	host, o = target(t, a, func(r *HTTPRequest) { r.Path = "/same"; r.Headers = headers })
	run(t, host, o)
	if got, _ := atA.Load().(string); got != "secret-key" {
		t.Errorf("the host itself received the header %q, want it", got)
	}
}

func tlsServer(t *testing.T, notAfter time.Time) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{selfSignedCert(t, notAfter)}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func TestHTTPSInvalidCertificateIsLostWithAReason(t *testing.T) {
	end := time.Now().Add(72 * time.Hour).Truncate(time.Second)
	srv := tlsServer(t, end)
	host, o := target(t, srv, func(r *HTTPRequest) { r.VerifyCertificate = true })
	res := run(t, host, o)
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "certificate") {
		t.Errorf("result = %+v, want a lost request with the certificate in the note", res)
	}
	host, o = target(t, srv, func(r *HTTPRequest) { r.VerifyCertificate = false })
	res = run(t, host, o)
	if len(res.RTTs) != 1 {
		t.Fatalf("without verification the answer counts: %+v", res)
	}
	if d := res.CertExpires.Sub(end); d < -time.Second || d > time.Second {
		t.Errorf("CertExpires = %v, want about %v", res.CertExpires, end)
	}
}

func TestHTTPUnresolvableNameReturnsTheSentinel(t *testing.T) {
	_, o := target(t, httptest.NewServer(http.NotFoundHandler()), nil)
	_, err := NewHTTP().Run(context.Background(), "no-such-host.invalid", o)
	if !errors.Is(err, ErrHostUnresolvable) {
		t.Errorf("err = %v, want ErrHostUnresolvable", err)
	}
}

func TestHTTPUnusableSourceAddressReturnsAnError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	host, o := target(t, srv, nil)
	o.SourceAddress = "192.0.2.1"
	if _, err := NewHTTP().Run(context.Background(), host, o); err == nil || !strings.Contains(err.Error(), "192.0.2.1") {
		t.Errorf("err = %v, want a message that names the source address", err)
	}
}

func TestHTTPTimeoutIsLostWithAReason(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(400 * time.Millisecond) }))
	defer srv.Close()
	host, o := target(t, srv, nil)
	o.Timeout = 100 * time.Millisecond
	if res := run(t, host, o); len(res.RTTs) != 0 || !strings.Contains(res.Note, "within") {
		t.Errorf("result = %+v, want a lost request with the time-out in the note", res)
	}
}

func TestHTTPNoteNeverRepeatsTheAddressWithItsQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	port := portOf(strings.TrimPrefix(closed.URL, "http://"))
	closed.Close()
	host, o := target(t, srv, func(r *HTTPRequest) { r.Port = port; r.Path = "/x?token=SECRET123" })
	res := run(t, host, o)
	if len(res.RTTs) != 0 || strings.Contains(res.Note, "SECRET123") {
		t.Errorf("result = %+v, the note must not repeat the query of the address", res)
	}
}

func TestHTTPRoundClosesItsConnections(t *testing.T) {
	var opened, closed atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		switch s {
		case http.StateNew:
			opened.Add(1)
		case http.StateClosed:
			closed.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()
	host, o := target(t, srv, nil)
	o.Count = 3
	run(t, host, o)
	deadline := time.Now().Add(2 * time.Second)
	for closed.Load() != opened.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if opened.Load() != 3 || closed.Load() != 3 {
		t.Errorf("opened %d, closed %d connections, want 3 and 3", opened.Load(), closed.Load())
	}
}

func TestHTTPNeedsARequestDescription(t *testing.T) {
	if _, err := NewHTTP().Run(context.Background(), "127.0.0.1", Options{Count: 1}); err == nil {
		t.Error("an HTTP round without a request must be refused")
	}
}
