package daemon

import (
	"errors"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/player"
)

func TestLocalPlayErrorPlayerNotFound(t *testing.T) {
	err := localPlayError(player.MissingExecutable("mpv"))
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
