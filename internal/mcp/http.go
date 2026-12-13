package mcp

import (
	"io"
	"net/http"
	"strings"
)

// HTTPHandler implements the stateless streamable-HTTP transport: a single
// /mcp endpoint accepting POST for one JSON-RPC message and GET (405). It does
// not allocate sessions or emit CORS headers. Authentication and Origin checks
// live in the LAN middleware, not here.
func HTTPHandler(core *Core) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// MCP clients must accept both JSON and SSE; we only ever send JSON.
		accept := r.Header.Get("Accept")
		if !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
			http.Error(w, "Accept must include application/json and text/event-stream", http.StatusBadRequest)
			return
		}
		// Version header: absent defaults to 2025-03-26; unsupported -> 400.
		version := r.Header.Get("MCP-Protocol-Version")
		if version == "" {
			version = "2025-03-26"
		}
		if !supportedVersions[version] && version != "2025-03-26" {
			http.Error(w, "unsupported protocol version", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
		if err != nil {
			http.Error(w, "cannot read body", http.StatusBadRequest)
			return
		}
		resp, write := core.Handle(r.Context(), body)
		if !write {
			// Notification or response to a server request: 202, no body.
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(resp)
	})
}
