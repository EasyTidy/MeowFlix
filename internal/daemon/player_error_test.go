package daemon

import (
	"errors"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/player"
)

func TestLocalPlayErrorPlayerNotFound(t *testing.T) {
	err := localPlayError(player.MissingExecutable("mpv"))
	var pnc *agent.PlayerNotConfiguredError
	if !errors.As(err, &pnc) || pnc.Player != "mpv" {
		t.Fatalf("error is not PlayerNotConfiguredError: %T %v", err, err)
	}
	zh := i18n.ErrorIn(err, "zh")
	if !strings.Contains(zh, "mpv") || !strings.Contains(zh, "设置") {
		t.Fatalf("zh message = %q", zh)
	}
	en := i18n.ErrorIn(err, "en")
	if !strings.Contains(en, "mpv") || !strings.Contains(en, "Settings") {
		t.Fatalf("en message = %q", en)
	}
}

func TestLocalPlayErrorOtherUnchanged(t *testing.T) {
	base := errors.New("boom")
	if got := localPlayError(base); got != base {
		t.Fatalf("other errors must pass through: %v", got)
	}
}
