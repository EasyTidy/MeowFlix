package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
)

type fakePrivateClock struct{ t time.Time }

func (c *fakePrivateClock) now() time.Time          { return c.t }
func (c *fakePrivateClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func enabledPrivateConfig(minutes int) config.PrivateConfig {
	return config.PrivateConfig{Enabled: true, AutoLockMinutes: minutes, HideWhenLocked: true}
}

func waitUntil(t *testing.T, d time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}

func TestLockTriggers(t *testing.T) {
	t.Run("disabling private locks immediately", func(t *testing.T) {
		d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
		d.configurePrivate(enabledPrivateConfig(10))
		if err := d.PrivateSetPassword("", "secret1"); err != nil {
			t.Fatal(err)
		}
		if err := d.PrivateUnlock("password", "secret1"); err != nil {
			t.Fatal(err)
		}
		if !d.PrivateUnlocked() {
			t.Fatal("setup: expected unlocked")
		}
		disabled := enabledPrivateConfig(10)
		disabled.Enabled = false
		d.configurePrivate(disabled)
		if d.PrivateUnlocked() {
			t.Fatal("disabling private.enabled must lock immediately")
		}
		if st := d.PrivateStatus(); !st.Locked || st.Enabled {
			t.Fatalf("status after disable = %+v", st)
		}
	})

	t.Run("changing password locks", func(t *testing.T) {
		d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
		d.configurePrivate(enabledPrivateConfig(10))
		if err := d.PrivateSetPassword("", "secret1"); err != nil {
			t.Fatal(err)
		}
		if err := d.PrivateUnlock("password", "secret1"); err != nil {
			t.Fatal(err)
		}
		if err := d.PrivateSetPassword("", "newpass1"); err != nil {
			t.Fatalf("change password while unlocked: %v", err)
		}
		if d.PrivateUnlocked() {
			t.Fatal("changing the password must lock")
		}
		if err := d.PrivateUnlock("password", "newpass1"); err != nil {
			t.Fatalf("unlock with new password: %v", err)
		}
	})

	t.Run("reload keeps unlocked state but a new manager starts locked", func(t *testing.T) {
		dir := t.TempDir()
		configPath := filepath.Join(dir, "meowflix.yaml")
		d := New(Options{ConfigPath: configPath})
		d.configurePrivate(enabledPrivateConfig(10))
		if err := d.PrivateSetPassword("", "secret1"); err != nil {
			t.Fatal(err)
		}
		if err := d.PrivateUnlock("password", "secret1"); err != nil {
			t.Fatal(err)
		}
		// A hot reload re-applies private config to the same Manager: the
		// unlocked session survives (and playback is not interrupted).
		d.configurePrivate(enabledPrivateConfig(25))
		if !d.PrivateUnlocked() {
			t.Fatal("reload must not change the unlocked state")
		}
		if st := d.PrivateStatus(); st.Locked || st.AutoLockMinutes != 25 {
			t.Fatalf("status after reload = %+v", st)
		}

		// A fresh daemon/Manager for the same credential file starts locked.
		d2 := New(Options{ConfigPath: configPath})
		d2.configurePrivate(enabledPrivateConfig(25))
		if d2.PrivateUnlocked() {
			t.Fatal("new Manager must start locked")
		}
		if st := d2.PrivateStatus(); !st.Enabled || !st.Locked {
			t.Fatalf("new daemon status = %+v", st)
		}
		if err := d2.PrivateUnlock("password", "secret1"); err != nil {
			t.Fatalf("unlock on new daemon: %v", err)
		}
	})

	t.Run("idle timeout uses injected clock and Touch refreshes it", func(t *testing.T) {
		dir := t.TempDir()
		clk := &fakePrivateClock{t: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
		m, err := private.NewWithClock(dir, clk.now)
		if err != nil {
			t.Fatal(err)
		}
		m.SetConfig(true, 10)
		if err := m.SetPassword("", "secret1"); err != nil {
			t.Fatal(err)
		}
		if err := m.UnlockPassword("secret1"); err != nil {
			t.Fatal(err)
		}
		d := New(Options{ConfigPath: filepath.Join(dir, "meowflix.yaml")})
		d.privateMu.Lock()
		d.privateMgr = m
		d.privateMu.Unlock()

		if !d.PrivateUnlocked() {
			t.Fatal("setup: expected unlocked")
		}
		clk.advance(9 * time.Minute)
		if !d.PrivateUnlocked() {
			t.Fatal("9 idle minutes must stay unlocked")
		}
		d.PrivateTouch()
		clk.advance(9 * time.Minute)
		if !d.PrivateUnlocked() {
			t.Fatal("PrivateTouch must refresh the idle timeout")
		}
		clk.advance(time.Minute)
		if d.PrivateUnlocked() {
			t.Fatal("auto_lock_minutes expiry must lock the daemon")
		}
		if st := d.PrivateStatus(); !st.Locked {
			t.Fatalf("status after idle timeout = %+v", st)
		}
		// Touch while locked/disabled is a harmless no-op.
		d.PrivateTouch()
		if d.PrivateUnlocked() {
			t.Fatal("Touch must not revive an expired session")
		}
	})

	t.Run("desktop session lock triggers lock and event", func(t *testing.T) {
		d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
		d.configurePrivate(enabledPrivateConfig(10))
		if err := d.PrivateSetPassword("", "secret1"); err != nil {
			t.Fatal(err)
		}
		if err := d.PrivateUnlock("password", "secret1"); err != nil {
			t.Fatal(err)
		}
		events, _, cancel := d.events.Subscribe()
		defer cancel()

		// lockTrigger is the hook the session watcher calls when the desktop
		// locks or wakes from sleep; tests inject it directly.
		lockTrigger := d.onSessionLock
		lockTrigger()
		if d.PrivateUnlocked() {
			t.Fatal("session lock trigger must lock the private library")
		}
		select {
		case ev := <-events:
			if ev.Name != ui.EventPrivate {
				t.Fatalf("event name = %q, want %q", ev.Name, ui.EventPrivate)
			}
			pe, ok := ev.Data.(ui.PrivateEvent)
			if !ok || !pe.Locked {
				t.Fatalf("event data = %#v, want locked private event", ev.Data)
			}
		case <-time.After(time.Second):
			t.Fatal("session lock did not publish a private lock event")
		}
		// Locking again while already locked is a no-op.
		lockTrigger()
		if d.PrivateUnlocked() {
			t.Fatal("repeated session lock must keep it locked")
		}
	})

	t.Run("watcher polls session state and locks", func(t *testing.T) {
		oldInterval := privateLockPollInterval
		oldProbe := sessionStateLocked
		defer func() {
			privateLockPollInterval = oldInterval
			sessionStateLocked = oldProbe
		}()
		privateLockPollInterval = 5 * time.Millisecond
		var locked atomic.Bool
		sessionStateLocked = func() bool { return locked.Load() }

		d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
		d.configurePrivate(enabledPrivateConfig(10))
		if err := d.PrivateSetPassword("", "secret1"); err != nil {
			t.Fatal(err)
		}
		if err := d.PrivateUnlock("password", "secret1"); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			d.watchPrivateLock(ctx)
			close(done)
		}()
		defer func() {
			cancel()
			<-done
		}()
		time.Sleep(20 * time.Millisecond)
		if !d.PrivateUnlocked() {
			t.Fatal("unlocked session must stay unlocked while the desktop is active")
		}
		locked.Store(true)
		if !waitUntil(t, time.Second, func() bool { return !d.PrivateUnlocked() }) {
			t.Fatal("watcher did not lock after the session locked")
		}
	})

	t.Run("sleep resume detection", func(t *testing.T) {
		start := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		if privateResumed(start, start.Add(30*time.Second), 30*time.Second) {
			t.Fatal("a normal poll interval must not count as resume")
		}
		if !privateResumed(start, start.Add(5*time.Minute), 30*time.Second) {
			t.Fatal("a wall-clock jump across sleep must count as resume")
		}
	})
}

func TestDisablingPrivatePublishesLockEvent(t *testing.T) {
	d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
	d.configurePrivate(enabledPrivateConfig(10))
	if err := d.PrivateSetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := d.PrivateUnlock("password", "secret1"); err != nil {
		t.Fatal(err)
	}
	events, _, cancel := d.events.Subscribe()
	defer cancel()

	disabled := enabledPrivateConfig(10)
	disabled.Enabled = false
	d.configurePrivate(disabled)
	select {
	case ev := <-events:
		pe, ok := ev.Data.(ui.PrivateEvent)
		if ev.Name != ui.EventPrivate || !ok || !pe.Locked {
			t.Fatalf("disabling private event = %s %#v, want locked private event", ev.Name, ev.Data)
		}
	case <-time.After(time.Second):
		t.Fatal("disabling private did not publish a lock event")
	}

	// Re-applying the disabled config while already locked stays quiet.
	d.configurePrivate(disabled)
	select {
	case ev := <-events:
		t.Fatalf("unexpected event while already locked: %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestSourceStreamTokenRejectsLockedPrivate(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "public.mkv"), []byte("PUBLIC-DATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.mkv"), []byte("SECRET-DATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	d := New(Options{ConfigPath: filepath.Join(t.TempDir(), "meowflix.yaml")})
	d.local.Store(st)
	cfgJSON, _ := json.Marshal(source.Config{Kind: "local", Root: root})
	srcID, err := st.SaveMediaSource(scrape.MediaSourceRow{
		Kind: "local", Name: "Local Source", ConfigJSON: string(cfgJSON), Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	lib, err := st.AddLibraryFullSource("Movies", fmt.Sprintf("source://%d/", srcID), "movies", srcID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib.ID, []*scrape.Item{
		{Key: "m:public", Kind: scrape.KindMovie, Title: "Public", Paths: []string{"/public.mkv"}},
		{Key: "m:secret", Kind: scrape.KindMovie, Title: "Secret", Paths: []string{"/secret.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}
	secret, err := st.ItemByKey(scrape.KindMovie, "m:secret")
	if err != nil || secret == nil {
		t.Fatalf("secret item: %v %v", secret, err)
	}
	if err := st.SetPrivate([]int64{secret.ID}, true); err != nil {
		t.Fatal(err)
	}
	// A second source has an item with the same relative path "/secret.mkv".
	// Private flags are scoped to their source: this one stays signable.
	src2ID, err := st.SaveMediaSource(scrape.MediaSourceRow{
		Kind: "local", Name: "Other Source", ConfigJSON: string(cfgJSON), Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	lib2, err := st.AddLibraryFullSource("Other Movies", fmt.Sprintf("source://%d/", src2ID), "movies", src2ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceItems(lib2.ID, []*scrape.Item{
		{Key: "m:other", Kind: scrape.KindMovie, Title: "Other Source Item", Paths: []string{"/secret.mkv"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Locked: signing a token for a private item's source path is refused;
	// public paths and the same path in another source still sign.
	if _, err := d.SourceStreamToken(srcID, "/secret.mkv", 60); err == nil ||
		!errors.Is(err, private.ErrLocked) || !strings.Contains(err.Error(), "private_locked") {
		t.Fatalf("locked private sign = %v, want private_locked / ErrLocked", err)
	}
	if _, err := d.SourceStreamToken(srcID, "/public.mkv", 60); err != nil {
		t.Fatalf("locked public sign: %v", err)
	}
	if _, err := d.SourceStreamToken(src2ID, "/secret.mkv", 60); err != nil {
		t.Fatalf("locked sign from another source with the same path: %v", err)
	}

	// Unlocked: signing the private path succeeds.
	d.configurePrivate(enabledPrivateConfig(10))
	if err := d.PrivateSetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := d.PrivateUnlock("password", "secret1"); err != nil {
		t.Fatal(err)
	}
	tok, err := d.SourceStreamToken(srcID, "/secret.mkv", 60)
	if err != nil {
		t.Fatalf("unlocked private sign: %v", err)
	}

	// Locking again refuses new private tokens but does not revoke an already
	// signed token (playback across lock keeps running until TTL).
	if err := d.PrivateLock(); err != nil {
		t.Fatal(err)
	}
	if d.PrivateUnlocked() {
		t.Fatal("setup: expected locked")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/stream/"+tok, nil)
	d.ServeSourceStream(rec, req, tok)
	if rec.Code != 200 || rec.Body.String() != "SECRET-DATA" {
		t.Fatalf("previously signed token after lock: %d %q, want 200 SECRET-DATA", rec.Code, rec.Body.String())
	}
	if _, err := d.SourceStreamToken(srcID, "/secret.mkv", 60); !errors.Is(err, private.ErrLocked) {
		t.Fatalf("re-signing while locked = %v, want ErrLocked", err)
	}
}
