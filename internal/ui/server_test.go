package ui

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/agentskills"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/install"
	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/internal/traktsync"
	"github.com/EasyTidy/MeowFlix/internal/update"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver/emby"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
)

type fakeBackend struct {
	path              string
	imageBase         string
	local             LocalLibrary // nil keeps /api/local/* answering 503
	lib               mediaserver.Browser
	traktHist         []trakt.HistoryItem
	traktRates        []trakt.RatingItem
	traktErr          error
	playbackOn        bool
	includeAdult      bool
	streamOn          bool
	streamCfg         config.AgentStreamConfig
	watchlogOn        bool
	watchRecs         map[int64]agent.WatchlogRecord
	watchNextID       int64
	watchLocalMatch   func(tmdbID int64, title string, year int, kind string) []int64
	cinemaClips       []scrape.CinemaClip
	cinemaClipErr     error
	cinemaClipUpdated []int64
	cinemaClipFlags   struct{ private, adult *bool }
	cinemaDeleted     int64
	cinemaRescans     int
	issueCalls        []streamIssueCall
	issueErr          error
	serveCalls        []string
	revokeCalls       int
	revokeErr         error
	localNow          *playback.NowPlaying
	localCmd          string
	localPos          float64
	localPlaystateErr error
	skillsOn          bool
	openRoute         string
	openErr           error
	skills            []agentskills.Status
	skillErr          error
	skillCalls        []string
	reloads           atomic.Int32
	hub               *EventHub
	statusCalls       atomic.Int32
	skipView          SkipMarkers
	skipErr           error
	savedSkip         SkipMarkerInput
	savedItemID       int64
	savedTarget       string
	localSkipV        string
	localSkipErr      error
	privateUnlocked   bool
	// Private-library fake state, mirroring internal/private.Manager's
	// externally visible behaviour (password check, failure limit, hello).
	privatePassword       string
	privateHello          bool
	privateHelloAvailable bool
	privateAutoLock       int
	privateLastActivity   int64
	privateFails          int
	touchCalls            int
	streamTokenErr        error
	localPlayErr          error
	localPlayed           []int64
	deletedID             int64
	editMeta              scrape.ItemMetadata
	clearProgID           int64
	clearProgErr          error
	adultScrapeProcessed  int
	adultScrapeFailed     int
	adultUnscraped        int
	adultScrapeErr        error
	adultScrapeIDs        [][]int64
	flagIDs               []int64
	flagPrivate           *bool
	flagAdult             *bool
	flagErr               error

	traktStart         *TraktAuthStart
	traktStartErr      error
	traktSaveErr       error
	traktCallbackErr   error
	traktCallbackCode  string
	traktCallbackState string
	traktDisconnects   int
	// traktSyncReset mirrors the daemon clearing sync metadata on disconnect.
	traktSyncReset int
	traktStatus    TraktStatus

	syncSettings       traktsync.Settings
	syncSettingsSet    bool
	syncSaveErr        error
	syncSaveCalls      int
	syncRunCalls       int
	syncRunErr         error
	syncPreview        *traktsync.Preview
	syncPreviewErr     error
	syncPreviewCtx     context.Context
	syncConfirmCalls   int
	syncConfirmErr     error
	syncConflicts      []traktsync.Conflict
	syncConflictsErr   error
	resolveConflictID  int64
	resolveConflict    string
	resolveConflictErr error
	backfillCandidates []traktsync.BackfillCandidate
	backfillErr        error
	resolveBackfillLib int64
	resolveBackfillKey string
	resolveBackfill    string
	resolveBackfillErr error

	playSessionReq  PlaybackSessionRequest
	playSessionRes  *PlaybackSession
	playSessionErr  error
	playProgressReq PlaybackProgressRequest
	playProgressRes PlaybackProgressResult
	playProgressErr error
	playStopID      string
	playStopPos     float64
	playStopDur     float64
	playStopErr     error
	playAdvanceReq  struct {
		id       string
		delta    int
		pos, dur float64
	}
	playAdvanceRes     *PlaybackSession
	playAdvanceErr     error
	playSkipID         string
	playSkipKind       string
	playSkipRes        PlaybackSkipAction
	playSkipErr        error
	playSkipPreRollID  string
	playSkipPreRollErr error
	playHandoffID      string
	playHandoffPos     float64
	playHandoffDur     float64
	playHandoffErr     error
	subtitlePref       *scrape.SubtitlePref
	seriesPref         *scrape.SeriesSubtitlePref
}

func (f *fakeBackend) Status(string) Status {
	f.statusCalls.Add(1)
	skills := f.skillsOn
	return Status{
		APIVersion: APIVersion, Version: "1.2.3", State: "running",
		Icon: "default", Theme: "dark_gold", Language: "zh", Nav: "top",
		ImageCache: true, ImageCacheDays: 30,
		AgentSkillsEnabled: &skills,
	}
}

// SubscribeEvents makes the fake an EventPublisher for the /api/events tests.
func (f *fakeBackend) SubscribeEvents(fn func(Event)) func() {
	if f.hub == nil {
		return func() {}
	}
	return f.hub.SubscribeFunc(fn)
}

// LibraryRevision implements LibraryRevisioner for the event snapshot.
func (f *fakeBackend) LibraryRevision() int64 { return 7 }
func (f *fakeBackend) ConfigPath() string     { return f.path }
func (f *fakeBackend) Reload()                { f.reloads.Add(1) }
func (f *fakeBackend) CheckUpdate(context.Context) (*update.Result, error) {
	return &update.Result{}, nil
}
func (f *fakeBackend) InstallUpdate(context.Context) error { return nil }
func (f *fakeBackend) Library() mediaserver.Browser        { return f.lib }
func (f *fakeBackend) UserState() mediaserver.UserState    { return nil }
func (f *fakeBackend) Player() Player                      { return nil }
func (f *fakeBackend) InstallStatus() install.Status       { return install.Status{} }
func (f *fakeBackend) IsService() bool                     { return false }
func (f *fakeBackend) InstallAction(context.Context, string, string) (string, error) {
	return "", nil
}
func (f *fakeBackend) LocalLibrary() LocalLibrary { return f.local }
func (f *fakeBackend) LocalImageBase() string {
	if f.imageBase != "" {
		return f.imageBase
	}
	return "http://127.0.0.1:1"
}
func (f *fakeBackend) LocalSettings() config.LibraryConfig {
	return config.LibraryConfig{GenreShelves: true}
}
func (f *fakeBackend) NavSettings() config.NavConfig { return config.NavConfig{} }
func (f *fakeBackend) LocalPlay(id int64, _ LocalPlayOptions) error {
	if f.localPlayErr != nil {
		return f.localPlayErr
	}
	f.localPlayed = append(f.localPlayed, id)
	return nil
}
func (f *fakeBackend) PrivateUnlocked() bool { return f.privateUnlocked }
func (f *fakeBackend) PrivateTouch()         { f.touchCalls++ }
func (f *fakeBackend) PrivateStatus() PrivateStatus {
	st := PrivateStatus{
		Enabled:         true,
		Locked:          !f.privateUnlocked,
		HelloAvailable:  f.privateHelloAvailable,
		HelloEnabled:    f.privateHello,
		AutoLockMinutes: f.privateAutoLock,
	}
	if f.privateUnlocked {
		st.LastActivity = f.privateLastActivity
	}
	return st
}
func (f *fakeBackend) PrivateUnlock(method, password string) error {
	switch method {
	case "password":
		if f.privateFails >= 5 {
			return private.ErrRateLimited
		}
		if f.privatePassword == "" {
			return private.ErrNoPassword
		}
		if password != f.privatePassword {
			f.privateFails++
			return private.ErrInvalidPassword
		}
		f.privateFails = 0
		f.privateUnlocked = true
		f.privateLastActivity = time.Now().Unix()
		return nil
	case "hello":
		if !f.privateHello {
			return private.ErrHelloUnavailable
		}
		f.privateUnlocked = true
		f.privateLastActivity = time.Now().Unix()
		return nil
	default:
		return errors.New("unknown unlock method")
	}
}
func (f *fakeBackend) PrivateLock() error {
	f.privateUnlocked = false
	return nil
}
func (f *fakeBackend) PrivateSetPassword(oldPassword, newPassword string) error {
	if utf8.RuneCountInString(newPassword) < private.MinPasswordLen {
		return private.ErrWeakPassword
	}
	if f.privatePassword != "" && !f.privateUnlocked {
		if f.privateFails >= 5 {
			return private.ErrRateLimited
		}
		if oldPassword != f.privatePassword {
			f.privateFails++
			return private.ErrInvalidPassword
		}
	}
	f.privatePassword = newPassword
	f.privateUnlocked = false
	f.privateFails = 0
	return nil
}
func (f *fakeBackend) PrivateSetHello(enabled bool) error {
	if enabled && f.privatePassword == "" {
		return private.ErrNoPassword
	}
	f.privateHello = enabled
	return nil
}
func (f *fakeBackend) PrivateReset() error {
	if !f.privateUnlocked {
		return private.ErrLocked
	}
	f.privatePassword = ""
	f.privateHello = false
	f.privateUnlocked = false
	f.privateFails = 0
	return nil
}
func (f *fakeBackend) LocalStop() error { return nil }
func (f *fakeBackend) CreatePlaybackSession(req PlaybackSessionRequest) (*PlaybackSession, error) {
	f.playSessionReq = req
	if f.playSessionErr != nil {
		return nil, f.playSessionErr
	}
	if f.playSessionRes == nil {
		return &PlaybackSession{ID: "s1", ItemID: req.ItemID, Player: "builtin"}, nil
	}
	return f.playSessionRes, nil
}
func (f *fakeBackend) PlaybackSession(string) (*PlaybackSession, error) {
	if f.playSessionErr != nil {
		return nil, f.playSessionErr
	}
	if f.playSessionRes == nil {
		return &PlaybackSession{ID: "s1", Player: "builtin"}, nil
	}
	return f.playSessionRes, nil
}
func (f *fakeBackend) ReportPlaybackProgress(_ string, req PlaybackProgressRequest) (PlaybackProgressResult, error) {
	f.playProgressReq = req
	if f.playProgressErr != nil {
		return PlaybackProgressResult{}, f.playProgressErr
	}
	return f.playProgressRes, nil
}
func (f *fakeBackend) StopPlaybackSession(id string, position, duration float64) error {
	f.playStopID, f.playStopPos, f.playStopDur = id, position, duration
	return f.playStopErr
}
func (f *fakeBackend) AdvancePlaybackSession(id string, delta int, position, duration float64) (*PlaybackSession, error) {
	f.playAdvanceReq.id, f.playAdvanceReq.delta, f.playAdvanceReq.pos, f.playAdvanceReq.dur = id, delta, position, duration
	if f.playAdvanceErr != nil {
		return nil, f.playAdvanceErr
	}
	return f.playAdvanceRes, nil
}
func (f *fakeBackend) SkipPlaybackSession(id, kind string) (PlaybackSkipAction, error) {
	f.playSkipID, f.playSkipKind = id, kind
	return f.playSkipRes, f.playSkipErr
}
func (f *fakeBackend) SkipPreRoll(id string) (*PlaybackSession, error) {
	f.playSkipPreRollID = id
	if f.playSkipPreRollErr != nil {
		return nil, f.playSkipPreRollErr
	}
	return f.playSessionRes, nil
}
func (f *fakeBackend) HandoffPlaybackSession(id string, position, duration float64) error {
	f.playHandoffID, f.playHandoffPos, f.playHandoffDur = id, position, duration
	return f.playHandoffErr
}
func (f *fakeBackend) LocalSubtitlePref(int64) (*scrape.SubtitlePref, error) {
	return f.subtitlePref, nil
}
func (f *fakeBackend) SaveLocalSubtitlePref(p scrape.SubtitlePref) error {
	f.subtitlePref = &p
	return nil
}
func (f *fakeBackend) LocalSeriesSubtitlePref(string) (*scrape.SeriesSubtitlePref, error) {
	return f.seriesPref, nil
}
func (f *fakeBackend) SaveLocalSeriesSubtitlePref(p scrape.SeriesSubtitlePref) error {
	f.seriesPref = &p
	return nil
}
func (f *fakeBackend) MountSubtitle(_ context.Context, path string) (ExternalSubtitle, error) {
	return ExternalSubtitle{Path: path, CachePath: "/cache/utf8.srt", Title: "Manual"}, nil
}
func (f *fakeBackend) MediaSources() ([]scrape.MediaSourceRow, error) {
	return []scrape.MediaSourceRow{{ID: 1, Kind: "webdav", Name: "NAS", Enabled: true}}, nil
}
func (f *fakeBackend) SaveMediaSource(row scrape.MediaSourceRow) (int64, error) {
	return 1, nil
}
func (f *fakeBackend) DeleteMediaSource(int64) error { return nil }
func (f *fakeBackend) TestMediaSource(context.Context, scrape.MediaSourceRow) error {
	return nil
}
func (f *fakeBackend) ImportExistingSources() (int, error)              { return 0, nil }
func (f *fakeBackend) TestMediaSourceByID(context.Context, int64) error { return nil }
func (f *fakeBackend) BrowseMediaSource(context.Context, int64, string) ([]source.Entry, error) {
	return []source.Entry{{Path: "/Movies", Name: "Movies", IsDir: true}}, nil
}
func (f *fakeBackend) SourceStreamToken(int64, string, int) (string, error) {
	if f.streamTokenErr != nil {
		return "", f.streamTokenErr
	}
	return "abc.def", nil
}
func (f *fakeBackend) ServeSourceStream(w http.ResponseWriter, r *http.Request, token string) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("stream:" + token))
}
func (f *fakeBackend) LocalPlaystate(command string, position float64) error {
	f.localCmd, f.localPos = command, position
	return f.localPlaystateErr
}
func (f *fakeBackend) LogTail(int) (string, error)    { return "line1\nline2", nil }
func (f *fakeBackend) LocalWatched(int64, bool) error { return nil }
func (f *fakeBackend) LocalClearProgress(id int64) error {
	f.clearProgID = id
	return f.clearProgErr
}
func (f *fakeBackend) LocalFavorite(int64, bool) error { return nil }
func (f *fakeBackend) DeleteLocalItem(id int64) error {
	f.deletedID = id
	return nil
}
func (f *fakeBackend) LocalItemImages(context.Context, int64) ([]string, []string, error) {
	return nil, nil, nil
}
func (f *fakeBackend) EditLocalItem(_ int64, meta scrape.ItemMetadata) error {
	f.editMeta = meta
	return nil
}
func (f *fakeBackend) SetLocalItemImages(int64, string, string) error { return nil }
func (f *fakeBackend) TraktStatus() TraktStatus                       { return f.traktStatus }
func (f *fakeBackend) TraktSaveSettings(string, string) error         { return f.traktSaveErr }
func (f *fakeBackend) TraktStartDevice() (*TraktDevice, error) {
	return &TraktDevice{}, nil
}
func (f *fakeBackend) TraktPollDevice(string) (TraktPoll, error) {
	return TraktPoll{}, nil
}
func (f *fakeBackend) TraktStartAuth() (*TraktAuthStart, error) {
	if f.traktStartErr != nil {
		return nil, f.traktStartErr
	}
	if f.traktStart == nil {
		return &TraktAuthStart{}, nil
	}
	return f.traktStart, nil
}
func (f *fakeBackend) TraktCompleteAuth(_ context.Context, code, state string) error {
	f.traktCallbackCode, f.traktCallbackState = code, state
	return f.traktCallbackErr
}
func (f *fakeBackend) TraktDisconnect() error {
	f.traktDisconnects++
	f.traktSyncReset++
	return nil
}
func (f *fakeBackend) TraktSyncSettings() traktsync.Settings {
	if !f.syncSettingsSet {
		return traktsync.DefaultSettings()
	}
	return f.syncSettings
}
func (f *fakeBackend) SaveTraktSyncSettings(s traktsync.Settings) error {
	f.syncSaveCalls++
	if f.syncSaveErr != nil {
		return f.syncSaveErr
	}
	f.syncSettings, f.syncSettingsSet = s, true
	return nil
}
func (f *fakeBackend) TraktSyncRun() error {
	f.syncRunCalls++
	return f.syncRunErr
}
func (f *fakeBackend) TraktSyncPreview(ctx context.Context) (*traktsync.Preview, error) {
	f.syncPreviewCtx = ctx
	if f.syncPreviewErr != nil {
		return nil, f.syncPreviewErr
	}
	if f.syncPreview == nil {
		return &traktsync.Preview{}, nil
	}
	return f.syncPreview, nil
}
func (f *fakeBackend) TraktConfirmInitialSync(context.Context) error {
	f.syncConfirmCalls++
	return f.syncConfirmErr
}
func (f *fakeBackend) TraktSyncConflicts() ([]traktsync.Conflict, error) {
	return f.syncConflicts, f.syncConflictsErr
}
func (f *fakeBackend) ResolveTraktSyncConflict(id int64, choice string) error {
	f.resolveConflictID, f.resolveConflict = id, choice
	return f.resolveConflictErr
}
func (f *fakeBackend) TraktBackfillCandidates() ([]traktsync.BackfillCandidate, error) {
	return f.backfillCandidates, f.backfillErr
}
func (f *fakeBackend) ResolveTraktBackfill(libraryID int64, seriesKey, choice string) error {
	f.resolveBackfillLib, f.resolveBackfillKey, f.resolveBackfill = libraryID, seriesKey, choice
	return f.resolveBackfillErr
}
func (f *fakeBackend) TraktHistory(context.Context, int, int, bool) ([]trakt.HistoryItem, error) {
	return f.traktHist, f.traktErr
}
func (f *fakeBackend) TraktRatings(context.Context, int, int, bool) ([]trakt.RatingItem, error) {
	return f.traktRates, f.traktErr
}
func (f *fakeBackend) AgentPlaybackEnabled() bool { return f.playbackOn }
func (f *fakeBackend) AgentIncludeAdult() bool    { return f.includeAdult }
func (f *fakeBackend) AgentStreamEnabled() bool   { return f.streamOn }
func (f *fakeBackend) AgentWatchlogEnabled() bool { return f.watchlogOn }

func (f *fakeBackend) ExternalWatchCreate(in agent.WatchlogInput) (*agent.WatchlogRecord, bool, error) {
	if f.watchRecs == nil {
		f.watchRecs = map[int64]agent.WatchlogRecord{}
	}
	if !in.Force {
		for _, w := range f.watchRecs {
			dateEq := w.WatchedAt == in.WatchedAt
			sameTMDB := in.TMDBID != 0 && w.TMDBID == in.TMDBID
			sameTitle := strings.EqualFold(w.Title, in.Title) &&
				(in.Year == 0 || w.Year == 0 || w.Year == in.Year)
			if dateEq && (sameTMDB || sameTitle) {
				cp := w
				return &cp, true, nil
			}
		}
	}
	f.watchNextID++
	kind := in.Kind
	if kind == "" {
		kind = "movie"
	}
	rec := agent.WatchlogRecord{
		ID: f.watchNextID, Title: in.Title, Year: in.Year, Kind: kind, TMDBID: in.TMDBID,
		WatchedAt: in.WatchedAt, Venue: in.Venue, VenueKind: in.VenueKind, Rating: in.Rating,
		Favorite: in.Favorite, Note: in.Note, IsAdult: in.IsAdult, MatchState: "unmatched",
		CreatedAt: 1, UpdatedAt: 1,
	}
	f.watchRecs[rec.ID] = rec
	cp := rec
	return &cp, false, nil
}

func (f *fakeBackend) ExternalWatchList(filter agent.WatchlogFilter) ([]agent.WatchlogRecord, int, error) {
	out := []agent.WatchlogRecord{}
	for _, w := range f.watchRecs {
		if w.IsAdult && !filter.IncludeAdult {
			continue
		}
		if filter.Query != "" && !strings.Contains(strings.ToLower(w.Title), strings.ToLower(filter.Query)) &&
			!strings.Contains(strings.ToLower(w.Note), strings.ToLower(filter.Query)) {
			continue
		}
		if filter.Year > 0 && w.Year != filter.Year {
			continue
		}
		if filter.VenueKind != "" && w.VenueKind != filter.VenueKind {
			continue
		}
		if filter.Favorite != nil && w.Favorite != *filter.Favorite {
			continue
		}
		if filter.From != "" && (w.WatchedAt == "" || w.WatchedAt < filter.From) {
			continue
		}
		if filter.To != "" && (w.WatchedAt == "" || w.WatchedAt > filter.To) {
			continue
		}
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool {
		switch filter.Sort {
		case "rating":
			return out[i].Rating > out[j].Rating
		case "added":
			return out[i].ID > out[j].ID
		default:
			return out[i].WatchedAt > out[j].WatchedAt
		}
	})
	total := len(out)
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > len(out) {
		offset = len(out)
	}
	out = out[offset:]
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, total, nil
}

func (f *fakeBackend) ExternalWatchUpdate(id int64, patch agent.WatchlogPatch, includeAdult bool) (*agent.WatchlogRecord, error) {
	w, ok := f.watchRecs[id]
	if !ok || (w.IsAdult && !includeAdult) {
		return nil, scrape.ErrExternalWatchNotFound
	}
	if patch.Title != nil {
		w.Title = *patch.Title
	}
	if patch.Year != nil {
		w.Year = *patch.Year
	}
	if patch.Kind != nil {
		w.Kind = *patch.Kind
	}
	if patch.TMDBID != nil {
		w.TMDBID = *patch.TMDBID
	}
	if patch.WatchedAt != nil {
		w.WatchedAt = *patch.WatchedAt
	}
	if patch.Venue != nil {
		w.Venue = *patch.Venue
	}
	if patch.VenueKind != nil {
		w.VenueKind = *patch.VenueKind
	}
	if patch.Rating != nil {
		w.Rating = *patch.Rating
	}
	if patch.Favorite != nil {
		w.Favorite = *patch.Favorite
	}
	if patch.Note != nil {
		w.Note = *patch.Note
	}
	if patch.IsAdult != nil {
		w.IsAdult = *patch.IsAdult
	}
	if patch.MatchState != nil {
		w.MatchState = *patch.MatchState
	}
	f.watchRecs[id] = w
	cp := w
	return &cp, nil
}

func (f *fakeBackend) ExternalWatchDelete(id int64) error {
	if _, ok := f.watchRecs[id]; !ok {
		return scrape.ErrExternalWatchNotFound
	}
	delete(f.watchRecs, id)
	return nil
}

func (f *fakeBackend) ExternalWatchLocalMatches(tmdbID int64, title string, year int, kind string) ([]int64, error) {
	if f.watchLocalMatch != nil {
		return f.watchLocalMatch(tmdbID, title, year, kind), nil
	}
	return nil, nil
}

func (f *fakeBackend) CinemaClips() ([]scrape.CinemaClip, error) {
	if f.cinemaClipErr != nil {
		return nil, f.cinemaClipErr
	}
	return f.cinemaClips, nil
}
func (f *fakeBackend) UpdateCinemaClipFlags(id int64, private, adult *bool) error {
	if f.cinemaClipErr != nil {
		return f.cinemaClipErr
	}
	f.cinemaClipUpdated = append(f.cinemaClipUpdated, id)
	f.cinemaClipFlags.private, f.cinemaClipFlags.adult = private, adult
	for i := range f.cinemaClips {
		if f.cinemaClips[i].ID == id {
			if private != nil {
				f.cinemaClips[i].Private = *private
			}
			if adult != nil {
				f.cinemaClips[i].Adult = *adult
			}
		}
	}
	return nil
}
func (f *fakeBackend) DeleteCinemaClip(id int64) error {
	if f.cinemaClipErr != nil {
		return f.cinemaClipErr
	}
	f.cinemaDeleted = id
	return nil
}
func (f *fakeBackend) RescanCinemaClips() error {
	if f.cinemaClipErr != nil {
		return f.cinemaClipErr
	}
	f.cinemaRescans++
	return nil
}
func (f *fakeBackend) AgentStreamConfig() config.AgentStreamConfig {
	return f.streamCfg
}

type streamIssueCall struct {
	ItemID int64
	Base   string
	IP     string
}

func (f *fakeBackend) IssueAgentStreamLink(itemID int64, base, ip string) (*agent.StreamLink, error) {
	f.issueCalls = append(f.issueCalls, streamIssueCall{ItemID: itemID, Base: base, IP: ip})
	if f.issueErr != nil {
		return nil, f.issueErr
	}
	base = strings.TrimRight(base, "/")
	reachable := "local_only"
	if pub := strings.TrimRight(strings.TrimSpace(f.streamCfg.PublicBaseURL), "/"); pub != "" && pub == base {
		reachable = "configured"
	} else if u, err := url.Parse(base); err == nil {
		switch h := strings.ToLower(u.Hostname()); {
		case h == "", h == "localhost", h == "::1", strings.HasPrefix(h, "127."):
		default:
			reachable = "lan"
		}
	}
	return &agent.StreamLink{
		Target:        "device",
		Item:          agent.Item{Source: "local", ID: strconv.FormatInt(itemID, 10), Kind: "movie", Title: "stream item"},
		StreamURL:     base + "/api/agent/stream/fake." + strconv.FormatInt(itemID, 10),
		Subtitles:     []agent.StreamSubtitle{},
		ExpiresAt:     time.Now().Add(15 * time.Minute).UTC(),
		DirectPlay:    true,
		ReachableFrom: reachable,
	}, nil
}

func (f *fakeBackend) ServeAgentStream(w http.ResponseWriter, r *http.Request, token string) {
	f.serveCalls = append(f.serveCalls, token)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("agent-stream:" + token))
}

func (f *fakeBackend) RevokeAgentStreams() error {
	f.revokeCalls++
	return f.revokeErr
}
func (f *fakeBackend) LocalNowPlaying() *playback.NowPlaying { return f.localNow }
func (f *fakeBackend) AgentSkillsEnabled() bool              { return f.skillsOn }
func (f *fakeBackend) OpenSettingsRoute(route string) error {
	f.openRoute = route
	return f.openErr
}
func (f *fakeBackend) AgentSkills() []agentskills.Status { return f.skills }
func (f *fakeBackend) InstallAgentSkill(id string) (agentskills.Status, error) {
	f.skillCalls = append(f.skillCalls, id)
	if f.skillErr != nil {
		return agentskills.Status{}, f.skillErr
	}
	return agentskills.Status{ID: id, Name: id, Detected: true, Installed: true}, nil
}
func (f *fakeBackend) ScrapeStatus() ScrapeStatus {
	return ScrapeStatus{AdultUnscraped: f.adultUnscraped}
}
func (f *fakeBackend) ScrapeStart(string) error { return nil }
func (f *fakeBackend) ScrapeCancel()            {}
func (f *fakeBackend) ScrapeSearch(context.Context, string, string) ([]ScrapeHit, error) {
	return nil, nil
}
func (f *fakeBackend) ScrapeArtwork() error                            { return nil }
func (f *fakeBackend) ScrapeRepair() error                             { return nil }
func (f *fakeBackend) ScrapeMatch(context.Context, int64, int64) error { return nil }
func (f *fakeBackend) ScrapeRefresh(context.Context, int64) error      { return nil }
func (f *fakeBackend) ManualAdultScrape(_ context.Context, ids []int64) (int, int, error) {
	f.adultScrapeIDs = append(f.adultScrapeIDs, append([]int64(nil), ids...))
	if f.adultScrapeErr != nil {
		return 0, 0, f.adultScrapeErr
	}
	return f.adultScrapeProcessed, f.adultScrapeFailed, nil
}
func (f *fakeBackend) SetLocalItemFlags(ids []int64, private, adult *bool) error {
	f.flagIDs = append([]int64(nil), ids...)
	f.flagPrivate, f.flagAdult = private, adult
	return f.flagErr
}
func (f *fakeBackend) Libraries() ([]scrape.Library, error) { return nil, nil }
func (f *fakeBackend) AddLibrary(string, string, string) (*scrape.Library, error) {
	return &scrape.Library{}, nil
}
func (f *fakeBackend) AddLibraryWithSource(string, string, string, int64) (*scrape.Library, error) {
	return &scrape.Library{}, nil
}
func (f *fakeBackend) UpdateLibrary(int64, string, string, string, bool) error { return nil }
func (f *fakeBackend) DeleteLibrary(int64) error                               { return nil }
func (f *fakeBackend) ScrapeSettings() ScrapeSettings                          { return ScrapeSettings{} }
func (f *fakeBackend) ScrapeSettingsKeySet() bool                              { return false }
func (f *fakeBackend) SaveScrapeSettings(ScrapeSettings) error                 { return nil }
func (f *fakeBackend) BrowseDirs(string) ([]DirEntry, error)                   { return nil, nil }
func (f *fakeBackend) EmbyServers() (EmbyServersStatus, error)                 { return EmbyServersStatus{}, nil }
func (f *fakeBackend) SaveEmbyServer(int64, EmbyServerInput) (int64, error)    { return 0, nil }
func (f *fakeBackend) DeleteEmbyServer(int64) error                            { return nil }
func (f *fakeBackend) ActivateEmbyServer(int64) error                          { return nil }
func (f *fakeBackend) SetCurrentEmbyServer(int64) error                        { return nil }
func (f *fakeBackend) EmbyServerImage(int64) ([]byte, string, error)           { return nil, "", nil }
func (f *fakeBackend) DiscoverEmbyServers(context.Context) ([]emby.DiscoveredServer, error) {
	return nil, nil
}
func (f *fakeBackend) TestEmbyServer(context.Context, int64, EmbyServerInput) (EmbyServerTestResult, error) {
	return EmbyServerTestResult{OK: true}, nil
}
func (f *fakeBackend) ClearConfigEmbyServer() error { return nil }
func (f *fakeBackend) SkipMarkers(context.Context, int64, string) (SkipMarkers, error) {
	return f.skipView, f.skipErr
}
func (f *fakeBackend) SaveSkipMarkers(_ context.Context, itemID int64, target string, in SkipMarkerInput) error {
	f.savedItemID, f.savedTarget, f.savedSkip = itemID, target, in
	return f.skipErr
}
func (f *fakeBackend) LocalSkip(kind string) error {
	f.localSkipV = kind
	return f.localSkipErr
}

var client *http.Client

// startTest starts a server and logs the shared test client in.
func startTest(t *testing.T) (*Server, *fakeBackend) {
	t.Helper()
	b := &fakeBackend{path: filepath.Join(t.TempDir(), "meowflix.yaml")}
	s, err := Start("127.0.0.1:0", b, NewAuth(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	jar, _ := cookiejar.New(nil)
	client = &http.Client{Jar: jar}
	if code, _ := do(t, "GET", s.LoginURL(), "", nil); code != 200 {
		t.Fatalf("login: %d", code)
	}
	return s, b
}

func do(t *testing.T, method, url, body string, hdr map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestGuard(t *testing.T) {
	s, b := startTest(t)
	api := s.URL() + "api/reload"
	json := map[string]string{"Content-Type": "application/json"}

	if code, _ := do(t, "GET", s.URL(), "", nil); code != 200 {
		t.Errorf("index: %d", code)
	}
	if code, _ := do(t, "GET", s.URL()+"api/status", "", map[string]string{"Host": "attacker.example"}); code != 403 {
		t.Errorf("foreign Host header: %d, want 403", code)
	}
	if code, _ := do(t, "POST", api, "{}", map[string]string{"Content-Type": "application/json", "Origin": "http://attacker.example"}); code != 403 {
		t.Errorf("cross-origin POST: %d, want 403", code)
	}
	if code, _ := do(t, "POST", api, "{}", map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"}); code != 403 {
		t.Errorf("cross-site POST: %d, want 403", code)
	}
	if code, _ := do(t, "POST", api, "{}", map[string]string{"Content-Type": "text/plain"}); code != 415 {
		t.Errorf("text/plain POST: %d, want 415", code)
	}
	if b.reloads.Load() != 0 {
		t.Fatal("rejected requests must not reach the backend")
	}
	if code, _ := do(t, "POST", api, "{}", json); code != 200 || b.reloads.Load() != 1 {
		t.Errorf("same-origin POST: %d reloads=%d", code, b.reloads.Load())
	}
}

func TestPutConfig(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	code, body := do(t, "PUT", s.URL()+"api/config", `{"server":{"enabled":true,"type":"emby","address":"ftp://x"}}`, hdr)
	if code != 422 || !strings.Contains(body, "server.address") {
		t.Fatalf("invalid config: %d %s", code, body)
	}
	if _, err := os.Stat(b.path); !os.IsNotExist(err) {
		t.Fatal("invalid config must not be written")
	}

	valid := `{"server":{"enabled":true,"type":"emby","address":"http://emby:8096","api_key":"k"},"players":{"default":"mpv"},
		"ui":{"enabled":true,"listen":"127.0.0.1:18096"},"update":{"enabled":true,"interval_hours":24},
		"agent":{"playback":{"enabled":true}}}`
	if code, body = do(t, "PUT", s.URL()+"api/config", valid, hdr); code != 200 {
		t.Fatalf("valid config: %d %s", code, body)
	}
	raw, err := os.ReadFile(b.path)
	if err != nil || !strings.Contains(string(raw), "address: http://emby:8096") {
		t.Fatalf("config not written: %v %s", err, raw)
	}
	if !strings.Contains(string(raw), "agent:") {
		t.Fatalf("agent section not written: %s", raw)
	}
	// A save that changes ui.listen answers first and reloads asynchronously.
	for deadline := time.Now().Add(2 * time.Second); b.reloads.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if b.reloads.Load() != 1 {
		t.Fatal("save should trigger a reload")
	}

	if code, _ = do(t, "PUT", s.URL()+"api/config/raw", `{"yaml":"server: [broken"}`, hdr); code != 422 {
		t.Fatalf("broken raw yaml: %d", code)
	}
}

// TestPutConfigKeepsOmittedSections: a page that posts only one section must
// not zero the others (a missing ui section used to disable the settings page
// itself).
func TestPutConfigKeepsOmittedSections(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	if code, body := do(t, "PUT", s.URL()+"api/config", `{"server":{"enabled":false},"ui":{"enabled":true,"listen":"127.0.0.1:18096","nav":"side"},"players":{"default":"mpv"}}`, hdr); code != 200 {
		t.Fatalf("initial save: %d %s", code, body)
	}
	if code, body := do(t, "PUT", s.URL()+"api/config", `{"players":{"default":"vlc"}}`, hdr); code != 200 {
		t.Fatalf("partial save: %d %s", code, body)
	}
	raw, err := os.ReadFile(b.path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "nav: side") || !strings.Contains(text, "enabled: true") {
		t.Fatalf("omitted ui section was rewritten:\n%s", text)
	}
	if !strings.Contains(text, "default: vlc") {
		t.Fatalf("posted section not saved:\n%s", text)
	}
}

// TestPutConfigRevisionConflict: a save based on an older file version is
// rejected instead of clobbering another window's changes.
func TestPutConfigRevisionConflict(t *testing.T) {
	s, _ := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	if code, body := do(t, "PUT", s.URL()+"api/config", `{"server":{"enabled":false},"players":{"default":"mpv"}}`, hdr); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	code, body := do(t, "PUT", s.URL()+"api/config",
		`{"players":{"default":"vlc"},"revision":"not-the-current-file"}`, hdr)
	if code != 409 {
		t.Fatalf("stale revision: %d %s, want 409", code, body)
	}
}

func TestTraktRoutes(t *testing.T) {
	s, _ := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	if code, body := do(t, "GET", s.URL()+"api/trakt/status", "", nil); code != 200 || !strings.Contains(body, "connected") {
		t.Fatalf("trakt status: %d %s", code, body)
	}
	if code, body := do(t, "POST", s.URL()+"api/trakt/device", "{}", hdr); code != 200 {
		t.Fatalf("trakt device: %d %s", code, body)
	}
	if code, _ := do(t, "POST", s.URL()+"api/trakt/device/poll", "{}", hdr); code != 400 {
		t.Fatalf("poll without device_code: %d, want 400", code)
	}
}

// TestLocalPlaystateRoute: the shell's transport controls are validated before
// reaching the player, and a valid command answers with the fresh status.
func TestLocalPlaystateRoute(t *testing.T) {
	s, _ := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	if code, body := do(t, "POST", s.URL()+"api/local/playstate", `{"command":"Fly"}`, hdr); code != 400 {
		t.Fatalf("unsupported command: %d %s", code, body)
	}
	for _, body := range []string{
		`{"command":"PlayPause"}`,
		`{"command":"Pause"}`,
		`{"command":"Resume"}`,
		`{"command":"Seek","position":42.5}`,
		`{"command":"Stop"}`,
	} {
		if code, resp := do(t, "POST", s.URL()+"api/local/playstate", body, hdr); code != 200 {
			t.Fatalf("%s: %d %s", body, code, resp)
		}
	}
}

// TestLocalFavoriteRoute: the favorite toggle is validated and answers with
// the new flag (the daemon publishes a library event for other shells).
func TestLocalFavoriteRoute(t *testing.T) {
	s, _ := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	if code, _ := do(t, "POST", s.URL()+"api/local/favorite", `{"id":0,"favorite":true}`, hdr); code != 400 {
		t.Fatalf("invalid id: %d, want 400", code)
	}
	code, body := do(t, "POST", s.URL()+"api/local/favorite", `{"id":7,"favorite":true}`, hdr)
	if code != 200 || !strings.Contains(body, `"favorite":true`) {
		t.Fatalf("favorite: %d %s", code, body)
	}
}

// TestLogTailRoute: the About page's log viewer gets the log text as JSON.
func TestLogTailRoute(t *testing.T) {
	s, _ := startTest(t)
	code, body := do(t, "GET", s.URL()+"api/log?lines=2", "", nil)
	if code != 200 {
		t.Fatalf("log tail: %d %s", code, body)
	}
	if !strings.Contains(body, `"text":"line1\nline2"`) {
		t.Fatalf("log tail body = %s", body)
	}
}

func TestStartRejectsNonLoopback(t *testing.T) {
	if _, err := Start("0.0.0.0:0", &fakeBackend{}, NewAuth(), slog.Default()); err == nil {
		t.Fatal("non-loopback listen should be refused")
	}
}

func TestPageRequiresLogin(t *testing.T) {
	s, b := startTest(t)
	anon := &http.Client{}
	get := func(c *http.Client, url string) int {
		resp, err := c.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := get(anon, s.URL()); code != 403 {
		t.Errorf("page without session: %d, want 403", code)
	}
	if code := get(anon, s.URL()+"api/config"); code != 401 {
		t.Errorf("api without session: %d, want 401", code)
	}
	if code := get(anon, s.URL()+"icons/classic.png"); code != 200 {
		t.Errorf("locked page assets should load: %d", code)
	}

	// A login link works exactly once.
	link := s.LoginURL()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	if code := get(c, link); code != 200 {
		t.Fatalf("first login: %d", code)
	}
	if code := get(c, s.URL()+"api/status"); code != 200 {
		t.Fatalf("api with session: %d", code)
	}
	if code := get(&http.Client{}, link); code != 403 {
		t.Errorf("reused ticket: %d, want 403", code)
	}
	if b.reloads.Load() != 0 {
		t.Fatal("unexpected backend call")
	}
}

func TestLaunchKey(t *testing.T) {
	auth := NewAuth()
	s, err := Start("127.0.0.1:0", &fakeBackend{}, auth, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	launch := func(key string) (int, string) {
		req, _ := http.NewRequest("POST", s.URL()+"api/launch", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(LaunchKeyHeader, key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, _ := launch("wrong"); code != 403 {
		t.Errorf("wrong key: %d, want 403", code)
	}
	code, body := launch(auth.Key())
	if code != 200 || !strings.Contains(body, "/login?t=") {
		t.Fatalf("launch: %d %s", code, body)
	}
}

func TestSafeFragment(t *testing.T) {
	for in, want := range map[string]string{
		"#/settings": "#/settings", "#/item/82827": "#/item/82827",
		"": "", "//evil.example": "", "https://evil.example": "", "#evil": "", "/x": "",
	} {
		if got := safeFragment(in); got != want {
			t.Errorf("safeFragment(%q) = %q, want %q", in, got, want)
		}
	}
}
