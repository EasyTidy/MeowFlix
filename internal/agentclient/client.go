// Package agentclient is shared by the CLI and MCP server: it locates a
// running daemon, exchanges the instance record's launch key for a Bearer
// token, calls /api/agent/* and maps daemon error codes to CLI exit codes.
package agentclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/instance"
)

const launchKeyHeader = "X-MeowFlix-Launch-Key"

// Error is a daemon error with its stable code.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return e.Code
}

// Client calls one daemon (local via instance record, or remote via token).
type Client struct {
	base      string
	token     string
	hc        *http.Client
	inProcess bool // daemon-hosted caller (LAN listener); may forward LAN context
}

// New connects to the daemon for configPath.
func New(configPath string) (*Client, error) {
	rec := instance.Running(configPath)
	if rec == nil {
		return nil, &Error{Code: "daemon_not_running", Message: "daemon is not running"}
	}
	return newWithRecord(rec, configPath)
}

// NewInProcess connects to the daemon this process serves. The LAN MCP
// listener lives inside the daemon, so the instance record carries our own
// pid — which the "another daemon is running" test in [New] rejects.
func NewInProcess(configPath string) (*Client, error) {
	rec := instance.Current(configPath)
	if rec == nil {
		return nil, &Error{Code: "daemon_not_running", Message: "daemon is not running"}
	}
	c, err := newWithRecord(rec, configPath)
	if err != nil {
		return nil, err
	}
	c.inProcess = true
	return c, nil
}

func newWithRecord(rec *instance.Record, configPath string) (*Client, error) {
	if rec == nil || rec.URL == "" || rec.Key == "" {
		return nil, &Error{Code: "daemon_not_running", Message: "instance record has no URL or key"}
	}
	c := &Client{base: strings.TrimRight(rec.URL, "/"), hc: &http.Client{Timeout: 15 * time.Second}}
	req, err := http.NewRequest(http.MethodPost, c.base+"/api/session", strings.NewReader("{}"))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(launchKeyHeader, rec.Key)
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, &Error{Code: "daemon_not_running", Message: err.Error()}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &Error{Status: resp.StatusCode, Code: "unauthorized", Message: strings.TrimSpace(string(data))}
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.Token == "" {
		return nil, &Error{Code: "unauthorized", Message: "session response has no token"}
	}
	c.token = out.Token
	return c, nil
}

// NewRemote connects to a LAN listener with an explicit token; it never
// reads the instance record.
func NewRemote(baseURL, token string) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/"), token: token, hc: &http.Client{Timeout: 15 * time.Second}}
}

// Base returns the daemon's base URL.
func (c *Client) Base() string { return c.base }

// Get calls a GET agent endpoint.
func (c *Client) Get(ctx context.Context, path string, q url.Values) ([]byte, error) {
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return c.do(ctx, http.MethodGet, path, nil)
}

// Post sends a JSON body to an agent endpoint.
func (c *Client) Post(ctx context.Context, path string, body any) ([]byte, error) {
	return c.do(ctx, http.MethodPost, path, body)
}

func (c *Client) do(ctx context.Context, method, path string, body any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	endpoint := c.base + "/" + strings.TrimLeft(path, "/")
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// The LAN listener runs the MCP server in-process, so tool calls arrive at
	// the loopback agent API from 127.0.0.1. Forward the original LAN request
	// facts (permissions, Host, TLS, source IP) for this call only.
	if c.inProcess {
		if lc, ok := agent.LANContextFrom(ctx); ok {
			raw, err := json.Marshal(lc)
			if err != nil {
				return nil, err
			}
			req.Header.Set(agent.LANContextHeader, string(raw))
		}
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, &Error{Code: "daemon_not_running", Message: err.Error()}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var payload struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		_ = json.Unmarshal(data, &payload)
		code := payload.Code
		if code == "" {
			code = fmt.Sprintf("http_%d", resp.StatusCode)
		}
		return nil, &Error{Status: resp.StatusCode, Code: code, Message: payload.Error}
	}
	return data, nil
}

// SkillsEnabled reports whether the daemon's "Enable AI features" switch
// (agent.skills.enabled) is on. It reads /api/status; an older daemon that
// does not report the field is treated as enabled so the CLI keeps its old
// behaviour until the daemon is updated.
func (c *Client) SkillsEnabled(ctx context.Context) (bool, error) {
	raw, err := c.Get(ctx, "api/status", nil)
	if err != nil {
		return false, err
	}
	var doc struct {
		Enabled *bool `json:"agent_skills_enabled"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Enabled == nil {
		return true, nil
	}
	return *doc.Enabled, nil
}

// CodeExit maps a daemon error code to the CLI exit code from the spec.
func CodeExit(code string) int {
	switch code {
	case "", "ok":
		return 0
	case "daemon_not_running":
		return 2
	case "bad_request", "not_playable", "not_found", "unsupported_protocol_version":
		return 1
	case "unauthorized", "forbidden_origin", "rate_limited", "playback_disabled", "stream_disabled", "watchlog_disabled", "playback_busy", "nothing_playing", "skills_disabled", "player_not_configured":
		return 3
	case "local_disabled", "emby_not_connected", "emby_no_user", "trakt_not_connected", "upstream_failed":
		return 4
	default:
		return 5
	}
}
