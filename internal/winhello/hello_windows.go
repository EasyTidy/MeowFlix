//go:build windows

package winhello

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
)

const (
	// createNoWindow keeps the bridge PowerShell from flashing a console
	// window; the Windows Hello prompt itself is system UI.
	createNoWindow = 0x08000000

	availTimeout  = 15 * time.Second
	verifyTimeout = 2 * time.Minute
	// availCacheTTL avoids spawning PowerShell for every status poll.
	availCacheTTL = 30 * time.Second

	// verifyMessage is shown inside the Windows Hello prompt.
	verifyMessage = "验证以解锁 MeowFlix 私密媒体库"
)

// psPreamble loads the WinRT projection in Windows PowerShell 5.1 and defines
// a small Await-Result helper: WinRT async operations are IAsyncOperation<T>,
// converted to a .NET Task through System.Runtime.WindowsRuntime before
// waiting on them. The type name contains a backtick, built with [char]96 so
// the Go raw string literal stays intact.
const psPreamble = `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
Add-Type -AssemblyName System.Runtime.WindowsRuntime | Out-Null
[void][Windows.Security.Credentials.UI.UserConsentVerifier, Windows.Security.Credentials.UI, ContentType=WindowsRuntime]
[void][Windows.Security.Credentials.UI.UserConsentVerifierAvailability, Windows.Security.Credentials.UI, ContentType=WindowsRuntime]
[void][Windows.Security.Credentials.UI.UserConsentVerificationResult, Windows.Security.Credentials.UI, ContentType=WindowsRuntime]
$asyncName = 'IAsyncOperation' + [char]96 + '1'
$asTask = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq $asyncName })[0]
function Await-Result($operation, $resultType) {
  $task = $asTask.MakeGenericMethod($resultType).Invoke($null, @($operation))
  $task.Wait(-1) | Out-Null
  return $task.Result
}
`

const psAvailabilityScript = psPreamble + `
$op = [Windows.Security.Credentials.UI.UserConsentVerifier]::CheckAvailabilityAsync()
$r = Await-Result $op ([Windows.Security.Credentials.UI.UserConsentVerifierAvailability])
[Console]::Out.Write([int]$r)
`

func verifyScript(message string) string {
	b64 := base64.StdEncoding.EncodeToString([]byte(message))
	return psPreamble + fmt.Sprintf(`
$message = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('%s'))
$op = [Windows.Security.Credentials.UI.UserConsentVerifier]::RequestVerificationAsync($message)
$r = Await-Result $op ([Windows.Security.Credentials.UI.UserConsentVerificationResult])
[Console]::Out.Write([int]$r)
`, b64)
}

var availCache struct {
	mu    sync.Mutex
	valid bool
	at    time.Time
	ok    bool
}

// Available reports whether Windows Hello (UserConsentVerifier) can verify
// this user right now. The result is cached briefly because it costs a helper
// process spawn.
func Available() bool {
	availCache.mu.Lock()
	defer availCache.mu.Unlock()
	if availCache.valid && time.Since(availCache.at) < availCacheTTL {
		return availCache.ok
	}
	ok := checkAvailable()
	availCache.valid = true
	availCache.at = time.Now()
	availCache.ok = ok
	return ok
}

func checkAvailable() bool {
	out, err := runPowerShell(psAvailabilityScript, availTimeout)
	if err != nil {
		return false
	}
	n, ok := parseEnum(out)
	return ok && n == 0 // UserConsentVerifierAvailability.Available
}

// Verify shows the Windows Hello prompt and reports whether the user proved
// their identity. It returns nil only on Verified; all other outcomes are
// sentinel errors so callers fall back to the password.
func Verify() error {
	out, err := runPowerShell(verifyScript(verifyMessage), verifyTimeout)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrFailed, err)
	}
	n, ok := parseEnum(out)
	if !ok {
		return fmt.Errorf("%w: unexpected verification result %q", ErrFailed, strings.TrimSpace(out))
	}
	return verificationError(n)
}

func runPowerShell(script string, timeout time.Duration) (string, error) {
	exe, err := powershellExe()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe,
		"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", encodeCommand(script))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("powershell timed out: %w", ctx.Err())
		}
		return "", fmt.Errorf("powershell: %w", err)
	}
	return string(out), nil
}

// powershellExe resolves Windows PowerShell 5.1 from SystemRoot instead of
// PATH, so a planted powershell.exe cannot intercept the call. PowerShell 7
// (pwsh) is deliberately not used: it has no WinRT projection.
func powershellExe() (string, error) {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	p := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p, nil
	}
	return "", fmt.Errorf("powershell.exe not found at %s", p)
}

// encodeCommand encodes script as base64 UTF-16LE for -EncodedCommand.
func encodeCommand(script string) string {
	u := utf16.Encode([]rune(script))
	buf := make([]byte, len(u)*2)
	for i, c := range u {
		buf[i*2] = byte(c)
		buf[i*2+1] = byte(c >> 8)
	}
	return base64.StdEncoding.EncodeToString(buf)
}
