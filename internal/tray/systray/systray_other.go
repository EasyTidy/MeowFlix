//go:build !windows

// Package systray is only implemented on Windows. This file keeps the package
// compilable (and `go build ./...` / `go vet ./...` green) on every other
// platform; nothing outside Windows imports it.
package systray
