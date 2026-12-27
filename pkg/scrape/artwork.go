package scrape

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"time"
)

func keepArtwork(it, old *Item) {
	if old == nil || it.Kind != old.Kind || it.TMDBID != old.TMDBID {
		return
	}
	if it.Kind == KindEpisode && (it.Season != old.Season || it.Episode != old.Episode ||
		it.SeriesTMDBID != old.SeriesTMDBID || it.SeriesTMDBID == 0 && it.SeriesKey != old.SeriesKey) {
		return
	}
	if (it.Poster == "" && it.ManualImages&1 == 0) || old.ManualImages&1 != 0 {
		it.Poster = old.Poster
	}
	if (it.Backdrop == "" && it.ManualImages&2 == 0) || old.ManualImages&2 != 0 {
		it.Backdrop = old.Backdrop
	}
	it.Logo = orDefault(it.Logo, old.Logo)
	it.ManualImages |= old.ManualImages
}

func mergeArtwork(it, other *Item) {
	keepArtwork(it, other)
	it.LocalPoster = orDefault(it.LocalPoster, other.LocalPoster)
	it.LocalBackdrop = orDefault(it.LocalBackdrop, other.LocalBackdrop)
	it.LocalLogo = orDefault(it.LocalLogo, other.LocalLogo)
}

func bindEpisodeArtwork(scan *ScanResult, prev map[string]*Item) {
	series := make(map[string]int64, len(scan.Series))
	for _, s := range scan.Series {
		series[s.Key] = s.TMDBID
	}
	for _, ep := range scan.Episodes {
		parent, ok := series[ep.SeriesKey]
		if !ok && prev[ep.SeriesKey] != nil {
			parent = prev[ep.SeriesKey].TMDBID
		}
		if ep.SeriesTMDBID != parent {
			ep.Poster, ep.Backdrop, ep.Logo, ep.ManualImages = "", "", "", 0
			ep.SeriesTMDBID = parent
		}
		keepArtwork(ep, prev[ep.Key])
	}
}

// ArtworkProgress counts candidates, successful writes, failed attempts and
// candidates for which no missing image was available. No item titles are
// exposed in background events.
type ArtworkProgress struct {
	Total       int `json:"total"`
	Done        int `json:"done"`
	Updated     int `json:"updated"`
	Failed      int `json:"failed"`
	Unavailable int `json:"unavailable"`
}

// BackfillArtwork is the bounded remote pass used by older engine callers.
func BackfillArtwork(ctx context.Context, st *Store, m Matcher, limit int) (int, error) {
	if limit <= 0 {
		limit = 200
	}
	p, err := fillArtwork(ctx, st, m, limit, false, true, nil)
	return p.Updated, err
}

// FillMissingArtwork works on the index only. It does not enumerate videos,
// change metadata or write any sidecars. An explicit retry also discovers local
// sidecars for rows created before local artwork was indexed.
func FillMissingArtwork(ctx context.Context, st *Store, m Matcher, local, reuseNFO bool, progress func(ArtworkProgress)) (ArtworkProgress, error) {
	return fillArtwork(ctx, st, m, 0, local, reuseNFO, progress)
}

type artworkCandidate struct {
	Item
	parentID   int64
	parentTMDB int64
}

func fillArtwork(ctx context.Context, st *Store, m Matcher, limit int, local, reuseNFO bool, progress func(ArtworkProgress)) (ArtworkProgress, error) {
	var p ArtworkProgress
	if st == nil || (m == nil && !local) {
		return p, nil
	}
	items, err := st.artworkCandidates(limit, local)
	if err != nil {
		return p, err
	}
	p.Total = len(items)
	notify := func() {
		if progress != nil {
			progress(p)
		}
	}
	notify()
	libs := map[int64]*os.Root{}
	if local {
		rows, err := st.Libraries()
		if err != nil {
			return p, err
		}
		for _, lib := range rows {
			if lib.Enabled && lib.SourceID == 0 {
				if root, err := os.OpenRoot(lib.Root); err == nil {
					libs[lib.ID] = root
					defer root.Close()
				}
			}
		}
	}
	dirs := newArtworkDirCache()
	type seasonResult struct {
		stills map[int]string
		err    error
	}
	seasons := map[string]seasonResult{}
	var lastErr error
	remoteStopped := false
	consecutiveFailures := 0
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return p, err
		}
		changed := false
		var itemErr error
		if root := libs[it.LibraryID]; root != nil && (it.LocalPoster == "" || it.Kind != KindEpisode && (it.LocalBackdrop == "" || it.LocalLogo == "")) {
			var info *NFOInfo
			if reuseNFO {
				info = bestNFO(&it.Item)
			}
			discoverLocalArtwork(root, &it.Item, info, dirs)
			changed, itemErr = st.fillSidecarArtwork(it.Item)
		}
		var poster, backdrop, logo string
		if m != nil && !remoteStopped && itemErr == nil && !it.Adult {
			switch it.Kind {
			case KindMovie:
				if it.TMDBID > 0 && it.needsMovieArtwork() {
					var d *MovieDetail
					d, itemErr = m.Movie(ctx, it.TMDBID)
					if d != nil && itemErr == nil {
						poster, backdrop, logo = d.PosterPath, d.Backdrop, d.Logo
					}
				}
			case KindSeries:
				if it.TMDBID > 0 && it.needsMovieArtwork() {
					var d *TVDetail
					d, itemErr = m.TV(ctx, it.TMDBID)
					if d != nil && itemErr == nil {
						poster, backdrop, logo = d.PosterPath, d.Backdrop, d.Logo
					}
				}
			case KindEpisode:
				if it.parentTMDB > 0 && it.Poster == "" && it.LocalPoster == "" {
					key := strconv.FormatInt(it.parentTMDB, 10) + ":" + strconv.Itoa(it.Season)
					res, ok := seasons[key]
					if !ok {
						info, err := m.Season(ctx, it.parentTMDB, it.Season)
						res = seasonResult{stills: make(map[int]string, len(info)), err: err}
						for _, e := range info {
							res.stills[e.Number] = e.Still
						}
						seasons[key] = res
					}
					poster, itemErr = res.stills[it.Episode], res.err
				}
			}
			if itemErr == nil {
				var wrote bool
				wrote, itemErr = st.fillProviderArtwork(it, poster, backdrop, logo)
				changed = changed || wrote
			}
		}
		p.Done++
		if changed {
			p.Updated++
		}
		var status *tmdbStatusError
		if errors.As(itemErr, &status) && status.code == http.StatusNotFound {
			itemErr = nil
		}
		if itemErr != nil {
			p.Failed++
			lastErr = itemErr
			consecutiveFailures++
		} else {
			consecutiveFailures = 0
			if !changed {
				p.Unavailable++
			}
		}
		notify()
		// TMDB already retries transient responses. Do not spend minutes on
		// the rest of a large library if the provider remains unavailable.
		if consecutiveFailures >= 5 {
			if !local {
				return p, lastErr
			}
			// A provider outage must not stop discovery of local sidecars.
			remoteStopped = true
		}
	}
	return p, lastErr
}

func (it Item) needsMovieArtwork() bool {
	return it.Poster == "" && it.LocalPoster == "" || it.Backdrop == "" && it.LocalBackdrop == "" || it.Logo == "" && it.LocalLogo == ""
}

// Keep the priority independent of scan timestamps: main images and stills
// before backdrop-only rows, then logo-only rows. No fixed global first page
// for background jobs, so one unfillable entry cannot starve another.
func (s *Store) artworkCandidates(limit int, local bool) ([]artworkCandidate, error) {
	parent := `(SELECT COALESCE(
		(SELECT MIN(s.id) FROM items s WHERE s.kind='series' AND s.key=e.series_key AND s.library_id=e.library_id
		 AND s.tmdb_id>0 AND s.is_adult=0 AND (s.is_private=0 OR e.is_private=1)),
		(SELECT MIN(s.id) FROM items s WHERE s.kind='series' AND s.key=e.series_key
		 AND s.tmdb_id>0 AND s.is_adult=0 AND (s.is_private=0 OR e.is_private=1))))`
	main := `((e.poster='' AND e.local_poster='') OR (e.kind<>'episode' AND
		((e.backdrop='' AND e.local_backdrop='') OR (e.logo='' AND e.local_logo=''))))`
	rows, err := s.db.Query(`SELECT e.*, COALESCE(p.id,0), COALESCE(p.tmdb_id,0) FROM (`+itemColumns+`) e
		JOIN libraries l ON l.id=e.library_id AND l.enabled=1
		LEFT JOIN items p ON e.kind='episode' AND p.id=`+parent+`
		WHERE (`+main+` AND e.is_adult=0 AND ((e.kind IN ('movie','series') AND e.tmdb_id>0) OR
		(e.kind='episode' AND e.episode>0 AND p.id IS NOT NULL))) OR
		(? AND l.source_id=0 AND `+main+`)
		ORDER BY (e.poster='' AND e.local_poster='') DESC,
		(e.kind<>'episode' AND e.backdrop='' AND e.local_backdrop='') DESC, e.id
		LIMIT ?`, local, limitOrAll(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []artworkCandidate
	for rows.Next() {
		var c artworkCandidate
		c.Item, err = scanItem(rows, &c.parentID, &c.parentTMDB)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func limitOrAll(n int) int {
	if n > 0 {
		return n
	}
	return -1
}

func (s *Store) fillSidecarArtwork(it Item) (bool, error) {
	res, err := s.db.Exec(`UPDATE items SET
		local_poster=CASE WHEN local_poster='' THEN ? ELSE local_poster END,
		local_backdrop=CASE WHEN local_backdrop='' THEN ? ELSE local_backdrop END,
		local_logo=CASE WHEN local_logo='' THEN ? ELSE local_logo END, updated_at=?
		WHERE id=? AND paths=? AND ((local_poster='' AND ?<>'') OR
		(local_backdrop='' AND ?<>'') OR (local_logo='' AND ?<>''))`, it.LocalPoster, it.LocalBackdrop, it.LocalLogo,
		time.Now().Unix(), it.ID, jsonString(sliceOrEmpty(it.Paths)), it.LocalPoster, it.LocalBackdrop, it.LocalLogo)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *Store) fillProviderArtwork(it artworkCandidate, poster, backdrop, logo string) (bool, error) {
	if poster == "" && backdrop == "" && logo == "" {
		return false, nil
	}
	res, err := s.db.Exec(`UPDATE items SET
		poster=CASE WHEN poster='' AND local_poster='' AND manual_images & 1=0 THEN ? ELSE poster END,
		backdrop=CASE WHEN backdrop='' AND local_backdrop='' AND manual_images & 2=0 THEN ? ELSE backdrop END,
		logo=CASE WHEN logo='' AND local_logo='' THEN ? ELSE logo END,
		series_tmdb_id=CASE WHEN kind='episode' THEN ? ELSE series_tmdb_id END, updated_at=?
		WHERE id=? AND kind=? AND tmdb_id=? AND is_adult=0 AND series_key=? AND season=? AND episode=?
		AND (kind<>'episode' OR EXISTS (SELECT 1 FROM items p WHERE p.id=? AND p.key=items.series_key
		 AND p.kind='series' AND p.tmdb_id=? AND p.is_adult=0 AND (p.is_private=0 OR items.is_private=1)))
		AND ((poster='' AND local_poster='' AND manual_images & 1=0 AND ?<>'') OR
		(backdrop='' AND local_backdrop='' AND manual_images & 2=0 AND ?<>'') OR (logo='' AND local_logo='' AND ?<>''))`,
		poster, backdrop, logo, it.parentTMDB, time.Now().Unix(), it.ID, it.Kind, it.TMDBID, it.SeriesKey,
		it.Season, it.Episode, it.parentID, it.parentTMDB, poster, backdrop, logo)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
