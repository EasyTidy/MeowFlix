package agent

import "context"

// LANContextHeader carries the LAN listener's effective permissions and the
// original client's request facts when the in-process MCP caller talks to the
// loopback settings server. The LAN listener strips any client-supplied copy,
// and the loopback server only honours it on loopback connections.
const LANContextHeader = "X-MeowFlix-Internal-LAN"

// LANContext is the LAN request state forwarded from the LAN listener to the
// loopback agent API for one in-process MCP tool call.
type LANContext struct {
	ClientIP      string `json:"client_ip"`
	Host          string `json:"host"`
	TLS           bool   `json:"tls"`
	AllowPlayback bool   `json:"allow_playback"`
	AllowStream   bool   `json:"allow_stream"`
	AllowWatchlog bool   `json:"allow_watchlog"`
}

type lanContextKey struct{}

// WithLANContext attaches the LAN listener facts to ctx.
func WithLANContext(ctx context.Context, lc LANContext) context.Context {
	return context.WithValue(ctx, lanContextKey{}, lc)
}

// LANContextFrom returns the LAN listener facts attached to ctx.
func LANContextFrom(ctx context.Context) (LANContext, bool) {
	lc, ok := ctx.Value(lanContextKey{}).(LANContext)
	return lc, ok
}
