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

	// Reset clears password and hello but fails nothing else.
	if err := m.SetHelloEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err := m.Reset(); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if m.HelloEnabled() {
		t.Fatal("Reset must clear hello")
	}
	if err := m.UnlockPassword("thirdpw1"); !errors.Is(err, ErrNoPassword) {
		t.Fatalf("after reset: got %v, want ErrNoPassword", err)
	}
	m2, _ := newTestManager(t, dir)
	m2.SetConfig(true, 10)
	if m2.HelloEnabled() {
		t.Fatal("Reset must persist cleared hello")
	}
	if err := m2.UnlockPassword("anything"); !errors.Is(err, ErrNoPassword) {
		t.Fatalf("reloaded after reset: got %v, want ErrNoPassword", err)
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
