package winhello

import (
	"errors"
	"runtime"
	"testing"
)

func TestHelloUnavailableOnNonWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows Hello availability depends on the host configuration")
	}
	if Available() {
		t.Fatal("Available() must be false outside Windows")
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
