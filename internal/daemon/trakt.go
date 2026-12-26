package daemon

// Trakt integration: one-way sync from the local scraped library to Trakt.
// Playback scrobbles and explicit watched/unwatched changes are pushed; Emby
// casting is left to the server (its own Trakt plugin would otherwise double
// scrobble). Credentials and tokens live in the SQLite settings table.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

const (
	keyTraktClientID  = "trakt.client_id"
	keyTraktSecret    = "trakt.client_secret"
	keyTraktAccess    = "trakt.access_token"
	keyTraktRefresh   = "trakt.refresh_token"
	keyTraktExpires   = "trakt.expires_at"
	keyTraktAccountID = "trakt.account_id" // synced account identifier (meta)
)

// traktClient builds a client from the stored settings. The save callback
// persists refreshed tokens.
func (d *Daemon) traktClient(st *scrape.Store) *trakt.Client {
	if st == nil {
		return nil
	}
	kv, err := st.Settings()
	if err != nil {
		return nil
	}
	var expires time.Time
	if v := kv[keyTraktExpires]; v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			expires = time.Unix(n, 0)
		}
	}
	c := trakt.New(kv[keyTraktClientID], kv[keyTraktSecret], trakt.Tokens{
		AccessToken: kv[keyTraktAccess], RefreshToken: kv[keyTraktRefresh], ExpiresAt: expires,
	}, func(t trakt.Tokens) {
		err := st.SetSettings(map[string]string{
			keyTraktAccess:  t.AccessToken,
			keyTraktRefresh: t.RefreshToken,
			keyTraktExpires: strconv.FormatInt(t.ExpiresAt.Unix(), 10),
		})
		if err != nil {
			d.setTraktError(err)
		}
	})
	if d.traktAPIBase != "" {
		c.SetBase(d.traktAPIBase)
	}
	if d.traktAuthBase != "" {
		c.SetAuthBase(d.traktAuthBase)
	}
	if pf := d.traktProxyFunc(); pf != nil {
		c.SetProxy(pf)
	}
	return c
}

// traktProxyFunc follows scrape.proxy (default: OS system proxy) so Trakt
// requests use the same proxy as TMDB scraping. Loopback endpoints stay direct
// for local test servers.
func (d *Daemon) traktProxyFunc() func(*http.Request) (*url.URL, error) {
	sc := d.scrapeConfig()
	fn, err := scrape.NewProxyFunc(scrape.ProxyConfig{Mode: sc.Proxy.Mode, URL: sc.Proxy.URL})
	if err != nil {
		fn, err = scrape.NewProxyFunc(scrape.ProxyConfig{Mode: scrape.ProxyModeSystem})
		if err != nil {
			return nil
		}
	}
	return func(req *http.Request) (*url.URL, error) {
		host := req.URL.Hostname()
		if strings.EqualFold(host, "localhost") {
			return nil, nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil, nil
		}
		return fn(req)
	}
}

// traktOpContext returns a timeout context tied to the daemon plus a root
// canceled by cancelTraktOperations (disconnect / credential change).
func (d *Daemon) traktOpContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	d.traktOpMu.Lock()
	root := d.traktOpCtx
	if root == nil || root.Err() != nil {
		root, d.traktOpCancel = context.WithCancel(d.syncBaseContext())
		d.traktOpCtx = root
	}
	d.traktOpMu.Unlock()
	if parent == nil {
		parent = d.syncBaseContext()
	}
	if timeout <= 0 {
		timeout = traktSyncRunTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	stop := context.AfterFunc(root, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

// cancelTraktOperations aborts every in-flight Trakt operation and resets the
// root so the next operation starts fresh.
func (d *Daemon) cancelTraktOperations() {
	d.traktOpMu.Lock()
	cancel := d.traktOpCancel
	d.traktOpCtx = nil
	d.traktOpCancel = nil
	d.traktOpMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// TraktStatus implements ui.Backend.
func (d *Daemon) TraktStatus() ui.TraktStatus {
	st := d.local.Load()
	if st == nil {
		return ui.TraktStatus{}
	}
	kv, _ := st.Settings()
	d.traktMu.Lock()
	lastErr := d.traktErr
	dev := d.traktDevice
	d.traktMu.Unlock()
	cid, sec := kv[keyTraktClientID], kv[keyTraktSecret]
	builtin := strings.TrimSpace(trakt.DefaultClientID) != ""
	status := ui.TraktStatus{
		Configured:       trakt.ResolveClientID(cid) != "",
		Connected:        kv[keyTraktAccess] != "",
		ClientID:         cid,
		ClientSecretSet:  sec != "",
		BuiltinAvailable: builtin,
		UsingBuiltin:     strings.TrimSpace(cid) == "" && builtin,
		RedirectURI:      trakt.DefaultRedirectURI,
		Error:            lastErr,
	}
	if dev != nil {
		status.DeviceCode = dev.DeviceCode
		status.UserCode = dev.UserCode
		status.VerificationURL = dev.VerificationURL
	}
	status.Sync = d.traktSyncSummary(st)
	return status
}

// TraktSaveSettings stores the Trakt application credentials. An empty
// clientID selects the built-in application when one is available; the Client
// Secret is optional (PKCE needs none). Changing the credentials drops the
// tokens and any pending authorization.
func (d *Daemon) TraktSaveSettings(clientID, clientSecret string) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	kv, err := st.Settings()
	if err != nil {
		return err
	}
	clientID = strings.TrimSpace(clientID)
	clientSecret = strings.TrimSpace(clientSecret)
	oldID, oldSecret := kv[keyTraktClientID], kv[keyTraktSecret]
	if clientID == "" && strings.TrimSpace(trakt.DefaultClientID) == "" {
		return i18n.Errorf(i18n.KeyTraktMissingCredentials)
	}
	// A blank secret keeps the saved one for the same Client ID (the secret
	// field is never pre-filled), but never carries over to a different app.
	if clientSecret == "" && clientID == oldID {
		clientSecret = oldSecret
	}
	updates := map[string]string{keyTraktClientID: clientID, keyTraktSecret: clientSecret}
	credentialsChanged := clientID != oldID || clientSecret != oldSecret
	if credentialsChanged {
		updates[keyTraktAccess] = ""
		updates[keyTraktRefresh] = ""
		updates[keyTraktExpires] = ""
		updates[keyTraktAccountID] = ""
		d.traktMu.Lock()
		d.traktDevice = nil  // a pending challenge used the old client
		d.traktPending = nil // a pending PKCE authorization used the old client
		d.traktMu.Unlock()
	}
	if err := st.SetSettings(updates); err != nil {
		return err
	}
	if credentialsChanged {
		// Dropping the tokens also drops sync state: a new app/account starts
		// again from the first-sync preview (design §6.8).
		if err := d.resetTraktSyncState(st); err != nil {
			return err
		}
		d.configureTraktSync()
	}
	d.publishTrakt()
	return nil
}

// TraktStartDevice begins the OAuth device flow with the saved credentials.
func (d *Daemon) TraktStartDevice() (*ui.TraktDevice, error) {
	c := d.traktClient(d.local.Load())
	if c == nil || !c.Configured() {
		return nil, i18n.Errorf(i18n.KeyTraktSaveCredentials)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	code, err := c.StartDevice(ctx)
	if err != nil {
		d.setTraktError(err)
		return nil, err
	}
	d.traktMu.Lock()
	d.traktDevice = code
	d.traktErr = ""
	d.traktMu.Unlock()
	d.publishTrakt()
	// Keep polling here: the shell only waits for `trakt` events, so closing
	// the settings page does not abandon a half-finished authorization.
	d.safeGo("trakt device authorization", func() { d.pollTraktDevice(c, *code) })
	return &ui.TraktDevice{
		DeviceCode: code.DeviceCode, UserCode: code.UserCode,
		VerificationURL: code.VerificationURL, ExpiresIn: code.ExpiresIn, Interval: code.Interval,
	}, nil
}

// pollTraktDevice waits for the user to approve the device code and publishes
// each outcome. Trakt's device endpoint rejects polls, so the interval comes
// from the challenge and backs off on slow_down.
func (d *Daemon) pollTraktDevice(c *trakt.Client, code trakt.DeviceCode) {
	interval := time.Duration(code.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	var deadline time.Time
	if code.ExpiresIn > 0 {
		deadline = time.Now().Add(time.Duration(code.ExpiresIn) * time.Second)
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		ctx := d.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			d.finishTraktDevice(errors.New("trakt: the device code expired; start again"))
			return
		}
		pollCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		status, err := c.PollDevice(pollCtx, code.DeviceCode)
		cancel()
		if err != nil {
			d.finishTraktDevice(err)
			return
		}
		switch status {
		case "connected":
			d.finishTraktDevice(nil)
			return
		case "slow_down":
			interval += 2 * time.Second
		case "authorization_pending":
		default:
			d.finishTraktDevice(fmt.Errorf("trakt: authorization failed (%s)", status))
			return
		}
		timer.Reset(interval)
	}
}

func (d *Daemon) finishTraktDevice(err error) {
	d.traktMu.Lock()
	d.traktDevice = nil
	if err != nil {
		d.traktErr = err.Error()
	} else {
		d.traktErr = ""
	}
	d.traktMu.Unlock()
	if err == nil {
		d.reconnectTraktSync()
	}
	d.publishTrakt()
}

// TraktPollDevice checks whether the user approved the device code.
func (d *Daemon) TraktPollDevice(deviceCode string) (ui.TraktPoll, error) {
	c := d.traktClient(d.local.Load())
	if c == nil {
		return ui.TraktPoll{}, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	status, err := c.PollDevice(ctx, deviceCode)
	if err != nil {
		d.setTraktError(err)
		return ui.TraktPoll{}, err
	}
	if status == "connected" {
		d.clearTraktError()
		d.reconnectTraktSync()
	}
	// The shell no longer polls: it waits for this event instead.
	d.publishTrakt()
	return ui.TraktPoll{Status: status}, nil
}

// TraktDisconnect forgets the tokens and synced account metadata but keeps
// the application credentials.
func (d *Daemon) TraktDisconnect() error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	d.stopScrobble()
	d.cancelTraktOperations()
	clearErr := st.SetSettings(map[string]string{
		keyTraktAccess: "", keyTraktRefresh: "", keyTraktExpires: "",
		keyTraktAccountID: "",
	})
	// Disconnect stops the scheduler and clears all sync metadata (outbox,
	// conflicts, baselines, backfill) while keeping local media and ratings.
	var resetErr error
	if clearErr == nil {
		resetErr = d.resetTraktSyncState(st)
	}
	// Always clear in-memory auth state and publish the disconnected status,
	// even when clearing sync metadata failed, so the settings page never
	// stays stuck on "connected".
	d.traktMu.Lock()
	d.traktDevice = nil
	d.traktPending = nil
	d.traktPlaybackEcho = nil
	d.traktPlaybackEchoActive = ""
	d.traktMu.Unlock()
	d.configureTraktSync()
	d.publishTrakt()
	if clearErr != nil {
		return clearErr
	}
	return resetErr
}

func (d *Daemon) setTraktError(err error) {
	if err == nil {
		return
	}
	d.traktMu.Lock()
	d.traktErr = err.Error()
	d.traktMu.Unlock()
}

func (d *Daemon) clearTraktError() {
	d.traktMu.Lock()
	d.traktErr = ""
	d.traktMu.Unlock()
}

// traktMediaFor maps a local item to the movie/episode Trakt scrobbles.
// Private items never map, so they cannot be scrobbled or checked in.
func (d *Daemon) traktMediaFor(st *scrape.Store, it *scrape.Item) (trakt.Media, bool) {
	if hiddenFromTrakt(it) {
		return trakt.Media{}, false
	}
	switch it.Kind {
	case scrape.KindMovie:
		if it.TMDBID > 0 {
			return trakt.Media{MovieTMDB: it.TMDBID}, true
		}
	case scrape.KindEpisode:
		if it.SeriesKey == "" || it.Season < 0 || it.Episode <= 0 {
			return trakt.Media{}, false
		}
		ser, err := st.ItemByKey(scrape.KindSeries, it.SeriesKey)
		if err != nil || ser == nil || ser.TMDBID == 0 || hiddenFromTrakt(ser) {
			return trakt.Media{}, false
		}
		return trakt.Media{ShowTMDB: ser.TMDBID, Season: it.Season, Episode: it.Episode}, true
	}
	return trakt.Media{}, false
}

// traktHistoryFor maps an item to a watched-history update. Private items are
// skipped.
func (d *Daemon) traktHistoryFor(st *scrape.Store, it *scrape.Item) (trakt.History, bool) {
	if hiddenFromTrakt(it) {
		return trakt.History{}, false
	}
	switch it.Kind {
	case scrape.KindMovie:
		if it.TMDBID > 0 {
			return trakt.History{Movies: []int64{it.TMDBID}}, true
		}
	case scrape.KindSeries:
		if it.TMDBID > 0 {
			return trakt.History{Shows: []trakt.Show{{TMDB: it.TMDBID}}}, true
		}
	case scrape.KindEpisode:
		media, ok := d.traktMediaFor(st, it)
		if !ok {
			return trakt.History{}, false
		}
		return trakt.History{Shows: []trakt.Show{{
			TMDB: media.ShowTMDB,
			Seasons: []trakt.Season{{
				Number: media.Season, Episodes: []int{media.Episode},
			}},
		}}}, true
	}
	return trakt.History{}, false
}

// traktPushWatched sends an explicit watched/unwatched change to Trakt. Once
// two-way sync owns writes (enabled and first sync confirmed) the sync engine
// pushes through its outbox instead.
func (d *Daemon) traktPushWatched(st *scrape.Store, it *scrape.Item, watched bool) {
	if st == nil || hiddenFromTrakt(it) {
		return
	}
	if d.syncOwnsWrites(st) {
		return
	}
	c := d.traktClient(st)
	if c == nil || !c.Connected() {
		return
	}
	h, ok := d.traktHistoryFor(st, it)
	if !ok {
		return
	}
	d.safeGo("trakt history", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var err error
		if watched {
			err = c.AddHistory(ctx, h)
		} else {
			err = c.RemoveHistory(ctx, h)
		}
		if err != nil {
			d.setTraktError(err)
			d.log.Warn("trakt history update failed", slog.String("err", err.Error()))
			return
		}
		d.clearTraktError()
	})
}

// traktScrobble reports one playback session to Trakt: a start when playback
// begins and a stop with the final position when it ends.
type traktScrobble struct {
	client *trakt.Client
	media  trakt.Media
	log    *slog.Logger
	d      *Daemon

	updates  chan [2]float64
	stopCh   chan struct{}
	stopOnce sync.Once

	mu      sync.Mutex
	pos     float64
	dur     float64
	started bool
}

func (d *Daemon) startTraktScrobble(st *scrape.Store, it *scrape.Item, startSec float64) *traktScrobble {
	// Private items are never reported to Trakt.
	if st == nil || hiddenFromTrakt(it) {
		return nil
	}
	// Once two-way sync owns Trakt writes (enabled and first sync confirmed),
	// the legacy real-time start/stop scrobble would bypass its outbox,
	// conflict policies and baseline. Before confirmation it keeps working.
	if d.syncOwnsWrites(st) {
		return nil
	}
	c := d.traktClient(st)
	if c == nil || !c.Connected() {
		return nil
	}
	media, ok := d.traktMediaFor(st, it)
	if !ok {
		return nil
	}
	s := &traktScrobble{
		client: c, media: media, log: d.log, d: d,
		pos: startSec, updates: make(chan [2]float64, 8), stopCh: make(chan struct{}),
	}
	go s.loop()
	return s
}

func (s *traktScrobble) progress(pos, dur float64) {
	select {
	case s.updates <- [2]float64{pos, dur}:
	default:
	}
	if dur > 0 && pos >= dur-1 {
		s.finish()
	}
}

func (s *traktScrobble) finish() {
	s.stopOnce.Do(func() { close(s.stopCh) })
}

func (s *traktScrobble) loop() {
	for {
		select {
		case <-s.stopCh:
			s.report("stop")
			return
		default:
		}
		select {
		case u := <-s.updates:
			s.mu.Lock()
			s.pos, s.dur = u[0], u[1]
			first := !s.started
			s.started = true
			s.mu.Unlock()
			if first {
				s.report("start")
			}
		case <-s.stopCh:
			s.report("stop")
			return
		}
	}
}

func (s *traktScrobble) report(action string) {
	s.mu.Lock()
	progress := 0.1
	if s.dur > 0 {
		progress = s.pos / s.dur * 100
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := s.client.Scrobble(ctx, s.media, action, progress); err != nil {
		s.d.setTraktError(err)
		s.log.Warn("trakt scrobble failed", slog.String("action", action), slog.String("err", err.Error()))
		return
	}
	s.d.clearTraktError()
}

// setScrobble replaces the current playback's scrobbler (stopping the old).
func (d *Daemon) setScrobble(s *traktScrobble) {
	d.traktMu.Lock()
	old := d.traktCurrent
	d.traktCurrent = s
	d.traktMu.Unlock()
	if old != nil {
		old.finish()
	}
}

// stopScrobble ends the current scrobble session, if any.
func (d *Daemon) stopScrobble() {
	d.traktMu.Lock()
	s := d.traktCurrent
	d.traktCurrent = nil
	d.traktMu.Unlock()
	if s != nil {
		s.finish()
	}
	d.stopPresence()
}
