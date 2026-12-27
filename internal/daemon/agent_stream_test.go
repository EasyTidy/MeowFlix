package daemon

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
)

func streamTestConfig() *config.Config {
	cfg := config.Default()
	cfg.Agent.Stream = config.AgentStreamConfig{
		Enabled:    true,
		TTLMinutes: config.DefaultStreamTTLMinutes,
	}
	return cfg
}

// newStreamTestDaemon builds a daemon backed by a temp index with one local
// library containing items. It returns the store and a key -> item id map.
func newStreamTestDaemon(t *testing.T, cfg *config.Config, items []*scrape.Item) (*Daemon, *scrape.Store, map[string]int64) {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	lib, err := st.AddLibrary("/media/stream-test", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, it := range items {
		got, err := st.ItemByKey(it.Kind, it.Key)
		if err != nil || got == nil {
			t.Fatalf("item %s: %v %v", it.Key, got, err)
		}
		ids[it.Key] = got.ID
	}
	if cfg == nil {
		cfg = streamTestConfig()
	}
	d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
	d.log = discardLogger()
	d.local.Store(st)
	d.cfgAtomic.Store(cfg)
	return d, st, ids
}

func writeStreamFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// streamURLFileName returns the decoded last path segment (the display name
// players read from the URL).
func streamURLFileName(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse stream url %q: %v", raw, err)
	}
	return path.Base(u.Path)
}

func streamTokenFromURL(t *testing.T, url, base string) string {
	t.Helper()
	prefix := strings.TrimRight(base, "/") + "/api/agent/stream/"
	if !strings.HasPrefix(url, prefix) {
		t.Fatalf("stream url %q does not start with %q", url, prefix)
	}
	// New links append the file name so players show it instead of the
	// token; older/token-only URLs are still accepted.
	tok, _, _ := strings.Cut(strings.TrimPrefix(url, prefix), "/")
	if tok == "" || strings.Count(tok, ".") != 1 {
		t.Fatalf("stream token %q has unexpected shape", tok)
	}
	return tok
}

func serveStream(t *testing.T, d *Daemon, method, token, remoteAddr string, rangeHeader string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/agent/stream/"+token, nil)
	req.RemoteAddr = remoteAddr
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	rec := httptest.NewRecorder()
	d.ServeAgentStream(rec, req, token)
	return rec
}

func decodeAgentToken(t *testing.T, token string) source.AgentStreamSpec {
	t.Helper()
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		t.Fatalf("token %q has no signature", token)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode token payload: %v", err)
	}
	var spec source.AgentStreamSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("unmarshal token payload: %v", err)
	}
	return spec
}

func TestStreamTokenGenerationRevoke(t *testing.T) {
	dir := t.TempDir()
	content := []byte("0123456789ABCDEF")
	video := writeStreamFile(t, dir, "movie.mkv", content)
	cfg := streamTestConfig()
	base := "http://192.168.31.10:18096"
	cfg.Agent.Stream.PublicBaseURL = base
	d, st, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
		{Key: "m:one", Kind: scrape.KindMovie, Title: "One", Year: 2024, Paths: []string{video}},
	})
	id := ids["m:one"]

	link, err := d.IssueAgentStream(id, base, "")
	if err != nil {
		t.Fatalf("IssueAgentStream: %v", err)
	}
	if link.Target != "device" || !link.DirectPlay {
		t.Fatalf("link = %+v, want target=device direct_play=true", link)
	}
	if link.ReachableFrom != "configured" {
		t.Fatalf("reachable_from = %q, want configured", link.ReachableFrom)
	}
	if link.Item.Source != "local" || link.Item.ID != strconv.FormatInt(id, 10) || link.Item.Title != "One" || link.Item.Kind != "movie" {
		t.Fatalf("link item = %+v", link.Item)
	}
	if d := time.Until(link.ExpiresAt); d <= 0 || d > time.Duration(config.DefaultStreamTTLMinutes)*time.Minute+time.Second {
		t.Fatalf("expires_at = %v (in %v), want within ttl", link.ExpiresAt, d)
	}
	if link.ExpiresAt.Location() != time.UTC {
		t.Fatalf("expires_at location = %v, want UTC", link.ExpiresAt.Location())
	}
	// JSON shape per spec.
	raw, err := json.Marshal(link)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"target", "item", "stream_url", "subtitles", "expires_at", "direct_play", "reachable_from"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("stream link JSON missing %q: %s", key, raw)
		}
	}
	if !strings.HasSuffix(body["expires_at"].(string), "Z") {
		t.Fatalf("expires_at not RFC3339 UTC: %v", body["expires_at"])
	}
	if got := streamURLFileName(t, link.StreamURL); got != "One.mkv" {
		t.Fatalf("stream_url file name = %q, want parsed title One.mkv", got)
	}
	if strings.Contains(string(raw), dir) || strings.Contains(string(raw), `"paths"`) {
		t.Fatalf("stream link leaks a directory path: %s", raw)
	}

	token := streamTokenFromURL(t, link.StreamURL, base)

	// Range GET -> 206 with the requested bytes.
	rec := serveStream(t, d, http.MethodGet, token, "127.0.0.1:5555", "bytes=4-7")
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("range GET status = %d, body %q", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != string(content[4:8]) {
		t.Fatalf("range body = %q, want %q", rec.Body.String(), content[4:8])
	}
	if got := rec.Header().Get("Content-Range"); got != "bytes 4-7/16" {
		t.Fatalf("Content-Range = %q", got)
	}
	if got := rec.Header().Get("Accept-Ranges"); got != "bytes" {
		t.Fatalf("Accept-Ranges = %q", got)
	}

	// HEAD -> 200 with size, no body.
	rec = serveStream(t, d, http.MethodHead, token, "127.0.0.1:5555", "")
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HEAD status = %d body = %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Length"); got != "16" {
		t.Fatalf("HEAD Content-Length = %q, want 16", got)
	}

	// Full GET.
	rec = serveStream(t, d, http.MethodGet, token, "127.0.0.1:5555", "")
	if rec.Code != http.StatusOK || rec.Body.String() != string(content) {
		t.Fatalf("GET status = %d body = %q", rec.Code, rec.Body.String())
	}

	// POST is not allowed.
	rec = serveStream(t, d, http.MethodPost, token, "127.0.0.1:5555", "")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", rec.Code)
	}

	// Revoke invalidates the old token.
	if err := d.RevokeAgentStreams(); err != nil {
		t.Fatalf("RevokeAgentStreams: %v", err)
	}
	rec = serveStream(t, d, http.MethodGet, token, "127.0.0.1:5555", "bytes=0-3")
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token status = %d, want 403/401", rec.Code)
	}
	if strings.Contains(rec.Body.String(), dir) || strings.Contains(rec.Body.String(), "movie.mkv") {
		t.Fatalf("rejection leaks path: %q", rec.Body.String())
	}

	// A newly issued link works again and differs from the revoked one.
	link2, err := d.IssueAgentStream(id, base, "")
	if err != nil {
		t.Fatalf("IssueAgentStream after revoke: %v", err)
	}
	token2 := streamTokenFromURL(t, link2.StreamURL, base)
	if token2 == token {
		t.Fatal("new token equals revoked token")
	}
	rec = serveStream(t, d, http.MethodGet, token2, "127.0.0.1:5555", "")
	if rec.Code != http.StatusOK || rec.Body.String() != string(content) {
		t.Fatalf("new token GET status = %d body = %q", rec.Code, rec.Body.String())
	}

	// A new daemon (restart) has a fresh generation: the old token is rejected.
	d2 := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
	d2.log = discardLogger()
	d2.local.Store(st)
	d2.cfgAtomic.Store(cfg)
	rec = serveStream(t, d2, http.MethodGet, token2, "127.0.0.1:5555", "")
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
		t.Fatalf("token from previous daemon status = %d, want 403/401", rec.Code)
	}
	link3, err := d2.IssueAgentStream(id, base, "")
	if err != nil {
		t.Fatalf("IssueAgentStream on restarted daemon: %v", err)
	}
	token3 := streamTokenFromURL(t, link3.StreamURL, base)
	if token3 == token2 {
		t.Fatal("restarted daemon reused token generation")
	}
	rec = serveStream(t, d2, http.MethodGet, token3, "127.0.0.1:5555", "")
	if rec.Code != http.StatusOK || rec.Body.String() != string(content) {
		t.Fatalf("restarted daemon token GET status = %d body = %q", rec.Code, rec.Body.String())
	}

	// Expiry: a link signed with a tiny ttl stops working once expired.
	short, err := d.IssueAgentStream(id, base, "", 100*time.Millisecond)
	if err != nil {
		t.Fatalf("IssueAgentStream short ttl: %v", err)
	}
	shortTok := streamTokenFromURL(t, short.StreamURL, base)
	time.Sleep(1200 * time.Millisecond)
	rec = serveStream(t, d, http.MethodGet, shortTok, "127.0.0.1:5555", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expired token status = %d, want 403", rec.Code)
	}
	if strings.Contains(strings.ToLower(rec.Body.String()), "expired") {
		t.Fatalf("expired rejection leaks detail: %q", rec.Body.String())
	}
}

func TestStreamReachableFrom(t *testing.T) {
	t.Run("link reachable_from", func(t *testing.T) {
		dir := t.TempDir()
		video := writeStreamFile(t, dir, "movie.mkv", []byte("abc"))
		cfg := streamTestConfig()
		d, _, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
			{Key: "m:one", Kind: scrape.KindMovie, Title: "One", Paths: []string{video}},
		})
		cases := []struct {
			base string
			want string
		}{
			{"http://192.168.31.10:18097", "lan"},
			{"http://127.0.0.1:18096", "local_only"},
			{"http://localhost:18096", "local_only"},
		}
		for _, tc := range cases {
			link, err := d.IssueAgentStream(ids["m:one"], tc.base, "")
			if err != nil {
				t.Fatalf("IssueAgentStream(%s): %v", tc.base, err)
			}
			if link.ReachableFrom != tc.want {
				t.Fatalf("base %s reachable_from = %q, want %q", tc.base, link.ReachableFrom, tc.want)
			}
		}
	})
}

func TestStreamRejectsPrivateAndAdult(t *testing.T) {
	dir := t.TempDir()
	publicV := writeStreamFile(t, dir, "public.mkv", []byte("PUBLIC"))
	privateV := writeStreamFile(t, dir, "private.mkv", []byte("PRIVATE"))
	adultV := writeStreamFile(t, dir, "adult.mkv", []byte("ADULT"))
	cfg := streamTestConfig()
	cfg.Agent.IncludeAdult = false
	d, _, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
		{Key: "m:public", Kind: scrape.KindMovie, Title: "Public", Paths: []string{publicV}},
		{Key: "m:private", Kind: scrape.KindMovie, Title: "Private Secret", Paths: []string{privateV}, Private: true},
		{Key: "m:adult", Kind: scrape.KindMovie, Title: "Adult Movie", Paths: []string{adultV}, Adult: true},
	})
	base := "http://127.0.0.1:18096"

	link, err := d.IssueAgentStream(ids["m:public"], base, "")
	if err != nil {
		t.Fatalf("public item rejected: %v", err)
	}
	if link == nil || link.StreamURL == "" {
		t.Fatalf("public link = %+v", link)
	}

	// Missing item: not found.
	if _, err := d.IssueAgentStream(999999, base, ""); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("missing item err = %v, want ErrNotFound", err)
	}

	// Private items are always not found for the agent, even while the UI
	// private library is unlocked.
	installPrivateTestManager(t, d, true, "secret1")
	if !d.PrivateUnlocked() {
		t.Fatal("test setup: private library should be unlocked")
	}
	if _, err := d.IssueAgentStream(ids["m:private"], base, ""); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("private item err = %v, want ErrNotFound", err)
	} else if strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), "Private Secret") {
		t.Fatalf("private rejection leaks info: %v", err)
	}

	// Adult items are hidden while agent.include_adult is false.
	if _, err := d.IssueAgentStream(ids["m:adult"], base, ""); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("adult hidden err = %v, want ErrNotFound", err)
	}

	// Enabling include_adult with stream enabled lets the adult item be issued.
	cfg2 := cfg.Clone()
	cfg2.Agent.IncludeAdult = true
	cfg2.Agent.Stream.Enabled = true
	d.cfgAtomic.Store(cfg2)
	adultLink, err := d.IssueAgentStream(ids["m:adult"], base, "")
	if err != nil {
		t.Fatalf("adult allowed err = %v", err)
	}
	if !adultLink.Item.Adult || adultLink.Item.Title != "Adult Movie" {
		t.Fatalf("adult link item = %+v", adultLink.Item)
	}
	adultTok := streamTokenFromURL(t, adultLink.StreamURL, base)
	if rec := serveStream(t, d, http.MethodGet, adultTok, "127.0.0.1:5555", ""); rec.Code != http.StatusOK || rec.Body.String() != "ADULT" {
		t.Fatalf("adult allowed GET = %d %q", rec.Code, rec.Body.String())
	}

	// Flipping include_adult back off also stops already-issued adult links.
	cfg3 := cfg.Clone()
	cfg3.Agent.IncludeAdult = false
	cfg3.Agent.Stream.Enabled = true
	d.cfgAtomic.Store(cfg3)
	if rec := serveStream(t, d, http.MethodGet, adultTok, "127.0.0.1:5555", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("adult token with include_adult=false = %d, want 403", rec.Code)
	}

	// Forged token for the private item (valid signature/gen) is rejected too.
	gen := d.currentStreamGen()
	forged, _, err := daemonSourceBridge.SignAgent(source.AgentStreamSpec{
		Purpose: source.AgentStreamPurpose, SourceID: 0, Path: privateV, ItemID: ids["m:private"], Gen: gen,
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if rec := serveStream(t, d, http.MethodGet, forged, "127.0.0.1:5555", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("forged private token = %d, want 403", rec.Code)
	}
}

func TestStreamSubtitles(t *testing.T) {
	dir := t.TempDir()
	videoContent := []byte("VIDEO-DATA")
	video := writeStreamFile(t, dir, "video.mkv", videoContent)
	srtContent := "1\n00:00:01,000 --> 00:00:02,000\n你好\n"
	writeStreamFile(t, dir, "video.zh.srt", []byte(srtContent))
	otherV := writeStreamFile(t, dir, "other.mkv", []byte("OTHER"))
	// A subtitle that does not share the video's basename must not be listed.
	writeStreamFile(t, dir, "unrelated.zh.srt", []byte("nope"))

	cfg := streamTestConfig()
	base := "http://192.168.31.10:18096"
	cfg.Agent.Stream.PublicBaseURL = base
	d, _, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
		{Key: "m:video", Kind: scrape.KindMovie, Title: "Video", Paths: []string{video}},
		{Key: "m:other", Kind: scrape.KindMovie, Title: "Other", Paths: []string{otherV}},
	})

	link, err := d.IssueAgentStream(ids["m:video"], base, "")
	if err != nil {
		t.Fatalf("IssueAgentStream: %v", err)
	}
	if len(link.Subtitles) != 1 {
		t.Fatalf("subtitles = %+v, want 1", link.Subtitles)
	}
	sub := link.Subtitles[0]
	if sub.Format != "srt" || sub.Language != "zh" || sub.Label == "" {
		t.Fatalf("subtitle = %+v, want format=srt language=zh label", sub)
	}
	if streamURLFileName(t, link.StreamURL) != "Video.mkv" || streamURLFileName(t, sub.URL) != "video.zh.srt" {
		t.Fatalf("stream/subtitle urls file names: %q %q", link.StreamURL, sub.URL)
	}
	videoTok := streamTokenFromURL(t, link.StreamURL, base)
	subTok := streamTokenFromURL(t, sub.URL, base)
	if subTok == videoTok {
		t.Fatal("subtitle token equals video token")
	}
	if strings.Contains(sub.Label, dir) || strings.Contains(sub.Label, "video.zh.srt") {
		t.Fatalf("subtitle label leaks filename: %q", sub.Label)
	}
	videoSpec := decodeAgentToken(t, videoTok)
	subSpec := decodeAgentToken(t, subTok)
	if !subSpec.Subtitle || subSpec.Subtitle == videoSpec.Subtitle {
		t.Fatalf("subtitle token spec = %+v, want Subtitle=true", subSpec)
	}
	if subSpec.Gen != videoSpec.Gen || subSpec.Exp != videoSpec.Exp || subSpec.ItemID != videoSpec.ItemID {
		t.Fatalf("subtitle token gen/exp/item = %d/%d/%d, video = %d/%d/%d",
			subSpec.Gen, subSpec.Exp, subSpec.ItemID, videoSpec.Gen, videoSpec.Exp, videoSpec.ItemID)
	}
	if subSpec.SourceID != 0 || !strings.HasSuffix(subSpec.Path, "/video.zh.srt") {
		t.Fatalf("subtitle token spec = %+v", subSpec)
	}
	// GET the subtitle URL returns the sidecar content.
	rec := serveStream(t, d, http.MethodGet, subTok, "127.0.0.1:5555", "")
	if rec.Code != http.StatusOK || rec.Body.String() != srtContent {
		t.Fatalf("subtitle GET = %d %q", rec.Code, rec.Body.String())
	}

	// Without sidecars: empty subtitles array, never null/omitted.
	link2, err := d.IssueAgentStream(ids["m:other"], base, "")
	if err != nil {
		t.Fatalf("IssueAgentStream no subs: %v", err)
	}
	if len(link2.Subtitles) != 0 {
		t.Fatalf("subtitles = %+v, want empty", link2.Subtitles)
	}
	raw, err := json.Marshal(link2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"subtitles":[]`) {
		t.Fatalf("no-subtitle JSON = %s, want subtitles:[]", raw)
	}

	// Even a tiny TTL (where the video expiry boundary has already been
	// reached within the same call) must not silently drop subtitle links.
	tiny, err := d.IssueAgentStream(ids["m:video"], base, "", time.Nanosecond)
	if err != nil {
		t.Fatalf("IssueAgentStream tiny ttl: %v", err)
	}
	if len(tiny.Subtitles) != 1 {
		t.Fatalf("tiny ttl subtitles = %+v, want 1", tiny.Subtitles)
	}
}

func TestStreamPathSafety(t *testing.T) {
	root := t.TempDir()
	secret := writeStreamFile(t, root, "secret.mkv", []byte("TOP-SECRET"))
	dir := filepath.Join(root, "library")
	video := writeStreamFile(t, dir, "video.mkv", []byte("VIDEO"))
	other := writeStreamFile(t, dir, "other.mkv", []byte("OTHER"))
	cfg := streamTestConfig()
	d, _, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
		{Key: "m:video", Kind: scrape.KindMovie, Title: "Video", Paths: []string{video}},
		{Key: "m:escape", Kind: scrape.KindMovie, Title: "Escape", Paths: []string{dir + string(filepath.Separator) + ".." + string(filepath.Separator) + "secret.mkv"}},
		{Key: "m:missing", Kind: scrape.KindMovie, Title: "Missing", Paths: []string{filepath.Join(dir, "gone.mkv")}},
		{Key: "s:show", Kind: scrape.KindSeries, Title: "Show", SeriesKey: "s:show", Paths: []string{dir}},
	})
	base := "http://127.0.0.1:18096"

	// Traversal, missing files and series directories never produce a link.
	if _, err := d.IssueAgentStream(ids["m:escape"], base, ""); !errors.Is(err, agent.ErrStreamNotPlayable) {
		t.Fatalf("traversal item err = %v, want ErrStreamNotPlayable", err)
	} else if strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), root) {
		t.Fatalf("traversal error leaks path: %v", err)
	}
	if _, err := d.IssueAgentStream(ids["m:missing"], base, ""); !errors.Is(err, agent.ErrStreamNotPlayable) {
		t.Fatalf("missing file err = %v, want ErrStreamNotPlayable", err)
	}
	if _, err := d.IssueAgentStream(ids["s:show"], base, ""); !errors.Is(err, agent.ErrStreamNotPlayable) {
		t.Fatalf("series dir err = %v, want ErrStreamNotPlayable", err)
	}

	// Malformed / empty / foreign (v1) tokens are rejected with 403.
	gen := d.currentStreamGen()
	v1Tok, err := daemonSourceBridge.Sign(0, video, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "garbage", "abc.def", v1Tok} {
		rec := serveStream(t, d, http.MethodGet, bad, "127.0.0.1:5555", "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("token %q status = %d, want 403", bad, rec.Code)
		}
	}

	// A validly signed token whose path is not part of the item is rejected.
	forge := func(spec source.AgentStreamSpec) string {
		t.Helper()
		tok, _, err := daemonSourceBridge.SignAgent(spec, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	wrongPath := forge(source.AgentStreamSpec{
		Purpose: source.AgentStreamPurpose, Path: other, ItemID: ids["m:video"], Gen: gen,
	})
	if rec := serveStream(t, d, http.MethodGet, wrongPath, "127.0.0.1:5555", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong-path token = %d, want 403", rec.Code)
	}
	wrongGen := forge(source.AgentStreamSpec{
		Purpose: source.AgentStreamPurpose, Path: video, ItemID: ids["m:video"], Gen: gen + 1024,
	})
	if rec := serveStream(t, d, http.MethodGet, wrongGen, "127.0.0.1:5555", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong-gen token = %d, want 403", rec.Code)
	}
	// Signing a traversal path itself fails already, and a token pointing at
	// the sibling secret file is rejected because it is not part of the item.
	if _, _, err := daemonSourceBridge.SignAgent(source.AgentStreamSpec{
		Purpose: source.AgentStreamPurpose, Path: "/../" + filepath.Base(secret), ItemID: ids["m:video"], Gen: gen,
	}, time.Minute); err == nil {
		t.Fatal("raw traversal path signed")
	}
	secretTok := forge(source.AgentStreamSpec{
		Purpose: source.AgentStreamPurpose, Path: "/" + filepath.ToSlash(secret), ItemID: ids["m:video"], Gen: gen,
	})
	if rec := serveStream(t, d, http.MethodGet, secretTok, "127.0.0.1:5555", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("secret-path token = %d, want 403", rec.Code)
	}

	// Tampered signature.
	link, err := d.IssueAgentStream(ids["m:video"], base, "")
	if err != nil {
		t.Fatal(err)
	}
	tok := streamTokenFromURL(t, link.StreamURL, base)
	tampered := tok[:len(tok)-1] + "x"
	if tampered == tok {
		tampered = tok[:len(tok)-1] + "y"
	}
	if rec := serveStream(t, d, http.MethodGet, tampered, "127.0.0.1:5555", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("tampered token = %d, want 403", rec.Code)
	}
}

func TestStreamClientIPBinding(t *testing.T) {
	dir := t.TempDir()
	video := writeStreamFile(t, dir, "movie.mkv", []byte("DATA"))
	srtContent := "subtitle"
	writeStreamFile(t, dir, "movie.zh.srt", []byte(srtContent))
	cfg := streamTestConfig()
	cfg.Agent.Stream.BindClientIP = true
	base := "http://192.168.31.10:18097"
	cfg.Agent.Stream.PublicBaseURL = base
	d, _, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
		{Key: "m:one", Kind: scrape.KindMovie, Title: "One", Paths: []string{video}},
	})
	link, err := d.IssueAgentStream(ids["m:one"], base, "192.168.31.50")
	if err != nil {
		t.Fatal(err)
	}
	tok := streamTokenFromURL(t, link.StreamURL, base)
	spec := decodeAgentToken(t, tok)
	if spec.IP != "192.168.31.50" {
		t.Fatalf("token IP = %q, want 192.168.31.50", spec.IP)
	}
	// Another client IP is refused for both video and subtitle tokens.
	rec := serveStream(t, d, http.MethodGet, tok, "192.168.31.51:4444", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("mismatched IP video = %d, want 403", rec.Code)
	}
	if len(link.Subtitles) != 1 {
		t.Fatalf("subtitles = %+v", link.Subtitles)
	}
	subTok := streamTokenFromURL(t, link.Subtitles[0].URL, base)
	if rec := serveStream(t, d, http.MethodGet, subTok, "192.168.31.51:4444", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("mismatched IP subtitle = %d, want 403", rec.Code)
	}
	// The requesting client works.
	if rec := serveStream(t, d, http.MethodGet, tok, "192.168.31.50:4444", ""); rec.Code != http.StatusOK {
		t.Fatalf("matching IP video = %d, want 200", rec.Code)
	}
	if rec := serveStream(t, d, http.MethodGet, subTok, "192.168.31.50:4444", ""); rec.Code != http.StatusOK || rec.Body.String() != srtContent {
		t.Fatalf("matching IP subtitle = %d %q", rec.Code, rec.Body.String())
	}

	// BindClientIP=true without a usable client IP must fail closed at issue.
	for _, emptyIP := range []string{"", "   "} {
		if _, err := d.IssueAgentStream(ids["m:one"], base, emptyIP); !errors.Is(err, agent.ErrStreamClientIPRequired) {
			t.Fatalf("IssueAgentStream with bind_client_ip and ip %q err = %v, want ErrStreamClientIPRequired", emptyIP, err)
		}
	}

	// Turning bind_client_ip off later must not widen a token that already
	// carries an IP: it stays bound to the original client.
	cfg2 := cfg.Clone()
	cfg2.Agent.Stream.BindClientIP = false
	d.cfgAtomic.Store(cfg2)
	if rec := serveStream(t, d, http.MethodGet, tok, "10.0.0.7:9999", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("bound token after disabling bind_client_ip from another IP = %d, want 403", rec.Code)
	}
	if rec := serveStream(t, d, http.MethodGet, tok, "192.168.31.50:4444", ""); rec.Code != http.StatusOK {
		t.Fatalf("bound token after disabling bind_client_ip from bound IP = %d, want 200", rec.Code)
	}
	if rec := serveStream(t, d, http.MethodGet, subTok, "10.0.0.7:9999", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("bound subtitle after disabling bind_client_ip from another IP = %d, want 403", rec.Code)
	}

	// Binding off at issue time leaves the new token unbound.
	link2, err := d.IssueAgentStream(ids["m:one"], base, "192.168.31.50")
	if err != nil {
		t.Fatal(err)
	}
	tok2 := streamTokenFromURL(t, link2.StreamURL, base)
	if ip := decodeAgentToken(t, tok2).IP; ip != "" {
		t.Fatalf("unbound token IP = %q, want empty", ip)
	}
	if rec := serveStream(t, d, http.MethodGet, tok2, "10.0.0.7:9999", ""); rec.Code != http.StatusOK {
		t.Fatalf("unbound token GET = %d, want 200", rec.Code)
	}
}

func TestStreamRemoteSource(t *testing.T) {
	root := t.TempDir()
	_ = writeStreamFile(t, root, "movies/film.mkv", []byte("REMOTE-FILM"))
	_ = writeStreamFile(t, root, "movies/film.en.srt", []byte("remote subtitle"))
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfgJSON := fmt.Sprintf(`{"kind":"local","root":%q}`, filepath.ToSlash(root))
	srcID, err := st.SaveMediaSource(scrape.MediaSourceRow{Kind: "local", Name: "Source", ConfigJSON: cfgJSON, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	lib, err := st.AddLibraryFullSource("Remote", fmt.Sprintf("source://%d/", srcID), "movies", srcID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "m:film", Kind: scrape.KindMovie, Title: "Film", Paths: []string{"/movies/film.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	it, err := st.ItemByKey(scrape.KindMovie, "m:film")
	if err != nil || it == nil {
		t.Fatalf("item: %v %v", it, err)
	}
	cfg := streamTestConfig()
	base := "http://127.0.0.1:18096"
	d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
	d.log = discardLogger()
	d.local.Store(st)
	d.cfgAtomic.Store(cfg)

	link, err := d.IssueAgentStream(it.ID, base, "")
	if err != nil {
		t.Fatalf("IssueAgentStream remote: %v", err)
	}
	tok := streamTokenFromURL(t, link.StreamURL, base)
	spec := decodeAgentToken(t, tok)
	if spec.SourceID != srcID {
		t.Fatalf("token source id = %d, want %d", spec.SourceID, srcID)
	}
	rec := serveStream(t, d, http.MethodGet, tok, "127.0.0.1:5555", "bytes=0-5")
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "REMOTE" {
		t.Fatalf("remote range = %d %q", rec.Code, rec.Body.String())
	}
	if len(link.Subtitles) != 1 {
		t.Fatalf("remote subtitles = %+v, want 1", link.Subtitles)
	}
	subTok := streamTokenFromURL(t, link.Subtitles[0].URL, base)
	if got := decodeAgentToken(t, subTok).Path; got != "/movies/film.en.srt" {
		t.Fatalf("remote subtitle token path = %q, want normalized /movies/film.en.srt", got)
	}
	rec = serveStream(t, d, http.MethodGet, subTok, "127.0.0.1:5555", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "remote subtitle" {
		t.Fatalf("remote subtitle = %d %q", rec.Code, rec.Body.String())
	}
	// A local token path that is not part of the remote item is rejected: the
	// item path is source-relative, so a token naming another path fails.
	bad := forgeAgentStreamToken(t, source.AgentStreamSpec{
		Purpose: source.AgentStreamPurpose, SourceID: srcID, Path: "/movies/other.mkv", ItemID: it.ID, Gen: d.currentStreamGen(),
	})
	if rec := serveStream(t, d, http.MethodGet, bad, "127.0.0.1:5555", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("remote wrong-path = %d, want 403", rec.Code)
	}
}

func forgeAgentStreamToken(t *testing.T, spec source.AgentStreamSpec) string {
	t.Helper()
	tok, _, err := daemonSourceBridge.SignAgent(spec, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestStreamOpenFailureRedaction(t *testing.T) {
	dir := t.TempDir()
	video := writeStreamFile(t, dir, "movie.mkv", []byte("0123456789ABCDEF"))
	cfg := streamTestConfig()
	base := "http://127.0.0.1:18096"
	d, _, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
		{Key: "m:one", Kind: scrape.KindMovie, Title: "One", Paths: []string{video}},
	})
	link, err := d.IssueAgentStream(ids["m:one"], base, "")
	if err != nil {
		t.Fatal(err)
	}
	tok := streamTokenFromURL(t, link.StreamURL, base)

	// Simulate the file becoming unopenable after Stat succeeded: the open
	// closure returns an error containing both the host path and a URL.
	secret := "http://user:pass@cloud.example/raw?token=secret " + video
	old := openAgentLocalStreamRange
	openAgentLocalStreamRange = func(string, int64, int64) (io.ReadCloser, error) {
		return nil, errors.New("open " + secret + ": access denied")
	}
	t.Cleanup(func() { openAgentLocalStreamRange = old })

	rec := serveStream(t, d, http.MethodGet, tok, "127.0.0.1:5555", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("open failure status = %d, want 404", rec.Code)
	}
	body := rec.Body.String()
	for _, banned := range []string{dir, video, "movie.mkv", "cloud.example", "token=secret", "user:pass", "access denied"} {
		if strings.Contains(body, banned) {
			t.Fatalf("open failure body leaks %q: %q", banned, body)
		}
	}
	if got := rec.Header().Get("Content-Length"); got != "" && got != strconv.Itoa(len(body)) {
		t.Fatalf("open failure left stale Content-Length %q for body %q", got, body)
	}

	// The helper itself returns a generic error without the path.
	if _, err := openLocalStreamRange(filepath.Join(dir, "missing.mkv"), 0, 4); err == nil || strings.Contains(err.Error(), dir) {
		t.Fatalf("openLocalStreamRange error = %v, want generic error without path", err)
	}
}

// Episode URLs use the parsed show name, season/episode code and episode
// title instead of the raw release file name, while keeping the extension.
func TestStreamURLEpisodeDisplayName(t *testing.T) {
	dir := t.TempDir()
	video := writeStreamFile(t, dir, "凡人修仙传.S01E01.2025.2160P.WEB-DL.H265.60FPS.AAC.mp4", []byte("EP"))
	cfg := streamTestConfig()
	base := "http://192.168.31.74:18098"
	d, _, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
		{Key: "s:凡人修仙传", Kind: scrape.KindSeries, Title: "凡人修仙传", SeriesKey: "s:凡人修仙传", Paths: []string{dir}},
		{Key: "e:s:凡人修仙传:1:1", Kind: scrape.KindEpisode, Title: "韩立成墨大夫亲传弟子", SeriesKey: "s:凡人修仙传",
			Season: 1, Episode: 1, Paths: []string{video}},
	})
	link, err := d.IssueAgentStream(ids["e:s:凡人修仙传:1:1"], base, "")
	if err != nil {
		t.Fatalf("IssueAgentStream: %v", err)
	}
	want := "凡人修仙传 S01E01 韩立成墨大夫亲传弟子.mp4"
	if got := streamURLFileName(t, link.StreamURL); got != want {
		t.Fatalf("stream file name = %q, want %q", got, want)
	}
}

// Awkward characters in metadata are cleaned; a missing title falls back to
// the original file name.
func TestStreamURLDisplayNameSanitizedAndFallback(t *testing.T) {
	dir := t.TempDir()
	special := writeStreamFile(t, dir, "raw.Version.Name.mkv", []byte("A"))
	untitled := writeStreamFile(t, dir, "fallback.name.mkv", []byte("B"))
	cfg := streamTestConfig()
	base := "http://127.0.0.1:18096"
	d, _, ids := newStreamTestDaemon(t, cfg, []*scrape.Item{
		{Key: "m:special", Kind: scrape.KindMovie, Title: `A/B: C? "D" | E*`, Year: 2024, Paths: []string{special}},
		{Key: "m:untitled", Kind: scrape.KindMovie, Title: "", Year: 2024, Paths: []string{untitled}},
	})
	link, err := d.IssueAgentStream(ids["m:special"], base, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := streamURLFileName(t, link.StreamURL); got != "A B - C D E.mkv" {
		t.Fatalf("sanitized file name = %q", got)
	}
	link, err = d.IssueAgentStream(ids["m:untitled"], base, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := streamURLFileName(t, link.StreamURL); got != "fallback.name.mkv" {
		t.Fatalf("fallback file name = %q", got)
	}
}
