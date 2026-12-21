package daemon

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/internal/winhello"
)

// installPrivateTestManager gives d a real Manager backed by a temp auth dir.
// Used by the visibility tests that need an unlocked private library without
// touching the lock-screen/config machinery.
func installPrivateTestManager(t *testing.T, d *Daemon, unlocked bool, password string) *private.Manager {
	t.Helper()
	m, err := private.New(t.TempDir())
	if err != nil {
		t.Fatalf("private.New: %v", err)
	}
	m.SetConfig(true, 10)
	if password != "" {
		if err := m.SetPassword("", password); err != nil {
			t.Fatalf("SetPassword: %v", err)
		}
		if unlocked {
			if err := m.UnlockPassword(password); err != nil {
				t.Fatalf("UnlockPassword: %v", err)
			}
		}
	}
	d.privateMu.Lock()
	d.privateMgr = m
	d.privateMu.Unlock()
	return m
}

func TestDaemonPrivateBackend(t *testing.T) {
	oldAvail := winhello.AvailableFunc
	t.Cleanup(func() { winhello.AvailableFunc = oldAvail })
	winhello.AvailableFunc = func() bool { return true }

	configPath := filepath.Join(t.TempDir(), "meowflix.yaml")
	d := New(Options{ConfigPath: configPath})
	d.configurePrivate(config.PrivateConfig{Enabled: true, AutoLockMinutes: 7, HideWhenLocked: true})

	st := d.PrivateStatus()
	if !st.Enabled || !st.Locked || !st.HelloAvailable || st.HelloEnabled || st.AutoLockMinutes != 7 || st.LastActivity != 0 {
		t.Fatalf("initial status = %+v", st)
	}
	if d.PrivateUnlocked() {
		t.Fatal("daemon must start locked")
	}

	if err := d.PrivateUnlock("password", "secret1"); !errors.Is(err, private.ErrNoPassword) {
		t.Fatalf("unlock without password = %v, want ErrNoPassword", err)
	}
	if err := d.PrivateSetPassword("", "short"); !errors.Is(err, private.ErrWeakPassword) {
		t.Fatalf("weak password = %v, want ErrWeakPassword", err)
	}
	if err := d.PrivateSetPassword("", "secret1"); err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	// Credentials are stored next to the config file.
	if _, err := os.Stat(filepath.Join(filepath.Dir(configPath), "private.auth")); err != nil {
		t.Fatalf("private.auth not next to config: %v", err)
	}

	if err := d.PrivateUnlock("password", "wrong"); !errors.Is(err, private.ErrInvalidPassword) {
		t.Fatalf("wrong password = %v, want ErrInvalidPassword", err)
	}
	if err := d.PrivateUnlock("bogus", "secret1"); err == nil {
		t.Fatal("unknown unlock method must fail")
	}
	if err := d.PrivateUnlock("hello", ""); !errors.Is(err, private.ErrHelloUnavailable) {
		t.Fatalf("hello unlock before enable = %v, want ErrHelloUnavailable", err)
	}
	if err := d.PrivateUnlock("password", "secret1"); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	if !d.PrivateUnlocked() {
		t.Fatal("unlock did not unlock")
	}
	st = d.PrivateStatus()
	if st.Locked || st.LastActivity == 0 {
		t.Fatalf("unlocked status = %+v", st)
	}

	if err := d.PrivateSetHello(true); err != nil {
		t.Fatalf("enable hello: %v", err)
	}
	if !d.PrivateStatus().HelloEnabled {
		t.Fatal("hello not enabled")
	}
	if err := d.PrivateLock(); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if d.PrivateUnlocked() {
		t.Fatal("lock did not lock")
	}
	if err := d.PrivateUnlock("hello", ""); err != nil {
		t.Fatalf("hello unlock: %v", err)
	}
	if !d.PrivateUnlocked() {
		t.Fatal("hello unlock did not unlock")
	}

	// Reset requires an unlocked session.
	if err := d.PrivateLock(); err != nil {
		t.Fatal(err)
	}
	if err := d.PrivateReset(); !errors.Is(err, private.ErrLocked) {
		t.Fatalf("locked reset = %v, want ErrLocked", err)
	}
	if err := d.PrivateUnlock("password", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := d.PrivateReset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	st = d.PrivateStatus()
	if !st.Locked || st.HelloEnabled {
		t.Fatalf("status after reset = %+v", st)
	}
	if err := d.PrivateUnlock("password", "secret1"); !errors.Is(err, private.ErrNoPassword) {
		t.Fatalf("unlock after reset = %v, want ErrNoPassword", err)
	}
}

func TestDaemonPrivateConfigAppliesLive(t *testing.T) {
	oldAvail := winhello.AvailableFunc
	t.Cleanup(func() { winhello.AvailableFunc = oldAvail })
	winhello.AvailableFunc = func() bool { return false }

	configPath := filepath.Join(t.TempDir(), "meowflix.yaml")
	d := New(Options{ConfigPath: configPath})
	d.configurePrivate(config.PrivateConfig{Enabled: true, AutoLockMinutes: 10, HideWhenLocked: true})
	if err := d.PrivateSetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := d.PrivateUnlock("password", "secret1"); err != nil {
		t.Fatal(err)
	}

	// Changing auto-lock applies live and keeps the session unlocked.
	d.configurePrivate(config.PrivateConfig{Enabled: true, AutoLockMinutes: 30, HideWhenLocked: true})
	if !d.PrivateUnlocked() || d.PrivateStatus().AutoLockMinutes != 30 {
		t.Fatalf("auto-lock change: unlocked=%v status=%+v", d.PrivateUnlocked(), d.PrivateStatus())
	}

	// Disabling the private library locks immediately and blocks unlocks.
	d.configurePrivate(config.PrivateConfig{Enabled: false, AutoLockMinutes: 30, HideWhenLocked: true})
	if d.PrivateUnlocked() {
		t.Fatal("disabling private must lock")
	}
	if st := d.PrivateStatus(); st.Enabled || !st.Locked {
		t.Fatalf("disabled status = %+v", st)
	}
	if err := d.PrivateUnlock("password", "secret1"); !errors.Is(err, private.ErrLocked) {
		t.Fatalf("unlock while disabled = %v, want ErrLocked", err)
	}

	// private config is applied live and must not restart the cast session.
	a := config.Default()
	b := a.Clone()
	b.Private = config.PrivateConfig{Enabled: true, AutoLockMinutes: 25, HideWhenLocked: true}
	if !coreEqual(a, b) {
		t.Fatal("private config changes must apply live, not restart the cast session")
	}
}

func TestPrivateStatusSkipsHelloProbeWhenDisabled(t *testing.T) {
	oldAvail := winhello.AvailableFunc
	t.Cleanup(func() { winhello.AvailableFunc = oldAvail })
	calls := 0
	winhello.AvailableFunc = func() bool {
		calls++
		return true
	}

	configPath := filepath.Join(t.TempDir(), "meowflix.yaml")
	d := New(Options{ConfigPath: configPath})
	d.configurePrivate(config.PrivateConfig{Enabled: false, AutoLockMinutes: 10, HideWhenLocked: true})

	st := d.PrivateStatus()
	if calls != 0 || st.HelloAvailable {
		t.Fatalf("disabled private probed hello: calls=%d status=%+v", calls, st)
	}
	// Repeated status polls while disabled still never probe.
	for i := 0; i < 3; i++ {
		_ = d.PrivateStatus()
	}
	if calls != 0 {
		t.Fatalf("disabled private status probed hello %d times", calls)
	}

	// Once enabled, configurePrivate pre-warms the capability probe so the first
	// status read reports the cached result instead of waiting on a background
	// probe.
	d.configurePrivate(config.PrivateConfig{Enabled: true, AutoLockMinutes: 10, HideWhenLocked: true})
	if calls != 1 {
		t.Fatalf("enabling private did not pre-warm hello probe: calls=%d", calls)
	}
	st = d.PrivateStatus()
	if calls != 2 || !st.HelloAvailable {
		t.Fatalf("enabled private status: calls=%d status=%+v", calls, st)
	}
}
