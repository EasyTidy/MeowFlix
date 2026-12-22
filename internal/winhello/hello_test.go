package winhello

import (
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func waitRefreshIdle() {
	for {
		availCache.mu.Lock()
		idle := !availCache.refreshing
		availCache.mu.Unlock()
		if idle {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func TestHelloUnavailableOnNonWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows Hello availability depends on the host configuration")
	}
	if Available() {
		t.Fatal("Available() must be false outside Windows")
	}
	waitRefreshIdle()
	if Available() {
		t.Fatal("Available() must stay false outside Windows after the probe")
	}
	if err := Verify(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Verify() = %v, want ErrUnavailable", err)
	}
	if err := VerifyFunc(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("VerifyFunc() = %v, want ErrUnavailable", err)
	}
}

func TestVerifyFuncIsInjectable(t *testing.T) {
	orig := VerifyFunc
	t.Cleanup(func() { VerifyFunc = orig })

	VerifyFunc = func() error { return ErrCanceled }
	if err := VerifyFunc(); !errors.Is(err, ErrCanceled) {
		t.Fatalf("VerifyFunc() = %v, want ErrCanceled", err)
	}
	VerifyFunc = func() error { return nil }
	if err := VerifyFunc(); err != nil {
		t.Fatalf("VerifyFunc() = %v, want nil", err)
	}
}

func TestVerificationErrorMapping(t *testing.T) {
	cases := []struct {
		result int
		want   error
	}{
		{0, nil},            // Verified
		{1, ErrUnavailable}, // DeviceNotPresent
		{2, ErrUnavailable}, // NotConfiguredForUser
		{3, ErrUnavailable}, // DisabledByPolicy
		{4, ErrFailed},      // DeviceBusy
		{5, ErrFailed},      // RetriesExhausted
		{6, ErrCanceled},    // Canceled
		{99, ErrFailed},     // unknown
	}
	for _, tc := range cases {
		err := verificationError(tc.result)
		if tc.want == nil {
			if err != nil {
				t.Errorf("verificationError(%d) = %v, want nil", tc.result, err)
			}
			continue
		}
		if !errors.Is(err, tc.want) {
			t.Errorf("verificationError(%d) = %v, want %v", tc.result, err, tc.want)
		}
	}
}

func TestParseEnum(t *testing.T) {
	cases := []struct {
		out string
		val int
		ok  bool
	}{
		{"0", 0, true},
		{"6\r\n", 6, true},
		{"noise\r\n3\n", 3, true},
		{"", 0, false},
		{"Verified", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseEnum(tc.out)
		if ok != tc.ok || (ok && got != tc.val) {
			t.Errorf("parseEnum(%q) = %d,%v want %d,%v", tc.out, got, ok, tc.val, tc.ok)
		}
	}
}

func TestHelperResultReturnsFixedSentinels(t *testing.T) {
	cases := []struct {
		n      int
		parsed bool
		want   error
	}{
		{0, true, nil},
		{0, false, ErrFailed},
		{1, true, ErrUnavailable},
		{2, true, ErrUnavailable},
		{3, true, ErrUnavailable},
		{4, true, ErrFailed},
		{5, true, ErrFailed},
		{6, true, ErrCanceled},
		{99, true, ErrFailed},
	}
	for _, tc := range cases {
		err := helperResult(tc.n, tc.parsed)
		if tc.want == nil {
			if err != nil {
				t.Errorf("helperResult(%d,%v) = %v, want nil", tc.n, tc.parsed, err)
			}
			continue
		}
		// The error must be the bare sentinel (fixed text), never wrapped with
		// bridge stderr details.
		if err != tc.want {
			t.Errorf("helperResult(%d,%v) = %v, want exact sentinel %v", tc.n, tc.parsed, err, tc.want)
		}
	}
}

func resetAvailabilityCache() {
	availCache.mu.Lock()
	availCache.hasValue = false
	availCache.ok = false
	availCache.at = time.Time{}
	availCache.refreshing = false
	availCache.generation = 0
	availCache.mu.Unlock()
}

func waitAvailable(t *testing.T, want bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for Available() != want {
		if time.Now().After(deadline) {
			t.Fatalf("Available() did not become %v", want)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAvailableNeverBlocksAndRefreshesInBackground(t *testing.T) {
	origProbe := checkAvailableFunc
	origTTL := availabilityTTL
	t.Cleanup(func() {
		checkAvailableFunc = origProbe
		availabilityTTL = origTTL
		resetAvailabilityCache()
	})
	resetAvailabilityCache()

	var probes atomic.Int32
	started := make(chan struct{}, 4)
	release := make(chan bool)
	checkAvailableFunc = func() bool {
		probes.Add(1)
		started <- struct{}{}
		return <-release
	}

	// First call with an empty cache: returns immediately (false) and starts
	// exactly one background probe.
	result := make(chan bool, 1)
	go func() { result <- Available() }()
	select {
	case got := <-result:
		if got {
			t.Fatal("Available() = true before the probe finished")
		}
	case <-time.After(time.Second):
		t.Fatal("Available() blocked on the platform probe")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("background probe did not start")
	}
	// Calls while a probe is in flight return the cached value immediately and
	// never start a second probe.
	for i := 0; i < 3; i++ {
		if Available() {
			t.Fatal("Available() = true while first probe is still blocked")
		}
	}
	if probes.Load() != 1 {
		t.Fatalf("concurrent probes = %d, want 1", probes.Load())
	}
	release <- true
	waitAvailable(t, true)
	if probes.Load() != 1 {
		t.Fatalf("probes after first refresh = %d, want 1", probes.Load())
	}

	// A stale cache serves the previous value immediately and refreshes in the
	// background (stale-while-revalidate).
	availCache.mu.Lock()
	availCache.at = time.Now().Add(-2 * availabilityTTL)
	availCache.mu.Unlock()
	released := make(chan struct{})
	checkAvailableFunc = func() bool {
		probes.Add(1)
		started <- struct{}{}
		<-released
		return false
	}
	start := time.Now()
	if !Available() {
		t.Fatal("stale Available() must return the previous cached value (true)")
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("stale Available() waited for the refresh")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("stale background refresh did not start")
	}
	// Still serving the stale value while the refresh is blocked.
	if !Available() {
		t.Fatal("Available() should keep serving the stale value while refreshing")
	}
	close(released)
	waitAvailable(t, false)
	if probes.Load() != 2 {
		t.Fatalf("probes after stale refresh = %d, want 2", probes.Load())
	}
}

func TestMarkHelloVerifiedRefreshesCache(t *testing.T) {
	origProbe := checkAvailableFunc
	t.Cleanup(func() {
		checkAvailableFunc = origProbe
		resetAvailabilityCache()
	})
	resetAvailabilityCache()
	var probes atomic.Int32
	checkAvailableFunc = func() bool {
		probes.Add(1)
		return false
	}
	markHelloVerified()
	if !Available() {
		t.Fatal("Available() = false after a successful verification")
	}
	if probes.Load() != 0 {
		t.Fatalf("fresh cache must not start a probe, got %d", probes.Load())
	}
}

func TestVerifiedHelloIgnoresInFlightProbeResult(t *testing.T) {
	origProbe := checkAvailableFunc
	t.Cleanup(func() {
		checkAvailableFunc = origProbe
		resetAvailabilityCache()
	})
	resetAvailabilityCache()

	// Simulate a probe that started before a successful verification.
	availCache.mu.Lock()
	availCache.refreshing = true
	startedGen := availCache.generation
	availCache.mu.Unlock()

	markHelloVerified()
	markAvailability(startedGen, false)
	if !Available() {
		t.Fatal("stale in-flight probe overwrote the verified availability")
	}

	// A probe started after the verification still updates the cache normally.
	availCache.mu.Lock()
	availCache.refreshing = true
	nextGen := availCache.generation
	availCache.mu.Unlock()
	markAvailability(nextGen, false)
	if Available() {
		t.Fatal("a probe started after verification should still be applied")
	}
}
