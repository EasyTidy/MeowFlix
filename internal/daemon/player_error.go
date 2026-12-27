package daemon

import (
	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/player"
)

// localPlayError turns "the configured player executable does not exist" into
// a localized, actionable hint instead of the raw fork/exec error.
func localPlayError(err error) error {
	if pnf, ok := player.IsPlayerNotFound(err); ok {
		return &agent.PlayerNotConfiguredError{
			Player: pnf.Player,
			Msg:    i18n.Errorf(i18n.KeyPlayerNotFound, pnf.Player),
		}
	}
	return err
}
