package daemon

// Trakt PKCE authorization: the daemon builds an authorization URL whose
// state carries the local loopback callback target, keeps the code verifier
// in memory only, and completes the token exchange when the Cloudflare Worker
// redirects the browser back to /oauth/trakt/callback on this machine.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

const traktAuthTTL = 10 * time.Minute

// pendingAuth is the single in-flight PKCE authorization. It is kept in memory
// only (the verifier never leaves the daemon) and is single-use / time-limited.
type pendingAuth struct {
	verifier string
	state    string
	clientID string
	expires  time.Time
}

func (p *pendingAuth) expired(now time.Time) bool {
	return !now.Before(p.expires)
}

// TraktStartAuth begins the PKCE authorization flow.
func (d *Daemon) TraktStartAuth() (*ui.TraktAuthStart, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	c := d.traktClient(st)
	if c == nil || !c.Configured() {
		return nil, i18n.Errorf(i18n.KeyTraktSaveCredentials)
	}
	host, port, err := d.traktLoopback()
	if err != nil {
		return nil, err
	}
	verifier, challenge, err := trakt.NewPKCE()
	if err != nil {
		return nil, err
	}
	nonce, err := newAuthNonce()
	if err != nil {
		return nil, err
	}
	rawState, err := json.Marshal(struct {
		N string `json:"n"`
		H string `json:"h"`
		P int    `json:"p"`
	}{N: nonce, H: host, P: port})
	if err != nil {
		return nil, fmt.Errorf("trakt: encode state: %w", err)
	}
	state := base64.RawURLEncoding.EncodeToString(rawState)
	clientID := c.ClientID()
	pending := &pendingAuth{
		verifier: verifier,
		state:    state,
		clientID: clientID,
		expires:  time.Now().Add(traktAuthTTL),
	}
	d.traktMu.Lock()
	d.traktPending = pending // a new start replaces any old pending authorization
	d.traktErr = ""
	d.traktMu.Unlock()
	d.publishTrakt()
	return &ui.TraktAuthStart{
		URL:         trakt.AuthorizationURL(clientID, trakt.DefaultRedirectURI, state, challenge),
		RedirectURI: trakt.DefaultRedirectURI,
	}, nil
}

func newAuthNonce() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("trakt: generate state nonce: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// traktLoopback returns the loopback host and port of the settings server that
// the Cloudflare Worker should redirect the browser back to. Only the three
// host forms accepted by the Worker are allowed.
func (d *Daemon) traktLoopback() (string, int, error) {
	listen := config.DefaultUIListen
	if cfg := d.config(); cfg != nil && strings.TrimSpace(cfg.UI.Listen) != "" {
		listen = strings.TrimSpace(cfg.UI.Listen)
	}
	host, portStr, err := net.SplitHostPort(listen)
	if err != nil {
		return "", 0, fmt.Errorf("trakt: invalid ui.listen %q: %w", listen, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("trakt: invalid ui.listen port in %q", listen)
	}
	host = strings.Trim(host, "[]")
	switch host {
	case "", "127.0.0.1":
		host = "127.0.0.1"
	case "localhost", "::1":
		// accepted as-is
	default:
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return "", 0, fmt.Errorf("trakt: ui.listen %q is not a loopback address", listen)
		}
		return "", 0, fmt.Errorf("trakt: ui.listen host %q is not supported by the callback Worker", listen)
	}
	return host, port, nil
}

// TraktAuthCallback completes the PKCE flow: validates the state against the
// pending authorization, exchanges the code for tokens, stores them, fetches
// the account id and publishes the trakt event.
func (d *Daemon) TraktAuthCallback(ctx context.Context, code, state string) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	code = strings.TrimSpace(code)
	state = strings.TrimSpace(state)
	if code == "" || state == "" {
		return errors.New("trakt: missing authorization code or state")
	}
	d.traktMu.Lock()
	p := d.traktPending
	if p == nil {
		d.traktMu.Unlock()
		return errors.New("trakt: no pending authorization; connect Trakt again")
	}
	if state != p.state {
		d.traktMu.Unlock()
		return errors.New("trakt: authorization state mismatch; connect Trakt again")
	}
	if p.expired(time.Now()) {
		d.traktPending = nil
		d.traktMu.Unlock()
		return errors.New("trakt: authorization expired; connect Trakt again")
	}
	d.traktPending = nil // single use: clear before any network call
	verifier, clientID := p.verifier, p.clientID
	d.traktMu.Unlock()

	c := d.traktClient(st)
	if c == nil || !c.Configured() {
		return i18n.Errorf(i18n.KeyTraktSaveCredentials)
	}
	if clientID != "" && c.ClientID() != clientID {
		return errors.New("trakt: application credentials changed; connect Trakt again")
	}
	// The authorization code is single-use; a dropped browser connection
	// should not abort the token exchange halfway through.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := c.ExchangeCode(ctx, code, verifier, trakt.DefaultRedirectURI); err != nil {
		d.setTraktError(err)
		if d.log != nil {
			d.log.Warn("trakt token exchange failed", slog.String("err", err.Error()))
		}
		d.publishTrakt()
		return err
	}
	d.clearTraktError()
	d.fetchTraktAccountID(ctx, st, c)
	d.reconnectTraktSync()
	d.publishTrakt()
	return nil
}

// TraktCompleteAuth implements ui.Backend for the loopback callback route.
func (d *Daemon) TraktCompleteAuth(ctx context.Context, code, state string) error {
	return d.TraktAuthCallback(ctx, code, state)
}

// fetchTraktAccountID records which Trakt account is connected. Authorizing a
// different account than the previously stored one resets all local sync state
// (baseline, outbox, conflicts, backfill) and clears first_sync_done before
// storing the new id, so the old account's state can never be applied to the
// new account. Reauthorizing the same account keeps the sync state. A failure
// is logged but does not undo an otherwise successful authorization.
func (d *Daemon) fetchTraktAccountID(ctx context.Context, st *scrape.Store, c *trakt.Client) {
	id, err := c.AccountID(ctx)
	if err != nil {
		if d.log != nil {
			d.log.Warn("trakt account lookup failed", slog.String("err", err.Error()))
		}
		return
	}
	if id == "" {
		return
	}
	kv, err := st.Settings()
	if err != nil {
		if d.log != nil {
			d.log.Warn("read trakt account id failed", slog.String("err", err.Error()))
		}
		return
	}
	if prev := kv[keyTraktAccountID]; prev != "" && prev != id {
		if err := d.resetTraktSyncState(st); err != nil {
			if d.log != nil {
				d.log.Warn("reset sync state for new account failed", slog.String("err", err.Error()))
			}
			return
		}
		if err := st.SetSyncMeta(metaFirstSyncDone, "0"); err != nil && d.log != nil {
			d.log.Warn("reset first_sync_done for new account failed", slog.String("err", err.Error()))
		}
	}
	if err := st.SetSettings(map[string]string{keyTraktAccountID: id}); err != nil {
		if d.log != nil {
			d.log.Warn("store trakt account id failed", slog.String("err", err.Error()))
		}
	}
}
