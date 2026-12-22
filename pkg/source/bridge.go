package source

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

// AgentStreamPurpose is the purpose claim carried by v2 agent stream tokens.
const AgentStreamPurpose = "agent-stream"

// DefaultAgentTokenTTL is used by SignAgent when ttl <= 0.
const DefaultAgentTokenTTL = 15 * time.Minute

type Bridge struct{ key []byte }

func NewBridge(key []byte) *Bridge {
	if len(key) == 0 {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
	}
	return &Bridge{key: key}
}

type bridgePayload struct {
	SourceID int64  `json:"s"`
	Path     string `json:"p"`
	Exp      int64  `json:"e"`
}

// AgentStreamSpec is the payload of a v2 agent stream token. The signature and
// token encoding match v1 ("<base64url payload>.<signature>"), but the payload
// carries Purpose so v1 and v2 tokens cannot be confused.
type AgentStreamSpec struct {
	Purpose  string `json:"purpose"` // "agent-stream"
	SourceID int64  `json:"s"`
	Path     string `json:"p"`
	ItemID   int64  `json:"i"`
	Gen      int64  `json:"g"`
	IP       string `json:"ip,omitempty"`
	Subtitle bool   `json:"sub,omitempty"`
	Exp      int64  `json:"e"`
}

func (b *Bridge) sign(raw []byte) string {
	m := hmac.New(sha256.New, b.key)
	m.Write(raw)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Sign returns a URL-safe token for sourceID/path valid for ttl.
func (b *Bridge) Sign(sourceID int64, p string, ttl time.Duration) (string, error) {
	clean, err := CleanPath(p)
	if err != nil {
		return "", err
	}
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	body, _ := json.Marshal(bridgePayload{SourceID: sourceID, Path: clean, Exp: time.Now().Add(ttl).Unix()})
	enc := base64.RawURLEncoding.EncodeToString(body)
	return enc + "." + b.sign([]byte(enc)), nil
}

func (b *Bridge) Verify(token string) (int64, string, int64, error) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return 0, "", 0, errors.New("invalid token")
	}
	if !hmac.Equal([]byte(parts[1]), []byte(b.sign([]byte(parts[0])))) {
		return 0, "", 0, errors.New("invalid signature")
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return 0, "", 0, err
	}
	var p struct {
		bridgePayload
		Purpose string `json:"purpose"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return 0, "", 0, err
	}
	if p.Purpose != "" {
		return 0, "", 0, errors.New("invalid token")
	}
	if time.Now().Unix() > p.Exp {
		return 0, "", 0, errors.New("token expired")
	}
	return p.SourceID, p.Path, p.Exp, nil
}

// SignAgent returns a v2 agent stream token for spec valid for ttl. An empty
// Purpose defaults to AgentStreamPurpose, other values are rejected. Path is
// normalized with CleanPath. ttl <= 0 uses DefaultAgentTokenTTL; callers are
// responsible for enforcing any upper bound on ttl.
func (b *Bridge) SignAgent(spec AgentStreamSpec, ttl time.Duration) (string, time.Time, error) {
	if spec.Purpose == "" {
		spec.Purpose = AgentStreamPurpose
	}
	if spec.Purpose != AgentStreamPurpose {
		return "", time.Time{}, errors.New("invalid purpose")
	}
	clean, err := CleanPath(spec.Path)
	if err != nil {
		return "", time.Time{}, err
	}
	spec.Path = clean
	if ttl <= 0 {
		ttl = DefaultAgentTokenTTL
	}
	spec.Exp = time.Now().Add(ttl).Unix()
	body, err := json.Marshal(spec)
	if err != nil {
		return "", time.Time{}, err
	}
	enc := base64.RawURLEncoding.EncodeToString(body)
	return enc + "." + b.sign([]byte(enc)), time.Unix(spec.Exp, 0), nil
}

// VerifyAgent validates a v2 agent stream token and returns its spec.
func (b *Bridge) VerifyAgent(token string) (AgentStreamSpec, error) {
	var spec AgentStreamSpec
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return spec, errors.New("invalid token")
	}
	if !hmac.Equal([]byte(parts[1]), []byte(b.sign([]byte(parts[0])))) {
		return spec, errors.New("invalid signature")
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return spec, err
	}
	if err := json.Unmarshal(body, &spec); err != nil {
		return spec, err
	}
	if spec.Purpose != AgentStreamPurpose {
		return AgentStreamSpec{}, errors.New("invalid token")
	}
	if time.Now().Unix() > spec.Exp {
		return AgentStreamSpec{}, errors.New("token expired")
	}
	return spec, nil
}

// Serve handles GET/HEAD for a signed token, supporting single HTTP Range.
func (b *Bridge) Serve(w http.ResponseWriter, r *http.Request, token string, resolve func(int64) (Source, error)) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, p, _, err := b.Verify(token)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	src, err := resolve(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	entry, err := src.Stat(r.Context(), p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	ServeRange(w, r, p, entry.Size, http.StatusBadGateway, func(ctx context.Context, offset, length int64) (io.ReadCloser, error) {
		rc, _, err := src.OpenRange(ctx, p, offset, length)
		return rc, err
	})
}

// ServeRange writes a GET/HEAD response for content of the given size,
// honoring a single HTTP Range when present. name is used to pick Content-Type
// from its extension. openRange is invoked only for GET bodies (never HEAD);
// open failures are reported with openErrStatus. It is exported so daemon
// agent streams (local files via os.Open+Seek or remote sources via
// Source.OpenRange) can reuse the same Range/HEAD/header handling as Serve.
func ServeRange(w http.ResponseWriter, r *http.Request, name string, size int64, openErrStatus int, openRange func(ctx context.Context, offset, length int64) (io.ReadCloser, error)) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	offset, length := int64(0), int64(0)
	status := http.StatusOK
	contentRange := ""
	if rng := r.Header.Get("Range"); rng != "" {
		start, end, ok := parseRange(rng, size)
		if !ok {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		offset = start
		length = end - start + 1
		status = http.StatusPartialContent
		contentRange = fmt.Sprintf("bytes %d-%d/%d", start, end, size)
	} else {
		length = size
	}
	// Open before writing any headers, so an open failure cannot leave a
	// stale Content-Length behind. The error body is generic on purpose:
	// openRange errors can carry host paths, source URLs or cloud credentials.
	var rc io.ReadCloser
	if r.Method != http.MethodHead {
		var err error
		rc, err = openRange(r.Context(), offset, length)
		if err != nil {
			http.Error(w, "stream unavailable", openErrStatus)
			return
		}
		defer rc.Close()
	}
	if contentRange != "" {
		w.Header().Set("Content-Range", contentRange)
	}
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	if r.Method == http.MethodHead {
		w.WriteHeader(status)
		return
	}
	w.WriteHeader(status)
	_, _ = io.CopyN(w, rc, length)
}

func parseRange(header string, size int64) (int64, int64, bool) {
	if !strings.HasPrefix(header, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(header, "bytes=")
	if strings.Contains(spec, ",") {
		spec = strings.SplitN(spec, ",", 2)[0]
	}
	parts := strings.SplitN(strings.TrimSpace(spec), "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	if parts[0] == "" {
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end := size - 1
	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= size {
			end = size - 1
		}
	}
	return start, end, true
}
