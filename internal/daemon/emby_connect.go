package daemon

// Local-network discovery and connection tests for Emby/Jellyfin servers.

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver/emby"
)

// DiscoverEmbyServers searches the local network for Emby and Jellyfin
// servers. It always returns the list it found (possibly empty) and reports
// probe failures by simply omitting unreachable candidates.
func (d *Daemon) DiscoverEmbyServers(ctx context.Context) ([]emby.DiscoveredServer, error) {
	return emby.Discover(ctx, 2*time.Second), nil
}

// TestEmbyServer checks the address is an Emby/Jellyfin server and that the
// supplied credentials (or stored ones for a saved/config server) can sign
// in. When no username/API key is given it looks for a password-free user on
// the server and signs in with that username.
func (d *Daemon) TestEmbyServer(ctx context.Context, id int64, in ui.EmbyServerInput) (ui.EmbyServerTestResult, error) {
	var out ui.EmbyServerTestResult
	in.Type = strings.TrimSpace(in.Type)
	in.Address = strings.TrimSpace(in.Address)
	in.Username = strings.TrimSpace(in.Username)
	in.DeviceName = strings.TrimSpace(in.DeviceName)
	if in.Address == "" || (!strings.HasPrefix(in.Address, "http://") && !strings.HasPrefix(in.Address, "https://")) {
		return out, i18n.Errorf(i18n.KeyLibraryBadServerURL)
	}
	if in.Type != "" && in.Type != "emby" && in.Type != "jellyfin" {
		return out, i18n.Errorf(i18n.KeyLibraryBadServerType)
	}
	address := strings.TrimRight(in.Address, "/")

	password, apiKey, username := in.Password, in.APIKey, in.Username
	if password == "" && apiKey == "" && username == "" {
		if id > 0 {
			if st := d.local.Load(); st != nil {
				if srv, err := st.EmbyServerByID(id); err == nil && srv != nil {
					username, password, apiKey = srv.Username, srv.Password, srv.APIKey
				}
			}
		} else if in.KeepSecrets {
			if srv, ok := d.configFileServer(); ok {
				username, password, apiKey = srv.Username, srv.Password, srv.APIKey
			}
		}
	}
	// An edited saved/config server with only the password left blank keeps
	// its stored secret pair; the username may have been typed.
	if password == "" && apiKey == "" && in.Password == "" && in.APIKey == "" && username != "" {
		if id > 0 {
			if st := d.local.Load(); st != nil {
				if srv, err := st.EmbyServerByID(id); err == nil && srv != nil && srv.Username == username {
					password, apiKey = srv.Password, srv.APIKey
				}
			}
		} else if in.KeepSecrets {
			if srv, ok := d.configFileServer(); ok && srv.Username == username {
				password, apiKey = srv.Password, srv.APIKey
			}
		}
	}

	probe, err := emby.ProbeServer(ctx, address, in.SkipTLSVerify)
	if err != nil {
		return out, i18n.Errorf(i18n.KeyLibraryServerUnreachable)
	}
	if in.Type == "" && probe.Type != "" {
		in.Type = probe.Type
	}
	if in.Type == "" {
		in.Type = "emby"
	}
	if apiKey == "" && username == "" {
		if probe.NoAuthUser == "" {
			return out, i18n.Errorf(i18n.KeyLibraryServerNeedsAuth)
		}
		username = probe.NoAuthUser
		password = ""
	}
	if apiKey == "" && username == "" {
		return out, i18n.Errorf(i18n.KeyLibraryServerUserRequired)
	}

	hc := &http.Client{Timeout: 8 * time.Second}
	if in.SkipTLSVerify {
		tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // opt-in per server
		hc.Transport = tr
	}
	if apiKey == "" {
		client := emby.New(emby.Options{
			Address: address, Username: username, Password: password,
			DeviceName: in.DeviceName, DeviceID: "meowflix-server-test",
			Flavor: flavorFor(in.Type), SkipTLSVerify: in.SkipTLSVerify, HTTPClient: hc,
		})
		if err := client.Authenticate(ctx); err != nil {
			return out, i18n.Errorf(i18n.KeyLibraryServerLoginFailed)
		}
	} else if err := verifyAPIKey(ctx, hc, address, apiKey); err != nil {
		return out, i18n.Errorf(i18n.KeyLibraryServerLoginFailed)
	}
	out = ui.EmbyServerTestResult{OK: true, Name: probe.Name, Type: in.Type, Username: username}
	return out, nil
}

func flavorFor(typ string) emby.Flavor {
	if typ == "jellyfin" {
		return emby.FlavorJellyfin
	}
	return emby.FlavorEmby
}

func verifyAPIKey(ctx context.Context, hc *http.Client, address, apiKey string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/System/Info", nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Emby-Token", apiKey)
	req.Header.Set("User-Agent", "MeowFlix")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("api key check: status %d", resp.StatusCode)
	}
	return nil
}

// ClearConfigEmbyServer removes the config-file server's connection fields.
// The casting plugin is switched off at the same time, otherwise the config
// would be invalid (enabled without an address). When saved servers exist and
// the config server was the default, the first saved server is promoted so
// there is still a usable default.
func (d *Daemon) ClearConfigEmbyServer() error {
	if st := d.local.Load(); st != nil {
		if list, err := st.EmbyServers(); err == nil && len(list) > 0 {
			if active, _ := st.ActiveEmbyServerID(); active == 0 {
				next := list[0]
				if err := d.applyServerToConfig(&next); err != nil {
					return err
				}
				if err := st.SetActiveEmbyServerID(next.ID); err != nil {
					return err
				}
				invalidateAvatar(next.ID)
				invalidateAvatar(0)
				return nil
			}
		}
	}
	raw, err := os.ReadFile(d.opts.ConfigPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	cfg, err := config.ParseBytes(raw, d.opts.ConfigPath, false)
	if err != nil {
		return err
	}
	cfg.Server.Address = ""
	cfg.Server.Username = ""
	cfg.Server.Password = ""
	cfg.Server.APIKey = ""
	cfg.Server.DeviceName = ""
	cfg.Server.Enabled = false
	invalidateAvatar(0)
	return config.Save(d.opts.ConfigPath, cfg)
}
