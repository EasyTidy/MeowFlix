package scrape

// Writers for Emby/Jellyfin/Kodi compatible sidecar metadata:
//   movie:   <movie>.nfo (or movie.nfo for generic file names) + -poster.jpg / -fanart.jpg
//   series:  tvshow.nfo + poster.jpg + fanart.jpg next to the series folder
//   episode: <episode>.nfo + -thumb.jpg
//
// Images are downloaded through the configured TMDB image base (mirror).

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ExportOptions configures sidecar writing.
type ExportOptions struct {
	NFO       bool
	Images    bool
	ImageBase string // TMDB image base (e.g. https://image.tmdb.org/t/p or a mirror)
	Overwrite bool   // re-download images that already exist
	Client    *http.Client
	Proxy     ProxyConfig
}

// ExportStats summarises one export pass.
type ExportStats struct {
	NFO     int `json:"nfo"`
	Images  int `json:"images"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// Exporter writes NFO files and artwork.
type Exporter struct {
	opts ExportOptions
}

// NewExporter builds an exporter.
func NewExporter(o ExportOptions) *Exporter {
	if o.Client == nil {
		o.Client = newHTTPClient(30*time.Second, proxyFuncFor(o.Proxy))
	}
	return &Exporter{opts: o}
}

// exportWorkers is how many items get their NFO/artwork written at once.
// Artwork downloads are network-bound, so a few workers remove most of the
// wall-clock time of a first scan with images enabled.
const exportWorkers = 4

// Export writes metadata for matched items. Errors on individual files are
// counted, not fatal. progress is called with (done, total).
func (e *Exporter) Export(ctx context.Context, items []*Item, progress func(done, total int, current string)) ExportStats {
	total := len(items)
	if total == 0 {
		return ExportStats{}
	}
	var done atomic.Int64
	var reportMu sync.Mutex
	report := func(cur string) {
		d := int(done.Add(1))
		if progress == nil {
			return
		}
		reportMu.Lock()
		defer reportMu.Unlock()
		progress(d, total, cur)
	}

	// An episode of a private series must not be exported either, even if
	// only the series row carries the flag (SetPrivate normally cascades).
	privateSeries := map[string]bool{}
	for _, it := range items {
		if it != nil && it.Private && it.Kind == KindSeries {
			if it.Key != "" {
				privateSeries[it.Key] = true
			}
			if it.SeriesKey != "" {
				privateSeries[it.SeriesKey] = true
			}
		}
	}

	workers := exportWorkers
	if total < workers {
		workers = total
	}
	jobs := make(chan *Item)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var merged ExportStats
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var st ExportStats
			defer func() {
				mu.Lock()
				merged.NFO += st.NFO
				merged.Images += st.Images
				merged.Skipped += st.Skipped
				merged.Failed += st.Failed
				mu.Unlock()
			}()
			for it := range jobs {
				if ctx.Err() != nil {
					return
				}
				// Private items never write NFO or download artwork: their
				// metadata and images must not leave the app as sidecars.
				if skipPrivateExport(it, privateSeries) {
					st.Skipped++
					report(it.DisplayTitle())
					continue
				}
				if it.State != MatchAuto && it.State != MatchManual {
					report(it.DisplayTitle())
					continue
				}
				switch it.Kind {
				case KindMovie:
					e.exportMovie(ctx, it, &st)
				case KindSeries:
					e.exportSeries(ctx, it, &st)
				case KindEpisode:
					e.exportEpisode(ctx, it, &st)
				}
				report(it.DisplayTitle())
			}
		}()
	}
send:
	for _, it := range items {
		select {
		case jobs <- it:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	return merged
}

// skipPrivateExport reports whether it is private (directly, or as an episode
// of a private series) and must not produce sidecar files or image downloads.
func skipPrivateExport(it *Item, privateSeries map[string]bool) bool {
	if it == nil {
		return true
	}
	if it.Private {
		return true
	}
	return it.Kind == KindEpisode && it.SeriesKey != "" && privateSeries[it.SeriesKey]
}

func (e *Exporter) exportMovie(ctx context.Context, it *Item, st *ExportStats) {
	if it == nil || it.Private || len(it.Paths) == 0 {
		return
	}
	path := it.Paths[0]
	// A Blu-ray/DVD stream must export next to the disc folder, not into
	// BDMV/STREAM where Kodi/Emby never look.
	if disc, ok := discMovieDir(path); ok {
		e.writeNFO(disc, "movie.nfo", movieNFO(it), st)
		e.image(ctx, it.Poster, "w500", filepath.Join(disc, "poster.jpg"), st)
		e.image(ctx, it.Backdrop, "w1280", filepath.Join(disc, "fanart.jpg"), st)
		return
	}
	dir := filepath.Dir(path)
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if genericName(base) {
		e.writeNFO(dir, "movie.nfo", movieNFO(it), st)
		e.image(ctx, it.Poster, "w500", filepath.Join(dir, "poster.jpg"), st)
		e.image(ctx, it.Backdrop, "w1280", filepath.Join(dir, "fanart.jpg"), st)
		return
	}
	e.writeNFO(dir, base+".nfo", movieNFO(it), st)
	e.image(ctx, it.Poster, "w500", filepath.Join(dir, base+"-poster.jpg"), st)
	e.image(ctx, it.Backdrop, "w1280", filepath.Join(dir, base+"-fanart.jpg"), st)
}

func (e *Exporter) exportSeries(ctx context.Context, it *Item, st *ExportStats) {
	if it == nil || it.Private || len(it.Paths) == 0 {
		return
	}
	dir := it.Paths[0]
	e.writeNFO(dir, "tvshow.nfo", seriesNFO(it), st)
	e.image(ctx, it.Poster, "w500", filepath.Join(dir, "poster.jpg"), st)
	e.image(ctx, it.Backdrop, "w1280", filepath.Join(dir, "fanart.jpg"), st)
}

func (e *Exporter) exportEpisode(ctx context.Context, it *Item, st *ExportStats) {
	if it == nil || it.Private || len(it.Paths) == 0 {
		return
	}
	path := it.Paths[0]
	dir := filepath.Dir(path)
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	e.writeNFO(dir, base+".nfo", episodeNFO(it), st)
	e.image(ctx, it.Poster, "w300", filepath.Join(dir, base+"-thumb.jpg"), st)
}

// nfoMarker is written into every generated NFO. A file without it was
// written or edited by the user and is never overwritten.
var nfoMarker = []byte("<!-- generated by MeowFlix; edits are overwritten on the next scan -->")

func (e *Exporter) writeNFO(dir, name string, data []byte, st *ExportStats) {
	if !e.opts.NFO {
		return
	}
	path := filepath.Join(dir, name)
	if existing, err := os.ReadFile(path); err == nil && !bytes.Contains(existing, nfoMarker) {
		st.Skipped++
		return
	}
	if err := writeFileAtomic(path, data); err != nil {
		st.Failed++
		return
	}
	st.NFO++
}

// exportImageTimeout bounds one artwork download when the caller's context has
// no deadline of its own.
const exportImageTimeout = 30 * time.Second

// maxExportImageBytes caps one downloaded artwork file.
const maxExportImageBytes = 20 << 20

// resolveImageURL resolves the URL for one artwork download. Relative TMDB
// paths go through imageBase as before; absolute http(s) URLs (returned by
// adult providers such as metatube/custom) are fetched directly. Other
// schemes are rejected so a metadata payload can never point the exporter at
// local files or non-HTTP protocols.
func resolveImageURL(path, size, imageBase string) (string, error) {
	raw := strings.TrimSpace(path)
	if raw == "" {
		return "", fmt.Errorf("scrape: empty image path")
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || u.User != nil {
			return "", fmt.Errorf("scrape: invalid image URL")
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", fmt.Errorf("scrape: unsupported image URL scheme %q", u.Scheme)
		}
		return raw, nil
	}
	if strings.Contains(raw, "://") {
		return "", fmt.Errorf("scrape: unsupported image URL scheme")
	}
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" {
		return "", fmt.Errorf("scrape: unsupported image URL scheme %q", u.Scheme)
	}
	base := strings.TrimRight(imageBase, "/")
	if base == "" {
		base = DefaultTMDBImages
	}
	return base + "/" + size + raw, nil
}

// image downloads path (a TMDB image path or an absolute http(s) URL) at size
// and stores it at dst.
func (e *Exporter) image(ctx context.Context, path, size, dst string, st *ExportStats) {
	if !e.opts.Images || path == "" {
		return
	}
	if !e.opts.Overwrite {
		if fi, err := os.Stat(dst); err == nil && fi.Size() > 0 {
			st.Skipped++
			return
		}
	}
	u, err := resolveImageURL(path, size, e.opts.ImageBase)
	if err != nil {
		st.Failed++
		return
	}
	reqCtx := ctx
	if _, ok := reqCtx.Deadline(); !ok {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(reqCtx, exportImageTimeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
	if err != nil {
		st.Failed++
		return
	}
	req.Header.Set("User-Agent", "MeowFlix-scraper")
	resp, err := e.opts.Client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		st.Failed++
		return
	}
	defer resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		st.Failed++
		return
	}
	if resp.ContentLength > maxExportImageBytes {
		st.Failed++
		return
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		st.Failed++
		return
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxExportImageBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxExportImageBytes {
		err = fmt.Errorf("image exceeds %d bytes", maxExportImageBytes)
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		_ = os.Remove(tmp)
		st.Failed++
		return
	}
	st.Images++
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---- NFO documents -------------------------------------------------------------

var xmlHdr = []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func movieNFO(it *Item) []byte {
	adult, hasAdult := adultMovieMeta(it)
	var b bytes.Buffer
	b.Write(xmlHdr)
	b.Write(nfoMarker)
	b.WriteString("\n<movie>\n")
	line(&b, "title", it.Title)
	if it.Year > 0 {
		line(&b, "year", fmt.Sprint(it.Year))
	}
	overview := it.Overview
	if overview == "" && hasAdult {
		overview = adult.Outline
	}
	line(&b, "plot", overview)
	rating := it.Rating
	if rating <= 0 && hasAdult && adult.Rating > 0 {
		rating = adult.Rating
	}
	if rating > 0 {
		line(&b, "rating", fmt.Sprintf("%.1f", rating))
	}
	runtime := it.Runtime
	if runtime <= 0 && hasAdult && adult.Runtime > 0 {
		runtime = adult.Runtime
	}
	if runtime > 0 {
		line(&b, "runtime", fmt.Sprint(runtime))
	}
	for _, g := range it.Genres {
		line(&b, "genre", g)
	}
	if it.TMDBID > 0 {
		fmt.Fprintf(&b, "  <uniqueid type=\"tmdb\" default=\"true\">%d</uniqueid>\n", it.TMDBID)
		fmt.Fprintf(&b, "  <tmdbid>%d</tmdbid>\n", it.TMDBID)
	}
	writeAdultMovieNFO(&b, it)
	line(&b, "thumb", "poster.jpg")
	b.WriteString("  <fanart><thumb>fanart.jpg</thumb></fanart>\n")
	b.WriteString("</movie>\n")
	return b.Bytes()
}

func seriesNFO(it *Item) []byte {
	var b bytes.Buffer
	b.Write(xmlHdr)
	b.Write(nfoMarker)
	b.WriteString("\n<tvshow>\n")
	line(&b, "title", it.Title)
	if it.Year > 0 {
		line(&b, "year", fmt.Sprint(it.Year))
	}
	line(&b, "plot", it.Overview)
	if it.Rating > 0 {
		line(&b, "rating", fmt.Sprintf("%.1f", it.Rating))
	}
	for _, g := range it.Genres {
		line(&b, "genre", g)
	}
	if it.TMDBID > 0 {
		fmt.Fprintf(&b, "  <uniqueid type=\"tmdb\" default=\"true\">%d</uniqueid>\n", it.TMDBID)
		fmt.Fprintf(&b, "  <tmdbid>%d</tmdbid>\n", it.TMDBID)
	}
	line(&b, "thumb", "poster.jpg")
	b.WriteString("  <fanart><thumb>fanart.jpg</thumb></fanart>\n")
	b.WriteString("</tvshow>\n")
	return b.Bytes()
}

func episodeNFO(it *Item) []byte {
	var b bytes.Buffer
	b.Write(xmlHdr)
	b.Write(nfoMarker)
	b.WriteString("\n<episodedetails>\n")
	line(&b, "title", it.Title)
	line(&b, "season", fmt.Sprint(it.Season))
	line(&b, "episode", fmt.Sprint(it.Episode))
	line(&b, "plot", it.Overview)
	if it.Rating > 0 {
		line(&b, "rating", fmt.Sprintf("%.1f", it.Rating))
	}
	if it.Runtime > 0 {
		line(&b, "runtime", fmt.Sprint(it.Runtime))
	}
	b.WriteString("</episodedetails>\n")
	return b.Bytes()
}

func line(b *bytes.Buffer, tag, value string) {
	if value == "" {
		return
	}
	fmt.Fprintf(b, "  <%s>%s</%s>\n", tag, esc(value), tag)
}
