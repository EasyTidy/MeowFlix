//go:build !windows

package instance

import "errors"

// SpawnWindow is Windows-only; callers fall back to a browser.
func SpawnWindow(string, string) (int, error) { return 0, errors.New("no native window") }
