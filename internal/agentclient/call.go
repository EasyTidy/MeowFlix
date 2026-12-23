package agentclient

import (
	"context"
	"encoding/json"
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
	"library_overview":      {"GET", "api/agent/overview"},
	"search_titles":         {"GET", "api/agent/search"},
	"list_candidates":       {"GET", "api/agent/candidates"},
	"taste_profile":         {"GET", "api/agent/taste"},
	"watch_history":         {"GET", "api/agent/history"},
	"item_detail":           {"GET", "api/agent/item"},
	"now_playing":           {"GET", "api/agent/now_playing"},
	"list_play_targets":     {"GET", "api/agent/targets"},
	"play_item":             {"POST", "api/agent/play"},
	"playback_control":      {"POST", "api/agent/playback"},
	"add_external_watch":    {"POST", "api/agent/external-watches"},
	"list_external_watches": {"GET", "api/agent/external-watches"},
	"update_external_watch": {"PATCH", "api/agent/external-watches"},
	"remove_external_watch": {"DELETE", "api/agent/external-watches"},
}

// Call implements mcp.ToolCaller: it dispatches a tool name + arguments to the
// matching agent endpoint and returns the raw JSON response as a string.
// Errors keep their stable daemon code in the message for the model.
func (c *Client) Call(ctx context.Context, name string, args map[string]any) (string, error) {
	route, ok := toolRoutes[name]
	if !ok {
		return "", fmt.Errorf("bad_request: unknown tool %s", name)
	}
	switch route.method {
	case "POST":
		raw, err := c.Post(ctx, route.endpoint, args)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	case "PATCH":
		id, ok := extractToolID(args)
		if !ok {
			return "", fmt.Errorf("bad_request: id is required")
		}
		body := make(map[string]any, len(args))
		for k, v := range args {
			if k != "id" {
				body[k] = v
			}
		}
		raw, err := c.do(ctx, route.method, route.endpoint+"/"+id, body)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	case "DELETE":
		id, ok := extractToolID(args)
		if !ok {
			return "", fmt.Errorf("bad_request: id is required")
		}
		raw, err := c.do(ctx, route.method, route.endpoint+"/"+id, nil)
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

// extractToolID pulls a positive integer id out of a tool argument map and
// returns it as the decimal string used in the endpoint path.
func extractToolID(args map[string]any) (string, bool) {
	v, ok := args["id"]
	if !ok || v == nil {
		return "", false
	}
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case float64:
		if x != float64(int64(x)) {
			return "", false
		}
		s = strconv.FormatInt(int64(x), 10)
	case int:
		s = strconv.Itoa(x)
	case int64:
		s = strconv.FormatInt(x, 10)
	case json.Number:
		s = x.String()
	default:
		return "", false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return "", false
	}
	return strconv.FormatInt(n, 10), true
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
