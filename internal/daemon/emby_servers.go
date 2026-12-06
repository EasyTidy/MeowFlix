package daemon

// Saved Emby/Jellyfin servers live in the local SQLite database; the YAML
// server section remains the default entry (active id 0). Activating another
// server restarts the app so the cast session reconnects with it.

import (
	"strings"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

var errNoLocalDB = i18n.Errorf("本地数据库未启用，无法保存服务器")

func (d *Daemon) EmbyServers() (ui.EmbyServersStatus, error) {
	st := d.local.Load()
	if st == nil {
		return ui.EmbyServersStatus{}, errNoLocalDB
	}
	list, err := st.EmbyServers()
	if err != nil {
		return ui.EmbyServersStatus{}, err
	}
	active, err := st.ActiveEmbyServerID()
	if err != nil {
		return ui.EmbyServersStatus{}, err
	}
	out := ui.EmbyServersStatus{ActiveID: active, Servers: []ui.EmbyServerInfo{}}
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
		return i18n.Errorf("服务器类型必须是 emby 或 jellyfin")
	}
	if !strings.HasPrefix(in.Address, "http://") && !strings.HasPrefix(in.Address, "https://") {
		return i18n.Errorf("服务器地址必须以 http:// 或 https:// 开头")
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
		return st.AddEmbyServer(e)
	}
	old, err := st.EmbyServerByID(id)
	if err != nil {
		return 0, err
	}
	if old == nil {
		return 0, i18n.Errorf("服务器不存在")
	}
	// Empty secrets mean "keep the stored one" (the page never receives them).
	if e.Password == "" {
		e.Password = old.Password
	}
	if e.APIKey == "" {
		e.APIKey = old.APIKey
	}
	return id, st.UpdateEmbyServer(e)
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
		d.requestRestart()
	}
	return nil
}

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
			return i18n.Errorf("服务器不存在")
		}
	}
	if err := st.SetActiveEmbyServerID(id); err != nil {
		return err
	}
	d.requestRestart()
	return nil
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
