// Package instance lets a second meowflix process find the daemon that is
// already running for a config file, so double-clicking meowflix.exe opens
// that daemon's settings page instead of starting a second daemon.
//
// The daemon writes a small record next to the config file (same directory
// and permissions as the config, which already holds the credentials). The
// record carries the settings page URL and a launch key; presenting the key
// to /api/launch returns a one-time login link.
package instance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/internal/update"
)

// FileName is the record's name, in the config file's directory.
const FileName = ".meowflix-instance.json"

// Record describes a running daemon.
type Record struct {
	PID     int       `json:"pid"`
	URL     string    `json:"url,omitempty"`      // settings page base URL; empty if unavailable
	Key     string    `json:"key,omitempty"`      // launch key for /api/launch
	UIError string    `json:"ui_error,omitempty"` // why the settings page is unavailable
	Config  string    `json:"config"`
	Started time.Time `json:"started"`
	// Version, Shell and Exe let a later double-click resolve the Flutter
	// shell directory without asking the daemon (a download may have completed
	// after the record was written). Older records leave these empty, which
	// keeps the embedded web page as the only entry point.
	Version string `json:"version,omitempty"`
	Shell   string `json:"shell,omitempty"` // ui.shell: auto | flutter | web
	Exe     string `json:"exe,omitempty"`   // daemon executable path
}

// Path returns the record path for a config file.
func Path(cfgPath string) string {
	return filepath.Join(filepath.Dir(cfgPath), FileName)
}

// Write atomically stores rec for cfgPath.
func Write(cfgPath string, rec Record) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	path := Path(cfgPath)
	tmp, err := os.CreateTemp(filepath.Dir(path), ".meowflix-instance-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Read loads the record for cfgPath.
func Read(cfgPath string) (*Record, error) {
	data, err := os.ReadFile(Path(cfgPath))
	if err != nil {
		return nil, err
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, fmt.Errorf("instance: parse %s: %w", Path(cfgPath), err)
	}
	return &rec, nil
}

// forConfig reports whether rec describes the daemon for cfgPath. Two config
// files in one directory share the record file; the config path inside the
// record tells them apart.
func forConfig(rec *Record, cfgPath string) bool {
	if rec.Config == "" {
		return true // records written by older versions did not carry it
	}
	a, _ := filepath.Abs(rec.Config)
	b, _ := filepath.Abs(cfgPath)
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// Remove deletes the record if it still belongs to pid and this config.
func Remove(cfgPath string, pid int) {
	if rec, err := Read(cfgPath); err == nil && rec.PID == pid && forConfig(rec, cfgPath) {
		_ = os.Remove(Path(cfgPath))
	}
}

// Running returns the record of another live daemon for cfgPath, or nil.
// A live pid whose settings page no longer answers is treated as stale
// (the pid was reused after a crash).
func Running(cfgPath string) *Record {
	rec := readRecord(cfgPath)
	if rec == nil || rec.PID == os.Getpid() {
		return nil
	}
	return usable(rec)
}

// Current returns the record this process wrote for cfgPath, or nil. Code
// that runs inside the daemon (the LAN MCP listener reaching the settings
// API) uses it: Running rejects the record of the calling process, because
// its question is "is another daemon already running".
func Current(cfgPath string) *Record {
	rec := readRecord(cfgPath)
	if rec == nil || rec.PID != os.Getpid() {
		return nil
	}
	return usable(rec)
}

// readRecord loads the record for cfgPath unless it belongs to another config
// file in the same directory.
func readRecord(cfgPath string) *Record {
	rec, err := Read(cfgPath)
	if err != nil || !forConfig(rec, cfgPath) {
		return nil
	}
	return rec
}

// usable reports whether rec still describes a live daemon whose settings
// page answers.
func usable(rec *Record) *Record {
	if !Alive(rec.PID) || !SameImage(rec.PID) {
		return nil
	}
	if rec.URL != "" {
		u, perr := url.Parse(rec.URL)
		if perr != nil {
			return nil
		}
		conn, derr := net.DialTimeout("tcp", u.Host, time.Second)
		if derr != nil {
			return nil
		}
		conn.Close()
	}
	return rec
}

// ErrNotRunning means no daemon is running for the config file.
var ErrNotRunning = errors.New("instance: not running")

// LoginLink returns a one-time settings-page login link from the daemon
// running for cfgPath. It returns ErrNotRunning when there is no such daemon
// (no record, or a stale one), so the caller can start one instead.
func LoginLink(ctx context.Context, cfgPath string) (string, error) {
	rec, err := Read(cfgPath)
	if err != nil {
		return "", ErrNotRunning
	}
	if !forConfig(rec, cfgPath) || rec.PID == os.Getpid() || !Alive(rec.PID) || !SameImage(rec.PID) {
		return "", ErrNotRunning
	}
	if rec.URL == "" {
		reason := rec.UIError
		if reason == "" {
			reason = i18n.T(i18n.Default(), i18n.KeyInstanceUIUnavailable)
		}
		return "", i18n.Errorf(i18n.KeyInstanceAlreadyRunning, rec.PID, reason)
	}
	link, err := requestLogin(ctx, rec)
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		// Nothing listens there: the daemon crashed and its pid was reused.
		return "", ErrNotRunning
	}
	if err != nil {
		return "", i18n.Errorf(i18n.KeyInstanceAlreadyRunningNoUI, rec.PID, err)
	}
	return link, nil
}

// OpenSettings opens the settings page of the daemon running for cfgPath:
// in MeowFlix's own window (a detached `meowflix -window` process) where
// possible, else in a browser app window. See LoginLink for errors.
func OpenSettings(ctx context.Context, cfgPath string) error {
	rec := Running(cfgPath)
	if rec == nil {
		return ErrNotRunning
	}
	if rec.URL == "" {
		_, err := LoginLink(ctx, cfgPath) // explains why there is no page
		return err
	}
	// Prefer the Flutter shell when this daemon build has one. ui.shell: web
	// makes UIExecutable return "", so the embedded page path is unchanged.
	if uiExe := UIExecutable(rec.Exe, rec.Shell, rec.Version); uiExe != "" {
		if _, err := SpawnUI(uiExe, cfgPath, "/settings", update.IsDevVersion(rec.Version)); err == nil {
			return nil
		}
	}
	if exe, err := os.Executable(); err == nil {
		if _, err := SpawnWindow(exe, cfgPath); err == nil {
			return nil
		}
	}
	link, err := LoginLink(ctx, cfgPath)
	if err != nil {
		return err
	}
	return ui.OpenApp(link)
}

func requestLogin(ctx context.Context, rec *Record) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rec.URL+"api/launch", bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ui.LaunchKeyHeader, rec.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var body struct {
		URL   string `json:"url"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("%s", resp.Status)
	}
	if resp.StatusCode != http.StatusOK || body.URL == "" {
		return "", fmt.Errorf("%s: %s", resp.Status, body.Error)
	}
	return body.URL, nil
}
