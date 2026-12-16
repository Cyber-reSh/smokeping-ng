package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/brightcolor/smokeping-ng/internal/agenthub"
	"github.com/brightcolor/smokeping-ng/internal/apperr"
	"github.com/brightcolor/smokeping-ng/internal/auth"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

// AgentHub is the part of the agent hub the API uses.
type AgentHub interface {
	Jobs(ctx context.Context, p store.Path, version string) (agenthub.Jobs, error)
	Accept(ctx context.Context, p store.Path, b agenthub.Batch) (agenthub.Accepted, error)
	AcceptTrace(path int64, r agenthub.TraceResult) bool
	LastError(id int64) (string, bool)
}

// AgentImage is the container image the setup of an agent names.
const AgentImage = "ghcr.io/brightcolor/smokeping-ng"

var errAgentsDisabled = apperr.New("agents_disabled", "This server does not take agents.",
	"Start the server with spng serve; agents are wired there.")

// agentAuthed checks the bearer token of an agent and passes its path on.
func (s *server) agentAuthed(h func(http.ResponseWriter, *http.Request, store.Path)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Agents == nil {
			writeError(w, r, errAgentsDisabled)
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			writeError(w, r, store.ErrAgentUnauthorized)
			return
		}
		p, err := s.Store.AgentByToken(r.Context(), token)
		if err != nil {
			writeError(w, r, err)
			return
		}
		h(w, r, p)
	}
}

func agentVersion(r *http.Request) string {
	v := strings.TrimSpace(r.Header.Get("X-Spng-Agent-Version"))
	if len(v) > 40 {
		v = v[:40]
	}
	return v
}

func (s *server) agentJobs(w http.ResponseWriter, r *http.Request, p store.Path) {
	jobs, err := s.Agents.Jobs(r.Context(), p, agentVersion(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (s *server) agentResults(w http.ResponseWriter, r *http.Request, p store.Path) {
	var b agenthub.Batch
	if err := decode(w, r, &b); err != nil {
		writeError(w, r, err)
		return
	}
	if b.Version == "" {
		b.Version = agentVersion(r)
	}
	res, err := s.Agents.Accept(r.Context(), p, b)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *server) agentTraces(w http.ResponseWriter, r *http.Request, p store.Path) {
	var res agenthub.TraceResult
	if err := decode(w, r, &res); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"accepted": s.Agents.AcceptTrace(p.ID, res)})
}

// agentSetup is what the interface shows once after a token was issued: the token and the commands that set up the
// agent with it.
type agentSetup struct {
	Install string `json:"install"`
	Docker  string `json:"docker"`
}

// serverURL is the address the agents reach this server at, as the browser that made the request sees it.
func serverURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func setupFor(r *http.Request, token, version string) agentSetup {
	url := serverURL(r)
	tag := "latest"
	if version != "" && version != "dev" && version != "test" {
		tag = version
	}
	return agentSetup{
		Install: fmt.Sprintf("sudo spng agent install --server %s --token %s", url, token),
		Docker: fmt.Sprintf("docker run -d --name spng-agent --restart unless-stopped --no-healthcheck --sysctl net.ipv4.ping_group_range=\"0 2147483647\" --cap-add NET_RAW -e SPNG_AGENT_SERVER=%s -e SPNG_AGENT_TOKEN=%s %s:%s agent run",
			url, token, AgentImage, tag),
	}
}

// issueToken makes a new token for an agent path; the old one stops working.
func (s *server) issueToken(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	token, err := s.Store.IssueAgentToken(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	p, _ := s.Store.GetPath(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]any{"path": pathView{Path: p}, "token": token, "setup": setupFor(r, token, s.Version)})
}

// revokeToken stops the token of an agent path.
func (s *server) revokeToken(w http.ResponseWriter, r *http.Request, _ auth.User) {
	id, err := parseID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.Store.RevokeAgentToken(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// agentNote says why a row of an agent measures nothing, or what went wrong at its last round.
func (s *server) agentNote(row store.Check, p store.Path, now time.Time) string {
	if note, ok := s.Agents.LastError(row.ID); ok && note != "" {
		return note
	}
	switch {
	case !p.HasToken:
		return fmt.Sprintf("The path %s has no token, so no agent measures it. Issue a token on the page Paths.", p.Name)
	case p.LastSeen.IsZero():
		return fmt.Sprintf("Waiting for the agent of the path %s to call in.", p.Name)
	case p.Offline:
		return fmt.Sprintf("The agent of the path %s is offline; it was last heard of %s ago.", p.Name, now.Sub(p.LastSeen).Round(time.Second))
	case p.AgentProblem != "":
		return p.AgentProblem
	}
	return ""
}
