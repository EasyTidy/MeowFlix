package ui

// The AI agent API: read-only endpoints under /api/agent/*, plus the two
// opt-in playback endpoints added in a later step. Handlers stay thin and
// delegate parsing, shaping and statistics to internal/agent. Responses never
// carry file paths, credentials, tokens or image URLs.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/agentskills"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver/emby"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/remote"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

const agentSampleLimit = 2000

// agentRoutes are also mounted on the LAN listener, so they must stay
// free of anything that touches this machine's files: the agent-skills
// endpoints are registered by routes() instead.
func (h *handler) agentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/agent/overview", h.agentOverview)
	mux.HandleFunc("GET /api/agent/search", h.agentSearch)
	mux.HandleFunc("GET /api/agent/candidates", h.agentCandidates)
	mux.HandleFunc("GET /api/agent/history", h.agentHistory)
	mux.HandleFunc("GET /api/agent/taste", h.agentTaste)
	mux.HandleFunc("GET /api/agent/item", h.agentItem)
	mux.HandleFunc("GET /api/agent/now_playing", h.agentNowPlaying)
	mux.HandleFunc("GET /api/agent/targets", h.agentTargets)
	mux.HandleFunc("POST /api/agent/play", h.agentPlay)
	mux.HandleFunc("POST /api/agent/playback", h.agentPlayback)
	// Device direct-play links. The serve route is a signed-token capability
	// and needs no session; revoke lives on the loopback routes() only.
	mux.HandleFunc("POST /api/agent/stream", h.agentStream)
	mux.HandleFunc("GET /api/agent/stream/{token}", h.agentStreamServe)
	// The optional trailing file name is for players that display the URL's
	// last path segment; authorization is the signed token alone.
	mux.HandleFunc("GET /api/agent/stream/{token}/{name...}", h.agentStreamServe)
	h.agentExternalWatchRoutes(mux)
}

func writeAgentErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorBody{Error: msg, Code: code})
}

func (h *handler) agentParams(w http.ResponseWriter, r *http.Request, defaultWatched string) (agent.Params, bool) {
	p, err := agent.ParseParams(r.URL.Query(), defaultWatched)
	if err != nil {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return agent.Params{}, false
	}
	return p, true
}

// ---- shaping ----------------------------------------------------------------

func idsOf(items []scrape.Item) []int64 {
	out := make([]int64, 0, len(items))
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func localToAgent(it scrape.Item, w scrape.WatchInfo, fields string) agent.Item {
	item := agent.Item{
		Source: "local", ID: strconv.FormatInt(it.ID, 10), Kind: string(it.Kind),
		Title: it.Title, Year: it.Year, Rating: it.Rating, Runtime: it.Runtime,
		Genres: it.Genres, Certification: it.Certification, Favorite: it.Favorite,
		Adult: it.Adult, TMDBID: it.TMDBID, Watched: w.Played(),
	}
	if w.Duration > 0 {
		item.Progress = w.Position / w.Duration
	}
	if fields == "full" {
		item.Overview = agent.Truncate(it.Overview, agent.MaxOverviewRunes)
		for _, p := range it.People {
			item.People = append(item.People, agent.Person{Name: p.Name, Role: p.Role})
		}
	}
	return item
}

func embyToAgent(it mediaserver.LibraryItem, fields string) agent.Item {
	item := agent.Item{
		Source: "emby", ID: it.ID, Kind: strings.ToLower(it.Type),
		Title: it.Name, Year: it.Year, Rating: it.Rating,
		Certification: it.OfficialRating, Watched: it.Played, Favorite: it.Favorite,
		Progress: it.PlayedPercentage / 100, Genres: it.Genres,
	}
	if it.RunTimeTicks > 0 {
		item.Runtime = int(it.RunTimeTicks / (60 * 10_000_000))
	}
	if v, ok := it.ProviderIDs["tmdb"]; ok {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			item.TMDBID = n
		}
	}
	if fields == "full" {
		item.Overview = agent.Truncate(it.Overview, agent.MaxOverviewRunes)
		for _, p := range it.People {
			item.People = append(item.People, agent.Person{Name: p.Name, Role: p.Role})
		}
	}
	return item
}

// agentVisibility is what the AI agent may see: private items never, adult
// items only while agent.include_adult is enabled. The private UI lock is
// deliberately not consulted: unlocking the app never exposes private items
// (or adult items while the switch is off) to the agent.
func (h *handler) agentVisibility() scrape.Visibility {
	return scrape.Visibility{IncludePrivate: false, IncludeAdult: h.b.AgentIncludeAdult()}
}

func localQuery(p agent.Params, vis scrape.Visibility) scrape.Query {
	q := scrape.Query{
		Visibility: vis,
		Genre:      p.Genre, Person: p.Person, Search: p.Search,
		YearFrom: p.YearFrom, YearTo: p.YearTo, RatingMin: p.RatingMin,
		RuntimeMax: p.RuntimeMax, Start: p.Offset, Limit: p.Limit, Dir: p.Dir,
	}
	switch p.Kind {
	case "movie":
		q.Kind = scrape.KindMovie
	case "series":
		q.Kind = scrape.KindSeries
	default:
		q.Kind = scrape.KindAny
	}
	switch p.Watched {
	case "unwatched":
		q.PlayStatus = "unplayed"
	case "watched":
		q.PlayStatus = "played"
	}
	switch p.Sort {
	case "title":
		q.Sort = scrape.SortTitle
	case "year":
		q.Sort = scrape.SortYear
	case "rating":
		q.Sort = scrape.SortRating
	case "added":
		q.Sort = scrape.SortUpdated
	case "runtime":
		q.Sort = scrape.SortRuntime
	}
	return q
}

// ---- sources ----------------------------------------------------------------

func (h *handler) agentLocal(p agent.Params) ([]agent.Item, int, *agent.SourceState) {
	st := h.b.LocalLibrary()
	if st == nil {
		return nil, 0, &agent.SourceState{Code: "local_disabled", Error: "local library is disabled"}
	}
	vis := h.agentVisibility()
	items, total, err := st.ListItems(localQuery(p, vis))
	if err != nil {
		return nil, 0, &agent.SourceState{Code: "upstream_failed", Error: err.Error()}
	}
	progress, _ := st.ProgressBatch(idsOf(items))
	out := make([]agent.Item, 0, len(items))
	skipped := 0
	for _, it := range items {
		// Defence in depth: even a library that ignores Query.Visibility must
		// not leak private items, or adult items while include_adult is off.
		if it.Private || (it.Adult && !vis.IncludeAdult) {
			skipped++
			continue
		}
		out = append(out, localToAgent(it, progress[it.ID], p.Fields))
	}
	if skipped > 0 && total >= skipped {
		total -= skipped
	}
	return out, total, nil
}

func (h *handler) agentEmby(ctx context.Context, p agent.Params) ([]agent.Item, int, *agent.SourceState) {
	lib := h.b.Library()
	if lib == nil {
		return nil, 0, &agent.SourceState{Code: "emby_not_connected", Error: "media server is not connected"}
	}
	iq := mediaserver.ItemQuery{
		Search: p.Search, Genre: p.Genre, Start: p.Offset, Limit: p.Limit,
		YearFrom: p.YearFrom, YearTo: p.YearTo, RatingMin: p.RatingMin,
	}
	switch p.Kind {
	case "movie":
		iq.Types = []string{"Movie"}
	case "series":
		iq.Types = []string{"Series"}
	default:
		iq.Types = []string{"Movie", "Series"}
	}
	switch p.Watched {
	case "unwatched":
		v := false
		iq.Played = &v
	case "watched":
		v := true
		iq.Played = &v
	}
	switch p.Sort {
	case "title":
		iq.SortBy = "SortName"
	case "year":
		iq.SortBy = "ProductionYear"
	case "rating":
		iq.SortBy = "CommunityRating"
	case "added":
		iq.SortBy = "DateCreated"
	default:
		iq.SortBy = "SortName"
	}
	if p.Dir == "asc" {
		iq.SortOrder = "Ascending"
	} else {
		iq.SortOrder = "Descending"
	}
	if p.Person != "" {
		people, err := lib.Persons(ctx, p.Person, 1)
		if err != nil {
			return nil, 0, &agent.SourceState{Code: "upstream_failed", Error: err.Error()}
		}
		if len(people) == 0 {
			return nil, 0, nil
		}
		iq.PersonID = people[0].ID
	}
	page, err := lib.Items(ctx, iq)
	if err != nil {
		code := "upstream_failed"
		if errors.Is(err, emby.ErrNoUser) {
			code = "emby_no_user"
		}
		return nil, 0, &agent.SourceState{Code: code, Error: err.Error()}
	}
	out := make([]agent.Item, 0, len(page.Items))
	for _, it := range page.Items {
		if p.RuntimeMax > 0 && it.RunTimeTicks > int64(p.RuntimeMax)*60*10_000_000 {
			continue
		}
		out = append(out, embyToAgent(it, p.Fields))
	}
	if p.RuntimeMax > 0 {
		return out, page.Total, &agent.SourceState{OK: true, Note: "runtime_max applied client-side"}
	}
	return out, page.Total, nil
}

func sortAgentItems(items []agent.Item, sortKey, dir string) {
	less := func(a, b agent.Item) bool {
		switch sortKey {
		case "title":
			return a.Title < b.Title
		case "year":
			return a.Year < b.Year
		case "runtime":
			return a.Runtime < b.Runtime
		case "added":
			return false
		default:
			return a.Rating < b.Rating
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if dir == "asc" {
			return less(items[i], items[j])
		}
		return less(items[j], items[i])
	})
}

func mergeSource(list *agent.List, key string, items []agent.Item, total int, st *agent.SourceState) {
	if st != nil {
		list.Sources[key] = *st
	}
	if st != nil && !st.OK {
		return
	}
	list.Items = append(list.Items, items...)
	list.Total += total
	if st == nil {
		list.Sources[key] = agent.SourceState{OK: true}
	}
}

func (h *handler) agentList(w http.ResponseWriter, r *http.Request, p agent.Params) {
	list := agent.List{
		Items: []agent.Item{}, Limit: p.Limit, Offset: p.Offset,
		Sources: map[string]agent.SourceState{},
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if p.Source == "local" || p.Source == "all" {
		items, total, st := h.agentLocal(p)
		mergeSource(&list, "local", items, total, st)
	}
	if p.Source == "emby" || p.Source == "all" {
		items, total, st := h.agentEmby(ctx, p)
		mergeSource(&list, "emby", items, total, st)
	}
	sortAgentItems(list.Items, p.Sort, p.Dir)
	agent.CapList(&list, agent.MaxResponseBytes)
	writeJSON(w, http.StatusOK, list)
}

// ---- handlers ---------------------------------------------------------------

func (h *handler) agentCandidates(w http.ResponseWriter, r *http.Request) {
	p, ok := h.agentParams(w, r, "unwatched")
	if !ok {
		return
	}
	h.agentList(w, r, p)
}

func (h *handler) agentSearch(w http.ResponseWriter, r *http.Request) {
	p, ok := h.agentParams(w, r, "all")
	if !ok {
		return
	}
	if p.Search == "" && p.Person == "" {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", "search or person is required")
		return
	}
	h.agentList(w, r, p)
}

func (h *handler) agentItem(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	source, id := q.Get("source"), strings.TrimSpace(q.Get("id"))
	if (source != "local" && source != "emby") || id == "" {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", `source must be "local" or "emby" and id is required`)
		return
	}
	switch source {
	case "local":
		st := h.b.LocalLibrary()
		if st == nil {
			writeAgentErr(w, http.StatusServiceUnavailable, "local_disabled", "local library is disabled")
			return
		}
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			writeAgentErr(w, http.StatusBadRequest, "bad_request", "id must be a number for source=local")
			return
		}
		it, err := st.GetItem(n)
		if err != nil || it == nil || it.Private || (it.Adult && !h.b.AgentIncludeAdult()) {
			writeAgentErr(w, http.StatusNotFound, "not_found", "no such item")
			return
		}
		w2 := scrape.WatchInfo{}
		if m, err := st.ProgressBatch([]int64{it.ID}); err == nil {
			w2 = m[it.ID]
		}
		writeJSON(w, http.StatusOK, localToAgent(*it, w2, "full"))
	case "emby":
		lib := h.b.Library()
		if lib == nil {
			writeAgentErr(w, http.StatusServiceUnavailable, "emby_not_connected", "media server is not connected")
			return
		}
		it, err := lib.Item(r.Context(), id)
		if err != nil || it == nil {
			writeAgentErr(w, http.StatusNotFound, "not_found", "no such item")
			return
		}
		writeJSON(w, http.StatusOK, embyToAgent(*it, "full"))
	}
}

func (h *handler) agentNowPlayingSnapshot() agent.NowPlaying {
	var np *playback.NowPlaying
	source := ""
	if pl := h.b.Player(); pl != nil {
		if cast := pl.NowPlaying(); cast != nil {
			np, source = cast, "emby"
		}
	}
	if np == nil {
		if local := h.b.LocalNowPlaying(); local != nil {
			np, source = local, "local"
		}
	}
	if np == nil {
		return agent.NowPlaying{}
	}
	if source == "local" {
		if np.Phase == "preroll" {
			id := np.UpcomingItemID
			if id == "" {
				id = np.ItemID
			}
			if h.agentLocalItemHidden(id) {
				return agent.NowPlaying{Playing: true, Private: true}
			}
			title := np.ClipTitle
			if title == "" {
				title = np.Title
			}
			return agent.NowPlaying{
				Playing: true, Source: source, Title: title,
				Position: np.Position, Duration: np.Duration, Paused: np.Paused, Player: np.Player,
				Phase: "preroll",
				Clip: &agent.NowPlayingClip{
					Title: title, Kind: np.ClipKind, Index: np.ClipIndex, Total: np.ClipTotal,
				},
				Upcoming: &agent.NowPlayingUpcoming{
					Source: "local", ID: id, Title: np.UpcomingTitle, Kind: np.UpcomingKind,
				},
			}
		}
		if h.agentNowPlayingPrivate(np) {
			// v1: private items are never described to the agent. Keep only the
			// fact that something is playing.
			return agent.NowPlaying{Playing: true, Private: true}
		}
	}
	return agent.NowPlaying{
		Playing: true, Source: source, ID: np.ItemID, Title: np.Title,
		Position: np.Position, Duration: np.Duration, Paused: np.Paused, Player: np.Player,
	}
}

// agentNowPlayingPrivate reports whether a local now-playing snapshot must be
// masked. Private items are always masked, whether or not the UI is unlocked;
// adult items are masked unless agent.include_adult is enabled. A local
// session whose item cannot be resolved (malformed id, no store, deleted row)
// is masked too: fail closed so an unresolvable session can never leak a
// title or id to the agent.
func (h *handler) agentNowPlayingPrivate(np *playback.NowPlaying) bool {
	return h.agentLocalItemHidden(np.ItemID)
}

// agentLocalItemHidden reports whether a local item id must be hidden from AI
// clients (private always, adult while agent.include_adult is off). Unknown or
// unresolvable ids fail closed.
func (h *handler) agentLocalItemHidden(idStr string) bool {
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		return true
	}
	st := h.b.LocalLibrary()
	if st == nil {
		return true
	}
	it, err := st.GetItem(id)
	if err != nil || it == nil {
		return true
	}
	return it.Private || (it.Adult && !h.b.AgentIncludeAdult())
}

func (h *handler) agentNowPlaying(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.agentNowPlayingSnapshot())
}

// ---- history ----------------------------------------------------------------

type agentHistoryEntry struct {
	agent.TraktEntry
	InLibrary bool   `json:"in_library"`
	Source    string `json:"source,omitempty"`
	ID        string `json:"id,omitempty"`
}

type agentHistory struct {
	Items   []agentHistoryEntry          `json:"items"`
	Total   int                          `json:"total"`
	Limit   int                          `json:"limit"`
	Offset  int                          `json:"offset"`
	Sources map[string]agent.SourceState `json:"sources"`
}

func (h *handler) agentHistory(w http.ResponseWriter, r *http.Request) {
	p, ok := h.agentParams(w, r, "all")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out := agentHistory{
		Items: []agentHistoryEntry{}, Limit: p.Limit, Offset: p.Offset,
		Sources: map[string]agent.SourceState{},
	}
	byTMDB := map[int64]agent.Item{}
	if p.Source == "local" || p.Source == "all" {
		items, _, st := h.agentLocal(agent.Params{Source: "local", Limit: agentSampleLimit, Fields: "basic", Kind: "any", Watched: "all", Sort: "title", Dir: "asc"})
		if st != nil && !st.OK {
			out.Sources["local"] = *st
		} else {
			out.Sources["local"] = agent.SourceState{OK: true}
			for _, it := range items {
				if it.TMDBID != 0 {
					byTMDB[it.TMDBID] = it
				}
			}
		}
	}
	if p.Source == "emby" || p.Source == "all" {
		items, _, st := h.agentEmby(ctx, agent.Params{Source: "emby", Limit: agentSampleLimit, Fields: "basic", Kind: "any", Watched: "all", Sort: "title", Dir: "asc"})
		if st != nil && !st.OK {
			out.Sources["emby"] = *st
		} else {
			out.Sources["emby"] = agent.SourceState{OK: true}
			for _, it := range items {
				if it.TMDBID != 0 {
					byTMDB[it.TMDBID] = it
				}
			}
		}
	}
	hist, err := h.b.TraktHistory(ctx, p.Page, p.Limit, p.Fresh)
	if err != nil {
		out.Sources["trakt"] = agent.SourceState{Code: agentUpstreamCode(err), Error: err.Error()}
	} else {
		out.Sources["trakt"] = agent.SourceState{OK: true}
		entries := agent.AggregateTraktHistory(hist)
		out.Total = len(entries)
		for _, e := range entries {
			row := agentHistoryEntry{TraktEntry: e}
			if item, ok := byTMDB[e.TMDBID]; ok && e.TMDBID != 0 {
				row.InLibrary, row.Source, row.ID = true, item.Source, item.ID
			}
			out.Items = append(out.Items, row)
		}
	}
	raw, _ := json.Marshal(out)
	if len(raw) > agent.MaxResponseBytes && len(out.Items) > 0 {
		out.Items = out.Items[:len(out.Items)/2]
	}
	writeJSON(w, http.StatusOK, out)
}

func agentUpstreamCode(err error) string {
	if errors.Is(err, trakt.ErrNotConnected) {
		return "trakt_not_connected"
	}
	return "upstream_failed"
}

// ---- taste ------------------------------------------------------------------

func (h *handler) agentTaste(w http.ResponseWriter, r *http.Request) {
	p, ok := h.agentParams(w, r, "all")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var watched, favorites []agent.Watched
	var gems []agent.Gem
	byTMDB := map[int64]agent.Item{}
	sampled := false
	toWatched := func(it agent.Item) agent.Watched {
		return agent.Watched{
			Genres: it.Genres, Year: it.Year, Runtime: it.Runtime, Rating: it.Rating,
			People: it.People,
		}
	}
	if p.Source == "local" || p.Source == "all" {
		qp := agent.Params{Source: "local", Kind: "any", Watched: "all", Fields: "basic", Sort: "title", Dir: "asc", Limit: agentSampleLimit}
		items, total, st := h.agentLocal(qp)
		if st == nil || st.OK {
			if total > agentSampleLimit {
				sampled = true
			}
			for _, it := range items {
				if it.TMDBID != 0 {
					byTMDB[it.TMDBID] = it
				}
			}
			qp.Watched = "played"
			seen, _, _ := h.agentLocal(qp)
			for _, it := range seen {
				watched = append(watched, toWatched(it))
			}
			for _, it := range items {
				if it.Favorite {
					favorites = append(favorites, toWatched(it))
				}
			}
			qp.Watched = "unwatched"
			qp.RatingMin = agent.GemRatingMin
			qp.Limit = agent.MaxGems
			unseen, _, _ := h.agentLocal(qp)
			for _, it := range unseen {
				gems = append(gems, agent.Gem{Source: it.Source, ID: it.ID, Title: it.Title, Rating: it.Rating})
			}
		}
	}
	if p.Source == "emby" || p.Source == "all" {
		qp := agent.Params{Source: "emby", Kind: "any", Watched: "all", Fields: "basic", Sort: "title", Dir: "asc", Limit: agentSampleLimit}
		items, total, st := h.agentEmby(ctx, qp)
		if st == nil || st.OK {
			if total > agentSampleLimit {
				sampled = true
			}
			for _, it := range items {
				w := toWatched(it)
				if it.TMDBID != 0 {
					byTMDB[it.TMDBID] = it
				}
				if it.Watched {
					watched = append(watched, w)
				}
				if it.Favorite {
					favorites = append(favorites, w)
				}
			}
			qp.Watched = "unwatched"
			qp.RatingMin = agent.GemRatingMin
			qp.Limit = agent.MaxGems
			unseen, _, _ := h.agentEmby(ctx, qp)
			for _, it := range unseen {
				gems = append(gems, agent.Gem{Source: it.Source, ID: it.ID, Title: it.Title, Rating: it.Rating})
			}
		}
	}
	var ratings []int
	if rates, err := h.b.TraktRatings(ctx, p.Page, agentSampleLimit, p.Fresh); err == nil {
		for _, r := range rates {
			if r.Rating >= 1 && r.Rating <= 10 {
				ratings = append(ratings, r.Rating)
			}
		}
	}
	if hist, err := h.b.TraktHistory(ctx, p.Page, agentSampleLimit, p.Fresh); err == nil {
		for _, e := range agent.AggregateTraktHistory(hist) {
			// Only aligned entries contribute genres/people; an unaligned
			// Trakt item is counted as a watch but carries no taste signal.
			if item, ok := byTMDB[e.TMDBID]; ok && e.TMDBID != 0 && !item.Watched {
				watched = append(watched, toWatched(item))
			}
			if len(watched) >= agentSampleLimit {
				sampled = true
				break
			}
		}
	}
	profile := agent.BuildProfile(watched, favorites, ratings, gems, sampled, agentSampleLimit)
	raw, _ := json.Marshal(profile)
	if len(raw) > agent.MaxResponseBytes && len(gems) > 0 {
		profile.GemsUnwatched = nil
	}
	writeJSON(w, http.StatusOK, profile)
}

// ---- overview ---------------------------------------------------------------

type agentSourceOverview struct {
	OK    bool   `json:"ok"`
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
}

type agentLocalOverview struct {
	agentSourceOverview
	Counts map[string]int      `json:"counts,omitempty"`
	Genres []scrape.GenreCount `json:"genres,omitempty"`
}

type agentView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"collection_type,omitempty"`
}

type agentEmbyOverview struct {
	agentSourceOverview
	Views []agentView `json:"views,omitempty"`
}

type agentTraktOverview struct {
	Configured bool `json:"configured"`
	Connected  bool `json:"connected"`
}

type agentOverview struct {
	Local           agentLocalOverview `json:"local"`
	Emby            agentEmbyOverview  `json:"emby"`
	Trakt           agentTraktOverview `json:"trakt"`
	PlaybackControl string             `json:"playback_control"`
}

func (h *handler) agentOverview(w http.ResponseWriter, r *http.Request) {
	out := agentOverview{PlaybackControl: "disabled"}
	if h.agentPlaybackAllowed(r) {
		out.PlaybackControl = "enabled"
	}
	if st := h.b.LocalLibrary(); st != nil {
		out.Local.OK = true
		vis := h.agentVisibility()
		if counts, err := st.Counts(0, vis); err == nil {
			out.Local.Counts = map[string]int{}
			for k, v := range counts {
				out.Local.Counts[string(k)] = v
			}
		}
		if genres, err := st.GenreCounts(0, vis); err == nil {
			out.Local.Genres = genres
		}
	} else {
		out.Local.Code, out.Local.Error = "local_disabled", "local library is disabled"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if lib := h.b.Library(); lib != nil {
		views, err := lib.Views(ctx)
		if err != nil {
			out.Emby.Code, out.Emby.Error = "upstream_failed", err.Error()
		} else {
			out.Emby.OK = true
			for _, v := range views {
				out.Emby.Views = append(out.Emby.Views, agentView{ID: v.ID, Name: v.Name, Type: v.CollectionType})
			}
		}
	} else {
		out.Emby.Code, out.Emby.Error = "emby_not_connected", "media server is not connected"
	}
	ts := h.b.TraktStatus()
	out.Trakt = agentTraktOverview{Configured: ts.Configured, Connected: ts.Connected}
	writeJSON(w, http.StatusOK, out)
}

// ---- playback (opt-in) -----------------------------------------------------

// agentContextKey is private so only this package (and the LAN middleware)
// can set/read the marker that grants playback to a LAN request.
type agentContextKey string

const (
	lanPlaybackAllowedKey agentContextKey = "lanPlaybackAllowed"
	lanStreamAllowedKey   agentContextKey = "lanStreamAllowed"
	lanWatchlogAllowedKey agentContextKey = "lanWatchlogAllowed"
	lanRequestKey         agentContextKey = "lanRequest"
	lanClientIPKey        agentContextKey = "lanClientIP"
	lanForwardHostKey     agentContextKey = "lanForwardHost"
	lanForwardTLSKey      agentContextKey = "lanForwardTLS"
)

// agentPlaybackAllowed is the double switch: the global agent.playback.enabled
// plus, when present, the LAN-scoped allow_playback marker set by the LAN
// middleware. Local (loopback) requests carry no marker and only need #1.
func (h *handler) agentPlaybackAllowed(r *http.Request) bool {
	if !h.b.AgentPlaybackEnabled() {
		return false
	}
	if v, ok := r.Context().Value(lanPlaybackAllowedKey).(bool); ok {
		return v
	}
	return true
}

// agentStreamAllowed is the stream-link equivalent of agentPlaybackAllowed:
// global agent.stream.enabled plus, on the LAN listener, allow_stream.
func (h *handler) agentStreamAllowed(r *http.Request) bool {
	if !h.b.AgentStreamEnabled() {
		return false
	}
	if v, ok := r.Context().Value(lanStreamAllowedKey).(bool); ok {
		return v
	}
	return true
}

// isLANRequest reports whether r arrived through the LAN listener.
func isLANRequest(r *http.Request) bool {
	v, _ := r.Context().Value(lanRequestKey).(bool)
	return v
}

// agentStreamBase resolves the URL base clients use to reach the daemon:
// public_base_url when configured, then the LAN request's scheme + Host, then
// the loopback settings port.
func (h *handler) agentStreamBase(r *http.Request) string {
	cfg := h.b.AgentStreamConfig()
	if pub := strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/"); pub != "" {
		return pub
	}
	if isLANRequest(r) {
		host := r.Host
		if forwarded, ok := r.Context().Value(lanForwardHostKey).(string); ok && forwarded != "" {
			host = forwarded
		}
		if host = strings.TrimRight(strings.TrimSpace(host), "/"); host != "" {
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			if forwardedTLS, ok := r.Context().Value(lanForwardTLSKey).(bool); ok && forwardedTLS {
				scheme = "https"
			}
			return scheme + "://" + host
		}
	}
	port := h.uiPort
	if port == "" {
		if _, p, err := net.SplitHostPort(r.Host); err == nil {
			port = p
		}
	}
	if port == "" {
		if _, p, err := net.SplitHostPort(config.DefaultUIListen); err == nil {
			port = p
		}
	}
	host := h.uiHost
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "18096"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// agentIssueStream validates the local item for the agent (private items and
// hidden adult items look nonexistent) and returns a signed StreamLink. It
// never touches server playback state.
func (h *handler) agentIssueStream(w http.ResponseWriter, r *http.Request, source, id string) {
	if !h.agentStreamAllowed(r) {
		writeAgentErr(w, http.StatusForbidden, "stream_disabled", "stream links are disabled")
		return
	}
	source = strings.TrimSpace(source)
	if source != "local" {
		if source == "emby" {
			writeAgentErr(w, http.StatusBadRequest, "bad_request", `device target only supports source "local"`)
			return
		}
		writeAgentErr(w, http.StatusBadRequest, "bad_request", `source must be "local"`)
		return
	}
	id = strings.TrimSpace(id)
	if id == "" {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", "id is required")
		return
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", "id must be a number for source=local")
		return
	}
	st := h.b.LocalLibrary()
	if st == nil {
		writeAgentErr(w, http.StatusServiceUnavailable, "local_disabled", "local library is disabled")
		return
	}
	// Defence in depth: hidden items look nonexistent, exactly like a missing
	// id, so the response never reveals that they exist.
	it, err := st.GetItem(n)
	if err != nil || it == nil || it.Private || (it.Adult && !h.b.AgentIncludeAdult()) {
		writeAgentErr(w, http.StatusNotFound, "not_found", "no such item")
		return
	}
	base := h.agentStreamBase(r)
	link, err := h.b.IssueAgentStreamLink(n, base, clientIP(r))
	if err != nil {
		switch {
		case errors.Is(err, agent.ErrNotFound):
			writeAgentErr(w, http.StatusNotFound, "not_found", "no such item")
		case errors.Is(err, agent.ErrStreamNotPlayable):
			writeAgentErr(w, http.StatusBadRequest, "not_playable", "item is not playable")
		case errors.Is(err, agent.ErrStreamClientIPRequired):
			writeAgentErr(w, http.StatusBadRequest, "bad_request", "client IP is required to bind stream links")
		default:
			h.log.Error("agent stream issue failed", slog.Int64("id", n), slog.String("err", err.Error()))
			writeAgentErr(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	origin := "local"
	if isLANRequest(r) {
		origin = "lan"
	}
	h.log.Info("agent stream link issued",
		slog.Int64("item_id", n),
		slog.String("origin", origin),
		slog.Time("expires_at", link.ExpiresAt),
		slog.Bool("adult", it.Adult),
		slog.Bool("private", it.Private),
	)
	writeJSON(w, http.StatusOK, link)
}

func (h *handler) agentStream(w http.ResponseWriter, r *http.Request) {
	if !h.agentStreamAllowed(r) {
		writeAgentErr(w, http.StatusForbidden, "stream_disabled", "stream links are disabled")
		return
	}
	var req struct {
		Source string `json:"source"`
		ID     string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}
	h.agentIssueStream(w, r, req.Source, req.ID)
}

func (h *handler) agentStreamServe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	h.b.ServeAgentStream(w, r, r.PathValue("token"))
}

func (h *handler) agentStreamRevoke(w http.ResponseWriter, r *http.Request) {
	if err := h.b.RevokeAgentStreams(); err != nil {
		h.log.Error("revoke agent streams", slog.String("err", err.Error()))
		writeAgentErr(w, http.StatusInternalServerError, "revoke_failed", "could not revoke stream links")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type agentPlayTargets struct {
	Server struct {
		Enabled bool `json:"enabled"`
	} `json:"server"`
	Device struct {
		Enabled          bool `json:"enabled"`
		PublicBaseURLSet bool `json:"public_base_url_set"`
	} `json:"device"`
	Hints []string `json:"hints"`
}

// agentTargets reports the effective playback targets for the caller: server
// playback and device stream links are gated separately (and on LAN, also by
// allow_playback / allow_stream).
func (h *handler) agentTargets(w http.ResponseWriter, r *http.Request) {
	var out agentPlayTargets
	out.Server.Enabled = h.agentPlaybackAllowed(r)
	out.Device.Enabled = h.agentStreamAllowed(r)
	out.Device.PublicBaseURLSet = strings.TrimSpace(h.b.AgentStreamConfig().PublicBaseURL) != ""
	out.Hints = []string{
		"device returns a direct-play URL for the target device to open; playback starts on that device, not on the MeowFlix host.",
		"server needs a local external player (mpv/VLC/etc.) configured in Settings → Playback (设置 → 播放 → 播放器路径); MeowFlix's built-in player is desktop-UI only and cannot be started via MCP. If no external player is configured, use target=\"device\".",
	}
	if !out.Device.PublicBaseURLSet {
		out.Hints = append(out.Hints, "If the target device cannot reach MeowFlix on the same network, configure agent.stream.public_base_url.")
	}
	writeJSON(w, http.StatusOK, out)
}

func writeAgentPlayErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "code": code})
}

// agentPlayError adds a now-playing snapshot to busy/idle errors so models can
// explain the current state to the user.
func agentPlayError(code, msg string) map[string]any {
	return map[string]any{
		"error": msg, "code": code, "now_playing": map[string]any{"playing": false},
	}
}

// agentPlay starts local or Emby playback, or with target=device returns a
// signed direct-play StreamLink without touching server playback. It never
// accepts a path or audio track: callers can only pick an id already in a
// library.
func (h *handler) agentPlay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source    string `json:"source"`
		ID        string `json:"id"`
		Target    string `json:"target"`
		FromStart bool   `json:"from_start"`
		Replace   bool   `json:"replace"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		if !h.agentPlaybackAllowed(r) {
			writeAgentPlayErr(w, http.StatusForbidden, "playback_disabled", "playback is disabled")
			return
		}
		writeAgentPlayErr(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Target = strings.TrimSpace(req.Target)
	switch req.Target {
	case "device":
		// Device links have their own switch and never start server playback,
		// touch now_playing or report playback_busy.
		h.agentIssueStream(w, r, req.Source, req.ID)
		return
	case "", "server":
	default:
		writeAgentPlayErr(w, http.StatusBadRequest, "bad_request", `target must be "server" or "device"`)
		return
	}
	if !h.agentPlaybackAllowed(r) {
		writeAgentPlayErr(w, http.StatusForbidden, "playback_disabled", "playback is disabled")
		return
	}
	if (req.Source != "local" && req.Source != "emby") || req.ID == "" {
		writeAgentPlayErr(w, http.StatusBadRequest, "bad_request", `source must be "local" or "emby" and id is required`)
		return
	}
	// Do not interrupt active playback unless explicitly asked.
	if np := h.agentNowPlayingSnapshot(); np.Playing && !req.Replace {
		body := agentPlayError("playback_busy", "something is already playing; set replace=true to override")
		body["now_playing"] = np
		writeJSON(w, http.StatusConflict, body)
		return
	}
	switch req.Source {
	case "local":
		st := h.b.LocalLibrary()
		if st == nil {
			writeAgentPlayErr(w, http.StatusServiceUnavailable, "local_disabled", "local library is disabled")
			return
		}
		id, err := strconv.ParseInt(req.ID, 10, 64)
		if err != nil {
			writeAgentPlayErr(w, http.StatusBadRequest, "not_playable", "invalid local item id")
			return
		}
		it, err := st.GetItem(id)
		if err != nil || it == nil || it.Private || (it.Adult && !h.b.AgentIncludeAdult()) {
			// Private items (and adult items while agent.include_adult is off)
			// are treated as nonexistent for the agent; do not reveal that they
			// exist or why they were refused.
			h.log.Warn("agent local play: item is not available to the agent",
				slog.Int64("id", id), slog.Any("err", err))
			writeAgentPlayErr(w, http.StatusBadRequest, "not_playable", "item is not playable")
			return
		}
		if len(it.Paths) == 0 {
			h.log.Warn("agent local play: item has no file",
				slog.Int64("id", id), slog.String("title", displayTitle(*it)), slog.Any("err", err))
			writeAgentPlayErr(w, http.StatusBadRequest, "not_playable", "item is not playable")
			return
		}
		if err := h.b.LocalPlay(id, LocalPlayOptions{FromStart: req.FromStart}); err != nil {
			// The player is started synchronously here, so the error is the
			// real reason (mpv refused the file, the player is missing, ...).
			h.log.Error("agent local play failed",
				slog.Int64("id", id), slog.String("title", displayTitle(*it)), slog.String("err", err.Error()))
			var pnc *agent.PlayerNotConfiguredError
			if errors.As(err, &pnc) {
				// The built-in player belongs to the desktop shell and cannot
				// be started by MCP/CLI. Give the AI an explicit instruction
				// it can relay to the user, plus the stream-link alternative.
				player := strings.TrimSpace(pnc.Player)
				if player == "" {
					player = "mpv/VLC"
				}
				msg := fmt.Sprintf("MeowFlix's built-in player is only available in the desktop app and cannot be started via MCP. "+
					"No external local player (%s) is configured. Tell the user to set an external player executable path "+
					"(for example mpv or VLC) in MeowFlix → Settings → Playback → Player paths (设置 → 播放 → 播放器路径), "+
					"then retry. Alternatively call play_item with target=\"device\" to get a direct-play stream URL for the user's player.",
					player)
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error":  msg,
					"code":   "player_not_configured",
					"player": player,
					"hint":   "Configure an external local player in Settings → Playback (设置 → 播放 → 播放器路径), or use target=\"device\".",
				})
				return
			}
			writeAgentPlayErr(w, http.StatusBadRequest, "not_playable", "item is not playable")
			return
		}
	case "emby":
		lib := h.b.Library()
		player := h.b.Player()
		if lib == nil || player == nil {
			writeAgentPlayErr(w, http.StatusServiceUnavailable, "emby_not_connected", "media server is not connected")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		item, err := lib.Item(ctx, req.ID)
		if err != nil || item == nil {
			writeAgentPlayErr(w, http.StatusBadRequest, "not_playable", "item is not playable")
			return
		}
		switch item.Type {
		case "Movie", "Series", "Season", "Episode":
		default:
			writeAgentPlayErr(w, http.StatusBadRequest, "not_playable", "item type is not playable")
			return
		}
		ids, _, ticks, err := buildPlayQueue(ctx, lib, *item)
		if err != nil {
			writeAgentPlayErr(w, http.StatusBadRequest, "not_playable", "item has no playable episodes")
			return
		}
		if req.FromStart {
			ticks = 0
		}
		if err := player.Play(ids, 0, ticks); err != nil {
			h.log.Error("agent play failed",
				slog.String("id", req.ID), slog.Int("queue", len(ids)), slog.String("err", err.Error()))
			writeAgentPlayErr(w, http.StatusBadRequest, "not_playable", "item is not playable")
			return
		}
	}
	writeJSON(w, http.StatusOK, h.agentNowPlayingSnapshot())
}

var agentPlaybackCommands = map[string]remote.PlaystateCommand{
	"pause":      remote.StatePause,
	"resume":     remote.StateUnpause,
	"play_pause": remote.StatePlayPause,
	"stop":       remote.StateStop,
	"seek":       remote.StateSeek,
}

// agentPlayback applies a transport command to the active cast or local
// session. Cast takes priority; seek position is in seconds.
func (h *handler) agentPlayback(w http.ResponseWriter, r *http.Request) {
	if !h.agentPlaybackAllowed(r) {
		writeAgentPlayErr(w, http.StatusForbidden, "playback_disabled", "playback is disabled")
		return
	}
	var req struct {
		Command  string   `json:"command"`
		Position *float64 `json:"position"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAgentPlayErr(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}
	cmd, ok := agentPlaybackCommands[req.Command]
	if !ok {
		writeAgentPlayErr(w, http.StatusBadRequest, "bad_request", "unsupported playback command")
		return
	}
	if req.Command == "seek" && req.Position == nil {
		writeAgentPlayErr(w, http.StatusBadRequest, "bad_request", "seek requires a position")
		return
	}
	position := 0.0
	if req.Position != nil {
		position = *req.Position
	}
	if position < 0 {
		writeAgentPlayErr(w, http.StatusBadRequest, "bad_request", "position must not be negative")
		return
	}
	// Cast session first, then local.
	if pl := h.b.Player(); pl != nil && pl.NowPlaying() != nil {
		if err := pl.PlaystateAt(cmd, int64(position*10_000_000)); err != nil {
			writeAgentPlayErr(w, http.StatusConflict, "nothing_playing", "no session is playing")
			return
		}
		writeJSON(w, http.StatusOK, h.agentNowPlayingSnapshot())
		return
	}
	if h.b.LocalNowPlaying() != nil {
		name := map[remote.PlaystateCommand]string{
			remote.StatePause: "Pause", remote.StateUnpause: "Resume",
			remote.StatePlayPause: "PlayPause", remote.StateStop: "Stop", remote.StateSeek: "Seek",
		}[cmd]
		if err := h.b.LocalPlaystate(name, position); err != nil {
			writeAgentPlayErr(w, http.StatusConflict, "nothing_playing", "no session is playing")
			return
		}
		writeJSON(w, http.StatusOK, h.agentNowPlayingSnapshot())
		return
	}
	body := agentPlayError("nothing_playing", "nothing is playing")
	body["now_playing"] = h.agentNowPlayingSnapshot()
	writeJSON(w, http.StatusConflict, body)
}

// ---- agent skills (opt-in) --------------------------------------------------

// agentSkillStatus is one assistant as the settings page shows it. The install
// directory stays on this side: the page only needs to know whether the
// assistant was found and whether the skill is already in place.
type agentSkillStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Detected  bool   `json:"detected"`
	Installed bool   `json:"installed"`
}

type agentSkillsOverview struct {
	Enabled bool               `json:"enabled"`
	Agents  []agentSkillStatus `json:"agents"`
}

func agentSkillView(st agentskills.Status) agentSkillStatus {
	return agentSkillStatus{ID: st.ID, Name: st.Name, Detected: st.Detected, Installed: st.Installed}
}

// agentSkills lists the assistants found on this machine. Reading the list is
// just a shallow directory check, so it answers even while the switch is off:
// the page expands the list as soon as the user opens it. Writing a skill is
// what needs the switch.
func (h *handler) agentSkills(w http.ResponseWriter, r *http.Request) {
	out := agentSkillsOverview{Enabled: h.b.AgentSkillsEnabled(), Agents: []agentSkillStatus{}}
	for _, st := range h.b.AgentSkills() {
		out.Agents = append(out.Agents, agentSkillView(st))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) agentSkillsInstall(w http.ResponseWriter, r *http.Request) {
	if !h.b.AgentSkillsEnabled() {
		writeAgentErr(w, http.StatusForbidden, "skills_disabled", "agent skills are disabled")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", "invalid request body")
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", "id is required")
		return
	}
	st, err := h.b.InstallAgentSkill(req.ID)
	switch {
	case errors.Is(err, agentskills.ErrUnknownAgent):
		writeAgentErr(w, http.StatusNotFound, "unknown_agent", "unknown agent")
	case errors.Is(err, agentskills.ErrNotDetected):
		writeAgentErr(w, http.StatusConflict, "not_detected", "agent is not installed on this machine")
	case err != nil:
		// The write error names a path; keep it in the log, not the response.
		h.log.Error("install agent skill", "agent", req.ID, "err", err)
		writeAgentErr(w, http.StatusInternalServerError, "install_failed", "could not write the skill file")
	default:
		writeJSON(w, http.StatusOK, agentSkillView(st))
	}
}
