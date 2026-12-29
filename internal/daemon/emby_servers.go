package daemon

// Saved Emby/Jellyfin servers live in the local SQLite database; the YAML
// server section is the persistent default. The side navigation can switch
// the running server without touching the config (it resets on restart).

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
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
	configAddress, configType := "", "emby"
	configUsername, configDevice := "", ""
	configPasswordSet, configAPIKeySet, configSkipTLS := false, false, false
	if cfg := d.config(); cfg != nil {
		configAddress = cfg.Server.Address
		configUsername = cfg.Server.Username
		configPasswordSet = cfg.Server.Password != ""
		configAPIKeySet = cfg.Server.APIKey != ""
		configDevice = cfg.Server.DeviceName
		configSkipTLS = cfg.Server.SkipTLSVerify
		if cfg.Server.Type != "" {
			configType = string(cfg.Server.Type)
		}
	}
	out := ui.EmbyServersStatus{
		ActiveID: active, CurrentID: d.currentServer.Load(), Servers: []ui.EmbyServerInfo{},
		ConfigAddress:       configAddress,
		ConfigType:          configType,
		ConfigUsername:      configUsername,
		ConfigPasswordSet:   configPasswordSet,
		ConfigAPIKeySet:     configAPIKeySet,
		ConfigDeviceName:    configDevice,
		ConfigSkipTLSVerify: configSkipTLS,
	}
	if configAddress != "" {
		out.ConfigName = d.EmbyServerName(0)
	}
	for _, s := range list {
		name := s.Name
		if s.NameAuto {
			if friendly := d.EmbyServerName(s.ID); friendly != "" {
				name = friendly
			}
		}
		out.Servers = append(out.Servers, ui.EmbyServerInfo{
			ID: s.ID, Name: name, Type: s.Type, Address: s.Address, Username: s.Username,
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
	requestedName := strings.TrimSpace(in.Name)
	if err := normalizeServer(&in); err != nil {
		return 0, err
	}
	autoName := requestedName == "" || requestedName == in.Address
	e := scrape.EmbyServer{
		ID: id, Name: in.Name, NameAuto: autoName, Type: in.Type, Address: in.Address, Username: in.Username,
		Password: in.Password, APIKey: in.APIKey, DeviceName: in.DeviceName, SkipTLSVerify: in.SkipTLSVerify,
	}
	if id == 0 {
		d.addServerMu.Lock()
		defer d.addServerMu.Unlock()
		// The first saved server becomes the config-file default. Write the
		// config before inserting, so a failed config write does not leave a
		// half-added server whose retry inserts a duplicate row.
		list, err := st.EmbyServers()
		if err != nil {
			return 0, err
		}
		first := len(list) == 0
		// A server already present in the config file counts as the first
		// server: adding another one only writes the database and leaves the
		// YAML default alone. Editing that config-only server (KeepSecrets)
		// saves it into the database and becomes the active default.
		configHasServer := false
		if first && !in.KeepSecrets {
			if srv, ok := d.configFileServer(); ok && strings.TrimSpace(srv.Address) != "" {
				configHasServer = true
			}
		}
		if in.FirstOnly && (!first || configHasServer) {
			return 0, nil // another window completed setup; the caller refreshes the list
		}
		writeDefault := first && !configHasServer
		if first && in.KeepSecrets {
			// Editing a server that so far only lived in the config file
			// leaves its secrets blank ("keep"): copy them from YAML.
			if srv, ok := d.configFileServer(); ok {
				if e.Password == "" {
					e.Password = srv.Password
				}
				if e.APIKey == "" {
					e.APIKey = srv.APIKey
				}
				if e.Username == "" {
					e.Username = srv.Username
				}
			}
		}
		if writeDefault {
			if err := d.applyServerToConfig(&e); err != nil {
				return 0, err
			}
		}
		newID, err := st.AddEmbyServer(e)
		if err != nil {
			return 0, err
		}
		if writeDefault {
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
	// Saving the dialog back without changing an auto-filled name keeps it
	// automatic, so a later server-name refresh can still update it.
	if old.NameAuto && requestedName == old.Name {
		e.NameAuto = true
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
		// Deleting the default promotes the next saved server (keeping the
		// YAML default in sync); with none left the config server is cleared.
		list, _ := st.EmbyServers()
		if len(list) > 0 {
			next := list[0]
			if err := d.applyServerToConfig(&next); err != nil {
				return err
			}
			if err := st.SetActiveEmbyServerID(next.ID); err != nil {
				return err
			}
			invalidateAvatar(next.ID)
		} else {
			if err := st.SetActiveEmbyServerID(0); err != nil {
				return err
			}
			if err := d.ClearConfigEmbyServer(); err != nil {
				return err
			}
		}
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

// configFileServer returns the server section as stored in the config file
// (falling back to the running config when the file cannot be read).
func (d *Daemon) configFileServer() (config.ServerConfig, bool) {
	if cfg, err := config.Parse(d.opts.ConfigPath, false); err == nil {
		return cfg.Server, true
	}
	if cfg := d.config(); cfg != nil {
		return cfg.Server, true
	}
	return config.ServerConfig{}, false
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
	// Writing a server as the default also turns the casting plugin on, so a
	// freshly connected server works right away (first-run disables it).
	cfg.Server.Enabled = true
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

var icoPNGMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// decodeICO converts an ICO file to PNG: a PNG payload is returned as-is, a
// BMP payload is expanded to NRGBA and re-encoded. Only uncompressed 24/32bpp
// entries are supported, which is what Emby and Jellyfin ship.
func decodeICO(data []byte) ([]byte, error) {
	if len(data) >= 8 && bytes.Equal(data[:8], icoPNGMagic) {
		return data, nil
	}
	if len(data) < 22 {
		return nil, errors.New("ico: truncated header")
	}
	if binary.LittleEndian.Uint16(data[2:]) != 1 {
		return nil, errors.New("ico: not an icon file")
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	if count == 0 || len(data) < 6+count*16 {
		return nil, errors.New("ico: no entries")
	}
	best, bestArea := -1, -1
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w, h := int(data[off]), int(data[off+1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		size := int(binary.LittleEndian.Uint32(data[off+8:]))
		pos := int(binary.LittleEndian.Uint32(data[off+12:]))
		if w*h <= bestArea || size <= 0 || pos < 0 || pos+size > len(data) {
			continue
		}
		best, bestArea = i, w*h
	}
	if best < 0 {
		return nil, errors.New("ico: no usable entry")
	}
	off := 6 + best*16
	size := int(binary.LittleEndian.Uint32(data[off+8:]))
	pos := int(binary.LittleEndian.Uint32(data[off+12:]))
	payload := data[pos : pos+size]
	if len(payload) >= 8 && bytes.Equal(payload[:8], icoPNGMagic) {
		return payload, nil
	}
	return decodeICOBitmap(payload)
}

func decodeICOBitmap(d []byte) ([]byte, error) {
	if len(d) < 40 {
		return nil, errors.New("ico: truncated bitmap header")
	}
	headerSize := int(binary.LittleEndian.Uint32(d[0:]))
	if headerSize < 40 || len(d) < headerSize {
		return nil, errors.New("ico: unsupported bitmap header")
	}
	width := int(int32(binary.LittleEndian.Uint32(d[4:])))
	height2 := int(int32(binary.LittleEndian.Uint32(d[8:])))
	bpp := int(binary.LittleEndian.Uint16(d[14:]))
	if width <= 0 || height2 <= 0 || height2%2 != 0 {
		return nil, errors.New("ico: invalid bitmap size")
	}
	if compression := binary.LittleEndian.Uint32(d[16:]); compression != 0 {
		return nil, errors.New("ico: compressed bitmaps are unsupported")
	}
	if bpp != 24 && bpp != 32 {
		return nil, fmt.Errorf("ico: unsupported depth %d", bpp)
	}
	height := height2 / 2
	rowSize := ((width*bpp + 31) / 32) * 4
	pixelStart := headerSize
	if bpp <= 8 {
		used := int(binary.LittleEndian.Uint32(d[32:]))
		if used == 0 {
			used = 256
		}
		pixelStart += used * 4
	}
	if len(d) < pixelStart+rowSize*height {
		return nil, errors.New("ico: truncated bitmap pixels")
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	anyAlpha := false
	for y := 0; y < height; y++ {
		row := pixelStart + (height-1-y)*rowSize
		for x := 0; x < width; x++ {
			i := row + x*bpp/8
			var r, g, b, a byte
			if bpp == 32 {
				b, g, r, a = d[i], d[i+1], d[i+2], d[i+3]
			} else {
				b, g, r, a = d[i], d[i+1], d[i+2], 255
			}
			if a != 0 {
				anyAlpha = true
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}
	// Legacy favicons keep transparency in the AND mask and leave the alpha
	// channel at zero; treating those as opaque beats a blank icon.
	if !anyAlpha {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type serverNameEntry struct {
	name    string
	address string
	at      time.Time
}

var embyNameCache = struct {
	sync.Mutex
	m map[int64]serverNameEntry
}{m: map[int64]serverNameEntry{}}

const serverNameTTL = 10 * time.Minute

// refreshEmbyServerNames fetches friendly names for the config server and
// every saved server whose name is still automatic; EmbyServerName persists
// them when they arrive.
func (d *Daemon) refreshEmbyServerNames() {
	if cfg := d.config(); cfg != nil && cfg.Server.Address != "" {
		_ = d.EmbyServerName(0)
	}
	st := d.local.Load()
	if st == nil {
		return
	}
	list, err := st.EmbyServers()
	if err != nil {
		return
	}
	for _, s := range list {
		if s.NameAuto {
			_ = d.EmbyServerName(s.ID)
		}
	}
}

// EmbyServerName returns the friendly server name from /System/Info/Public,
// cached per server for a few minutes. It returns "" when the server cannot
// be reached; callers then fall back to the address.
func (d *Daemon) EmbyServerName(id int64) string {
	address, _, _, _, _, _, skip := d.embyServerFields(id)
	if address == "" {
		return ""
	}
	embyNameCache.Lock()
	if e, ok := embyNameCache.m[id]; ok && e.address == address {
		// A failed lookup is cached briefly too: an offline server must not
		// stall every server-list request for the full timeout.
		ttl := serverNameTTL
		if e.name == "" {
			ttl = time.Minute
		}
		if time.Since(e.at) < ttl {
			embyNameCache.Unlock()
			return e.name
		}
	}
	embyNameCache.Unlock()

	tr := &http.Transport{}
	if skip {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in per server
	}
	hc := &http.Client{Timeout: 2 * time.Second, Transport: tr}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	remember := func(name string) string {
		embyNameCache.Lock()
		embyNameCache.m[id] = serverNameEntry{name: name, address: address, at: time.Now()}
		embyNameCache.Unlock()
		if id > 0 && name != "" {
			if st := d.local.Load(); st != nil {
				_ = st.UpdateEmbyServerAutoName(id, name)
			}
		}
		return name
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(address, "/")+"/System/Info/Public", nil)
	if err != nil {
		return remember("")
	}
	req.Header.Set("User-Agent", "MeowFlix")
	resp, err := hc.Do(req)
	if err != nil {
		return remember("")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return remember("")
	}
	var out struct {
		ServerName string `json:"ServerName"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return remember("")
	}
	return remember(strings.TrimSpace(out.ServerName))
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
	if uid := client.UserID(); uid != "" {
		if data, ct, err := fetch("/Users/" + uid + "/Images/Primary"); err == nil {
			return save(data, ct)
		}
	}
	if data, ct, err := fetch("/Branding/Splashscreen"); err == nil {
		return save(data, ct)
	}
	// Emby/Jellyfin favicons are ICO; convert them to PNG the UI can decode.
	if data, _, err := fetch("/favicon.ico"); err == nil {
		if converted, derr := decodeICO(data); derr == nil {
			return save(converted, "image/png")
		}
	}
	return nil, "", errors.New("没有可用的服务器图片")
}
