package ui

// The local scraped library (SQLite) as seen by the settings page. The page
// has a source switch: "资源库" reads these endpoints, "Emby" reads the media
// server. Images are proxied through the configured TMDB image base.

import (
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// LocalLibrary is the read side of the scraped library; *scrape.Store
// implements it.
type LocalLibrary interface {
	ListItems(scrape.Query) ([]scrape.Item, int, error)
	GetItem(int64) (*scrape.Item, error)
	Counts(int64) (map[scrape.Kind]int, error)
}

// localItem is the JSON shape the library page already understands, with
// ready-made image URLs so the front end does not need to know the source.
type localItem struct {
	ID           int64   `json:"id"`
	Type         string  `json:"type"` // Movie | Series | Episode
	Name         string  `json:"name"`
	Overview     string  `json:"overview,omitempty"`
	Year         int     `json:"year,omitempty"`
	Rating       float64 `json:"rating,omitempty"`
	Season       int     `json:"season,omitempty"`
	Episode      int     `json:"episode,omitempty"`
	SeriesKey    string  `json:"series_key,omitempty"`
	TMDBID       int64   `json:"tmdb_id,omitempty"`
	RuntimeTicks int64   `json:"runtime_ticks,omitempty"`
	MatchState   string  `json:"match_state,omitempty"`
	PrimaryURL   string  `json:"primary_url,omitempty"`
	BackdropURL  string  `json:"backdrop_url,omitempty"`
	ThumbURL     string  `json:"thumb_url,omitempty"`
}

type localRow struct {
	Title string      `json:"title"`
	Items []localItem `json:"items"`
}

func (h *handler) localRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/local/home", h.localHome)
	mux.HandleFunc("GET /api/local/items", h.localItems)
	mux.HandleFunc("GET /api/local/item/{id}", h.localItemByID)
	mux.HandleFunc("GET /api/local/search", h.localSearch)
	mux.HandleFunc("GET /api/local/image", h.localImage)
}

var errLocalDisabled = i18n.Errorf("本地刮削库未启用或不可用")

// toLocalItem converts a stored item, adding image proxy URLs.
func (h *handler) toLocalItem(it scrape.Item) localItem {
	d := localItem{
		ID: it.ID, Name: it.Title, Overview: it.Overview, Year: it.Year,
		Rating: it.Rating, Season: it.Season, Episode: it.Episode,
		SeriesKey: it.SeriesKey, TMDBID: it.TMDBID, MatchState: string(it.State),
		RuntimeTicks: int64(it.Runtime) * 60 * 10_000_000,
	}
	switch it.Kind {
	case scrape.KindMovie:
		d.Type = "Movie"
		d.PrimaryURL = h.localImageURL(it.Poster, "w342")
		d.BackdropURL = h.localImageURL(it.Backdrop, "w780")
		d.ThumbURL = h.localImageURL(it.Backdrop, "w500")
	case scrape.KindSeries:
		d.Type = "Series"
		d.PrimaryURL = h.localImageURL(it.Poster, "w342")
		d.BackdropURL = h.localImageURL(it.Backdrop, "w780")
		d.ThumbURL = h.localImageURL(it.Backdrop, "w500")
	case scrape.KindEpisode:
		d.Type = "Episode"
		d.PrimaryURL = h.localImageURL(it.Poster, "w300")
	}
	return d
}

func (h *handler) localImageURL(path, size string) string {
	if path == "" {
		return ""
	}
	return "/api/local/image?size=" + url.QueryEscape(size) + "&path=" + url.QueryEscape(path)
}

func (h *handler) localHome(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	lang := reqLang(r)
	var rows []localRow
	for _, spec := range []struct {
		kind  scrape.Kind
		title string
	}{
		{scrape.KindMovie, i18n.T(lang, "电影")},
		{scrape.KindSeries, i18n.T(lang, "剧集")},
	} {
		items, total, err := st.ListItems(scrape.Query{Kind: spec.kind, Sort: scrape.SortUpdated, Limit: 20})
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		if total == 0 {
			continue
		}
		row := localRow{Title: spec.title}
		for _, it := range items {
			row.Items = append(row.Items, h.toLocalItem(it))
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

func (h *handler) localItems(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	q := r.URL.Query()
	kind := scrape.KindMovie
	if q.Get("kind") == "series" || q.Get("kind") == "tv" {
		kind = scrape.KindSeries
	}
	sortBy := scrape.SortTitle
	switch q.Get("sort") {
	case "updated":
		sortBy = scrape.SortUpdated
	case "year":
		sortBy = scrape.SortYear
	case "rating":
		sortBy = scrape.SortRating
	}
	start, _ := strconv.Atoi(q.Get("start"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	libID, _ := strconv.ParseInt(q.Get("library"), 10, 64)
	items, total, err := st.ListItems(scrape.Query{
		Kind: kind, Search: strings.TrimSpace(q.Get("search")), Sort: sortBy,
		Start: start, Limit: limit, LibraryID: libID,
	})
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	out := make([]localItem, 0, len(items))
	for _, it := range items {
		out = append(out, h.toLocalItem(it))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": total})
}

func (h *handler) localItemByID(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf("无效的条目 ID"))
		return
	}
	it, err := st.GetItem(id)
	if err != nil {
		writeErr(w, r, http.StatusNotFound, err)
		return
	}
	doc := map[string]any{"item": h.toLocalItem(*it)}
	if it.Kind == scrape.KindSeries {
		eps, _, err := st.ListItems(scrape.Query{Kind: scrape.KindEpisode, SeriesKey: it.Key, Sort: scrape.SortSeasonEp, Limit: 500})
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		out := make([]localItem, 0, len(eps))
		for _, ep := range eps {
			out = append(out, h.toLocalItem(ep))
		}
		doc["episodes"] = out
	}
	writeJSON(w, http.StatusOK, doc)
}

func (h *handler) localSearch(w http.ResponseWriter, r *http.Request) {
	st := h.b.LocalLibrary()
	if st == nil {
		writeErr(w, r, http.StatusServiceUnavailable, errLocalDisabled)
		return
	}
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	if term == "" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []localItem{}, "total": 0})
		return
	}
	var out []localItem
	for _, kind := range []scrape.Kind{scrape.KindMovie, scrape.KindSeries} {
		items, _, err := st.ListItems(scrape.Query{Kind: kind, Search: term, Limit: 30, Sort: scrape.SortTitle})
		if err != nil {
			writeErr(w, r, http.StatusInternalServerError, err)
			return
		}
		for _, it := range items {
			out = append(out, h.toLocalItem(it))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": len(out)})
}

var (
	localImageSize = regexp.MustCompile(`^(original|w[0-9]{2,4}|h[0-9]{2,4})$`)
	localImagePath = regexp.MustCompile(`^/[A-Za-z0-9._/-]+\.(jpg|jpeg|png|webp)$`)
	localImageHTTP = &http.Client{Timeout: 20 * time.Second}
)

// localImage proxies a TMDB image through the configured image base (works
// with the same mirror/proxy as the scraper).
func (h *handler) localImage(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	size := r.URL.Query().Get("size")
	if !localImagePath.MatchString(path) || strings.Contains(path, "..") || !localImageSize.MatchString(size) {
		writeErr(w, r, http.StatusBadRequest, i18n.Errorf("无效的图片参数"))
		return
	}
	target := strings.TrimRight(h.b.LocalImageBase(), "/") + "/" + size + path
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, err)
		return
	}
	req.Header.Set("User-Agent", "MeowFlix")
	resp, err := localImageHTTP.Do(req)
	if err != nil {
		writeErr(w, r, http.StatusBadGateway, err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeErr(w, r, http.StatusNotFound, i18n.Errorf("图片获取失败"))
		return
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "image/") {
		writeErr(w, r, http.StatusBadGateway, i18n.Errorf("图片获取失败"))
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 20<<20))
}
