package daemon

// Agent direct-play stream links: signed per-item URLs (and per-subtitle URLs)
// that let a target device fetch local media through the daemon with HTTP
// Range support. Tokens are HMAC-signed v2 agent stream tokens carrying a
// per-process generation; revocation bumps the generation and restart gives a
// fresh one. Responses and logs never carry directory paths, source addresses
// or credentials (issued URLs end with the file's base name so players show
// it instead of the signed token), and private/adult visibility follows the
// agent rules.

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
)

const agentStreamURLPath = "/api/agent/stream/"

// errStreamOpenFailed is the only error handed back from stream open closures
// to source.ServeRange. Raw os/source errors can contain host paths, source
// addresses or cloud URLs and must never reach a response body.
var errStreamOpenFailed = errors.New("stream open failed")

// openAgentLocalStreamRange is a test seam around openLocalStreamRange; tests
// override it to simulate an open failure after Stat succeeded.
var openAgentLocalStreamRange = openLocalStreamRange

// newAgentStreamGen returns a non-zero random generation value. A random
// value (rather than a counter) guarantees two processes started at any time
// do not share a generation, so links from a previous run never validate.
func newAgentStreamGen() int64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		if v := int64(binary.LittleEndian.Uint64(b[:]) & math.MaxInt64); v != 0 {
			return v
		}
	}
	v := time.Now().UnixNano()
	if v == 0 {
		v = 1
	}
	return v
}

// currentStreamGen lazily initializes the generation of a zero-value Daemon.
func (d *Daemon) currentStreamGen() int64 {
	if g := d.streamGen.Load(); g != 0 {
		return g
	}
	g := newAgentStreamGen()
	if d.streamGen.CompareAndSwap(0, g) {
		return g
	}
	return d.streamGen.Load()
}

// RevokeAgentStreams invalidates every previously issued agent stream link
// (video and subtitle tokens alike) by advancing the generation.
func (d *Daemon) RevokeAgentStreams() error {
	d.currentStreamGen()
	d.streamGen.Add(1)
	return nil
}

// streamReachableFrom classifies an already resolved base URL for the
// reachable_from field of StreamLink.
func streamReachableFrom(cfg config.AgentStreamConfig, base string) string {
	pub := strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/")
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if pub != "" && pub == b {
		return "configured"
	}
	if u, err := url.Parse(b); err == nil {
		h := strings.ToLower(u.Hostname())
		if h == "localhost" || h == "::1" || strings.HasPrefix(h, "127.") {
			return "local_only"
		}
		return "lan"
	}
	return "local_only"
}

// streamTTL resolves the link lifetime from agent.stream.ttl_minutes (clamped
// to 1..120 minutes) or an explicit positive override (capped at 120 minutes).
func streamTTL(cfg config.AgentStreamConfig, override []time.Duration) time.Duration {
	maxTTL := time.Duration(config.MaxStreamTTLMinutes) * time.Minute
	if len(override) > 0 && override[0] > 0 {
		ttl := override[0]
		if ttl > maxTTL {
			ttl = maxTTL
		}
		return ttl
	}
	mins := cfg.TTLMinutes
	if mins < 1 {
		mins = config.DefaultStreamTTLMinutes
	}
	if mins > config.MaxStreamTTLMinutes {
		mins = config.MaxStreamTTLMinutes
	}
	return time.Duration(mins) * time.Minute
}

// streamSubtitleFile is a sidecar subtitle discovered beside a video, either
// as a host path (local library) or a source-relative path (remote source).
type streamSubtitleFile struct {
	path     string
	name     string
	language string
	label    string
	format   string
}

// IssueAgentStream creates a direct-play link for one local library item.
// The base URL is resolved by the UI handler (agentStreamBase, trimmed here).
// ttlOverride is optional; when omitted the lifetime comes from
// agent.stream.ttl_minutes. Missing items, private items and adult items while
// agent.include_adult is off all return agent.ErrNotFound so their existence
// is never revealed. The caller is responsible for gating on
// agent.stream.enabled before calling.
func (d *Daemon) IssueAgentStream(itemID int64, base string, ip string, ttlOverride ...time.Duration) (*agent.StreamLink, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil, errors.New("agent stream: base URL is required")
	}
	st := d.local.Load()
	if st == nil {
		return nil, agent.ErrStreamNotPlayable
	}
	it, err := st.GetItem(itemID)
	if err != nil || it == nil {
		return nil, agent.ErrNotFound
	}
	if it.Private || (it.Adult && !d.AgentIncludeAdult()) {
		return nil, agent.ErrNotFound
	}
	if it.Kind == scrape.KindSeries || len(it.Paths) == 0 {
		return nil, agent.ErrStreamNotPlayable
	}
	lib, err := st.LibraryByID(it.LibraryID)
	if err != nil || lib == nil {
		return nil, agent.ErrStreamNotPlayable
	}
	sourceID := lib.SourceID
	videoPath := it.Paths[0]
	var subFiles []streamSubtitleFile

	if sourceID == 0 {
		fi, err := os.Stat(videoPath)
		if err != nil || fi.IsDir() {
			return nil, agent.ErrStreamNotPlayable
		}
		for _, s := range scanSubtitleFiles(videoPath) {
			baseName := filepath.Base(s.Path)
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(baseName), "."))
			subFiles = append(subFiles, streamSubtitleFile{
				path:     s.Path,
				name:     baseName,
				language: s.Language,
				label:    streamSubtitleLabel(s.Language, s.Title, baseName, s.Forced),
				format:   ext,
			})
		}
	} else {
		src, err := d.sourceByID(sourceID)
		if err != nil || src == nil {
			return nil, agent.ErrStreamNotPlayable
		}
		clean, err := source.CleanPath(videoPath)
		if err != nil || clean == "/" {
			return nil, agent.ErrStreamNotPlayable
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		entry, err := src.Stat(ctx, clean)
		if err != nil || entry.IsDir {
			return nil, agent.ErrStreamNotPlayable
		}
		videoPath = clean
		subFiles = scanSourceSubtitles(ctx, src, clean)
	}

	cfg := d.AgentStreamConfig()
	ttl := streamTTL(cfg, ttlOverride)
	bindIP := ""
	if cfg.BindClientIP {
		bindIP = normalizeStreamIP(ip)
		if bindIP == "" {
			return nil, agent.ErrStreamClientIPRequired
		}
	}
	gen := d.currentStreamGen()
	spec := source.AgentStreamSpec{
		Purpose:  source.AgentStreamPurpose,
		SourceID: sourceID,
		Path:     videoPath,
		ItemID:   it.ID,
		Gen:      gen,
		IP:       bindIP,
	}
	videoTok, exp, err := daemonSourceBridge.SignAgent(spec, ttl)
	if err != nil {
		return nil, agent.ErrStreamNotPlayable
	}

	subs := make([]agent.StreamSubtitle, 0, len(subFiles))
	for _, sf := range subFiles {
		subSpec := spec
		subSpec.Path = sf.path
		subSpec.Subtitle = true
		remaining := time.Until(exp)
		if remaining <= 0 {
			// The video link is already at (or past) its expiry boundary; still
			// sign the subtitle with the smallest positive ttl instead of
			// dropping it, so the subtitle list never depends on clock ticks.
			remaining = time.Nanosecond
		}
		subTok, _, err := daemonSourceBridge.SignAgent(subSpec, remaining)
		if err != nil {
			continue
		}
		subs = append(subs, agent.StreamSubtitle{
			URL:      agentStreamURL(base, subTok, sf.name),
			Language: sf.language,
			Label:    sf.label,
			Format:   sf.format,
		})
	}

	return &agent.StreamLink{
		Target:        "device",
		Item:          streamAgentItem(st, *it),
		StreamURL:     agentStreamURL(base, videoTok, streamDisplayFileName(st, it, videoPath)),
		Subtitles:     subs,
		ExpiresAt:     exp.UTC(),
		DirectPlay:    true,
		ReachableFrom: streamReachableFrom(cfg, base),
	}, nil
}

// agentStreamURL builds the signed stream URL. The trailing file name is
// cosmetic for the target player: players derive the display title and media
// type from the URL's last path segment, which used to be only the opaque
// signed token. ServeAgentStream ignores the name and trusts the token alone.
func agentStreamURL(base, token, name string) string {
	u := base + agentStreamURLPath + token
	if name = strings.TrimSpace(name); name != "" {
		u += "/" + url.PathEscape(name)
	}
	return u
}

// streamPathBase returns the file name of a local or source-relative path,
// regardless of which separator the path uses.
func streamPathBase(p string) string {
	return path.Base(strings.ReplaceAll(p, "\\", "/"))
}

// streamDisplayFileName builds the trailing file name of a stream URL from the
// library item's parsed title instead of the raw release file name (players
// show the last URL segment as the title). The original extension is kept so
// players choose the right media type.
func streamDisplayFileName(st *scrape.Store, it *scrape.Item, originalPath string) string {
	original := streamPathBase(originalPath)
	title := streamDisplayTitle(st, it)
	if title == "" {
		return original
	}
	return title + path.Ext(original)
}

// streamDisplayTitle returns a player-friendly title for the URL: the parsed
// item title, prefixed with the series title and season/episode code for
// episodes. Characters that are awkward or unsafe in a URL path segment are
// replaced.
func streamDisplayTitle(st *scrape.Store, it *scrape.Item) string {
	if it == nil {
		return ""
	}
	title := streamSafeDisplayTitle(it.Title)
	if it.Kind != scrape.KindEpisode {
		return title
	}
	series := ""
	if st != nil && it.SeriesKey != "" {
		if s, err := st.ItemByKey(scrape.KindSeries, it.SeriesKey); err == nil && s != nil {
			series = streamSafeDisplayTitle(s.Title)
		}
	}
	code := ""
	if it.Season > 0 || it.Episode > 0 {
		code = fmt.Sprintf("S%02dE%02d", it.Season, it.Episode)
	}
	switch {
	case series != "" && title != "" && title != series:
		if code != "" {
			return series + " " + code + " " + title
		}
		return series + " " + title
	case series != "":
		if code != "" {
			return series + " " + code
		}
		return series
	default:
		return title
	}
}

func streamSafeDisplayTitle(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	repl := strings.NewReplacer(
		"/", " ", "\\", " ", ":", " -", "*", "", "?", "", "\"", "",
		"<", "", ">", "", "|", "", "\n", " ", "\r", " ", "\t", " ",
	)
	s = repl.Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, ". ")
	const maxRunes = 120
	if utf8.RuneCountInString(s) > maxRunes {
		s = strings.TrimSpace(string([]rune(s)[:maxRunes]))
	}
	return s
}

// IssueAgentStreamLink mirrors IssueAgentStream for the ui.Backend interface
// used by the agent HTTP handlers.
func (d *Daemon) IssueAgentStreamLink(itemID int64, base, ip string) (*agent.StreamLink, error) {
	return d.IssueAgentStream(itemID, base, ip)
}

func streamAgentItem(st *scrape.Store, it scrape.Item) agent.Item {
	item := agent.Item{
		Source: "local", ID: strconv.FormatInt(it.ID, 10), Kind: string(it.Kind),
		Title: it.Title, Year: it.Year, Rating: it.Rating, Runtime: it.Runtime,
		Genres: it.Genres, Certification: it.Certification, Favorite: it.Favorite,
		Adult: it.Adult, TMDBID: it.TMDBID,
		Overview: agent.Truncate(it.Overview, agent.MaxOverviewRunes),
	}
	for _, p := range it.People {
		item.People = append(item.People, agent.Person{Name: p.Name, Role: p.Role})
	}
	if progress, err := st.ProgressBatch([]int64{it.ID}); err == nil {
		if w, ok := progress[it.ID]; ok {
			item.Watched = w.Played()
			if w.Duration > 0 {
				item.Progress = w.Position / w.Duration
			}
		}
	}
	return item
}

var streamSubtitleLabels = map[string]string{
	"zh":      "中文",
	"zh-Hans": "简体中文",
	"zh-Hant": "繁體中文",
	"en":      "English",
	"ja":      "日本語",
	"ko":      "한국어",
	"fr":      "Français",
	"de":      "Deutsch",
	"es":      "Español",
	"ru":      "Русский",
}

// streamSubtitleLabel builds a display label from the language tag, falling
// back to the sidecar's tag suffix and then its file stem. It never returns a
// directory path.
func streamSubtitleLabel(language, title, baseName string, forced bool) string {
	label := streamSubtitleLabels[language]
	if label == "" {
		label = strings.TrimSpace(title)
	}
	if label == "" {
		label = strings.TrimSuffix(baseName, filepath.Ext(baseName))
	}
	if forced {
		label += " (forced)"
	}
	return label
}

// subtitleTagPart reports whether name is a sidecar subtitle for the video
// basename videoBase and returns the dot-separated tag part (e.g. "zh-Hans").
func subtitleTagPart(name, videoBase string) (string, bool) {
	ext := strings.ToLower(path.Ext(name))
	if !subtitleExts[ext] {
		return "", false
	}
	stem := strings.TrimSuffix(name, path.Ext(name))
	lowerStem := strings.ToLower(stem)
	lowerBase := strings.ToLower(videoBase)
	switch {
	case lowerStem == lowerBase:
		return "", true
	case strings.HasPrefix(lowerStem, lowerBase+"."):
		return stem[len(videoBase)+1:], true
	}
	return "", false
}

func subtitleTagLanguage(tagPart string) (language string, forced bool) {
	for _, tag := range strings.Split(tagPart, ".") {
		lower := strings.ToLower(tag)
		if lower == "forced" {
			forced = true
			continue
		}
		if lang, ok := subtitleLangTags[lower]; ok && language == "" {
			language = lang
		}
	}
	return language, forced
}

// scanSourceSubtitles lists sidecar subtitles in a remote source directory
// using the same basename/tag rules as scanSubtitleFiles.
func scanSourceSubtitles(ctx context.Context, src source.Source, videoPath string) []streamSubtitleFile {
	videoPath = path.Clean(videoPath)
	dir := path.Dir(videoPath)
	base := path.Base(videoPath)
	videoBase := strings.TrimSuffix(base, path.Ext(base))
	entries, err := src.ReadDir(ctx, dir)
	if err != nil {
		return nil
	}
	var out []streamSubtitleFile
	for _, e := range entries {
		if e.IsDir {
			continue
		}
		name := e.Name
		if name == "" {
			name = path.Base(e.Path)
		}
		tagPart, ok := subtitleTagPart(name, videoBase)
		if !ok {
			continue
		}
		subPath := e.Path
		if subPath == "" {
			subPath = path.Join(dir, name)
		}
		cleanSubPath, err := source.CleanPath(subPath)
		if err != nil {
			continue
		}
		lang, forced := subtitleTagLanguage(tagPart)
		ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
		out = append(out, streamSubtitleFile{
			path:     cleanSubPath,
			name:     name,
			language: lang,
			label:    streamSubtitleLabel(lang, tagPart, name, forced),
			format:   ext,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// ServeAgentStream serves GET/HEAD requests for a signed agent stream token
// (video or subtitle), honoring a single HTTP Range like the source bridge.
// Invalid, expired, revoked, IP-mismatched or path-mismatched tokens receive
// a uniform 403 without internal detail.
func (d *Daemon) ServeAgentStream(w http.ResponseWriter, r *http.Request, token string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sw := &streamResponseWriter{ResponseWriter: w}

	reject := func(reason string, itemID int64) {
		http.Error(sw, "forbidden", http.StatusForbidden)
		d.logAgentStream(reason, itemID, sw.statusCode(), sw.bytes, false)
	}

	spec, err := daemonSourceBridge.VerifyAgent(strings.TrimSpace(token))
	if err != nil {
		reject("rejected token", 0)
		return
	}
	if spec.Purpose != source.AgentStreamPurpose || spec.Gen == 0 || spec.Gen != d.currentStreamGen() {
		reject("rejected generation", spec.ItemID)
		return
	}
	if spec.Exp == 0 || time.Now().Unix() > spec.Exp {
		reject("rejected expired", spec.ItemID)
		return
	}
	// A token that carries an IP stays bound to it even if bind_client_ip is
	// later switched off: turning the setting off must not widen live links.
	if spec.IP != "" {
		if normalizeStreamIP(spec.IP) != normalizeStreamIP(streamClientIP(r)) {
			reject("rejected client ip", spec.ItemID)
			return
		}
	}
	st := d.local.Load()
	if st == nil {
		reject("rejected no library", spec.ItemID)
		return
	}
	it, err := st.GetItem(spec.ItemID)
	if err != nil || it == nil || it.Private || (it.Adult && !d.AgentIncludeAdult()) {
		reject("rejected item", spec.ItemID)
		return
	}
	lib, err := st.LibraryByID(it.LibraryID)
	if err != nil || lib == nil || lib.SourceID != spec.SourceID {
		reject("rejected source", spec.ItemID)
		return
	}

	if lib.SourceID == 0 {
		filePath, ok := matchLocalStreamPath(it, spec.Path, spec.Subtitle)
		if !ok {
			reject("rejected path", spec.ItemID)
			return
		}
		fi, err := os.Stat(filePath)
		if err != nil || fi.IsDir() {
			sw.status = http.StatusNotFound
			http.Error(sw, "not found", http.StatusNotFound)
			d.logAgentStream("stream file missing", spec.ItemID, sw.status, sw.bytes, spec.Subtitle)
			return
		}
		source.ServeRange(sw, r, filepath.Base(filePath), fi.Size(), http.StatusNotFound, func(_ context.Context, offset, length int64) (io.ReadCloser, error) {
			rc, err := openAgentLocalStreamRange(filePath, offset, length)
			if err != nil {
				return nil, errStreamOpenFailed
			}
			return rc, nil
		})
		d.logAgentStream("stream served", spec.ItemID, sw.statusCode(), sw.bytes, spec.Subtitle)
		return
	}

	streamPath, ok := matchSourceStreamPath(it, spec.Path, spec.Subtitle)
	if !ok {
		reject("rejected path", spec.ItemID)
		return
	}
	src, err := d.sourceByID(lib.SourceID)
	if err != nil || src == nil {
		sw.status = http.StatusBadGateway
		http.Error(sw, "stream unavailable", http.StatusBadGateway)
		d.logAgentStream("stream source unavailable", spec.ItemID, sw.status, sw.bytes, spec.Subtitle)
		return
	}
	entry, err := src.Stat(r.Context(), streamPath)
	if err != nil || entry.IsDir {
		sw.status = http.StatusNotFound
		http.Error(sw, "not found", http.StatusNotFound)
		d.logAgentStream("stream file missing", spec.ItemID, sw.status, sw.bytes, spec.Subtitle)
		return
	}
	source.ServeRange(sw, r, streamPath, entry.Size, http.StatusBadGateway, func(ctx context.Context, offset, length int64) (io.ReadCloser, error) {
		rc, _, err := src.OpenRange(ctx, streamPath, offset, length)
		if err != nil {
			return nil, errStreamOpenFailed
		}
		return rc, nil
	})
	d.logAgentStream("stream served", spec.ItemID, sw.statusCode(), sw.bytes, spec.Subtitle)
}

func matchLocalStreamPath(it *scrape.Item, specPath string, subtitle bool) (string, bool) {
	for _, p := range it.Paths {
		if !subtitle {
			if cleanLocalStreamPath(p) == specPath {
				return p, true
			}
			continue
		}
		for _, s := range scanSubtitleFiles(p) {
			if cleanLocalStreamPath(s.Path) == specPath {
				return s.Path, true
			}
		}
	}
	return "", false
}

func cleanLocalStreamPath(p string) string {
	clean, err := source.CleanPath(p)
	if err != nil {
		return ""
	}
	return clean
}

func matchSourceStreamPath(it *scrape.Item, specPath string, subtitle bool) (string, bool) {
	if !subtitle {
		for _, p := range it.Paths {
			clean, err := source.CleanPath(p)
			if err != nil {
				continue
			}
			if clean == specPath {
				return clean, true
			}
		}
		return "", false
	}
	subDir := path.Dir(specPath)
	name := path.Base(specPath)
	for _, p := range it.Paths {
		clean, err := source.CleanPath(p)
		if err != nil {
			continue
		}
		if path.Dir(clean) != subDir {
			continue
		}
		videoBase := strings.TrimSuffix(path.Base(clean), path.Ext(path.Base(clean)))
		if _, ok := subtitleTagPart(name, videoBase); ok {
			return specPath, true
		}
	}
	return "", false
}

// openLocalStreamRange opens a local file at offset/length. Errors are
// intentionally generic: os.PathError carries the absolute host path.
func openLocalStreamRange(filePath string, offset, length int64) (io.ReadCloser, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, errStreamOpenFailed
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, errStreamOpenFailed
	}
	return streamRangeReader{Reader: io.LimitReader(f, length), Closer: f}, nil
}

type streamRangeReader struct {
	io.Reader
	io.Closer
}

// streamResponseWriter counts bytes written and remembers the status code for
// the agent stream access log.
type streamResponseWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *streamResponseWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *streamResponseWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

func (w *streamResponseWriter) statusCode() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (d *Daemon) logAgentStream(msg string, itemID int64, status int, bytes int64, subtitle bool) {
	if d.log == nil {
		return
	}
	attrs := []any{
		slog.Int64("item_id", itemID),
		slog.Int("status", status),
		slog.Int64("bytes", bytes),
	}
	if subtitle {
		attrs = append(attrs, slog.Bool("subtitle", true))
	}
	d.log.Info("agent stream: "+msg, attrs...)
}

func streamClientIP(r *http.Request) string {
	addr := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	return normalizeStreamIP(addr)
}

func normalizeStreamIP(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.Trim(s, "[]")
	if ip := net.ParseIP(s); ip != nil {
		return ip.String()
	}
	return s
}
