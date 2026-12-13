package agentclient

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

// toolRoutes maps an MCP tool name to (HTTP method, agent endpoint). Write
// tools are POST; everything else is GET.
var toolRoutes = map[string]struct {
	method   string
	endpoint string
}{
	"library_overview": {"GET", "api/agent/overview"},
	"search_titles":    {"GET", "api/agent/search"},
	"list_candidates":  {"GET", "api/agent/candidates"},
	"taste_profile":    {"GET", "api/agent/taste"},
	"watch_history":    {"GET", "api/agent/history"},
	"item_detail":      {"GET", "api/agent/item"},
	"now_playing":      {"GET", "api/agent/now_playing"},
	"play_item":        {"POST", "api/agent/play"},
	"playback_control": {"POST", "api/agent/playback"},
}

// NewOffline returns a Client whose calls always fail with err. It lets the
// MCP stdio server start (and complete initialize) even when no daemon is
// running, so tools/call can surface a stable error instead of exiting.
func NewOffline(err error) *Client {
	if err == nil {
		err = &Error{Code: "daemon_not_running", Message: "daemon is not running"}
	}
	return &Client{offline: err}
}

// Call implements mcp.ToolCaller: it dispatches a tool name + arguments to the
// matching agent endpoint and returns the raw JSON response as a string.
// Errors keep their stable daemon code in the message for the model.
func (c *Client) Call(ctx context.Context, name string, args map[string]any) (string, error) {
	if c.offline != nil {
		return "", c.offline
	}
	route, ok := toolRoutes[name]
	if !ok {
		return "", fmt.Errorf("bad_request: unknown tool %s", name)
	}
	if route.method == "POST" {
		raw, err := c.Post(ctx, route.endpoint, args)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	q := url.Values{}
	for key, value := range args {
		if value == nil {
			continue
		}
		q.Set(key, scalar(value))
	}
	raw, err := c.Get(ctx, route.endpoint, q)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		return fmt.Sprint(v)
	}
}
