package source

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBridgeAgentTokenRoundTrip(t *testing.T) {
	b := NewBridge([]byte("secret"))
	spec := AgentStreamSpec{
		Purpose:  "agent-stream",
		ItemID:   42,
		SourceID: -1,
		Path:     "/movies/a.mkv",
		Gen:      7,
		IP:       "192.168.31.50",
		Subtitle: true,
	}
	tok, exp, err := b.SignAgent(spec, 15*time.Minute)
	if err != nil {
		t.Fatalf("SignAgent: %v", err)
	}
	if time.Until(exp) <= 0 {
		t.Fatalf("exp = %v, want in the future", exp)
	}
	if strings.Count(tok, ".") != 1 {
		t.Fatalf("token format = %q, want <payload>.<sig>", tok)
	}
	got, err := b.VerifyAgent(tok)
	if err != nil {
		t.Fatalf("VerifyAgent: %v", err)
	}
	got.Exp = 0
	if got != spec {
		t.Fatalf("round trip = %+v, want %+v", got, spec)
	}
	if exp.Unix() != mustAgentExp(t, tok) {
		t.Fatalf("exp %d != payload exp %d", exp.Unix(), mustAgentExp(t, tok))
	}

	// TTL <= 0 falls back to the 15 minute default.
	tok2, exp2, err := b.SignAgent(spec, 0)
	if err != nil {
		t.Fatalf("SignAgent default ttl: %v", err)
	}
	if d := time.Until(exp2); d < 14*time.Minute || d > 15*time.Minute {
		t.Fatalf("default ttl exp in %v, want ~15m", d)
	}
	if _, err := b.VerifyAgent(tok2); err != nil {
		t.Fatalf("VerifyAgent default ttl: %v", err)
	}

	// Empty Purpose defaults to AgentStreamPurpose.
	defaulted, _, err := b.SignAgent(AgentStreamSpec{ItemID: 9, SourceID: 1, Path: "/movies/b.mkv", Gen: 3}, time.Minute)
	if err != nil {
		t.Fatalf("SignAgent default purpose: %v", err)
	}
	gotDefault, err := b.VerifyAgent(defaulted)
	if err != nil {
		t.Fatalf("VerifyAgent default purpose: %v", err)
	}
	if gotDefault.Purpose != AgentStreamPurpose {
		t.Fatalf("default purpose = %q, want %q", gotDefault.Purpose, AgentStreamPurpose)
	}
	if gotDefault.ItemID != 9 || gotDefault.SourceID != 1 || gotDefault.Path != "/movies/b.mkv" || gotDefault.Gen != 3 {
		t.Fatalf("default purpose spec = %+v", gotDefault)
	}

	// Path is cleaned with CleanPath.
	cleaned, _, err := b.SignAgent(AgentStreamSpec{Purpose: "agent-stream", ItemID: 1, Path: "movies//./a.mkv"}, time.Minute)
	if err != nil {
		t.Fatalf("SignAgent clean: %v", err)
	}
	gotClean, err := b.VerifyAgent(cleaned)
	if err != nil {
		t.Fatalf("VerifyAgent clean: %v", err)
	}
	if gotClean.Path != "/movies/a.mkv" {
		t.Fatalf("cleaned path = %q", gotClean.Path)
	}
	if _, _, err := b.SignAgent(AgentStreamSpec{Purpose: "agent-stream", Path: "/../etc/passwd"}, time.Minute); err == nil {
		t.Fatal("traversal path accepted")
	}
	if _, _, err := b.SignAgent(AgentStreamSpec{Purpose: "other", Path: "/movies/a.mkv"}, time.Minute); err == nil {
		t.Fatal("wrong purpose accepted")
	}
}

// mustAgentExp decodes the exp field from a signed agent token payload.
func mustAgentExp(t *testing.T, tok string) int64 {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(strings.SplitN(tok, ".", 2)[0])
	if err != nil {
		t.Fatalf("decode token payload: %v", err)
	}
	var spec AgentStreamSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("unmarshal token payload: %v", err)
	}
	if spec.Purpose != "agent-stream" {
		t.Fatalf("payload purpose = %q", spec.Purpose)
	}
	return spec.Exp
}

func TestBridgeAgentTokenRejects(t *testing.T) {
	b := NewBridge([]byte("secret"))
	spec := AgentStreamSpec{Purpose: "agent-stream", ItemID: 42, SourceID: 1, Path: "/movies/a.mkv", Gen: 7}
	tok, _, err := b.SignAgent(spec, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(tok, ".", 2)

	// Tampered payload keeps the original signature.
	raw, _ := base64.RawURLEncoding.DecodeString(parts[0])
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["i"] = 43
	tampered, _ := json.Marshal(m)
	badPayload := base64.RawURLEncoding.EncodeToString(tampered) + "." + parts[1]
	if _, err := b.VerifyAgent(badPayload); err == nil {
		t.Fatal("tampered payload accepted")
	}

	// Tampered signature.
	if _, err := b.VerifyAgent(parts[0] + "." + parts[1] + "x"); err == nil {
		t.Fatal("tampered signature accepted")
	}
	// Different key.
	if _, err := NewBridge([]byte("other")).VerifyAgent(tok); err == nil {
		t.Fatal("token accepted under different key")
	}
	// Malformed tokens.
	for _, bad := range []string{"", "nodot", ".", "a.b.c", "!!!.!!!"} {
		if _, err := b.VerifyAgent(bad); err == nil {
			t.Fatalf("malformed token %q accepted", bad)
		}
	}

	// Expired token (crafted through the internal signer so the test is deterministic).
	expiredSpec := spec
	expiredSpec.Exp = time.Now().Add(-time.Minute).Unix()
	body, _ := json.Marshal(expiredSpec)
	enc := base64.RawURLEncoding.EncodeToString(body)
	expiredTok := enc + "." + b.sign([]byte(enc))
	if _, err := b.VerifyAgent(expiredTok); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired token err = %v, want expired", err)
	}

	// Invalid purpose inside a correctly signed payload.
	wrongPurpose := spec
	wrongPurpose.Purpose = "other"
	wrongPurpose.Exp = time.Now().Add(time.Minute).Unix()
	body, _ = json.Marshal(wrongPurpose)
	enc = base64.RawURLEncoding.EncodeToString(body)
	if _, err := b.VerifyAgent(enc + "." + b.sign([]byte(enc))); err == nil {
		t.Fatal("wrong purpose accepted")
	}

	// v1 -> v2 cross rejection.
	v1Tok, err := b.Sign(1, "/movies/a.mkv", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.VerifyAgent(v1Tok); err == nil {
		t.Fatal("v1 token accepted by VerifyAgent")
	}

	// v2 -> v1 cross rejection.
	if _, _, _, err := b.Verify(tok); err == nil {
		t.Fatal("v2 agent token accepted by Verify")
	}
}

func TestBridgeServeRangeUnchanged(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "movie.mkv"), []byte("0123456789"), 0o600)
	src, err := New(Config{Kind: "local", Root: root})
	if err != nil {
		t.Fatal(err)
	}
	b := NewBridge([]byte("secret"))
	tok, err := b.Sign(7, "/movie.mkv", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(id int64) (Source, error) {
		if id != 7 {
			return nil, errors.New("bad id")
		}
		return src, nil
	}

	cases := []struct {
		name         string
		method       string
		token        string
		rangeHeader  string
		status       int
		body         string
		contentRange string
		length       string
	}{
		{name: "range", method: "GET", token: tok, rangeHeader: "bytes=4-7", status: 206, body: "4567", contentRange: "bytes 4-7/10", length: "4"},
		{name: "suffix range", method: "GET", token: tok, rangeHeader: "bytes=-3", status: 206, body: "789", contentRange: "bytes 7-9/10", length: "3"},
		{name: "open range", method: "GET", token: tok, rangeHeader: "bytes=8-", status: 206, body: "89", contentRange: "bytes 8-9/10", length: "2"},
		{name: "full", method: "GET", token: tok, status: 200, body: "0123456789", length: "10"},
		{name: "head", method: "HEAD", token: tok, status: 200, body: "", length: "10"},
		{name: "head range", method: "HEAD", token: tok, rangeHeader: "bytes=0-3", status: 206, body: "", contentRange: "bytes 0-3/10", length: "4"},
		{name: "bad range", method: "GET", token: tok, rangeHeader: "bytes=50-60", status: 416, body: "range not satisfiable\n", contentRange: "bytes */10"},
		{name: "post", method: "POST", token: tok, status: 405, body: "method not allowed\n"},
		{name: "bad token", method: "GET", token: tok + "x", status: 401, body: "invalid signature\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/stream/"+tc.token, nil)
			if tc.rangeHeader != "" {
				req.Header.Set("Range", tc.rangeHeader)
			}
			rec := httptest.NewRecorder()
			b.Serve(rec, req, tc.token, resolve)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if rec.Body.String() != tc.body {
				t.Fatalf("body = %q, want %q", rec.Body.String(), tc.body)
			}
			if got := rec.Header().Get("Content-Range"); got != tc.contentRange {
				t.Fatalf("Content-Range = %q, want %q", got, tc.contentRange)
			}
			if tc.length != "" {
				if got := rec.Header().Get("Content-Length"); got != tc.length {
					t.Fatalf("Content-Length = %q, want %q", got, tc.length)
				}
				if got := rec.Header().Get("Accept-Ranges"); got != "bytes" {
					t.Fatalf("Accept-Ranges = %q", got)
				}
				wantCT := mime.TypeByExtension(".mkv")
				if wantCT == "" {
					wantCT = "application/octet-stream"
				}
				if got := rec.Header().Get("Content-Type"); got != wantCT {
					t.Fatalf("Content-Type = %q, want %q", got, wantCT)
				}
			}
		})
	}

	// Missing file is 404.
	missing, _ := b.Sign(7, "/missing.mkv", time.Minute)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/stream/"+missing, nil)
	b.Serve(rec, req, missing, resolve)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing file status = %d, want 404", rec.Code)
	}
}

type fakeBridgeSource struct {
	data []byte
}

func (f *fakeBridgeSource) Type() string               { return "fake" }
func (f *fakeBridgeSource) Test(context.Context) error { return nil }
func (f *fakeBridgeSource) ReadDir(context.Context, string) ([]Entry, error) {
	return nil, errors.New("not implemented")
}
func (f *fakeBridgeSource) ReadFile(context.Context, string, int64) ([]byte, error) {
	return nil, errors.New("not implemented")
}
func (f *fakeBridgeSource) Stat(_ context.Context, p string) (Entry, error) {
	if p != "/a.bin" {
		return Entry{}, errors.New("not found")
	}
	return Entry{Path: p, Name: "a.bin", Size: int64(len(f.data))}, nil
}
func (f *fakeBridgeSource) OpenRange(_ context.Context, p string, offset, length int64) (io.ReadCloser, int64, error) {
	if offset < 0 || length < 0 || offset+length > int64(len(f.data)) {
		return nil, 0, errors.New("bad range")
	}
	return io.NopCloser(strings.NewReader(string(f.data[offset : offset+length]))), length, nil
}

func TestServeRangeHelperReuse(t *testing.T) {
	// Reused directly for a local file (daemon agent stream path).
	dir := t.TempDir()
	file := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(file, []byte("abcdefghij"), 0o600); err != nil {
		t.Fatal(err)
	}
	openLocal := func(_ context.Context, offset, length int64) (io.ReadCloser, error) {
		f, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			f.Close()
			return nil, err
		}
		return f, nil
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()
	ServeRange(rec, req, "clip.mp4", 10, http.StatusInternalServerError, openLocal)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "cdef" {
		t.Fatalf("local serveRange = %d %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Range"); got != "bytes 2-5/10" {
		t.Fatalf("Content-Range = %q", got)
	}
	if got, want := rec.Header().Get("Content-Type"), mime.TypeByExtension(".mp4"); got != want {
		t.Fatalf("Content-Type = %q, want %q", got, want)
	}
	if got := rec.Header().Get("Content-Length"); got != "4" {
		t.Fatalf("Content-Length = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("Cache-Control = %q, want private, no-store", got)
	}

	// HEAD with local file must not open the file.
	headRec := httptest.NewRecorder()
	ServeRange(headRec, httptest.NewRequest("HEAD", "/", nil), "clip.mp4", 10, http.StatusInternalServerError,
		func(context.Context, int64, int64) (io.ReadCloser, error) {
			t.Fatal("openRange called for HEAD")
			return nil, nil
		})
	if headRec.Code != http.StatusOK || headRec.Header().Get("Content-Length") != "10" || headRec.Body.Len() != 0 {
		t.Fatalf("HEAD = %d len=%q body=%q", headRec.Code, headRec.Header().Get("Content-Length"), headRec.Body.String())
	}

	// Reused for a remote/fake source via openRange adapter.
	fs := &fakeBridgeSource{data: []byte("0123456789")}
	openFake := func(ctx context.Context, offset, length int64) (io.ReadCloser, error) {
		rc, _, err := fs.OpenRange(ctx, "/a.bin", offset, length)
		return rc, err
	}
	fullRec := httptest.NewRecorder()
	ServeRange(fullRec, httptest.NewRequest("GET", "/", nil), "a.bin", 10, http.StatusBadGateway, openFake)
	if fullRec.Code != http.StatusOK || fullRec.Body.String() != "0123456789" {
		t.Fatalf("fake serveRange = %d %q", fullRec.Code, fullRec.Body.String())
	}
	wantBinary := mime.TypeByExtension(".bin")
	if wantBinary == "" {
		wantBinary = "application/octet-stream"
	}
	if got := fullRec.Header().Get("Content-Type"); got != wantBinary {
		t.Fatalf("Content-Type = %q, want %q", got, wantBinary)
	}

	// Open error uses the caller-supplied status and a generic body: raw
	// open errors can carry host paths, source URLs or credentials. No stale
	// Content-Length from the would-be body may remain either.
	errRec := httptest.NewRecorder()
	ServeRange(errRec, httptest.NewRequest("GET", "/", nil), "a.bin", 10, http.StatusBadGateway,
		func(context.Context, int64, int64) (io.ReadCloser, error) {
			return nil, errors.New("open C:\\secret\\a.bin http://user:pass@host/raw?token=x: boom")
		})
	if errRec.Code != http.StatusBadGateway {
		t.Fatalf("open error status = %d", errRec.Code)
	}
	body := errRec.Body.String()
	for _, banned := range []string{"secret", "a.bin", "http://", "user:pass", "token=x", "boom"} {
		if strings.Contains(body, banned) {
			t.Fatalf("open error body leaks %q: %q", banned, body)
		}
	}
	if got := errRec.Header().Get("Content-Length"); got != "" {
		t.Fatalf("open error kept Content-Length %q, want none", got)
	}

	// Method check is shared.
	postRec := httptest.NewRecorder()
	ServeRange(postRec, httptest.NewRequest("POST", "/", nil), "a.bin", 10, http.StatusBadGateway, openFake)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d", postRec.Code)
	}

	// Unknown extension falls back to application/octet-stream.
	fallbackRec := httptest.NewRecorder()
	ServeRange(fallbackRec, httptest.NewRequest("GET", "/", nil), "noext", 10, http.StatusBadGateway, openFake)
	if got := fallbackRec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("fallback Content-Type = %q", got)
	}
}
