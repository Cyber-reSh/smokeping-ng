package probe

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const jsonAnswer = `{"status":"ok","data":{"items":[{"name":"first","count":3},{"name":"second"}],"ready":true,"none":null}}`

func jsonServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Api-Version", "2.4")
		io.WriteString(w, jsonAnswer)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestJSONAssertions(t *testing.T) {
	srv := jsonServer(t)
	for _, tc := range []struct {
		name  string
		lines []string
		lost  string // empty: the request counts
	}{
		{"a field that exists", []string{"status"}, ""},
		{"a field with its value", []string{"status=ok"}, ""},
		{"a nested field and a list position", []string{"data.items.0.name=first", "data.items[1].name=second"}, ""},
		{"a number", []string{"data.items.0.count=3"}, ""},
		{"a boolean and null", []string{"data.ready=true", "data.none=null"}, ""},
		{"a missing field", []string{"data.missing"}, "no field"},
		{"a list position beyond the list", []string{"data.items.5.name"}, "no field"},
		{"another value", []string{"status=failed"}, `is "ok", not "failed"`},
		{"the second line fails", []string{"status=ok", "data.ready=false"}, "data.ready"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, o := target(t, srv, func(r *HTTPRequest) { r.ExpectJSON = tc.lines })
			res := run(t, host, o)
			if tc.lost == "" {
				if len(res.RTTs) != 1 {
					t.Fatalf("want an answer, got %+v", res)
				}
				return
			}
			if len(res.RTTs) != 0 || !strings.Contains(res.Note, tc.lost) {
				t.Fatalf("want a lost request whose note has %q, got %+v", tc.lost, res)
			}
		})
	}
}

func TestJSONAssertionOnAnAnswerThatIsNoJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>") }))
	defer srv.Close()
	host, o := target(t, srv, func(r *HTTPRequest) { r.ExpectJSON = []string{"status"} })
	res := run(t, host, o)
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "no JSON") {
		t.Fatalf("got %+v", res)
	}
}

func TestJSONThatTheReadLimitCutsOffIsNamed(t *testing.T) {
	srv := jsonServer(t)
	host, o := target(t, srv, func(r *HTTPRequest) { r.ExpectJSON = []string{"status"}; r.MaxBodyBytes = 10 })
	res := run(t, host, o)
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "probe.http.max_body_kb") {
		t.Fatalf("got %+v", res)
	}
}

func TestRegexAssertion(t *testing.T) {
	srv := jsonServer(t)
	host, o := target(t, srv, func(r *HTTPRequest) { r.ExpectRegex = `"count":\s*\d+` })
	if res := run(t, host, o); len(res.RTTs) != 1 {
		t.Fatalf("a matching pattern must count: %+v", res)
	}
	host, o = target(t, srv, func(r *HTTPRequest) { r.ExpectRegex = `"count":\s*9{3}` })
	if res := run(t, host, o); len(res.RTTs) != 0 || !strings.Contains(res.Note, "does not match") {
		t.Fatalf("another pattern must be lost with a reason: %+v", res)
	}
}

func TestHeaderAssertion(t *testing.T) {
	srv := jsonServer(t)
	for _, tc := range []struct {
		line string
		lost string
	}{
		{"X-Api-Version", ""},
		{"x-api-version: 2.", ""},
		{"Content-Type: JSON", ""},
		{"X-Missing", "no header"},
		{"X-Api-Version: 3", "does not contain"},
	} {
		host, o := target(t, srv, func(r *HTTPRequest) { r.ExpectHeader = []string{tc.line} })
		res := run(t, host, o)
		if tc.lost == "" && len(res.RTTs) != 1 {
			t.Errorf("%q: want an answer, got %+v", tc.line, res)
		}
		if tc.lost != "" && (len(res.RTTs) != 0 || !strings.Contains(res.Note, tc.lost)) {
			t.Errorf("%q: want a lost request with %q, got %+v", tc.line, tc.lost, res)
		}
	}
}

func TestEveryMethodAndBodyTypeSetsTheContentType(t *testing.T) {
	type seen struct{ method, ctype, body string }
	got := make(chan seen, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- seen{r.Method, r.Header.Get("Content-Type"), string(b)}
	}))
	defer srv.Close()
	for _, tc := range []struct{ method, bodyType, body, header, wantType string }{
		{"PUT", BodyJSON, `{"a":1}`, "", "application/json"},
		{"PATCH", BodyForm, "a=1&b=2", "", "application/x-www-form-urlencoded"},
		{"DELETE", BodyRaw, "plain", "", ""},
		{"POST", BodyJSON, `{"a":1}`, "Content-Type: application/vnd.api+json", "application/vnd.api+json"},
		{"OPTIONS", "", "", "", ""},
	} {
		host, o := target(t, srv, func(r *HTTPRequest) {
			r.Method, r.BodyType, r.Body = tc.method, tc.bodyType, tc.body
			if tc.header != "" {
				r.Headers = []string{tc.header}
			}
		})
		if res := run(t, host, o); len(res.RTTs) != 1 {
			t.Fatalf("%s: %+v", tc.method, res)
		}
		s := <-got
		if s.method != tc.method || s.ctype != tc.wantType || s.body != tc.body {
			t.Errorf("%s: the server saw %+v, want content type %q and body %q", tc.method, s, tc.wantType, tc.body)
		}
	}
}

func TestHTTP2IsSpokenOnRequestAndNeedsTLS(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "h2:"+r.Proto) }))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	host, o := target(t, srv, func(r *HTTPRequest) { r.Version = HTTP2; r.VerifyCertificate = false; r.ExpectText = "h2:HTTP/2.0" })
	o.Preview = true
	res := run(t, host, o)
	if len(res.RTTs) != 1 || res.Answer == nil || res.Answer.Proto != "HTTP/2.0" {
		t.Fatalf("want an HTTP/2 answer, got %+v", res)
	}
	host, o = target(t, srv, func(r *HTTPRequest) { r.Version = HTTP11; r.VerifyCertificate = false; r.ExpectText = "h2:HTTP/1.1" })
	if res := run(t, host, o); len(res.RTTs) != 1 {
		t.Fatalf("a check for HTTP/1.1 must stay on HTTP/1.1: %+v", res)
	}
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer plain.Close()
	host, o = target(t, plain, func(r *HTTPRequest) { r.Version = HTTP2 })
	if res := run(t, host, o); len(res.RTTs) != 0 || !strings.Contains(res.Note, "needs the scheme https") {
		t.Fatalf("HTTP/2 without TLS must be refused with a reason: %+v", res)
	}
}

func TestTheAnswerOfATestRoundIsKeptOnlyOnRequest(t *testing.T) {
	srv := jsonServer(t)
	host, o := target(t, srv, nil)
	if res := run(t, host, o); res.Answer != nil {
		t.Fatalf("a saved check keeps nothing of the answer: %+v", res.Answer)
	}
	o.Preview = true
	res := run(t, host, o)
	a := res.Answer
	if a == nil || a.Status != 200 || !strings.HasPrefix(a.ContentType, "application/json") || !strings.Contains(a.Snippet, `"status":"ok"`) || a.Size != int64(len(jsonAnswer)) {
		t.Fatalf("answer = %+v", a)
	}
}

func TestTheAnswerOfARejectedStatusIsShownToo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":"bad token"}`)
	}))
	defer srv.Close()
	host, o := target(t, srv, nil)
	o.Preview = true
	res := run(t, host, o)
	if len(res.RTTs) != 0 || res.Answer == nil || res.Answer.Status != 401 || !strings.Contains(res.Answer.Snippet, "bad token") {
		t.Fatalf("got %+v", res)
	}
}

func TestJSONPathSyntax(t *testing.T) {
	for _, ok := range []string{"a", "a.b", "a.0.b", "a[0].b", "a=b", "data.items[2]=x y"} {
		if err := ValidJSONPath(ok); err != nil {
			t.Errorf("%q must be valid: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "=x", "a..b", ".a", "a."} {
		if err := ValidJSONPath(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
