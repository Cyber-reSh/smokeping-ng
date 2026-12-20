package probe

import (
	"net/url"
	"testing"
)

func TestTheSignInStaysOnThePortOfTheCheck(t *testing.T) {
	s := &jmapSession{address: "mail.example.org", m: &MailLogin{Port: 443}}
	for raw, want := range map[string]bool{
		"https://mail.example.org/jmap":     true,
		"https://mail.example.org:443/jmap": true,
		"https://mail.example.org:8443/":    false,
		"https://other.example.org/":        false,
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := s.pin(u); ok != want {
			t.Errorf("%s: pinned = %v, want %v", raw, ok, want)
		}
	}
}
