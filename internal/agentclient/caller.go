package agentclient

import (
	"context"
	"errors"
	"sync"
)

// Caller is an MCP server's view of the daemon: it opens the session on the
// first tool call and reopens it when the daemon restarted underneath, so a
// long-lived AI client recovers without being restarted.
type Caller struct {
	configPath string
	inProcess  bool

	mu     sync.Mutex
	client *Client
}

// NewCaller follows the instance record of another daemon: the stdio MCP
// server, which routinely starts before MeowFlix does.
func NewCaller(configPath string) *Caller {
	return &Caller{configPath: configPath}
}

// NewInProcessCaller is for code running inside the daemon itself (the LAN
// MCP listener). It reads the record this process wrote.
func NewInProcessCaller(configPath string) *Caller {
	return &Caller{configPath: configPath, inProcess: true}
}

// Call implements mcp.ToolCaller.
func (c *Caller) Call(ctx context.Context, name string, args map[string]any) (string, error) {
	client, err := c.session()
	if err != nil {
		return "", err
	}
	out, err := client.Call(ctx, name, args)
	if !stale(err) {
		return out, err
	}
	// The daemon restarted: its port moved or the old session token died.
	// Re-resolve the record and try the tool once more.
	c.drop(client)
	client, err = c.session()
	if err != nil {
		return "", err
	}
	return client.Call(ctx, name, args)
}

// session returns the open client, connecting on first use.
func (c *Caller) session() (*Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		return c.client, nil
	}
	var (
		client *Client
		err    error
	)
	if c.inProcess {
		client, err = NewInProcess(c.configPath)
	} else {
		client, err = New(c.configPath)
	}
	if err != nil {
		return nil, err
	}
	c.client = client
	return client, nil
}

// drop forgets client unless another goroutine already replaced it.
func (c *Caller) drop(client *Client) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == client {
		c.client = nil
	}
}

// stale reports whether err means the session is gone rather than the call
// being refused: the daemon is not reachable, or our token was issued by a
// daemon that has since restarted.
func stale(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Code == "daemon_not_running" || e.Code == "unauthorized"
}
