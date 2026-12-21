// Package private implements the private-library lock state machine: Argon2id
// password credentials, the DPAPI-encrypted private.auth file, unlock rate
// limiting and the idle auto-lock timeout.
//
// The unlocked state lives only in process memory: a new Manager always starts
// locked, and nothing about the unlocked session is ever persisted or sent to
// another device.
package private

import (
	"errors"
	"sync"
	"time"
	"unicode/utf8"
)

// Sentinel errors returned by Manager methods. Callers map them to UI/API
// errors; they never contain credentials.
var (
	// ErrLocked reports that the private library is disabled or locked, so the
	// requested action is not allowed.
	ErrLocked = errors.New("private library is locked")
	// ErrInvalidPassword reports a wrong password (or wrong current password).
	ErrInvalidPassword = errors.New("invalid password")
	// ErrRateLimited reports that too many password failures pushed the manager
	// into a backoff window.
	ErrRateLimited = errors.New("too many attempts, try again later")
	// ErrNoPassword reports that no password has been set yet.
	ErrNoPassword = errors.New("no password is set")
	// ErrWeakPassword reports that a new password is shorter than MinPasswordLen.
	ErrWeakPassword = errors.New("password too short")
	// ErrHelloUnavailable reports that Windows Hello is not enabled for the
	// private library.
	ErrHelloUnavailable = errors.New("windows hello is unavailable")
)

const (
	defaultAutoLockMinutes = 10
	// MaxAutoLockMinutes caps the idle timeout at one day, mirroring
	// config.MaxPrivateAutoLockMinutes.
	MaxAutoLockMinutes = 1440

	// maxUnlockFails is the number of consecutive failures that triggers a
	// backoff window.
	maxUnlockFails = 5
	// rateLimitBase is the first backoff (after 5 failures); each further
	// failure doubles it, capped at rateLimitMax.
	rateLimitBase = 30 * time.Second
	rateLimitMax  = 5 * time.Minute
)

// Status is a snapshot of the private-library lock state. It carries no
// credentials or unlock material.
type Status struct {
	Enabled         bool `json:"enabled"`
	Locked          bool `json:"locked"`
	HelloAvailable  bool `json:"hello_available"`
	HelloEnabled    bool `json:"hello_enabled"`
	AutoLockMinutes int  `json:"auto_lock_minutes"`
	// LastActivity is the Unix time of the last unlock/Touch while unlocked;
	// 0 when locked.
	LastActivity int64 `json:"last_activity"`
}

// Manager owns the private-library lock state for one process.
type Manager struct {
	mu              sync.Mutex
	enabled         bool
	autoLockMinutes int
	rec             *authRecord
	unlocked        bool
	lastActivity    time.Time
	fails           int
	lockedUntil     time.Time
	now             func() time.Time
	authDir         string
}

// New loads the credential file in authDir (a missing file is a fresh record)
// and returns a manager that starts disabled and locked. The caller enables it
// with SetConfig from the loaded configuration.
func New(authDir string) (*Manager, error) {
	return NewWithClock(authDir, time.Now)
}

// NewWithClock is New with an injectable time source. Production code uses
// New; tests use NewWithClock to exercise the idle timeout without sleeping.
func NewWithClock(authDir string, now func() time.Time) (*Manager, error) {
	rec, err := loadAuth(authDir)
	if err != nil {
		return nil, err
	}
	if now == nil {
		now = time.Now
	}
	return &Manager{
		autoLockMinutes: defaultAutoLockMinutes,
		rec:             rec,
		now:             now,
		authDir:         authDir,
	}, nil
}

// SetConfig applies the private config section, typically on startup and on
// hot reload. Disabling the private library locks it immediately. A negative
// autoLockMinutes is treated as 0 (no idle timeout); values above
// MaxAutoLockMinutes are clamped to MaxAutoLockMinutes.
func (m *Manager) SetConfig(enabled bool, autoLockMinutes int) {
	if autoLockMinutes < 0 {
		autoLockMinutes = 0
	}
	if autoLockMinutes > MaxAutoLockMinutes {
		autoLockMinutes = MaxAutoLockMinutes
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.enabled = enabled
	m.autoLockMinutes = autoLockMinutes
	if !enabled {
		m.lockLocked()
	}
}

// Status reports the current lock state. helloAvailable is the platform's
// Windows Hello capability (CheckAvailability) and is passed through as-is.
// Status first applies the idle timeout so a stale unlocked session is
// reported as locked.
func (m *Manager) Status(helloAvailable bool) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(m.now())
	st := Status{
		Enabled:         m.enabled,
		Locked:          !m.unlocked,
		HelloAvailable:  helloAvailable,
		HelloEnabled:    m.rec != nil && m.rec.HelloEnabled,
		AutoLockMinutes: m.autoLockMinutes,
	}
	if m.unlocked {
		st.LastActivity = m.lastActivity.Unix()
	}
	return st
}

// Unlocked reports whether the private library is unlocked. It locks the
// session first if the idle timeout has elapsed.
func (m *Manager) Unlocked() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.unlocked {
		return false
	}
	m.expireLocked(m.now())
	return m.unlocked
}

// Touch refreshes the idle timer while unlocked. It is a no-op while locked,
// and an already-expired session is locked rather than revived.
func (m *Manager) Touch() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.unlocked {
		return
	}
	now := m.now()
	if m.idleExpired(now) {
		m.lockLocked()
		return
	}
	m.lastActivity = now
}

// Lock locks the private library immediately. Playback already in progress is
// not touched: locking only closes browse/unlock access.
func (m *Manager) Lock() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lockLocked()
}

// UnlockPassword unlocks with the password set via SetPassword. Failure
// counting and rate limiting are in memory only.
func (m *Manager) UnlockPassword(pw string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.enabled {
		return ErrLocked
	}
	now := m.now()
	if err := m.verifyPasswordLocked(pw, now); err != nil {
		return err
	}
	m.unlockLocked(now)
	return nil
}

// verifyPasswordLocked checks pw against the stored password hash under the
// shared rate limit: during a backoff window it returns ErrRateLimited without
// verifying, and a wrong password counts as a failure. Every password-checking
// entry point (unlock and changing the password) must go through it so none
// becomes a brute-force oracle. Callers hold m.mu.
func (m *Manager) verifyPasswordLocked(pw string, now time.Time) error {
	if now.Before(m.lockedUntil) {
		return ErrRateLimited
	}
	if m.rec == nil || m.rec.Password == "" {
		return ErrNoPassword
	}
	ok, err := VerifyPassword(pw, m.rec.Password)
	if err != nil {
		return err
	}
	if !ok {
		m.recordFailure(now)
		return ErrInvalidPassword
	}
	return nil
}

// UnlockHello unlocks after the caller has already verified the user through
// Windows Hello. It fails with ErrHelloUnavailable unless hello is enabled.
func (m *Manager) UnlockHello() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.enabled {
		return ErrLocked
	}
	if m.rec == nil || !m.rec.HelloEnabled {
		return ErrHelloUnavailable
	}
	m.unlockLocked(m.now())
	return nil
}

// HelloEnabled reports whether Windows Hello is enabled for unlocking.
func (m *Manager) HelloEnabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rec != nil && m.rec.HelloEnabled
}

// SetHelloEnabled turns Windows Hello unlock on or off and persists the flag.
// Enabling it requires a successful Hello verification by the caller first and
// an existing password, so the password always remains a fallback. Disabling
// is always allowed.
func (m *Manager) SetHelloEnabled(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if enabled && (m.rec == nil || m.rec.Password == "") {
		return ErrNoPassword
	}
	if m.rec == nil {
		m.rec = &authRecord{Version: authVersion}
	}
	if m.rec.HelloEnabled == enabled {
		return nil
	}
	prev := m.rec.HelloEnabled
	m.rec.HelloEnabled = enabled
	if err := saveAuth(m.authDir, m.rec); err != nil {
		m.rec.HelloEnabled = prev
		return err
	}
	return nil
}

// SetPassword sets the first password or changes the current one. When a
// password already exists and the library is locked, old must match it; while
// unlocked the old password may be empty. Old-password checks share the unlock
// rate limit (backoff window and failure counting), so this cannot be used as
// a guessing oracle. A successful change locks the private library, as
// required by the lock triggers.
func (m *Manager) SetPassword(old, new string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if utf8.RuneCountInString(new) < MinPasswordLen {
		return ErrWeakPassword
	}
	now := m.now()
	// Apply the idle timeout first: an expired session must not skip the
	// old-password check.
	m.expireLocked(now)
	if m.rec != nil && m.rec.Password != "" && !m.unlocked {
		if err := m.verifyPasswordLocked(old, now); err != nil {
			return err
		}
	}
	hash, err := HashPassword(new)
	if err != nil {
		return err
	}
	if m.rec == nil {
		m.rec = &authRecord{Version: authVersion}
	}
	prev := *m.rec
	m.rec.Password = hash
	if err := saveAuth(m.authDir, m.rec); err != nil {
		*m.rec = prev
		return err
	}
	m.lockLocked()
	m.fails = 0
	m.lockedUntil = time.Time{}
	return nil
}

// Reset clears the password and disables Windows Hello and locks the manager.
// It is only allowed while the library is unlocked (including an unexpired
// idle session); while locked it returns ErrLocked. There is no API-level
// recovery for a forgotten password: deleting private.auth from the local
// filesystem is the documented recovery path (local file trust boundary).
// Item private flags in the library are untouched; the user can set a new
// password afterwards and see them again.
func (m *Manager) Reset() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireLocked(m.now())
	if !m.unlocked {
		return ErrLocked
	}
	prev := authRecord{Version: authVersion}
	if m.rec != nil {
		prev = *m.rec
	}
	m.rec = &authRecord{Version: authVersion}
	if err := saveAuth(m.authDir, m.rec); err != nil {
		m.rec = &prev
		return err
	}
	m.lockLocked()
	m.fails = 0
	m.lockedUntil = time.Time{}
	return nil
}

// unlockLocked grants an unlock session starting at now and clears the
// failure counters.
func (m *Manager) unlockLocked(now time.Time) {
	m.unlocked = true
	m.lastActivity = now
	m.fails = 0
	m.lockedUntil = time.Time{}
}

// lockLocked clears the in-memory session. Failure counters are kept so a
// backoff window survives a manual lock.
func (m *Manager) lockLocked() {
	m.unlocked = false
	m.lastActivity = time.Time{}
}

// idleExpired reports whether the unlocked session has been idle past the
// auto-lock timeout. 0 disables the timeout.
func (m *Manager) idleExpired(now time.Time) bool {
	if m.autoLockMinutes <= 0 {
		return false
	}
	return now.Sub(m.lastActivity) >= time.Duration(m.autoLockMinutes)*time.Minute
}

// expireLocked locks an expired session. Callers hold m.mu.
func (m *Manager) expireLocked(now time.Time) {
	if m.unlocked && m.idleExpired(now) {
		m.lockLocked()
	}
}

// recordFailure counts a wrong password and starts/extends the backoff window
// once maxUnlockFails consecutive failures are reached: 30s, 60s, 120s, ...
// capped at rateLimitMax.
func (m *Manager) recordFailure(now time.Time) {
	m.fails++
	if m.fails < maxUnlockFails {
		return
	}
	n := m.fails - maxUnlockFails
	if n > 10 {
		m.lockedUntil = now.Add(rateLimitMax)
		return
	}
	backoff := rateLimitBase * time.Duration(1<<uint(n))
	if backoff > rateLimitMax {
		backoff = rateLimitMax
	}
	m.lockedUntil = now.Add(backoff)
}
