package daemon

// Saved Emby/Jellyfin servers live in the local SQLite database; the YAML
// server section is the persistent default. The side navigation can switch
// the running server without touching the config (it resets on restart).

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver/emby"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

var errNoLocalDB = i18n.Errorf(i18n.KeyLibraryDBDisabled)

func (d *Daemon) EmbyServers() (ui.EmbyServersStatus, error) {
	st := d.local.Load()
	if st == nil {
		return ui.EmbyServersStatus{Servers: []ui.EmbyServerInfo{}}, nil
	}
	list, err := st.EmbyServers()
	if err != nil {
		return ui.EmbyServersStatus{}, err
	}
	active, err := st.ActiveEmbyServerID()
	if err != nil {
		return ui.EmbyServersStatus{}, err
	}
	// The settings page is usable before the first valid config was loaded
	// (no file, invalid YAML). A nil dereference here used to drop the
	// connection and show an empty list.
	configAddress := ""
	if cfg := d.config(); cfg != nil {
		configAddress = cfg.Server.Address
	}
	out := ui.EmbyServersStatus{
		ActiveID: active, CurrentID: d.currentServer.Load(), Servers: []ui.EmbyServerInfo{},
		ConfigAddress: configAddress,
	}
	for _, s := range list {
		out.Servers = append(out.Servers, ui.EmbyServerInfo{
			ID: s.ID, Name: s.Name, Type: s.Type, Address: s.Address, Username: s.Username,
			PasswordSet: s.Password != "", APIKeySet: s.APIKey != "",
			DeviceName: s.DeviceName, SkipTLSVerify: s.SkipTLSVerify,
		})
	}
	return out, nil
}

func normalizeServer(in *ui.EmbyServerInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Type = strings.TrimSpace(in.Type)
	in.Address = strings.TrimSpace(in.Address)
	in.Username = strings.TrimSpace(in.Username)
	in.DeviceName = strings.TrimSpace(in.DeviceName)
	if in.Type == "" {
		in.Type = "emby"
	}
	if in.Type != "emby" && in.Type != "jellyfin" {
		return i18n.Errorf(i18n.KeyLibraryBadServerType)
	}
	if !strings.HasPrefix(in.Address, "http://") && !strings.HasPrefix(in.Address, "https://") {
		return i18n.Errorf(i18n.KeyLibraryBadServerURL)
	}
	if in.Name == "" {
		in.Name = in.Address
	}
	return nil
}

func (d *Daemon) SaveEmbyServer(id int64, in ui.EmbyServerInput) (int64, error) {
	st := d.local.Load()
	if st == nil {
		return 0, errNoLocalDB
	}
	if err := normalizeServer(&in); err != nil {
		return 0, err
	}
	e := scrape.EmbyServer{
		ID: id, Name: in.Name, Type: in.Type, Address: in.Address, Username: in.Username,
		Password: in.Password, APIKey: in.APIKey, DeviceName: in.DeviceName, SkipTLSVerify: in.SkipTLSVerify,
	}
	if id == 0 {
		// The first saved server becomes the config-file default. Write the
		// config before inserting, so a failed config write does not leave a
		// half-added server whose retry inserts a duplicate row.
		list, err := st.EmbyServers()
		if err != nil {
			return 0, err
		}
		first := len(list) == 0
		if first {
			if err := d.applyServerToConfig(&e); err != nil {
				return 0, err
			}
		}
		newID, err := st.AddEmbyServer(e)
		if err != nil {
			return 0, err
		}
		if first {
			if err := st.SetActiveEmbyServerID(newID); err != nil {
				return newID, err
			}
			invalidateAvatar(0)
			go d.Reload()
		}
		return newID, nil
	}
	old, err := st.EmbyServerByID(id)
	if err != nil {
		return 0, err
	}
	if old == nil {
		return 0, i18n.Errorf(i18n.KeyLibraryServerNotFound)
	}
	// Empty secrets mean "keep the stored one" (the page never receives them).
	if e.Password == "" {
		e.Password = old.Password
	}
	if e.APIKey == "" {
		e.APIKey = old.APIKey
	}
	// Editing the default server must update the running session and the YAML
	// section, not just the database row.
	if active, _ := st.ActiveEmbyServerID(); active == id {
		if err := d.applyServerToConfig(&e); err != nil {
			return id, err
		}
	}
	if err := st.UpdateEmbyServer(e); err != nil {
		return id, err
	}
	invalidateAvatar(id)
	if active, _ := st.ActiveEmbyServerID(); active == id {
		// The config write above is picked up by the config watcher.
		invalidateAvatar(0)
	} else if d.currentServer.Load() == id {
		d.requestRestart()
	}
	return id, nil
}

func (d *Daemon) DeleteEmbyServer(id int64) error {
	st := d.local.Load()
	if st == nil {
		return errNoLocalDB
	}
	if err := st.DeleteEmbyServer(id); err != nil {
		return err
	}
	if active, _ := st.ActiveEmbyServerID(); active == id {
		_ = st.SetActiveEmbyServerID(0)
	}
	invalidateAvatar(id)
	invalidateAvatar(0)
	if d.currentServer.Load() == id {
		d.currentServer.Store(0)
		d.requestRestart()
	}
	return nil
}

// ActivateEmbyServer makes a server the persistent default: it replaces the
// YAML server section and ends any runtime-only switch.
func (d *Daemon) ActivateEmbyServer(id int64) error {
	st := d.local.Load()
	if st == nil {
		return errNoLocalDB
	}
	if id > 0 {
		srv, err := st.EmbyServerByID(id)
		if err != nil {
			return err
		}
		if srv == nil {
			return i18n.Errorf(i18n.KeyLibraryServerNotFound)
		}
		if err := d.applyServerToConfig(srv); err != nil {
			return err
		}
	}
	if err := st.SetActiveEmbyServerID(id); err != nil {
		return err
	}
	d.currentServer.Store(0)
	invalidateAvatar(id)
	invalidateAvatar(0)
	// When a server was written to the config, the config watcher applies it
	// (one restart). Asking for a restart here too made it restart twice.
	if id == 0 {
		d.requestRestart()
	}
	return nil
}

// SetCurrentEmbyServer switches the server used right now, without changing
// the config file or the stored default. It lasts until the daemon restarts.
func (d *Daemon) SetCurrentEmbyServer(id int64) error {
	st := d.local.Load()
	if st == nil {
		return errNoLocalDB
	}
	if id > 0 {
		srv, err := st.EmbyServerByID(id)
		if err != nil {
			return err
		}
		if srv == nil {
			return i18n.Errorf(i18n.KeyLibraryServerNotFound)
		}
	}
	d.currentServer.Store(id)
	invalidateAvatar(id)
	if id == 0 {
		invalidateAvatar(0)
	}
	d.requestRestart()
	return nil
}

// applyServerToConfig writes one saved server into the YAML server section,
// preserving the rest of the file (including comments). It re-reads the file
// without environment overrides: values supplied through the environment must
// not be persisted, and edits the user has not yet triggered a reload for must
// not be overwritten by the in-memory copy.
func (d *Daemon) applyServerToConfig(srv *scrape.EmbyServer) error {
	var cfg *config.Config
	raw, err := os.ReadFile(d.opts.ConfigPath)
	switch {
	case err == nil:
		cfg, err = config.ParseBytes(raw, d.opts.ConfigPath, false)
		if err != nil {
			// The settings page is usable while the YAML is broken; adding a
			// server must still work and start from defaults.
			cfg = config.Default()
		}
	case errors.Is(err, os.ErrNotExist):
		// First run: start from defaults rather than refusing, so the very
		// first server can be added from the settings page.
		if base := d.config(); base != nil {
			cfg = base.Clone()
		} else {
			cfg = config.Default()
		}
	default:
		return err
	}
	cfg.Server.Type = config.ServerType(srv.Type)
	cfg.Server.Address = srv.Address
	cfg.Server.Username = srv.Username
	cfg.Server.Password = srv.Password
	cfg.Server.APIKey = srv.APIKey
	if srv.DeviceName != "" {
		cfg.Server.DeviceName = srv.DeviceName
	}
	cfg.Server.SkipTLSVerify = srv.SkipTLSVerify
	return config.Save(d.opts.ConfigPath, cfg)
}

// requestRestart asks the supervisor loop to restart the app (and reconnect
// the cast session) with the new active server.
func (d *Daemon) requestRestart() {
	if d.restartCh == nil {
		return
	}
	select {
	case d.restartCh <- struct{}{}:
	default:
	}
}

// ---- server avatar ------------------------------------------------------------

type embyAvatar struct {
	data  []byte
	ctype string
	at    time.Time
}

const avatarCacheTTL = 10 * time.Minute

var embyAvatarCache = struct {
	sync.Mutex
	m map[int64]embyAvatar
}{m: map[int64]embyAvatar{}}

// invalidateAvatar forgets a cached avatar after the server was edited,
// activated or deleted; id 0 is the config-file default server.
func invalidateAvatar(id int64) {
	embyAvatarCache.Lock()
	delete(embyAvatarCache.m, id)
	embyAvatarCache.Unlock()
}

// embyServerFields resolves a server id (0 = config default) to connection
// fields for the image proxy.
func (d *Daemon) embyServerFields(id int64) (address, typ, user, pass, key, device string, skip bool) {
	if id == 0 {
		cfg := d.config()
		if cfg == nil {
			return
		}
		s := cfg.Server
		return s.Address, string(s.Type), s.Username, s.Password, s.APIKey, s.DeviceName, s.SkipTLSVerify
	}
	st := d.local.Load()
	if st == nil {
		return
	}
	srv, err := st.EmbyServerByID(id)
	if err != nil || srv == nil {
		return
	}
	return srv.Address, srv.Type, srv.Username, srv.Password, srv.APIKey, srv.DeviceName, srv.SkipTLSVerify
}

// EmbyServerImage returns a server's branding splashscreen, or the signed-in
// user's avatar, whichever the server actually has.
func (d *Daemon) EmbyServerImage(id int64) ([]byte, string, error) {
	embyAvatarCache.Lock()
	if e, ok := embyAvatarCache.m[id]; ok && time.Since(e.at) < avatarCacheTTL {
		embyAvatarCache.Unlock()
		return e.data, e.ctype, nil
	}
	embyAvatarCache.Unlock()

	address, typ, user, pass, key, device, skip := d.embyServerFields(id)
	if address == "" {
		return nil, "", errors.New("服务器地址为空")
	}
	flavor := emby.FlavorEmby
	if typ == "jellyfin" {
		flavor = emby.FlavorJellyfin
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	tr := &http.Transport{}
	if skip {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in per server
	}
	hc := &http.Client{Timeout: 10 * time.Second, Transport: tr}
	client := emby.New(emby.Options{
		Address: address, Username: user, Password: pass, APIKey: key,
		DeviceName: device, DeviceID: "meowflix-avatar", Flavor: flavor,
		SkipTLSVerify: skip, HTTPClient: hc,
	})
	if err := client.Authenticate(ctx); err != nil {
		return nil, "", err
	}
	fetch := func(path string) ([]byte, string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(address, "/")+path, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("X-Emby-Token", client.Token())
		req.Header.Set("User-Agent", "MeowFlix")
		resp, err := hc.Do(req)
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		ct := resp.Header.Get("Content-Type")
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(ct, "image/") {
			return nil, "", fmt.Errorf("image: HTTP %d", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil || len(data) == 0 {
			return nil, "", errors.New("image: empty body")
		}
		return data, ct, nil
	}
	save := func(data []byte, ct string) ([]byte, string, error) {
		embyAvatarCache.Lock()
		embyAvatarCache.m[id] = embyAvatar{data: data, ctype: ct, at: time.Now()}
		embyAvatarCache.Unlock()
		return data, ct, nil
	}
	if data, ct, err := fetch("/Branding/Splashscreen"); err == nil {
		return save(data, ct)
	}
	if uid := client.UserID(); uid != "" {
		if data, ct, err := fetch("/Users/" + uid + "/Images/Primary"); err == nil {
			return save(data, ct)
		}
	}
	return nil, "", errors.New("没有可用的服务器图片")
}
