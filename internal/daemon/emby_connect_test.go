package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func fakeEmby(t *testing.T, users string, passwords map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/System/Info/Public":
			w.Write([]byte(`{"ServerName":"Test Server","Version":"4.8.0","Id":"srv1"}`))
		case "/Users/Public":
			w.Write([]byte(users))
		case "/Users/AuthenticateByName":
			var body struct {
				Username string `json:"Username"`
				Pw       string `json:"Pw"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad body", http.StatusBadRequest)
				return
			}
			want, ok := passwords[body.Username]
			if !ok || want != body.Pw {
				http.Error(w, "invalid credentials", http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"AccessToken":"tok","User":{"Id":"u1"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newConnectDaemon(t *testing.T) *Daemon {
	t.Helper()
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	d := &Daemon{opts: Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")}}
	d.local.Store(st)
	return d
}

func TestTestEmbyServerPasswordless(t *testing.T) {
	srv := fakeEmby(t, `[{"Name":"guest","HasPassword":false}]`, map[string]string{"guest": ""})
	d := newConnectDaemon(t)
	res, err := d.TestEmbyServer(context.Background(), 0, ui.EmbyServerInput{Address: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Username != "guest" || res.Name != "Test Server" || res.Type != "emby" {
		t.Fatalf("result = %+v", res)
	}
}

func TestTestEmbyServerNeedsAuth(t *testing.T) {
	srv := fakeEmby(t, `[{"Name":"rick","HasPassword":true}]`, map[string]string{"rick": "secret"})
	d := newConnectDaemon(t)
	if _, err := d.TestEmbyServer(context.Background(), 0, ui.EmbyServerInput{Address: srv.URL}); err == nil {
		t.Fatal("expected an auth-required error")
	}
	res, err := d.TestEmbyServer(context.Background(), 0, ui.EmbyServerInput{
		Address: srv.URL, Username: "rick", Password: "secret",
	})
	if err != nil || !res.OK || res.Username != "rick" {
		t.Fatalf("login = %+v, %v", res, err)
	}
	if _, err := d.TestEmbyServer(context.Background(), 0, ui.EmbyServerInput{
		Address: srv.URL, Username: "rick", Password: "wrong",
	}); err == nil {
		t.Fatal("wrong password was accepted")
	}
}

func TestTestEmbyServerKeepSecretsFromConfig(t *testing.T) {
	srv := fakeEmby(t, `[{"Name":"rick","HasPassword":true}]`, map[string]string{"rick": "secret"})
	d := newConnectDaemon(t)
	cfg := config.Default()
	cfg.Server.Enabled = true
	cfg.Server.Address = srv.URL
	cfg.Server.Username = "rick"
	cfg.Server.Password = "secret"
	if err := config.Save(d.opts.ConfigPath, cfg); err != nil {
		t.Fatal(err)
	}
	res, err := d.TestEmbyServer(context.Background(), 0, ui.EmbyServerInput{
		Address: srv.URL, Username: "rick", KeepSecrets: true,
	})
	if err != nil || !res.OK {
		t.Fatalf("keep-secrets test = %+v, %v", res, err)
	}
}

func readServerConfig(t *testing.T, path string) config.ServerConfig {
	t.Helper()
	cfg, err := config.Parse(path, false)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Server
}

// The first saved server writes the database and the YAML default; later
// servers only live in the database; changing the default rewrites YAML; and
// deleting the default promotes the next server (or clears YAML when none is
// left).
func TestSavedServerYAMLSyncRules(t *testing.T) {
	d := newConnectDaemon(t)
	cfg := config.Default()
	// First-run style config: server disabled, no connection fields yet.
	cfg.Server.Enabled = false
	cfg.Server.Address = "http://old:8096"
	cfg.Server.Username = "old"
	cfg.Server.Password = "oldpw"
	if err := config.Save(d.opts.ConfigPath, cfg); err != nil {
		t.Fatal(err)
	}
	st := d.local.Load()

	// Editing the config-only server with blank secrets keeps the YAML ones
	// and turns the plugin on so the connected server is usable right away.
	firstID, err := d.SaveEmbyServer(0, ui.EmbyServerInput{
		Type: "emby", Address: "http://old:8096", Username: "old", KeepSecrets: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	row, _ := st.EmbyServerByID(firstID)
	if row == nil || row.Password != "oldpw" {
		t.Fatalf("first saved server = %+v", row)
	}
	if s := readServerConfig(t, d.opts.ConfigPath); s.Address != "http://old:8096" || s.Password != "oldpw" || !s.Enabled {
		t.Fatalf("config after first = %+v", s)
	}
	if active, _ := st.ActiveEmbyServerID(); active != firstID {
		t.Fatalf("active = %d, want %d", active, firstID)
	}

	// Second server: database only, YAML untouched.
	secondID, err := d.SaveEmbyServer(0, ui.EmbyServerInput{
		Type: "jellyfin", Address: "http://second:8096", Username: "rick", Password: "pw2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := readServerConfig(t, d.opts.ConfigPath); s.Address != "http://old:8096" {
		t.Fatalf("config after second = %+v", s)
	}
	if active, _ := st.ActiveEmbyServerID(); active != firstID {
		t.Fatalf("active after second = %d", active)
	}

	// Switching the default rewrites YAML to the chosen server.
	if err := d.ActivateEmbyServer(secondID); err != nil {
		t.Fatal(err)
	}
	s := readServerConfig(t, d.opts.ConfigPath)
	if s.Type != config.ServerJellyfin || s.Address != "http://second:8096" || s.Username != "rick" || s.Password != "pw2" {
		t.Fatalf("config after activate = %+v", s)
	}

	// Deleting the default promotes the remaining server and rewrites YAML.
	if err := d.DeleteEmbyServer(secondID); err != nil {
		t.Fatal(err)
	}
	if active, _ := st.ActiveEmbyServerID(); active != firstID {
		t.Fatalf("active after delete = %d, want %d", active, firstID)
	}
	if s := readServerConfig(t, d.opts.ConfigPath); s.Address != "http://old:8096" || s.Password != "oldpw" {
		t.Fatalf("config after delete default = %+v", s)
	}

	// Deleting the last server clears the YAML server fields.
	if err := d.DeleteEmbyServer(firstID); err != nil {
		t.Fatal(err)
	}
	if s := readServerConfig(t, d.opts.ConfigPath); s.Address != "" || s.Username != "" || s.Password != "" || s.Enabled {
		t.Fatalf("config after delete last = %+v", s)
	}
	if _, err := os.Stat(d.opts.ConfigPath); err != nil {
		t.Fatal(err)
	}
}

// A server already in the config file counts as the first server: adding a
// new one writes the database only, keeps the YAML default, and deleting the
// config server afterwards promotes the saved one.
func TestAddServerWithConfigOnlyDefaultKeepsYAML(t *testing.T) {
	d := newConnectDaemon(t)
	cfg := config.Default()
	cfg.Server.Enabled = true
	cfg.Server.Address = "http://old:8096"
	cfg.Server.Username = "old"
	cfg.Server.Password = "oldpw"
	if err := config.Save(d.opts.ConfigPath, cfg); err != nil {
		t.Fatal(err)
	}
	st := d.local.Load()

	id, err := d.SaveEmbyServer(0, ui.EmbyServerInput{
		Type: "jellyfin", Address: "http://new:8096", Username: "rick", Password: "pw2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := readServerConfig(t, d.opts.ConfigPath); s.Address != "http://old:8096" || s.Password != "oldpw" {
		t.Fatalf("config changed by second server = %+v", s)
	}
	if active, _ := st.ActiveEmbyServerID(); active != 0 {
		t.Fatalf("active = %d, want config default 0", active)
	}

	// Deleting the config-file default promotes the saved server into YAML.
	if err := d.ClearConfigEmbyServer(); err != nil {
		t.Fatal(err)
	}
	if active, _ := st.ActiveEmbyServerID(); active != id {
		t.Fatalf("active after clearing config = %d, want %d", active, id)
	}
	s := readServerConfig(t, d.opts.ConfigPath)
	if s.Address != "http://new:8096" || s.Type != config.ServerJellyfin || s.Password != "pw2" || !s.Enabled {
		t.Fatalf("config after promoting saved server = %+v", s)
	}
}
