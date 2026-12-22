package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/brightcolor/spng/internal/agenthub"
	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/auth"
	"github.com/brightcolor/spng/internal/store"
)

// AgentHub is the part of the agent hub the API uses.
type AgentHub interface {
	Jobs(ctx context.Context, p store.Path, version string, secure bool) (agenthub.Jobs, error)
	Accept(ctx context.Context, p store.Path, b agenthub.Batch) (agenthub.Accepted, error)
	AcceptTrace(path int64, r agenthub.TraceResult) bool
	LastError(id int64) (string, bool)
	Notice(id int64) string
}

var errAgentsDisabled = apperr.New("agents_disabled", "This server does not take satellites.",
	"Start the server with spng serve; satellites are wired there.")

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
	return agenthub.Clip(strings.TrimSpace(r.Header.Get("X-Spng-Agent-Version")), agenthub.MaxVersionLength)
}

func (s *server) agentJobs(w http.ResponseWriter, r *http.Request, p store.Path) {
	jobs, err := s.Agents.Jobs(r.Context(), p, agentVersion(r), s.secureRequest(r))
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
	// Server is the address the agent is told to reach this server at.
	Server string `json:"server"`
	// Install installs the service when the program file is already on the machine.
	Install string `json:"install"`
	Docker  string `json:"docker"`
	// Downloads holds the commands that fetch the program and install it, one per system and processor. It is empty
	// for a development build, which has no released files.
	Downloads []setupDownload `json:"downloads"`
}

type setupDownload struct {
	OS      string `json:"os"` // linux, darwin or windows
	Arch    string `json:"arch"`
	Command string `json:"command"`
}

// secureRequest says whether a request came over TLS: it ended TLS here, or it came from a trusted proxy
// (setting server.trusted_proxies) that says in X-Forwarded-Proto that it did. The header of any other sender counts
// for nothing, because anyone can write it.
func (s *server) secureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	sender := clientAddress(r, nil)
	trusted := s.Settings.Current().List("server.trusted_proxies")
	return sender.IsValid() && inNetworks(sender, trusted) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// serverURL is the address the agents reach this server at, as the browser that made the request sees it.
func serverURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// released reports whether version is one of a published release.
func released(version string) bool { return version != "" && version != "dev" && version != "test" }

// downloads returns the commands that fetch the released program and install the agent, per system and processor.
func downloads(template, version, server, token string) []setupDownload {
	out := []setupDownload{}
	if !released(version) {
		return out
	}
	for _, system := range []string{"linux", "darwin", "windows"} {
		format := "tar.gz"
		if system == "windows" {
			format = "zip"
		}
		for _, arch := range []string{"amd64", "arm64"} {
			url := strings.NewReplacer("{version}", version, "{os}", system, "{arch}", arch, "{format}", format).Replace(template)
			file := url[strings.LastIndex(url, "/")+1:]
			var command string
			if system == "windows" {
				command = fmt.Sprintf("Invoke-WebRequest %s -OutFile %s\nExpand-Archive %s -DestinationPath spng -Force\n.\\spng\\spng.exe satellite install --server %s --token %s",
					url, file, file, server, token)
			} else {
				command = fmt.Sprintf("curl -fLO %s\ntar -xzf %s spng\nsudo ./spng satellite install --server %s --token %s", url, file, server, token)
			}
			out = append(out, setupDownload{OS: system, Arch: arch, Command: command})
		}
	}
	return out
}

func (s *server) setupFor(r *http.Request, token string) agentSetup {
	url := serverURL(r)
	v := s.Settings.Current()
	tag := "latest"
	if released(s.Version) {
		tag = s.Version
	}
	return agentSetup{
		Server:  url,
		Install: fmt.Sprintf("sudo spng satellite install --server %s --token %s", url, token),
		Docker: fmt.Sprintf("docker run -d --name spng-satellite --restart unless-stopped --no-healthcheck --sysctl net.ipv4.ping_group_range=\"0 2147483647\" --cap-add NET_RAW -e SPNG_SATELLITE_SERVER=%s -e SPNG_SATELLITE_TOKEN=%s %s:%s satellite run",
			url, token, v.String("satellite.image"), tag),
		Downloads: downloads(v.String("satellite.download_url"), s.Version, url, token),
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
	writeJSON(w, http.StatusOK, map[string]any{"path": pathView{Path: p}, "token": token, "setup": s.setupFor(r, token)})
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
		return fmt.Sprintf("The satellite %s has no token, so it measures nothing. Issue a token on the page Satellites.", p.Name)
	case p.LastSeen.IsZero():
		return fmt.Sprintf("Waiting for the satellite %s to call in.", p.Name)
	case p.Offline:
		return fmt.Sprintf("The satellite %s is offline; it was last heard of %s ago.", p.Name, now.Sub(p.LastSeen).Round(time.Second))
	case p.AgentProblem != "":
		return p.AgentProblem
	}
	return ""
}
