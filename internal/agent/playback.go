package agent

// PlayerNotConfiguredError reports that server-side local playback needs an
// external local player (mpv/VLC/...) and its executable could not be
// launched. The built-in player exists only inside the desktop shell and
// cannot be driven by MCP/CLI, so callers turn this into an actionable hint.
type PlayerNotConfiguredError struct {
	Player string
	// Msg carries the localized "player not found ..." text for the desktop
	// settings page; Unwrap keeps i18n.ErrorIn translation working.
	Msg error
}

func (e *PlayerNotConfiguredError) Error() string {
	if e.Msg != nil {
		return e.Msg.Error()
	}
	return "no local player configured: " + e.Player
}

func (e *PlayerNotConfiguredError) Unwrap() error { return e.Msg }
