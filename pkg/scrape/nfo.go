package scrape

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
)

// NFOInfo is the subset of an Emby/Jellyfin/Kodi NFO file the index reuses.
type NFOInfo struct {
	Title    string
	Year     int
	Overview string
	Rating   float64
	Runtime  int
	Genres   []string
	TMDBID   int64
	thumbs   []nfoThumb
	fanart   []nfoThumb
	path     string
}

type nfoSet struct {
	Name string `xml:"name,omitempty"`
}

type nfoThumb struct {
	Aspect string `xml:"aspect,attr"`
	Value  string `xml:",chardata"`
}

type nfoXML struct {
	Thumbs        []nfoThumb `xml:"thumb"`
	Fanart        []nfoThumb `xml:"fanart>thumb"`
	Title         string     `xml:"title"`
	OriginalTitle string     `xml:"originaltitle,omitempty"`
	SortTitle     string     `xml:"sorttitle,omitempty"`
	Num           string     `xml:"num,omitempty"`
	Year          int        `xml:"year"`
	Premiered     string     `xml:"premiered,omitempty"`
	Plot          string     `xml:"plot"`
	Outline       string     `xml:"outline"`
	Rating        float64    `xml:"rating"`
	Runtime       int        `xml:"runtime"`
	Genres        []string   `xml:"genre"`
	Maker         string     `xml:"maker,omitempty"`
	Label         string     `xml:"label,omitempty"`
	Publisher     string     `xml:"publisher,omitempty"`
	Set           *nfoSet    `xml:"set,omitempty"`
	Trailer       string     `xml:"trailer,omitempty"`
	TMDBID        int64      `xml:"tmdbid"`
	UniqueIDs     []struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"`
	} `xml:"uniqueid"`
}

// adultNFOPayload is the subset of the adult_meta JSON payload that is safe
// to write into a Kodi movie NFO. Internal fields (provider, source_url,
// provider-scoped "provider#id" unique ids, ...) have no destination here and
// are deliberately never read.
type adultNFOPayload struct {
	Num           string
	OriginalTitle string
	SortTitle     string
	Outline       string
	Maker         string
	Label         string
	Publisher     string
	Series        string
	Premiered     string
	Trailer       string
	Director      string
	Rating        float64
	Runtime       int
	Actors        []string
	Tags          []string
	UniqueIDs     map[string]string
}

// empty reports whether the parsed payload carries no safe NFO field. An empty
// object "{}" or a payload with only internal fields (provider, source_url,
// provider-scoped ids) must not turn on adult NFO tags.
func (m adultNFOPayload) empty() bool {
	if m.Num != "" || m.OriginalTitle != "" || m.SortTitle != "" || m.Outline != "" ||
		m.Maker != "" || m.Label != "" || m.Publisher != "" || m.Series != "" ||
		m.Premiered != "" || m.Trailer != "" || m.Director != "" ||
		len(m.Actors) > 0 || len(m.Tags) > 0 || adultUniqueNum(m.UniqueIDs) != "" ||
		m.Rating != 0 || m.Runtime != 0 {
		return false
	}
	return true
}

// adultMovieMeta returns the adult metadata to write for an item. Only adult,
// non-private items with a usable payload qualify; malformed, "{}" and
// internal-only payloads are treated as no metadata.
func adultMovieMeta(it *Item) (adultNFOPayload, bool) {
	if it == nil || !it.Adult || it.Private || strings.TrimSpace(it.AdultMeta) == "" {
		return adultNFOPayload{}, false
	}
	meta, ok := parseAdultNFOPayload(it.AdultMeta)
	if !ok || meta.empty() {
		return adultNFOPayload{}, false
	}
	return meta, true
}

// writeAdultMovieNFO appends the adult-specific Kodi <movie> tags to a movie
// NFO. Fields come from the item's adult_meta payload (Item.AdultMeta). Only
// adult, non-private items with a payload get them; an empty or malformed
// payload adds nothing, so ordinary items always produce the plain NFO.
func writeAdultMovieNFO(b *bytes.Buffer, it *Item) {
	meta, ok := adultMovieMeta(it)
	if !ok {
		return
	}
	num := meta.Num
	if num == "" {
		num = adultUniqueNum(meta.UniqueIDs)
	}
	if num == "" {
		for _, p := range it.Paths {
			if n := ParseAdultNumber(p); n != "" {
				num = n
				break
			}
		}
	}
	line(b, "originaltitle", meta.OriginalTitle)
	line(b, "sorttitle", meta.SortTitle)
	line(b, "outline", meta.Outline)
	line(b, "num", num)
	if num != "" {
		fmt.Fprintf(b, "  <uniqueid type=\"num\">%s</uniqueid>\n", esc(num))
	}
	line(b, "maker", meta.Maker)
	line(b, "label", meta.Label)
	line(b, "publisher", meta.Publisher)
	if meta.Series != "" {
		fmt.Fprintf(b, "  <set><name>%s</name></set>\n", esc(meta.Series))
	}
	line(b, "premiered", meta.Premiered)
	line(b, "trailer", meta.Trailer)
	for _, actor := range meta.Actors {
		fmt.Fprintf(b, "  <actor><name>%s</name></actor>\n", esc(actor))
	}
	line(b, "director", meta.Director)
	for _, tag := range meta.Tags {
		line(b, "tag", tag)
	}
}

// normalizeAdultPayloadKey maps payload keys such as "original_title",
// "OriginalTitle" and "original-title" to the same canonical form, so payloads
// marshalled from Go structs with or without json tags parse the same way.
func normalizeAdultPayloadKey(k string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(k) {
		switch r {
		case '_', '-', ' ':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func parseAdultNFOPayload(payload string) (adultNFOPayload, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &raw); err != nil || raw == nil {
		return adultNFOPayload{}, false
	}
	norm := make(map[string]json.RawMessage, len(raw))
	for k, v := range raw {
		norm[normalizeAdultPayloadKey(k)] = v
	}
	getString := func(keys ...string) string {
		for _, k := range keys {
			raw, ok := norm[k]
			if !ok {
				continue
			}
			var s string
			if err := json.Unmarshal(raw, &s); err == nil {
				if s = strings.TrimSpace(s); s != "" {
					return s
				}
			}
		}
		return ""
	}
	getFloat := func(keys ...string) float64 {
		for _, k := range keys {
			raw, ok := norm[k]
			if !ok {
				continue
			}
			var f float64
			if err := json.Unmarshal(raw, &f); err == nil {
				return f
			}
			var s string
			if err := json.Unmarshal(raw, &s); err == nil {
				if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
					return f
				}
			}
		}
		return 0
	}
	var out adultNFOPayload
	out.Num = getString("num", "number")
	out.OriginalTitle = getString("originaltitle")
	out.SortTitle = getString("sorttitle")
	out.Outline = getString("outline", "plot")
	out.Maker = getString("maker", "studio")
	out.Label = getString("label")
	out.Publisher = getString("publisher")
	out.Series = getString("series")
	out.Premiered = getString("premiered", "releasedate")
	out.Trailer = getString("trailer")
	out.Director = getString("director")
	out.Rating = getFloat("rating")
	if rt := getFloat("runtime"); rt > 0 {
		out.Runtime = int(math.Round(rt))
	}
	out.Actors = decodeAdultNameList(norm["actors"])
	out.Tags = decodeAdultNameList(norm["tags"])
	out.UniqueIDs = decodeAdultUniqueIDs(norm["uniqueids"])
	return out, true
}

// decodeAdultNameList accepts a list of names written either as plain strings
// or as objects carrying a name/title (e.g. [{"name":"Actor"}]).
func decodeAdultNameList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	trim := func(s string) string { return strings.TrimSpace(s) }
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		if single = trim(single); single != "" {
			return []string{single}
		}
		return nil
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		var s string
		if err := json.Unmarshal(item, &s); err == nil {
			if s = trim(s); s != "" {
				out = append(out, s)
			}
			continue
		}
		var obj struct {
			Name  string `json:"name"`
			Title string `json:"title"`
		}
		if err := json.Unmarshal(item, &obj); err == nil {
			name := trim(obj.Name)
			if name == "" {
				name = trim(obj.Title)
			}
			if name != "" {
				out = append(out, name)
			}
		}
	}
	return out
}

func decodeAdultUniqueIDs(raw json.RawMessage) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err == nil {
		return m
	}
	var anyMap map[string]any
	if err := json.Unmarshal(raw, &anyMap); err != nil {
		return nil
	}
	out := make(map[string]string, len(anyMap))
	for k, v := range anyMap {
		switch x := v.(type) {
		case string:
			out[k] = x
		case float64:
			out[k] = strconv.FormatInt(int64(x), 10)
		}
	}
	return out
}

// adultUniqueNum returns the "num" value from a uniqueids map. Provider-scoped
// ids ("provider#id") are intentionally ignored.
func adultUniqueNum(ids map[string]string) string {
	for k, v := range ids {
		if normalizeAdultPayloadKey(k) == "num" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// nfoCandidates lists the NFO files an item may have, best match first.
func nfoCandidates(it *Item) []string {
	if len(it.Paths) == 0 {
		return nil
	}
	switch it.Kind {
	case KindMovie:
		p := it.Paths[0]
		dir := filepath.Dir(p)
		base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		var out []string
		// Blu-ray/DVD folders: the disc root's movie.nfo is authoritative;
		// per-stream NFOs under BDMV/STREAM are usually junk and must not
		// rename the movie to "00001".
		if discDir, ok := discMovieDir(p); ok {
			out = append(out,
				filepath.Join(discDir, "movie.nfo"),
				filepath.Join(discDir, "BD_VIDEO", "movie.nfo"),
			)
		}
		// Folder-level movie.nfo wins over a video-named sidecar: release
		// folders often ship a stale/wrong sidecar with the video name while
		// movie.nfo was curated for the actual film.
		movieNFO := filepath.Join(dir, "movie.nfo")
		out = append(out, movieNFO)
		videoNFO := filepath.Join(dir, base+".nfo")
		if videoNFO != movieNFO {
			out = append(out, videoNFO)
		}
		return out
	case KindSeries:
		// Season folders and per-season download folders sit inside the show
		// folder, whose tvshow.nfo lives one level up. Checking the parent
		// too lets those rows reuse the show metadata instead of searching
		// TMDB with a folder-derived title like "Show S01 2160p".
		var out []string
		seen := map[string]bool{}
		for _, p := range it.Paths {
			dir := p
			for depth := 0; depth < 2; depth++ {
				cand := filepath.Join(dir, "tvshow.nfo")
				if !seen[cand] {
					seen[cand] = true
					out = append(out, cand)
				}
				parent := filepath.Dir(dir)
				if parent == dir {
					break
				}
				dir = parent
			}
		}
		return out
	case KindEpisode:
		p := it.Paths[0]
		dir := filepath.Dir(p)
		base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		return []string{filepath.Join(dir, base+".nfo")}
	}
	return nil
}

// ReadNFO parses an NFO file. It accepts UTF-8 (with or without BOM) and
// UTF-16 files and ignores malformed documents.
func ReadNFO(path string) (*NFOInfo, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 2<<20))
	if err != nil || len(data) == 0 {
		return nil, false
	}
	data = decodeNFOBytes(data)
	var doc nfoXML
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, false
	}
	info := &NFOInfo{
		Title:    strings.TrimSpace(doc.Title),
		Year:     doc.Year,
		Overview: strings.TrimSpace(orDefault(doc.Plot, doc.Outline)),
		Rating:   doc.Rating,
		Runtime:  doc.Runtime,
		TMDBID:   doc.TMDBID,
		thumbs:   doc.Thumbs, fanart: doc.Fanart, path: path,
	}
	if info.Year == 0 && len(doc.Premiered) >= 4 {
		if y, err := strconv.Atoi(doc.Premiered[:4]); err == nil {
			info.Year = y
		}
	}
	for _, g := range doc.Genres {
		if g = strings.TrimSpace(g); g != "" {
			info.Genres = append(info.Genres, g)
		}
	}
	if info.TMDBID == 0 {
		for _, uid := range doc.UniqueIDs {
			if strings.Contains(strings.ToLower(uid.Type), "tmdb") {
				if id, err := strconv.ParseInt(strings.TrimSpace(uid.Value), 10, 64); err == nil {
					info.TMDBID = id
					break
				}
			}
		}
	}
	if info.Title == "" && info.Overview == "" && info.Year == 0 && info.TMDBID == 0 && len(info.Genres) == 0 && len(info.thumbs) == 0 && len(info.fanart) == 0 {
		return nil, false
	}
	return info, true
}

func decodeNFOBytes(data []byte) []byte {
	// UTF-8 BOM
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return data[3:]
	}
	// UTF-16 LE/BE BOM
	if len(data) >= 2 && (data[0] == 0xFF && data[1] == 0xFE || data[0] == 0xFE && data[1] == 0xFF) {
		little := data[0] == 0xFF
		body := data[2:]
		u16 := make([]uint16, 0, len(body)/2)
		for i := 0; i+1 < len(body); i += 2 {
			if little {
				u16 = append(u16, binary.LittleEndian.Uint16(body[i:i+2]))
			} else {
				u16 = append(u16, binary.BigEndian.Uint16(body[i:i+2]))
			}
		}
		return []byte(string(utf16.Decode(u16)))
	}
	return data
}

// nfoWorkers is how many items read their local NFO files at once. NFO opens
// are dominated by file-open latency (often a network share), so reading one
// item at a time made a large library wait through thousands of round trips.
const nfoWorkers = 8

// reuseNFO applies local NFO metadata to items with a bounded worker pool and
// reports progress after each item. Manual matches are left untouched.
func reuseNFO(ctx context.Context, items []*Item, genreLang string, root *os.Root, reuseMetadata bool, progress func(done int, current string)) {
	if len(items) == 0 {
		return
	}
	workers := nfoWorkers
	if len(items) < workers {
		workers = len(items)
	}
	jobs := make(chan *Item)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	dirs := newArtworkDirCache()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				if ctx.Err() != nil {
					return
				}
				var nfo *NFOInfo
				if reuseMetadata {
					nfo = bestNFO(it)
					if nfo != nil && nfo.hasMetadata() && it.State != MatchManual {
						applyNFOInfo(it, nfo)
						it.Genres = NormalizeGenreNames(it.Genres, genreLang)
					}
				}
				discoverLocalArtwork(root, it, nfo, dirs)
				mu.Lock()
				done++
				d := done
				if progress != nil {
					progress(d, it.DisplayTitle())
				}
				mu.Unlock()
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
}

// applyNFO checks for a local NFO next to the item and fills the item from it.
// It reports whether an NFO was found and applied.
func bestNFO(it *Item) *NFOInfo {
	var chosen *NFOInfo
	for _, cand := range nfoCandidates(it) {
		info, ok := ReadNFO(cand)
		if !ok {
			continue
		}
		if chosen == nil {
			chosen = info
			if !LooksLikeReleaseName(info.Title) {
				break // the preferred candidate already has a clean title
			}
			continue
		}
		// Keep the normal candidate priority, but when the preferred NFO's
		// title is a raw release/folder name, a sibling NFO with a clean
		// title is better (e.g. stale Emby movie.nfo + proper sidecar NFO).
		if LooksLikeReleaseName(chosen.Title) && !LooksLikeReleaseName(info.Title) {
			chosen = info
			break
		}
	}
	return chosen
}

func applyNFO(it *Item) bool {
	info := bestNFO(it)
	if info == nil || !info.hasMetadata() {
		return false
	}
	applyNFOInfo(it, info)
	return true
}

func (info *NFOInfo) hasMetadata() bool {
	return info.Title != "" || info.Overview != "" || info.Year > 0 || info.TMDBID > 0 || len(info.Genres) > 0
}

func applyNFOInfo(it *Item, info *NFOInfo) {
	if title := CleanTitleForDisplay(info.Title); title != "" {
		it.Title = title
	}
	if info.Year > 0 {
		it.Year = info.Year
	}
	if info.Overview != "" {
		it.Overview = info.Overview
	}
	if info.Rating > 0 {
		it.Rating = info.Rating
	}
	if info.Runtime > 0 {
		it.Runtime = info.Runtime
	}
	if len(info.Genres) > 0 {
		it.Genres = info.Genres
	}
	if info.TMDBID > 0 && it.TMDBID != info.TMDBID {
		it.TMDBID = info.TMDBID
		it.Poster, it.Backdrop, it.Logo, it.ManualImages = "", "", "", 0
		it.CollectionID, it.CollectionName, it.CollectionPoster, it.CollectionBackdrop = 0, "", "", ""
		it.CollectionChecked = false
	}
	it.State = MatchNFO
	it.Score = 1
}
