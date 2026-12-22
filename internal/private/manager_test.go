package private

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestManager(t *testing.T, dir string) (*Manager, *fakeClock) {
	t.Helper()
	m, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	clk := &fakeClock{t: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	m.now = clk.now
	return m, clk
}

func TestPrivateManagerStartupLocked(t *testing.T) {
	dir := t.TempDir()
	m, _ := newTestManager(t, dir)
	if !m.Status(false).Locked {
		t.Fatal("new manager must start locked")
	}
	if m.Unlocked() {
		t.Fatal("new manager must not be unlocked")
	}
	st := m.Status(true)
	if st.Enabled || !st.Locked || !st.HelloAvailable || st.HelloEnabled || st.AutoLockMinutes != 10 || st.LastActivity != 0 {
		t.Fatalf("unexpected startup status: %+v", st)
	}
}

func TestPrivatePasswordRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m, _ := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetPassword("", "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak password: got %v, want ErrWeakPassword", err)
	}
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	if m.Unlocked() {
		t.Fatal("setting a password must lock the manager")
	}

	raw, err := os.ReadFile(authPath(dir))
	if err != nil {
		t.Fatalf("read auth file: %v", err)
	}
	if strings.Contains(string(raw), "secret1") {
		t.Fatal("auth file must not contain the plaintext password")
	}

	m2, _ := newTestManager(t, dir)
	m2.SetConfig(true, 10)
	if m2.HelloEnabled() {
		t.Fatal("unexpected hello state on fresh record")
	}
	ok, err := VerifyPassword("secret1", m2.rec.Password)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(correct) = %v, %v; want true, nil", ok, err)
	}
	ok, err = VerifyPassword("wrong-pass", m2.rec.Password)
	if err != nil || ok {
		t.Fatalf("VerifyPassword(wrong) = %v, %v; want false, nil", ok, err)
	}
	if err := m2.UnlockPassword("wrong-pass"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("wrong unlock: got %v, want ErrInvalidPassword", err)
	}
	if err := m2.UnlockPassword("secret1"); err != nil {
		t.Fatalf("correct unlock: %v", err)
	}
	if !m2.Unlocked() || m2.Status(false).Locked {
		t.Fatal("manager should be unlocked")
	}
}

func TestPrivateHashFormat(t *testing.T) {
	encoded, err := HashPassword("secret1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(encoded, "secret1") {
		t.Fatal("encoded hash leaks the password")
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(encoded), &doc); err != nil {
		t.Fatalf("encoded hash is not JSON: %v", err)
	}
	if doc["algo"] != "argon2id" {
		t.Fatalf("algo = %v, want argon2id", doc["algo"])
	}
	for _, k := range []string{"salt", "time", "memory", "threads", "keyLen", "hash"} {
		if _, ok := doc[k]; !ok {
			t.Fatalf("encoded hash missing %q", k)
		}
	}
	if _, err := HashPassword("short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("HashPassword(short) = %v, want ErrWeakPassword", err)
	}
	if _, err := VerifyPassword("secret1", "not-json"); err == nil {
		t.Fatal("VerifyPassword on malformed hash must error")
	}
	// Two hashes of the same password must differ (random salt).
	other, err := HashPassword("secret1")
	if err != nil {
		t.Fatal(err)
	}
	if other == encoded {
		t.Fatal("hashes of the same password must use distinct salts")
	}
}

func TestPrivateUnlockRateLimit(t *testing.T) {
	dir := t.TempDir()
	m, clk := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.UnlockPassword("x"); !errors.Is(err, ErrNoPassword) {
		t.Fatalf("unlock without password: got %v, want ErrNoPassword", err)
	}
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := m.UnlockPassword("bad-pass"); !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("attempt %d: got %v, want ErrInvalidPassword", i+1, err)
		}
	}
	if err := m.UnlockPassword("secret1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("6th attempt: got %v, want ErrRateLimited", err)
	}
	clk.advance(29 * time.Second)
	if err := m.UnlockPassword("secret1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("after 29s: got %v, want ErrRateLimited", err)
	}
	clk.advance(2 * time.Second)
	if err := m.UnlockPassword("bad-pass"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("after 31s wrong password: got %v, want ErrInvalidPassword", err)
	}
	// Consecutive failures back off longer: second block is 60s.
	if err := m.UnlockPassword("secret1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("after re-failing: got %v, want ErrRateLimited", err)
	}
	clk.advance(31 * time.Second)
	if err := m.UnlockPassword("secret1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("31s into second block: got %v, want ErrRateLimited", err)
	}
	clk.advance(30 * time.Second)
	if err := m.UnlockPassword("secret1"); err != nil {
		t.Fatalf("after second block: %v", err)
	}
	if !m.Unlocked() {
		t.Fatal("should be unlocked after successful retry")
	}
}

func TestPrivateAutoLock(t *testing.T) {
	dir := t.TempDir()
	m, clk := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := m.UnlockPassword("secret1"); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(false); st.Locked || st.LastActivity != clk.t.Unix() {
		t.Fatalf("just unlocked status: %+v", st)
	}
	clk.advance(9 * time.Minute)
	if !m.Unlocked() {
		t.Fatal("9 minutes idle must stay unlocked")
	}
	m.Touch()
	clk.advance(9 * time.Minute)
	if !m.Unlocked() {
		t.Fatal("Touch must refresh the idle timer")
	}
	clk.advance(time.Minute)
	if m.Unlocked() {
		t.Fatal("10 minutes after last activity must auto-lock")
	}
	if !m.Status(false).Locked {
		t.Fatal("Status must report locked after auto-lock timeout")
	}

	// 0 disables auto-lock.
	m.SetConfig(true, 0)
	if err := m.UnlockPassword("secret1"); err != nil {
		t.Fatal(err)
	}
	clk.advance(24 * time.Hour)
	if !m.Unlocked() {
		t.Fatal("auto_lock_minutes=0 must never auto-lock")
	}

	// Disabling the private library locks immediately.
	m.SetConfig(false, 0)
	if m.Unlocked() {
		t.Fatal("disabling must lock")
	}
	if err := m.UnlockPassword("secret1"); !errors.Is(err, ErrLocked) {
		t.Fatalf("unlock while disabled: got %v, want ErrLocked", err)
	}
}

func TestPrivateLockAndTouch(t *testing.T) {
	dir := t.TempDir()
	m, clk := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := m.UnlockPassword("secret1"); err != nil {
		t.Fatal(err)
	}
	clk.advance(5 * time.Minute)
	m.Lock()
	if m.Unlocked() || !m.Status(false).Locked {
		t.Fatal("Lock must lock immediately")
	}
	if st := m.Status(false); st.LastActivity != 0 {
		t.Fatalf("locked status must clear LastActivity, got %d", st.LastActivity)
	}
	// Touch while locked must not unlock or move LastActivity.
	m.Touch()
	if m.Unlocked() || m.Status(false).LastActivity != 0 {
		t.Fatal("Touch while locked must be a no-op")
	}
	// Expired session cannot be revived by Touch.
	if err := m.UnlockPassword("secret1"); err != nil {
		t.Fatal(err)
	}
	clk.advance(11 * time.Minute)
	m.Touch()
	if m.Unlocked() {
		t.Fatal("Touch after expiry must not revive the session")
	}
}

func TestPrivateSetPasswordAndReset(t *testing.T) {
	dir := t.TempDir()
	m, _ := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPassword("", "newpass1"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("changing password while locked without old: got %v, want ErrInvalidPassword", err)
	}
	if err := m.SetPassword("bad-old", "newpass1"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("changing password with wrong old: got %v, want ErrInvalidPassword", err)
	}
	if err := m.SetPassword("secret1", "newpass1"); err != nil {
		t.Fatalf("change password: %v", err)
	}
	if m.Unlocked() {
		t.Fatal("password change must lock")
	}
	if err := m.UnlockPassword("secret1"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("old password must stop working, got %v", err)
	}
	// While unlocked the old password is not required.
	if err := m.UnlockPassword("newpass1"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPassword("", "thirdpw1"); err != nil {
		t.Fatalf("change password while unlocked: %v", err)
	}
	if m.Unlocked() {
		t.Fatal("password change must lock even when previously unlocked")
	}

	// Reset clears password and hello but only while unlocked.
	if err := m.SetHelloEnabled(true); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(authPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Reset(); !errors.Is(err, ErrLocked) {
		t.Fatalf("Reset while locked: got %v, want ErrLocked", err)
	}
	after, err := os.ReadFile(authPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("Reset while locked must not touch the auth file")
	}
	// The password still works after a refused reset, and the password
	// survives a reload (no reset happened).
	m2, _ := newTestManager(t, dir)
	m2.SetConfig(true, 10)
	if err := m2.UnlockPassword("thirdpw1"); err != nil {
		t.Fatalf("password after refused reset: %v", err)
	}
	if err := m2.Reset(); err != nil {
		t.Fatalf("Reset while unlocked: %v", err)
	}
	if m2.Unlocked() {
		t.Fatal("Reset must lock")
	}
	if m2.HelloEnabled() {
		t.Fatal("Reset must clear hello")
	}
	if err := m2.UnlockPassword("thirdpw1"); !errors.Is(err, ErrNoPassword) {
		t.Fatalf("after reset: got %v, want ErrNoPassword", err)
	}
	m3, _ := newTestManager(t, dir)
	m3.SetConfig(true, 10)
	if m3.HelloEnabled() {
		t.Fatal("Reset must persist cleared hello")
	}
	if err := m3.UnlockPassword("anything"); !errors.Is(err, ErrNoPassword) {
		t.Fatalf("reloaded after reset: got %v, want ErrNoPassword", err)
	}
}

func TestPrivateResetRequiresUnexpiredUnlock(t *testing.T) {
	dir := t.TempDir()
	m, clk := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := m.UnlockPassword("secret1"); err != nil {
		t.Fatal(err)
	}
	// An idle-expired session is locked even though the in-memory flag was
	// never cleared explicitly.
	clk.advance(11 * time.Minute)
	if err := m.Reset(); !errors.Is(err, ErrLocked) {
		t.Fatalf("Reset after idle expiry: got %v, want ErrLocked", err)
	}
	if err := m.UnlockPassword("secret1"); err != nil {
		t.Fatalf("password must still exist after refused reset: %v", err)
	}
	if err := m.Reset(); err != nil {
		t.Fatalf("Reset while freshly unlocked: %v", err)
	}
}

func TestPrivateSetPasswordSharesRateLimit(t *testing.T) {
	dir := t.TempDir()
	m, clk := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	// Wrong old passwords through SetPassword count toward the unlock rate
	// limit; the 5th consecutive failure starts the backoff window.
	for i := 0; i < 5; i++ {
		if err := m.SetPassword("bad-pass", "newpass1"); !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("attempt %d: got %v, want ErrInvalidPassword", i+1, err)
		}
	}
	if err := m.SetPassword("secret1", "newpass1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("correct old during backoff: got %v, want ErrRateLimited", err)
	}
	if err := m.SetPassword("", "newpass1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("empty old during backoff: got %v, want ErrRateLimited", err)
	}
	if err := m.UnlockPassword("secret1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("unlock during shared backoff: got %v, want ErrRateLimited", err)
	}
	clk.advance(31 * time.Second)
	if err := m.SetPassword("secret1", "newpass1"); err != nil {
		t.Fatalf("SetPassword after backoff: %v", err)
	}
	if err := m.UnlockPassword("newpass1"); err != nil {
		t.Fatalf("new password after change: %v", err)
	}
}

func TestPrivateSetPasswordExpiredSessionNeedsOld(t *testing.T) {
	dir := t.TempDir()
	m, clk := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := m.UnlockPassword("secret1"); err != nil {
		t.Fatal(err)
	}
	clk.advance(11 * time.Minute)
	if err := m.SetPassword("", "newpass1"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("expired session skipped old password: got %v, want ErrInvalidPassword", err)
	}
	if err := m.SetPassword("secret1", "newpass1"); err != nil {
		t.Fatalf("expired session with correct old: %v", err)
	}
}

func TestPrivateRateLimitCap(t *testing.T) {
	dir := t.TempDir()
	m, clk := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	// The first four failures do not start a backoff window.
	for i := 0; i < maxUnlockFails-1; i++ {
		if err := m.UnlockPassword("bad-pass"); !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("failure %d: got %v, want ErrInvalidPassword", i+1, err)
		}
		if !m.lockedUntil.IsZero() {
			t.Fatalf("failure %d must not start backoff", i+1)
		}
	}
	if err := m.UnlockPassword("bad-pass"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("5th failure: got %v, want ErrInvalidPassword", err)
	}
	// 5 failures -> 30s, then each further failure doubles: 60s, 120s, 240s,
	// and 480s is capped at 300s; the cap holds for further failures too.
	want := []time.Duration{30 * time.Second, 60 * time.Second, 120 * time.Second, 240 * time.Second, 300 * time.Second, 300 * time.Second}
	for i, w := range want {
		if got := m.lockedUntil.Sub(clk.t); got != w {
			t.Fatalf("backoff %d = %v, want %v", i, got, w)
		}
		if i == len(want)-1 {
			break
		}
		// One second before expiry is still rate limited.
		clk.advance(w - time.Second)
		if err := m.UnlockPassword("secret1"); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("one second before end of %v backoff: got %v, want ErrRateLimited", w, err)
		}
		// Exactly at expiry a wrong attempt is allowed and sets the next backoff.
		clk.advance(time.Second)
		if err := m.UnlockPassword("bad-pass"); !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("after %v backoff: got %v, want ErrInvalidPassword", w, err)
		}
	}
}

func TestPrivateHelloRequiresPassword(t *testing.T) {
	dir := t.TempDir()
	m, _ := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetHelloEnabled(true); !errors.Is(err, ErrNoPassword) {
		t.Fatalf("hello without password: got %v, want ErrNoPassword", err)
	}
	if m.HelloEnabled() {
		t.Fatal("hello must stay disabled without a password")
	}
	if err := m.SetHelloEnabled(false); err != nil {
		t.Fatalf("disabling hello without password: %v", err)
	}
}

func TestPrivateSetConfigClampsAutoLock(t *testing.T) {
	dir := t.TempDir()
	m, _ := newTestManager(t, dir)
	m.SetConfig(true, -5)
	if got := m.Status(false).AutoLockMinutes; got != 0 {
		t.Fatalf("negative auto lock = %d, want 0", got)
	}
	m.SetConfig(true, 99999)
	if got := m.Status(false).AutoLockMinutes; got != MaxAutoLockMinutes {
		t.Fatalf("huge auto lock = %d, want %d", got, MaxAutoLockMinutes)
	}
}

func TestPrivateAuthFileErrors(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Fatal("New(\"\") must fail")
	}
	dir := t.TempDir()
	if err := os.WriteFile(authPath(dir), []byte("not a valid auth file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir); err == nil {
		t.Fatal("New must fail on a corrupt/undecryptable auth file")
	}
	// An empty file is treated as a fresh record.
	dir2 := t.TempDir()
	if err := os.WriteFile(authPath(dir2), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(dir2)
	if err != nil {
		t.Fatalf("New on empty auth file: %v", err)
	}
	if m.HelloEnabled() {
		t.Fatal("empty auth file must load as no password, hello off")
	}
}

func TestPrivateVerifyPasswordRejectsTamperedParams(t *testing.T) {
	encoded, err := HashPassword("secret1")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(encoded), &doc); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]any{"time": 11, "memory": 2 * 1024 * 1024, "threads": 65, "keyLen": 2048} {
		bad := make(map[string]any, len(doc))
		for kk, vv := range doc {
			bad[kk] = vv
		}
		bad[k] = v
		raw, err := json.Marshal(bad)
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := VerifyPassword("secret1", string(raw)); err == nil || ok {
			t.Fatalf("tampered %s=%v must be rejected, got ok=%v err=%v", k, v, ok, err)
		}
	}
}

func TestPrivateHello(t *testing.T) {
	dir := t.TempDir()
	m, _ := newTestManager(t, dir)
	m.SetConfig(true, 10)
	if err := m.SetPassword("", "secret1"); err != nil {
		t.Fatal(err)
	}
	if err := m.UnlockHello(); !errors.Is(err, ErrHelloUnavailable) {
		t.Fatalf("hello before enabling: got %v, want ErrHelloUnavailable", err)
	}
	if err := m.SetHelloEnabled(true); err != nil {
		t.Fatal(err)
	}
	if !m.HelloEnabled() || !m.Status(true).HelloEnabled {
		t.Fatal("hello should be enabled")
	}
	m2, _ := newTestManager(t, dir)
	m2.SetConfig(true, 10)
	if !m2.HelloEnabled() {
		t.Fatal("hello enabled state must persist")
	}
	if err := m2.UnlockHello(); err != nil {
		t.Fatalf("UnlockHello: %v", err)
	}
	if !m2.Unlocked() {
		t.Fatal("UnlockHello should unlock")
	}
	// Turning hello off locks nothing by itself, but future hello unlock fails.
	if err := m2.SetHelloEnabled(false); err != nil {
		t.Fatal(err)
	}
	m2.Lock()
	if err := m2.UnlockHello(); !errors.Is(err, ErrHelloUnavailable) {
		t.Fatalf("hello after disabling: got %v, want ErrHelloUnavailable", err)
	}
	// Hello unlock requires the library to be enabled.
	m2.SetConfig(false, 10)
	if err := m2.UnlockHello(); !errors.Is(err, ErrLocked) {
		t.Fatalf("hello while disabled: got %v, want ErrLocked", err)
	}
}
