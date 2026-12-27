package ui

// Integration between the local media library and the external watch log
// (观影记录): local items matched by a watch record are marked
// "watched_externally", while records without a local file appear as virtual
// cards in the Movie/Series grids.

import (
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// localWatchlogRecords loads every watch-log record (including adult ones; the
// local UI shows them with a badge). Failures degrade to no decoration.
func (h *handler) localWatchlogRecords() []agent.WatchlogRecord {
	watches, _, err := h.b.ExternalWatchList(agent.WatchlogFilter{
		IncludeAdult: true, Limit: 200,
	})
	if err != nil {
		return nil
	}
	return watches
}

func watchKindCompatible(local scrape.Kind, wKind string) bool {
	switch local {
	case scrape.KindMovie:
		return wKind == "" || wKind == "movie" || wKind == "unknown"
	case scrape.KindSeries:
		return wKind == "" || wKind == "series" || wKind == "unknown"
	}
	return false
}

func normalizeWatchTitle(s string) string {
	s = cleanDisplayName(s)
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// externalWatchMatchesLocalItem reports whether w describes the same work as
// a local movie/series: by TMDB id when both sides have one, otherwise by
// title (+ year when both know it).
func externalWatchMatchesLocalItem(kind scrape.Kind, tmdbID int64, title string, year int, w *agent.WatchlogRecord) bool {
	if w == nil || !watchKindCompatible(kind, w.Kind) {
		return false
	}
	if tmdbID > 0 && w.TMDBID > 0 {
		return tmdbID == w.TMDBID
	}
	lt := normalizeWatchTitle(title)
	if lt == "" || lt != normalizeWatchTitle(w.Title) {
		return false
	}
	if year > 0 && w.Year > 0 && year != w.Year {
		return false
	}
	return true
}

func applyExternalWatch(d *localItem, w agent.WatchlogRecord) {
	d.WatchedExternally = true
	d.ExternalWatchID = w.ID
	d.ExternalWatchedAt = w.WatchedAt
	d.ExternalVenue = w.Venue
}

// decorateExternalWatch marks local movie/series rows that have a matching
// watch-log record so cards and the detail page can show "已在观影记录中看过".
func (h *handler) decorateExternalWatch(items []localItem) []localItem {
	if len(items) == 0 {
		return items
	}
	watches := h.localWatchlogRecords()
	if len(watches) == 0 {
		return items
	}
	for i := range items {
		if items[i].WatchlogOnly || items[i].WatchedExternally {
			continue
		}
		var kind scrape.Kind
		switch items[i].Type {
		case "Movie":
			kind = scrape.KindMovie
		case "Series":
			kind = scrape.KindSeries
		default:
			continue
		}
		for j := range watches {
			if externalWatchMatchesLocalItem(kind, items[i].TMDBID, items[i].rawTitle, items[i].Year, &watches[j]) {
				applyExternalWatch(&items[i], watches[j])
				break
			}
		}
	}
	return items
}

// toLocalWatchItem shapes an external watch record as a virtual card for the
// Movies/TV grids. Its id is negative so it can never collide with a local
// item id; clients treat watchlog_only cards as non-playable reminders.
func (h *handler) toLocalWatchItem(w agent.WatchlogRecord) localItem {
	typ := "Movie"
	kind := scrape.KindMovie
	if w.Kind == "series" {
		typ, kind = "Series", scrape.KindSeries
	}
	d := localItem{
		ID: -w.ID, Kind: kind, rawTitle: w.Title, Type: typ,
		Name: cleanDisplayName(w.Title), Overview: w.Overview, Year: w.Year,
		TMDBID: w.TMDBID, MatchState: w.MatchState, Adult: w.IsAdult,
		PrimaryURL:        h.localImageURL(w.PosterPath, "w342"),
		BackdropURL:       h.localImageURL(w.BackdropPath, "w1280"),
		ThumbURL:          h.localImageURL(w.BackdropPath, "w780"),
		WatchlogOnly:      true,
		WatchedExternally: true,
		ExternalWatchID:   w.ID,
		ExternalWatchedAt: w.WatchedAt,
		ExternalVenue:     w.Venue,
	}
	if w.CreatedAt > 0 {
		d.added = time.Unix(w.CreatedAt, 0)
	}
	return d
}

// virtualWatchlogEligible reports whether the query is plain movie/series
// browsing: filters that need local-only fields (genre, certification,
// library/source, play state, TMDB rating, search) exclude virtual cards.
func virtualWatchlogEligible(q scrape.Query) bool {
	if q.Search != "" || q.Genre != "" || q.Certification != "" ||
		q.LibraryID != 0 || len(q.LibraryIDs) > 0 || q.PlayStatus != "" || q.RatingMin > 0 {
		return false
	}
	return q.Kind == scrape.KindMovie || q.Kind == scrape.KindSeries || q.Kind == scrape.KindAny
}

// watchlogVirtualItems lists watch-log records without a local file as virtual
// local cards for the requested Movie/Series grid.
func (h *handler) watchlogVirtualItems(q scrape.Query) []localItem {
	watches := h.localWatchlogRecords()
	if len(watches) == 0 {
		return nil
	}
	out := make([]localItem, 0, len(watches))
	for _, w := range watches {
		switch q.Kind {
		case scrape.KindMovie:
			if w.Kind == "series" {
				continue
			}
		case scrape.KindSeries:
			if w.Kind != "series" {
				continue
			}
		}
		if q.Favorite && !w.Favorite {
			continue
		}
		if q.YearFrom > 0 && (w.Year == 0 || w.Year < q.YearFrom) {
			continue
		}
		if q.YearTo > 0 && (w.Year == 0 || w.Year > q.YearTo) {
			continue
		}
		if matches, err := h.b.ExternalWatchLocalMatches(w.TMDBID, w.Title, w.Year, w.Kind); err == nil && len(matches) > 0 {
			continue // already shown as a real local item (marked watched_externally)
		}
		out = append(out, h.toLocalWatchItem(w))
	}
	return out
}
