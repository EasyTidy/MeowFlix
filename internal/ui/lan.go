package ui

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"log/slog"
)

// LANOptions is the runtime configuration for the independent LAN listener.
// It is built from config.AgentLANConfig plus the shared MCP handler.
type LANOptions struct {
	Token          string
	AllowPlayback  bool
	AllowStream    bool
	AllowWatchlog  bool // reserved for the watchlog agent endpoints
	AllowedOrigins []string
	MCP            http.Handler // streamable HTTP handler for /mcp
}

// NewLANHandler builds the LAN-only router from a backend without depending on
// the loopback settings server. It is what the daemon starts on Agent.LAN.
func NewLANHandler(b Backend, log *slog.Logger, cfg LANOptions, mcpHandler http.Handler) http.Handler {
	h := &handler{b: b, log: log, auth: NewAuth(), eventsHub: NewEventHub()}
	return h.LANHandler(cfg, mcpHandler)
}

// LANHandler builds the restricted router for the LAN listener. Only /mcp and
// /api/agent/* are exposed; everything else is 404. The middleware chain is,
// outermost first: rate limit -> token -> Origin -> no-CORS/OPTIONS -> logging
// -> context marker -> mux. It deliberately does NOT use guard/requireSession.
func (h *handler) LANHandler(cfg LANOptions, mcpHandler http.Handler) http.Handler {
	mux := http.NewServeMux()
	if mcpHandler != nil {
		mux.Handle("/mcp", mcpHandler)
	}
	h.agentRoutes(mux)

	limiter := newLANLimiter()
	allowed := make(map[string]bool, len(cfg.AllowedOrigins))
	for _, o := range cfg.AllowedOrigins {
		allowed[o] = true
	}

	var next http.Handler = mux
	// Mark LAN playback/stream permissions and the LAN request origin for the
	// agent handlers; the handlers combine these with the global switches.
	next = lanPlaybackMarker(cfg.AllowPlayback, next)
	next = lanStreamMarker(cfg.AllowStream, next)
	next = lanRequestMarker(next)
	next = lanLogger(h.log, next)
	next = lanNoCORS(next)
	next = lanOrigin(allowed, next)
	next = lanToken(cfg.Token, limiter, next)
	next = lanRateLimit(limiter, next)
	return next
}

func lanWriteErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorBody{Error: msg, Code: code})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// lanLimiter blocks an IP for 30s after 5 consecutive auth failures.
type lanLimiter struct {
	mu      sync.Mutex
	fails   map[string]int
	blocked map[string]time.Time
}

func newLANLimiter() *lanLimiter {
	return &lanLimiter{fails: map[string]int{}, blocked: map[string]time.Time{}}
}

func (l *lanLimiter) blockedNow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	until, ok := l.blocked[ip]
	if !ok {
		return false
	}
	if time.Now().Before(until) {
		return true
	}
	delete(l.blocked, ip)
	l.fails[ip] = 0
	return false
}

func (l *lanLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[ip]++
	if l.fails[ip] >= 5 {
		l.blocked[ip] = time.Now().Add(30 * time.Second)
	}
}

func (l *lanLimiter) success(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, ip)
}

func lanRateLimit(l *lanLimiter, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.blockedNow(clientIP(r)) {
			lanWriteErr(w, http.StatusTooManyRequests, "rate_limited", "too many failed attempts")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isAgentStreamServe reports whether r fetches a signed agent stream URL. Such
// URLs are short-lived HMAC capabilities verified by ServeAgentStream (and
// optionally bound to the client IP), so device players fetch them without the
// LAN API token. Only GET/HEAD under /api/agent/stream/ qualify.
func isAgentStreamServe(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := cleanPath(r.URL.Path)
	return strings.HasPrefix(p, "/api/agent/stream/") && len(p) > len("/api/agent/stream/")
}

func lanToken(token string, l *lanLimiter, next http.Handler) http.Handler {
	want := []byte(token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAgentStreamServe(r) {
			next.ServeHTTP(w, r)
			return
		}
		supplied, present := bearerToken(r)
		got := []byte(supplied)
		// constant-time compare; bearerToken already validated the prefix
		ok := present && subtle.ConstantTimeCompare(got, want) == 1
		if !ok {
			l.fail(clientIP(r))
			lanWriteErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
			return
		}
		l.success(clientIP(r))
		next.ServeHTTP(w, r)
	})
}

func lanOrigin(allowed map[string]bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && !allowed[origin] {
			lanWriteErr(w, http.StatusForbidden, "forbidden_origin", "origin is not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// lanNoCORS rejects preflight and never emits Access-Control-Allow-* headers.
func lanNoCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			lanWriteErr(w, http.StatusForbidden, "forbidden_origin", "CORS preflight is not allowed")
			return
		}
		w.Header().Del("Access-Control-Allow-Origin")
		w.Header().Del("Access-Control-Allow-Methods")
		w.Header().Del("Access-Control-Allow-Headers")
		next.ServeHTTP(w, r)
	})
}

// lanStatusWriter records the status code without buffering the body.
type lanStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *lanStatusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *lanStatusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// lanPathForLog keeps signed stream tokens out of the request log. It uses the
// same cleanPath normalisation as isAgentStreamServe so non-canonical spellings
// such as "/api/agent/./stream/<token>" are redacted too.
func lanPathForLog(p string) string {
	if strings.HasPrefix(cleanPath(p), "/api/agent/stream/") {
		return "/api/agent/stream/<redacted>"
	}
	return p
}

func lanLogger(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &lanStatusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		// Never log the token or request body; only IP/method/path/status.
		log.Info("lan request", "ip", clientIP(r), "method", r.Method, "path", lanPathForLog(r.URL.Path), "status", sw.status)
	})
}

func lanPlaybackMarker(allowed bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), lanPlaybackAllowedKey, allowed)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func lanStreamMarker(allowed bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), lanStreamAllowedKey, allowed)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// lanRequestMarker marks a request as arriving through the LAN listener so
// stream links are built from the request's scheme and Host.
func lanRequestMarker(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), lanRequestKey, true)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
