package daemon

import (
	"io"
	"log/slog"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
)

func lanDaemon(t *testing.T) *Daemon {
	t.Helper()
	d := &Daemon{opts: Options{ConfigPath: t.TempDir() + "/meowflix.yaml"}}
	d.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	return d
}

func TestConfigureLANLifecycle(t *testing.T) {
	d := lanDaemon(t)

	// Missing token -> not started.
	d.configureLAN(config.AgentLANConfig{Enabled: true, Listen: "127.0.0.1:0"})
	if d.lanSrv != nil {
		t.Fatal("LAN must not start without a token")
	}

	// Enabled -> binds; a second call restarts; disabling stops.
	cfg := config.AgentLANConfig{Enabled: true, Listen: "127.0.0.1:0", Token: "secret"}
	d.configureLAN(cfg)
	if d.lanSrv == nil {
		t.Fatal("LAN should be running")
	}
	first := d.lanSrv
	d.configureLAN(cfg)
	if d.lanSrv == nil || d.lanSrv == first {
		t.Fatal("configureLAN should rebuild a fresh listener")
	}
	d.configureLAN(config.AgentLANConfig{})
	if d.lanSrv != nil {
		t.Fatal("disabling should stop the listener")
	}
}

func TestConfigureLANBadBind(t *testing.T) {
	d := lanDaemon(t)
	// An unbindable address leaves no server behind.
	d.configureLAN(config.AgentLANConfig{Enabled: true, Listen: "256.0.0.1:1", Token: "t"})
	if d.lanSrv != nil {
		t.Fatal("bad bind must not leave a server")
	}
}
