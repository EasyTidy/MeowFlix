package player

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// PlayerNotFoundError means a player could not be launched because its
// configured executable does not exist (or no executable is configured). It
// carries the player name so callers can show a "configure the player" hint.
type PlayerNotFoundError struct {
	Player string
	Err    error
}

func (e *PlayerNotFoundError) Error() string {
	return fmt.Sprintf("launch %s: %v", e.Player, e.Err)
}

// Unwrap exposes the underlying launch error.
func (e *PlayerNotFoundError) Unwrap() error { return e.Err }

// IsPlayerNotFound extracts a *PlayerNotFoundError from err.
func IsPlayerNotFound(err error) (*PlayerNotFoundError, bool) {
	var e *PlayerNotFoundError
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// WrapLaunchError wraps a cmd.Start error. A missing executable becomes a
// *PlayerNotFoundError so the settings UI can tell the user to configure the
// player; any other launch failure keeps the "launch <name>: <err>" form.
func WrapLaunchError(name string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
		return &PlayerNotFoundError{Player: name, Err: err}
	}
	return fmt.Errorf("launch %s: %w", name, err)
}

// MissingExecutable builds a *PlayerNotFoundError for a player that has no
// executable configured at all.
func MissingExecutable(name string) error {
	return &PlayerNotFoundError{Player: name, Err: errors.New("no executable configured")}
}
