package ui

// Probe a local media file with ffprobe so the detail page can offer file
// versions (multiple paths of one item) and audio-track selection. ffprobe is
// optional: when it is not on PATH the audio list is empty and the UI simply
// hides that selector.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

type mediaVersion struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

type mediaAudio struct {
	ID       int    `json:"id"`    // 1-based ordinal among audio streams (mpv --aid)
	Index    int    `json:"index"` // absolute ffprobe stream index
	Codec    string `json:"codec,omitempty"`
	Channels int    `json:"channels,omitempty"`
	Layout   string `json:"channel_layout,omitempty"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
	Default  bool   `json:"default,omitempty"`
}

// mediaChapter is one chapter marker of a movie file.
type mediaChapter struct {
	Start float64 `json:"start"` // seconds
	End   float64 `json:"end,omitempty"`
	Title string  `json:"title,omitempty"`
}

type mediaInfoDoc struct {
	// ItemID is the row the versions belong to. For a series this is the
	// resume episode, so the split action targets the episode, not the series.
	ItemID   int64          `json:"item_id,omitempty"`
	File     string         `json:"file,omitempty"`
	Versions []mediaVersion `json:"versions,omitempty"`
	Audio    []mediaAudio   `json:"audio,omitempty"`
	Chapters []mediaChapter `json:"chapters,omitempty"`
	ProbeOK  bool           `json:"probe_ok"`
}

// probeCache keeps ffprobe results for the lifetime of the daemon; keyed by
// file path, invalidated when size or mtime changes.
var probeCache = struct {
	sync.Mutex
	m map[string]probeEntry
}{m: map[string]probeEntry{}}

type probeEntry struct {
	size, mod int64
	audio     []mediaAudio
	chapters  []mediaChapter
}

// localMedia lists playable file versions and audio tracks for an item.
func (h *handler) localMedia(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	it, err := st.GetItem(id)
	if err != nil {
		writeErr(w, r, http.StatusNotFound, err)
		return
	}
	if h.privateLocked(it) {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf(i18n.KeyLibraryNotFound))
		return
	}
	vis := h.vis(r)
	target := it
	if it.Kind == scrape.KindSeries {
		// The hero / play button resolves a series to its resume episode (or
		// the first episode); probe exactly that file.
		ep, _, _, ok, err := st.ResumeEpisode(it.LibraryID, it.Key)
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		if ok && !h.privateLocked(&ep) {
			target = &ep
		} else {
			eps, _, err := st.ListItems(scrape.Query{Kind: scrape.KindEpisode, LibraryID: it.LibraryID, SeriesKey: it.Key, Sort: scrape.SortSeasonEp, Limit: 1, Visibility: vis})
			if err != nil {
				writeErr(w, r, http.StatusInternalServerError, err)
				return
			}
			if len(eps) == 0 {
				writeJSON(w, http.StatusOK, mediaInfoDoc{})
				return
			}
			target = &eps[0]
		}
	}
	paths := scrape.SortedPaths(target.Paths)
	doc := mediaInfoDoc{ItemID: target.ID}
	for _, p := range paths {
		if p == "" {
			continue
		}
		doc.Versions = append(doc.Versions, mediaVersion{Path: p, Name: fileLabel(p)})
	}
	chosen := ""
	if q := r.URL.Query().Get("path"); q != "" {
		for _, v := range doc.Versions {
			if v.Path == q {
				chosen = q
				break
			}
		}
	}
	if chosen == "" && len(doc.Versions) > 0 {
		chosen = doc.Versions[0].Path
	}
	if chosen != "" {
		doc.File = chosen
		audio, chapters, ok := probeMedia(r.Context(), chosen)
		doc.Audio, doc.Chapters, doc.ProbeOK = audio, chapters, ok
	}
	writeJSON(w, http.StatusOK, doc)
}

// fileLabel is a compact version label: the file name without its extension.
func fileLabel(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func probeMedia(ctx context.Context, path string) ([]mediaAudio, []mediaChapter, bool) {
	bin, err := findFFprobe()
	if err != nil {
		return nil, nil, false
	}
	key := path
	var size, mod int64
	if st, err := os.Stat(path); err == nil {
		size, mod = st.Size(), st.ModTime().UnixNano()
	}
	probeCache.Lock()
	if e, ok := probeCache.m[key]; ok && e.size == size && e.mod == mod {
		probeCache.Unlock()
		return e.audio, e.chapters, true
	}
	probeCache.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-v", "error", "-select_streams", "a",
		"-show_entries", "stream=index,codec_name,channels,channel_layout:stream_tags=language,title:stream_disposition=default",
		"-show_chapters", "-of", "json", path)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, nil, false
	}
	var doc struct {
		Streams []struct {
			Index  int    `json:"index"`
			Codec  string `json:"codec_name"`
			Chans  int    `json:"channels"`
			Layout string `json:"channel_layout"`
			Tags   struct {
				Language string `json:"language"`
				Title    string `json:"title"`
			} `json:"tags"`
			Disposition struct {
				Default int `json:"default"`
			} `json:"disposition"`
		} `json:"streams"`
		Chapters []struct {
			StartTime string  `json:"start_time"`
			EndTime   string  `json:"end_time"`
			Start     float64 `json:"start"`
			End       float64 `json:"end"`
			Tags      struct {
				Title string `json:"title"`
			} `json:"tags"`
		} `json:"chapters"`
	}
	if json.Unmarshal(out, &doc) != nil {
		return nil, nil, false
	}
	audio := make([]mediaAudio, 0, len(doc.Streams))
	for i, s := range doc.Streams {
		audio = append(audio, mediaAudio{
			ID: i + 1, Index: s.Index, Codec: s.Codec, Channels: s.Chans,
			Layout: s.Layout, Language: s.Tags.Language, Title: s.Tags.Title,
			Default: s.Disposition.Default == 1,
		})
	}
	var chapters []mediaChapter
	for _, c := range doc.Chapters {
		start := c.Start
		if v, err := strconv.ParseFloat(c.StartTime, 64); err == nil {
			start = v
		}
		end := c.End
		if v, err := strconv.ParseFloat(c.EndTime, 64); err == nil {
			end = v
		}
		chapters = append(chapters, mediaChapter{
			Start: start, End: end, Title: strings.TrimSpace(c.Tags.Title),
		})
	}
	probeCache.Lock()
	probeCache.m[key] = probeEntry{size: size, mod: mod, audio: audio, chapters: chapters}
	probeCache.Unlock()
	return audio, chapters, true
}
