package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/brightcolor/spng/internal/agenthub"
	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/probe"
)

// Server is what the agent needs from the server.
type Server interface {
	Jobs(ctx context.Context) (agenthub.Jobs, error)
	Push(ctx context.Context, b agenthub.Batch) (agenthub.Accepted, error)
	Trace(ctx context.Context, r agenthub.TraceResult) error
}

// Client talks to the server over HTTPS with the token of the agent.
type Client struct {
	base, token, version string
	http                 *http.Client
}

// NewClient builds a client for the configuration. timeout limits every request.
func NewClient(c Config, version string, timeout time.Duration) *Client {
	return &Client{base: c.Server, token: c.Token, version: version,
		http: &http.Client{Timeout: timeout, CheckRedirect: stayWithServer}}
}

// maxRedirects ends a chain of redirects inside the server, as the default client of net/http does.
const maxRedirects = 10

// stayWithServer follows redirects within the origin of the configured server only. Every request carries the
// token of the agent, which would otherwise travel to another service or, after a redirect to http, unencrypted.
func stayWithServer(next *http.Request, via []*http.Request) error {
	from := via[0].URL
	if !probe.SameOrigin(from, next.URL) || len(via) >= maxRedirects {
		return apperr.New("server_redirected",
			fmt.Sprintf("The server %s://%s sends the satellite on with a redirect to %s://%s. The satellite does not follow, so its token stays with the configured server.",
				from.Scheme, from.Host, next.URL.Scheme, next.URL.Host),
			"Enter the final address as the server of the satellite (--server or "+EnvServer+"), or correct the reverse proxy in front of Smokeping-ng.")
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Spng-Agent-Version", c.version)
	req.Header.Set("User-Agent", "Smokeping-ng-agent/"+c.version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var refused *apperr.Error
		if errors.As(err, &refused) {
			return refused
		}
		return apperr.New("server_unreachable", fmt.Sprintf("The server %s cannot be reached: %v.", c.base, err),
			"Check the address, the network and the firewall of this machine; the satellite keeps trying.")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error *apperr.Error `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error != nil && e.Error.Message != "" {
			return e.Error
		}
		return apperr.New("server_error", fmt.Sprintf("The server %s answered with status %d and no readable reason.", c.base, resp.StatusCode),
			"Check that the address leads to Smokeping-ng and not to another site; the satellite keeps trying.")
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return apperr.New("server_error", fmt.Sprintf("The answer of the server %s cannot be read.", c.base),
				"Check that the address leads to Smokeping-ng and that the server and the satellite have the same version.")
		}
	}
	return nil
}

// Jobs asks for the work of the agent.
func (c *Client) Jobs(ctx context.Context) (agenthub.Jobs, error) {
	var j agenthub.Jobs
	err := c.do(ctx, http.MethodGet, "/api/v1/agent/jobs", nil, &j)
	return j, err
}

// Push delivers rounds.
func (c *Client) Push(ctx context.Context, b agenthub.Batch) (agenthub.Accepted, error) {
	var a agenthub.Accepted
	err := c.do(ctx, http.MethodPost, "/api/v1/agent/results", b, &a)
	return a, err
}

// Trace delivers the result of a trace.
func (c *Client) Trace(ctx context.Context, r agenthub.TraceResult) error {
	return c.do(ctx, http.MethodPost, "/api/v1/agent/traces", r, nil)
}

// IsUnauthorized reports whether the server refused the token.
func IsUnauthorized(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code == "agent_unauthorized"
}
