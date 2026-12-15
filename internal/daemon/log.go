package daemon

import (
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
)

// maxLogSize is when the log file is rotated to path+".1" (one old file kept).
const maxLogSize = 10 << 20

var maskPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(api_key=)[^&\s"']+`),
	regexp.MustCompile(`(?i)(X-Emby-Token\s*[:=]\s*)[^\s"',]+`),
	regexp.MustCompile(`(?i)(Token=")[^"]*`),
	regexp.MustCompile(`(?i)("?(?:password|api_key|token)"?\s*[=:]\s*"?)[^",\s&}]+`),
}

func maskSecrets(p []byte) []byte {
	for _, re := range maskPatterns {
		p = re.ReplaceAll(p, []byte("${1}***"))
	}
	return p
}

// logSink is an io.Writer whose destination (stderr or a file) can be
// swapped at runtime, so log.file / log.level apply on config reload without
// rebuilding every component's logger.
type logSink struct {
	mu   sync.Mutex
	w    io.Writer
	f    *os.File
	path string
	mask bool
}

func newLogSink() *logSink { return &logSink{w: os.Stderr} }

// setMask turns log.mask_sensitive on or off. It existed in the config but no
// code read it, so tokens written through log lines were never redacted.
func (s *logSink) setMask(on bool) {
	s.mu.Lock()
	s.mask = on
	s.mu.Unlock()
}

func (s *logSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mask {
		p = maskSecrets(p)
	}
	if s.f != nil {
		if fi, err := s.f.Stat(); err == nil && fi.Size() > maxLogSize {
			s.rotateLocked()
		}
	}
	return s.w.Write(p)
}

// rotateLocked renames the current log to path+".1" and reopens an empty one.
func (s *logSink) rotateLocked() {
	if s.path == "" || s.f == nil {
		return
	}
	_ = s.f.Close()
	s.f = nil
	old := s.path + ".1"
	_ = os.Remove(old)
	_ = os.Rename(s.path, old)
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		s.w = os.Stderr
		s.path = ""
		return
	}
	s.f, s.w = f, f
}

// setFile switches output to path ("" = stderr). On failure output stays on
// stderr and the error is returned.
func (s *logSink) setFile(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if path == s.path && (path == "" || s.f != nil) {
		return nil
	}
	var f *os.File
	if path != "" {
		var err error
		if f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err != nil {
			s.closeLocked()
			s.w, s.path = os.Stderr, ""
			return err
		}
	}
	s.closeLocked()
	s.path, s.f = path, f
	if f != nil {
		s.w = f
	} else {
		s.w = os.Stderr
	}
	return nil
}

func (s *logSink) closeLocked() {
	if s.f != nil {
		_ = s.f.Close()
		s.f = nil
	}
}

func (s *logSink) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
	s.w = os.Stderr
}

// ParseLevel maps a config level name to a slog level (default info).
func ParseLevel(name string) slog.Level {
	switch strings.ToLower(name) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}
