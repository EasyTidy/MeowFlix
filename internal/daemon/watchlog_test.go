package daemon

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func watchlogTestDaemon(t *testing.T) (*Daemon, *scrape.Store) {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := config.Default()
	d := &Daemon{}
	d.cfgAtomic.Store(cfg)
	d.local.Store(st)
	return d, st
}

func TestWatchlogEnabledReadsLiveConfig(t *testing.T) {
	var d Daemon
	if d.AgentWatchlogEnabled() {
		t.Fatal("AgentWatchlogEnabled must default false")
	}
	cfg := config.Default()
	cfg.Agent.Watchlog.Enabled = true
	d.cfgAtomic.Store(cfg)
	if !d.AgentWatchlogEnabled() {
		t.Fatal("AgentWatchlogEnabled must follow the live config")
	}
}

func TestWatchlogCreateSurvivesTMDBFailure(t *testing.T) {
	d, _ := watchlogTestDaemon(t)
	called := 0
	d.watchMetaLookup = func(ctx context.Context, title string, year int, kind string, tmdbID int64, adult bool) (*watchMeta, error) {
		called++
		return nil, errors.New("tmdb down")
	}
	rec, dup, err := d.ExternalWatchCreate(agent.WatchlogInput{
		Title: "Dune", Year: 2021, WatchedAt: "2026-12-01", VenueKind: "cinema",
	})
	if err != nil || dup {
		t.Fatalf("create: rec=%+v dup=%v err=%v", rec, dup, err)
	}
	if called != 1 {
		t.Fatalf("lookup called %d times, want 1", called)
	}
	if rec.MatchState != "unmatched" || rec.PosterPath != "" || rec.ID == 0 {
		t.Fatalf("record after failure = %+v", rec)
	}
	if rec.Title != "Dune" || rec.VenueKind != "cinema" {
		t.Fatalf("base fields lost: %+v", rec)
	}
}

func TestWatchlogEnrichMatched(t *testing.T) {
	d, _ := watchlogTestDaemon(t)
	called := 0
	d.watchMetaLookup = func(ctx context.Context, title string, year int, kind string, tmdbID int64, adult bool) (*watchMeta, error) {
		called++
		if adult && tmdbID == 0 {
			t.Fatal("adult record without tmdb_id must not be sent to ordinary TMDB")
		}
		return &watchMeta{TMDBID: 438631, PosterPath: "/p.jpg", BackdropPath: "/b.jpg", Overview: "desert", Year: 2021, Kind: "movie"}, nil
	}
	rec, dup, err := d.ExternalWatchCreate(agent.WatchlogInput{Title: "Dune", Year: 2021})
	if err != nil || dup {
		t.Fatalf("create: %+v %v %v", rec, dup, err)
	}
	if rec.MatchState != "matched" || rec.TMDBID != 438631 || rec.PosterPath != "/p.jpg" ||
		rec.BackdropPath != "/b.jpg" || rec.Overview != "desert" {
		t.Fatalf("enriched record = %+v", rec)
	}

	// Adult record without tmdb_id skips the resolver entirely and stays unmatched.
	before := called
	adult, dup, err := d.ExternalWatchCreate(agent.WatchlogInput{Title: "Adult", IsAdult: true})
	if err != nil || dup {
		t.Fatalf("adult create: %+v %v %v", adult, dup, err)
	}
	if called != before || adult.MatchState != "unmatched" {
		t.Fatalf("adult lookup called=%d (before %d), record=%+v", called, before, adult)
	}

	// Explicit tmdb_id on an adult record is allowed to resolve.
	explicit, _, err := d.ExternalWatchCreate(agent.WatchlogInput{Title: "Adult Explicit", IsAdult: true, TMDBID: 99})
	if err != nil {
		t.Fatal(err)
	}
	if called != before+1 || explicit.MatchState != "matched" || explicit.TMDBID != 438631 {
		t.Fatalf("explicit adult lookup called=%d, record=%+v", called, explicit)
	}

	// Duplicate creation does not call the resolver again.
	_, dup, err = d.ExternalWatchCreate(agent.WatchlogInput{Title: "Dune", Year: 2021})
	if err != nil || !dup {
		t.Fatalf("duplicate create: dup=%v err=%v", dup, err)
	}
	if called != before+1 {
		t.Fatalf("duplicate triggered lookup: called=%d", called)
	}
}

func TestWatchlogBackendUpdateDeleteList(t *testing.T) {
	d, _ := watchlogTestDaemon(t)
	rec, _, err := d.ExternalWatchCreate(agent.WatchlogInput{Title: "Heat", Year: 1995, VenueKind: "cinema", Rating: 8})
	if err != nil {
		t.Fatal(err)
	}
	fav := true
	upd, err := d.ExternalWatchUpdate(rec.ID, agent.WatchlogPatch{Favorite: &fav}, false)
	if err != nil || !upd.Favorite {
		t.Fatalf("update: %+v %v", upd, err)
	}
	list, total, err := d.ExternalWatchList(agent.WatchlogFilter{IncludeAdult: false})
	if err != nil || total != 1 || list[0].Title != "Heat" {
		t.Fatalf("list: %+v total=%d err=%v", list, total, err)
	}
	if err := d.ExternalWatchDelete(rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExternalWatchUpdate(rec.ID, agent.WatchlogPatch{}, false); !errors.Is(err, scrape.ErrExternalWatchNotFound) {
		t.Fatalf("update deleted err = %v", err)
	}
}
