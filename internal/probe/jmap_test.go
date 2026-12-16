package probe

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testSession = `{"accounts":{"a1":{"name":"probe"}},"primaryAccounts":{"urn:ietf:params:jmap:mail":"a1"},"apiUrl":"/jmap/api"}`

// jmapServer starts a TLS server and returns the port the check uses.
func jmapServer(t *testing.T, h http.HandlerFunc) int {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	return port
}

func jmapOpts(port int, m MailLogin) Options {
	m.Port = port
	if m.Path == "" {
		m.Path = "/.well-known/jmap"
	}
	if m.Auth == "" {
		m.Auth = "basic"
	}
	if m.MaxBodyBytes == 0 {
		m.MaxBodyBytes = 64 << 10
	}
	if m.FollowRedirects == 0 {
		m.FollowRedirects = 3
	}
	return Options{Count: 3, Timeout: 2 * time.Second, Mail: &m}
}

func basicOK(r *http.Request, user, pass string) bool {
	u, p, ok := r.BasicAuth()
	return ok && u == user && p == pass
}

func TestJMAPBasicSignIn(t *testing.T) {
	var calls atomic.Int32
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/.well-known/jmap" || !basicOK(r, "probe@example.org", "s3cret") || r.Header.Get("User-Agent") != "spng-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, testSession)
	})
	o := jmapOpts(port, MailLogin{Username: "probe@example.org", Password: "s3cret", UserAgent: "spng-test"})
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 3 || len(res.RTTs) != 3 || res.Note != "" || calls.Load() != 3 {
		t.Fatalf("result = %+v, calls = %d, want 3 sign-ins", res, calls.Load())
	}
	if res.CertExpires.IsZero() {
		t.Error("the end of the certificate is missing")
	}
}

func TestJMAPBearerToken(t *testing.T) {
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, testSession)
	})
	o := jmapOpts(port, MailLogin{Auth: "bearer", Password: "tok-123"})
	o.Count = 1
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 1 {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestJMAPRefusedSignInPauses(t *testing.T) {
	var calls atomic.Int32
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "wrong-pw", PauseAfterRefusal: 10 * time.Minute})
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	p := newJMAP(func() time.Time { return now })
	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil || res.Sent != 1 || len(res.RTTs) != 0 {
		t.Fatalf("result = %+v, err = %v, want one refused sign-in", res, err)
	}
	if !strings.Contains(res.Note, "refused the sign-in for u") || strings.Contains(res.Note, "wrong-pw") {
		t.Errorf("note = %q", res.Note)
	}
	now = now.Add(9 * time.Minute)
	if _, err := p.Run(context.Background(), "127.0.0.1", o); err == nil || !strings.Contains(err.Error(), "12:10 UTC") {
		t.Errorf("err = %v, want the pause until 12:10", err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, the paused round must not ask the server", calls.Load())
	}
}

func TestJMAPSessionWithoutAccountIsLost(t *testing.T) {
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"accounts":{},"apiUrl":"/jmap/api"}`)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "no account") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestJMAPAnswerThatIsNoSessionIsLost(t *testing.T) {
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<html>Welcome</html>")
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "not a JMAP session") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestJMAPServerErrorIsLostWithoutPause(t *testing.T) {
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p", PauseAfterRefusal: time.Hour})
	p := newJMAP(time.Now)
	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil || res.Sent != 3 || !strings.Contains(res.Note, "status 503") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if _, err := p.Run(context.Background(), "127.0.0.1", o); err != nil {
		t.Errorf("err = %v, a server error must not pause the check", err)
	}
}

func TestJMAPRedirectOnTheSameHost(t *testing.T) {
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jmap" {
			http.Redirect(w, r, "/jmap/session", http.StatusTemporaryRedirect)
			return
		}
		if !basicOK(r, "u", "p") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, testSession)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p"})
	o.Count = 1
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 1 {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestJMAPRedirectToAnotherHostIsNotFollowed(t *testing.T) {
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://other.example/jmap", http.StatusTemporaryRedirect)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p", PauseAfterRefusal: time.Hour})
	o.Count = 1
	p := newJMAP(time.Now)
	res, err := p.Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "another host") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	if _, err := p.Run(context.Background(), "127.0.0.1", o); err != nil {
		t.Errorf("err = %v, a redirect must not pause the check", err)
	}
}

func TestJMAPOpenMailboxCallsMailboxGet(t *testing.T) {
	var asked atomic.Value
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !basicOK(r, "u", "p") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/jmap/api" && r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			asked.Store(string(body))
			io.WriteString(w, `{"methodResponses":[["Mailbox/get",{"accountId":"a1","list":[{"id":"m1"}]},"0"]],"sessionState":"s"}`)
			return
		}
		io.WriteString(w, testSession)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p", OpenMailbox: true})
	o.Count = 1
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 1 {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	var call struct {
		Using       []string          `json:"using"`
		MethodCalls []json.RawMessage `json:"methodCalls"`
	}
	body, _ := asked.Load().(string)
	if err := json.Unmarshal([]byte(body), &call); err != nil || len(call.MethodCalls) != 1 ||
		!strings.Contains(string(call.MethodCalls[0]), `"Mailbox/get"`) || !strings.Contains(string(call.MethodCalls[0]), `"accountId":"a1"`) {
		t.Errorf("request = %s", body)
	}
}

func TestJMAPMailboxGetErrorIsLost(t *testing.T) {
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			io.WriteString(w, `{"methodResponses":[["error",{"type":"accountNotFound"},"0"]]}`)
			return
		}
		io.WriteString(w, testSession)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p", OpenMailbox: true})
	o.Count = 1
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "accountNotFound") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestJMAPApiURLOnAnotherHostGetsNoCredentials(t *testing.T) {
	var posts atomic.Int32
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		io.WriteString(w, `{"accounts":{"a1":{}},"primaryAccounts":{"urn:ietf:params:jmap:mail":"a1"},"apiUrl":"https://other.example/jmap/api"}`)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p", OpenMailbox: true})
	o.Count = 1
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "another host") || posts.Load() != 0 {
		t.Fatalf("result = %+v, err = %v, posts = %d", res, err, posts.Load())
	}
}

func TestJMAPBodyLimit(t *testing.T) {
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, testSession)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p", MaxBodyBytes: 40})
	o.Count = 1
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "larger than") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}

func TestJMAPCertificateCheck(t *testing.T) {
	var calls atomic.Int32
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, testSession)
	})
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p", VerifyCertificate: true})
	o.Count = 1
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "certificate is not valid") || calls.Load() != 0 {
		t.Fatalf("result = %+v, err = %v, calls = %d", res, err, calls.Load())
	}
}

func TestJMAPGuardRefusesTheAddress(t *testing.T) {
	port := jmapServer(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, testSession) })
	o := jmapOpts(port, MailLogin{Username: "u", Password: "p"})
	o.Count = 1
	o.Guard, _ = NetworkGuard([]string{"10.0.0.0/8"})
	res, err := NewJMAP().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "outside the networks") {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
}
