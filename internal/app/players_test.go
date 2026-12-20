package app

import (
	"io"
	"log/slog"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
)

func TestBuildPlayersBuiltinDefaultFallsBackToExternal(t *testing.T) {
	cfg := config.Default()
	cfg.Players.Default = "builtin"
	a := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), t.TempDir())
	pl, ok := a.buildPlayers().Select("/movie.mkv")
	if !ok || pl == nil || pl.Name() != "mpv" {
		t.Fatalf("Select with players.default=builtin = %v ok=%v, want mpv fallback", pl, ok)
	}
}
