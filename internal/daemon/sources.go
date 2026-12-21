package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
)

var daemonSourceBridge = source.NewBridge(nil)

func (d *Daemon) MediaSources() ([]scrape.MediaSourceRow, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.MediaSources()
}

func (d *Daemon) SaveMediaSource(row scrape.MediaSourceRow) (int64, error) {
	st := d.local.Load()
	if st == nil {
		return 0, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.SaveMediaSource(row)
}

func (d *Daemon) DeleteMediaSource(id int64) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.DeleteMediaSource(id)
}

func sourceFromRow(row scrape.MediaSourceRow) (source.Source, error) {
	var cfg source.Config
	if row.ConfigJSON != "" {
		if err := json.Unmarshal([]byte(row.ConfigJSON), &cfg); err != nil {
			return nil, fmt.Errorf("invalid source config: %w", err)
		}
	}
	if row.SecretJSON != "" && row.SecretJSON != "{}" {
		var secret map[string]string
		if err := json.Unmarshal([]byte(row.SecretJSON), &secret); err == nil {
			if v := secret["password"]; v != "" {
				cfg.Password = v
			}
			if v := secret["token"]; v != "" {
				cfg.Token = v
			}
		}
	}
	if cfg.Kind == "" {
		cfg.Kind = row.Kind
	}
	return source.New(cfg)
}

func (d *Daemon) TestMediaSource(ctx context.Context, row scrape.MediaSourceRow) error {
	// Editing forms cannot read back masked secrets; when testing an existing
	// source without re-entering its password/token, borrow the stored one.
	if row.ID > 0 && (row.SecretJSON == "" || row.SecretJSON == "{}") {
		if st := d.local.Load(); st != nil {
			if existing, _ := st.MediaSource(row.ID); existing != nil {
				row.SecretJSON = existing.SecretJSON
			}
		}
	}
	src, err := sourceFromRow(row)
	if err != nil {
		return err
	}
	return src.Test(ctx)
}

func (d *Daemon) sourceByID(id int64) (source.Source, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	row, err := st.MediaSource(id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, fmt.Errorf("source %d not found", id)
	}
	return sourceFromRow(*row)
}

func (d *Daemon) TestMediaSourceByID(ctx context.Context, id int64) error {
	src, err := d.sourceByID(id)
	if err != nil {
		return err
	}
	return src.Test(ctx)
}

func (d *Daemon) BrowseMediaSource(ctx context.Context, id int64, path string) ([]source.Entry, error) {
	src, err := d.sourceByID(id)
	if err != nil {
		return nil, err
	}
	if path == "" {
		path = "/"
	}
	return src.ReadDir(ctx, path)
}

func (d *Daemon) SourceStreamToken(id int64, path string, ttlSeconds int) (string, error) {
	if _, err := d.sourceByID(id); err != nil {
		return "", err
	}
	// Locked private library: refuse new tokens for private items' files.
	// Tokens already signed stay valid until their TTL (Bridge.Verify/Serve
	// never consult the lock), so playback in progress is not interrupted.
	if !d.PrivateUnlocked() {
		priv, err := d.sourcePathPrivate(id, path)
		if err != nil {
			return "", err
		}
		if priv {
			return "", fmt.Errorf("private_locked: %w", private.ErrLocked)
		}
	}
	ttl := time.Duration(ttlSeconds) * time.Second
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	return daemonSourceBridge.Sign(id, path, ttl)
}

func (d *Daemon) ServeSourceStream(w http.ResponseWriter, r *http.Request, token string) {
	daemonSourceBridge.Serve(w, r, token, func(id int64) (source.Source, error) {
		st := d.local.Load()
		if st == nil {
			return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
		}
		row, err := st.MediaSource(id)
		if err != nil || row == nil {
			return nil, fmt.Errorf("source %d not found", id)
		}
		return sourceFromRow(*row)
	})
}

// ImportExistingSources turns an existing config-level OpenList (host+token)
// into a managed media source so users do not configure it twice.
func (d *Daemon) ImportExistingSources() (int, error) {
	cfg := d.config()
	if cfg == nil || strings.TrimSpace(cfg.Openlist.Host) == "" {
		return 0, nil
	}
	st := d.local.Load()
	if st == nil {
		return 0, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	host := strings.TrimRight(strings.TrimSpace(cfg.Openlist.Host), "/")
	rows, err := st.MediaSources()
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		if row.Kind != "openlist" {
			continue
		}
		var existing source.Config
		if json.Unmarshal([]byte(row.ConfigJSON), &existing) == nil && strings.TrimRight(strings.TrimSpace(existing.URL), "/") == host {
			return 0, nil
		}
	}
	cfgJSON, _ := json.Marshal(map[string]any{
		"kind":            "openlist",
		"url":             host,
		"root":            "/",
		"skip_tls_verify": false,
	})
	secret := "{}"
	if cfg.Openlist.Token != "" {
		raw, _ := json.Marshal(map[string]string{"token": cfg.Openlist.Token})
		secret = string(raw)
	}
	if _, err := st.SaveMediaSource(scrape.MediaSourceRow{
		Kind: "openlist", Name: "OpenList", ConfigJSON: string(cfgJSON),
		SecretJSON: secret, Enabled: true,
	}); err != nil {
		return 0, err
	}
	return 1, nil
}

// DiscoverSources scans the local network for SMB/WebDAV/OpenList advertisers
// (mDNS) and UPnP media servers (SSDP).
func (d *Daemon) DiscoverSources(ctx context.Context) ([]source.Discovered, error) {
	return source.DiscoverLAN(ctx, 2*time.Second), nil
}
