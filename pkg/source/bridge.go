package source

import (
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
	var p bridgePayload
	if err := json.Unmarshal(body, &p); err != nil {
		return 0, "", 0, err
	}
	if time.Now().Unix() > p.Exp {
		return 0, "", 0, errors.New("token expired")
	}
	return p.SourceID, p.Path, p.Exp, nil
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
	size := entry.Size
	offset, length := int64(0), int64(0)
	status := http.StatusOK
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
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	} else {
		length = size
	}
	ct := mime.TypeByExtension(path.Ext(p))
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	if r.Method == http.MethodHead {
		w.WriteHeader(status)
		return
	}
	rc, _, err := src.OpenRange(r.Context(), p, offset, length)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer rc.Close()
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
