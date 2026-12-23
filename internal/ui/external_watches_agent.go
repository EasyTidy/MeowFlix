package ui

import (
	"errors"
	"net/http"
)

var errWatchlogDisabled = errors.New("watchlog writes are disabled; enable agent.watchlog.enabled in settings (or allow_watchlog for LAN)")

// Agent watchlog routes, mounted on both the loopback settings router and the
// LAN listener. Reads follow agent.include_adult; writes additionally require
// agent.watchlog.enabled and, on the LAN listener, allow_watchlog.
func (h *handler) agentExternalWatchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/agent/external-watches", h.agentWatchlogList)
	mux.HandleFunc("POST /api/agent/external-watches", h.agentWatchlogCreate)
	mux.HandleFunc("PATCH /api/agent/external-watches/{id}", h.agentWatchlogUpdate)
	mux.HandleFunc("DELETE /api/agent/external-watches/{id}", h.agentWatchlogDelete)
}

func (h *handler) agentWatchlogAllowed(r *http.Request) bool {
	if !h.b.AgentWatchlogEnabled() {
		return false
	}
	if v, ok := r.Context().Value(lanWatchlogAllowedKey).(bool); ok {
		return v
	}
	return true
}

func (h *handler) requireAgentWatchlogWrite(w http.ResponseWriter, r *http.Request) bool {
	if h.agentWatchlogAllowed(r) {
		return true
	}
	writeWatchlogErr(w, http.StatusForbidden, "watchlog_disabled", errWatchlogDisabled)
	return false
}

func (h *handler) agentWatchlogList(w http.ResponseWriter, r *http.Request) {
	watchlogList(h, w, r, h.b.AgentIncludeAdult())
}

func (h *handler) agentWatchlogCreate(w http.ResponseWriter, r *http.Request) {
	if !h.requireAgentWatchlogWrite(w, r) {
		return
	}
	watchlogCreate(h, w, r)
}

func (h *handler) agentWatchlogUpdate(w http.ResponseWriter, r *http.Request) {
	if !h.requireAgentWatchlogWrite(w, r) {
		return
	}
	watchlogUpdate(h, w, r, h.b.AgentIncludeAdult())
}

func (h *handler) agentWatchlogDelete(w http.ResponseWriter, r *http.Request) {
	if !h.requireAgentWatchlogWrite(w, r) {
		return
	}
	watchlogDelete(h, w, r)
}
