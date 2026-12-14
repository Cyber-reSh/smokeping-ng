package notify

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/nicholas-fedor/shoutrrr"
	"github.com/nicholas-fedor/shoutrrr/pkg/router"
	"github.com/nicholas-fedor/shoutrrr/pkg/types"
)

// Sender delivers a message to a service address. It exists so tests can replace the real services.
type Sender interface {
	// Validate checks that the address names a supported service and is complete, without sending anything.
	Validate(rawURL string) error
	// Send delivers one message. The title is shown by services that have a title or subject.
	Send(ctx context.Context, rawURL, title, message string) error
	// Schemes lists the supported services.
	Schemes() []string
}

// Shoutrrr is the Sender that uses the Shoutrrr library, which knows many messaging and mail services.
type Shoutrrr struct{}

// Validate creates the service from the address, which checks every part of it.
func (Shoutrrr) Validate(rawURL string) error {
	r, err := router.NewWithOptions(nil, types.SenderOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	return r.AddService(rawURL)
}

// Send delivers the message through the service named by the address.
func (Shoutrrr) Send(ctx context.Context, rawURL, title, message string) error {
	return shoutrrr.SendContext(ctx, rawURL, message, &types.Params{"title": title})
}

// Schemes lists the supported services, for example ntfy and telegram.
func (Shoutrrr) Schemes() []string { return router.SupportedSchemas() }

// SchemeOf returns the service of an address: the text before "://", without any "+" part ("generic+https" gives
// "generic"). It returns "" when the address has no scheme.
func SchemeOf(rawURL string) string {
	i := strings.Index(rawURL, "://")
	if i <= 0 {
		return ""
	}
	s := strings.ToLower(rawURL[:i])
	if j := strings.Index(s, "+"); j > 0 {
		s = s[:j]
	}
	return s
}

// Describe returns the address with everything secret removed: the service and nothing else.
func Describe(rawURL string) string {
	s := SchemeOf(rawURL)
	if s == "" {
		return ""
	}
	return s + "://…"
}

// secrets returns the parts of an address that must not appear in a message: the user name, the password, the
// path pieces and the values of the query. Short pieces such as "587" or "to" are left out, because they would
// blank harmless text.
func secrets(rawURL string) []string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	var parts []string
	add := func(p string) {
		if len(p) >= minSecretLength {
			parts = append(parts, p, url.QueryEscape(p), url.PathEscape(p))
		}
	}
	if u.User != nil {
		add(u.User.Username())
		if pw, ok := u.User.Password(); ok {
			add(pw)
		}
	}
	for _, seg := range strings.Split(u.Path, "/") {
		add(seg)
	}
	for _, vals := range u.Query() {
		for _, v := range vals {
			add(v)
		}
	}
	return parts
}

// minSecretLength is the shortest piece of an address that is treated as secret when messages are cleaned.
const minSecretLength = 4

// Redact removes the secret parts of the address from text, for example an error message of the library that
// quotes the request address with a token inside.
func Redact(text, rawURL string) string {
	for _, p := range secrets(rawURL) {
		text = strings.ReplaceAll(text, p, "•••")
	}
	return text
}

// Failure turns an error of the library into a sentence that names the service, never shows a secret and ends in
// a full stop.
func Failure(rawURL string, err error) string {
	scheme := SchemeOf(rawURL)
	if scheme == "" {
		scheme = "the service"
	}
	msg := strings.TrimSpace(Redact(err.Error(), rawURL))
	return fmt.Sprintf("The message could not be delivered to %s: %s.", scheme, strings.TrimRight(msg, ". "))
}
