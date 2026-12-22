// Package winhello wraps the Windows Hello user-consent prompt
// (Windows.Security.Credentials.UI.UserConsentVerifier) used to unlock the
// private library.
//
// The prompt is a system UI that requires an interactive desktop session.
// Outside Windows, or when no PIN/biometric credential is configured, it
// reports unavailable so callers fall back to the password. Every failure is
// returned as one of the sentinel errors below; callers never need to inspect
// platform specifics.
package winhello

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrUnavailable reports that Windows Hello cannot verify this user on this
	// machine right now (non-Windows, no PIN/biometrics configured, disabled by
	// policy, no device, or no interactive session).
	ErrUnavailable = errors.New("windows hello is not available")
	// ErrCanceled reports that the user dismissed the verification prompt.
	ErrCanceled = errors.New("windows hello verification was canceled")
	// ErrFailed reports any other verification failure (device busy, retries
	// exhausted, bridge failure).
	ErrFailed = errors.New("windows hello verification failed")
)

// UserConsentVerificationResult values (Windows.Security.Credentials.UI).
const (
	resultVerified         = 0
	resultDeviceNotPresent = 1
	resultNotConfigured    = 2
	resultDisabledByPolicy = 3
	resultDeviceBusy       = 4
	resultRetriesExhausted = 5
	resultCanceled         = 6
)

var (
	// VerifyFunc is what the HTTP handlers call to verify the user. Tests
	// replace it to simulate a successful or failed Windows Hello prompt.
	VerifyFunc = Verify
	// AvailableFunc is what the daemon calls to report hello_available. Tests
	// replace it so status calls never spawn a platform helper.
	AvailableFunc = Available
)

var (
	// checkAvailableFunc performs the platform capability probe. Tests replace
	// it to control probe timing without starting a helper process.
	checkAvailableFunc = checkAvailable
	// availabilityTTL is how long a probe result is served before a background
	// refresh is started.
	availabilityTTL = 30 * time.Second
)

var availCache struct {
	mu         sync.Mutex
	hasValue   bool
	ok         bool
	at         time.Time
	refreshing bool
	// generation is bumped by markHelloVerified so a probe that started before
	// the successful verification cannot overwrite its result with stale data.
	generation uint64
}

// Available reports whether Windows Hello can verify this user right now. It
// never blocks on the platform probe: it returns the cached result (false
// until the first probe completes) and, when the cache is missing or stale,
// starts a single background probe that refreshes the cache.
func Available() bool {
	availCache.mu.Lock()
	defer availCache.mu.Unlock()
	if !availCache.refreshing && (!availCache.hasValue || time.Since(availCache.at) >= availabilityTTL) {
		availCache.refreshing = true
		gen := availCache.generation
		go refreshAvailability(gen)
	}
	return availCache.ok
}

// refreshAvailability runs one probe and stores its result unless a verified
// result superseded this probe while it was in flight.
func refreshAvailability(gen uint64) {
	markAvailability(gen, probeAvailability())
}

func probeAvailability() (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return checkAvailableFunc()
}

func markAvailability(gen uint64, ok bool) {
	availCache.mu.Lock()
	defer availCache.mu.Unlock()
	if gen != availCache.generation {
		return
	}
	availCache.hasValue = true
	availCache.ok = ok
	availCache.at = time.Now()
	availCache.refreshing = false
}

// markHelloVerified refreshes the cached availability after a successful
// Windows Hello prompt so a stale "unavailable" does not linger. It also
// invalidates any probe already in flight.
func markHelloVerified() {
	availCache.mu.Lock()
	defer availCache.mu.Unlock()
	availCache.hasValue = true
	availCache.ok = true
	availCache.at = time.Now()
	availCache.generation++
	availCache.refreshing = false
}

// helperResult maps the bridge's parsed result to Verify's public error. Only
// the fixed sentinel errors are ever returned to callers; bridge details stay
// in the server log.
func helperResult(n int, parsed bool) error {
	if !parsed {
		return ErrFailed
	}
	return verificationError(n)
}

// verificationError maps a UserConsentVerificationResult value to a sentinel
// error; 0 (Verified) is nil.
func verificationError(result int) error {
	switch result {
	case resultVerified:
		return nil
	case resultDeviceNotPresent, resultNotConfigured, resultDisabledByPolicy:
		return ErrUnavailable
	case resultCanceled:
		return ErrCanceled
	default:
		// DeviceBusy, RetriesExhausted and unknown values.
		return ErrFailed
	}
}

// parseEnum extracts the integer result printed by the platform helper. It
// takes the last line so host noise before the result is ignored.
func parseEnum(out string) (int, bool) {
	s := strings.TrimSpace(out)
	if i := strings.LastIndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
	}
	if s == "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}
