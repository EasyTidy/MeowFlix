package daemon

import (
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func TestCoreEqualIgnoresShellSections(t *testing.T) {
	a := config.Default()
	a.Server.Address = "http://emby:8096"
	b := a.Clone()
	b.UI.Listen = "127.0.0.1:1"
	b.Tray.Enabled = !a.Tray.Enabled
	b.Update.Mirror = "https://mirror.example/"
	b.Log.Level = "debug"
	if !coreEqual(a, b) {
		t.Fatal("log/ui/tray/update changes must not restart the cast session")
	}
	b.Players.Exe["mpv"] = `C:\mpv.exe`
	if coreEqual(a, b) {
		t.Fatal("player change must restart the cast session")
	}
}

func TestTraktSettingsStorage(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &Daemon{}
	d.local.Store(st)

	if err := d.TraktSaveSettings("cid", "csecret"); err != nil {
		t.Fatal(err)
	}
	s := d.TraktStatus()
	if !s.Configured || s.Connected || s.ClientID != "cid" || !s.ClientSecretSet {
		t.Fatalf("status = %+v", s)
	}
	if err := st.SetSettings(map[string]string{
		keyTraktAccess: "at", keyTraktRefresh: "rt", keyTraktExpires: "9999999999",
	}); err != nil {
		t.Fatal(err)
	}
	if s := d.TraktStatus(); !s.Connected {
		t.Fatalf("status after tokens = %+v", s)
	}
	// Changing the application credentials must drop the old tokens.
	if err := d.TraktSaveSettings("cid", "new-secret"); err != nil {
		t.Fatal(err)
	}
	if s := d.TraktStatus(); s.Connected {
		t.Fatalf("tokens kept after credential change: %+v", s)
	}
	if err := st.SetSettings(map[string]string{keyTraktAccess: "at"}); err != nil {
		t.Fatal(err)
	}
	if err := d.TraktDisconnect(); err != nil {
		t.Fatal(err)
	}
	if s := d.TraktStatus(); s.Connected || !s.Configured {
		t.Fatalf("status after disconnect = %+v", s)
	}
}

// TestTraktHistoryMapping checks the TMDB/season/episode mapping used for
// scrobbles and watched-history updates.
func TestTraktHistoryMapping(t *testing.T) {
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.AddLibrary("/media/trakt", "tv")
	items := []*scrape.Item{
		{Key: "m:movie", Kind: scrape.KindMovie, Title: "Movie", TMDBID: 12},
		{Key: "s:show", Kind: scrape.KindSeries, Title: "Show", TMDBID: 34, SeriesKey: "s:show"},
		{Key: "e:s:show:2:7", Kind: scrape.KindEpisode, Title: "E7", SeriesKey: "s:show", Season: 2, Episode: 7},
	}
	if err := st.ReplaceItems(lib.ID, items); err != nil {
		t.Fatal(err)
	}
	all, _, _ := st.ListItems(scrape.Query{})
	byKey := map[string]*scrape.Item{}
	for i := range all {
		byKey[all[i].Key] = &all[i]
	}
	d := &Daemon{}
	media, ok := d.traktMediaFor(st, byKey["m:movie"])
	if !ok || media.MovieTMDB != 12 {
		t.Fatalf("movie media = %+v %v", media, ok)
	}
	media, ok = d.traktMediaFor(st, byKey["e:s:show:2:7"])
	if !ok || media.ShowTMDB != 34 || media.Season != 2 || media.Episode != 7 {
		t.Fatalf("episode media = %+v %v", media, ok)
	}
	hist, ok := d.traktHistoryFor(st, byKey["s:show"])
	if !ok || len(hist.Shows) != 1 || hist.Shows[0].TMDB != 34 {
		t.Fatalf("series history = %+v %v", hist, ok)
	}
	hist, ok = d.traktHistoryFor(st, byKey["e:s:show:2:7"])
	if !ok || len(hist.Shows) != 1 || len(hist.Shows[0].Seasons) != 1 ||
		hist.Shows[0].Seasons[0].Number != 2 || hist.Shows[0].Seasons[0].Episodes[0] != 7 {
		t.Fatalf("episode history = %+v %v", hist, ok)
	}
}

func TestSanitizeShellKeepsPageReachable(t *testing.T) {
	c := config.Default()
	c.UI.Listen = "0.0.0.0:80"
	c.Update.IntervalHours = 0
	c.Tray.Enabled = true
	got := sanitizeShell(c)
	if got.UI != config.Default().UI || got.Update != config.Default().Update {
		t.Fatalf("invalid ui/update should fall back to defaults: %+v %+v", got.UI, got.Update)
	}
	if !got.Tray.Enabled {
		t.Fatal("valid sections must be kept")
	}
}
