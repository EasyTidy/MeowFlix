//go:build windows

package winhello

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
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

	// verifyMessage is shown inside the Windows Hello prompt.
	verifyMessage = "验证以解锁 MeowFlix 私密媒体库"
)

// verifyMu serializes Verify so two requests cannot open two system prompts
// at once.
var verifyMu sync.Mutex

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

// checkAvailable performs the real capability probe. Available only calls it
// from a background goroutine, never from the HTTP request path.
func checkAvailable() bool {
	out, err := runPowerShell(psAvailabilityScript, availTimeout)
	if err != nil {
		slog.Warn("windows hello availability check failed", "err", err)
		return false
	}
	n, ok := parseEnum(out)
	if !ok {
		slog.Warn("windows hello availability check: unexpected result", "out", truncateOutput(strings.TrimSpace(out), 256))
		return false
	}
	return n == 0 // UserConsentVerifierAvailability.Available
}

// Verify shows the Windows Hello prompt and reports whether the user proved
// their identity. It returns nil only on Verified; all other outcomes are one
// of the fixed sentinel errors so callers fall back to the password. Bridge
// details (including PowerShell stderr) are logged server-side and never
// returned to the caller.
func Verify() error {
	verifyMu.Lock()
	defer verifyMu.Unlock()
	out, err := runPowerShell(verifyScript(verifyMessage), verifyTimeout)
	if err != nil {
		slog.Error("windows hello verification failed", "err", err)
		return ErrFailed
	}
	n, ok := parseEnum(out)
	if !ok {
		slog.Error("windows hello verification failed", "reason", "unexpected result",
			"out", truncateOutput(strings.TrimSpace(out), 256))
		return helperResult(n, ok)
	}
	if verr := helperResult(n, ok); verr != nil {
		if verr != ErrCanceled {
			slog.Warn("windows hello verification did not succeed", "result", n, "err", verr)
		}
		return verr
	}
	markHelloVerified()
	return nil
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
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("powershell timed out: %w", ctx.Err())
		}
		if detail := truncateOutput(strings.TrimSpace(stderr.String()), 1024); detail != "" {
			return "", fmt.Errorf("powershell: %w: %s", err, detail)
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

// truncateOutput bounds helper diagnostics written to the server log.
func truncateOutput(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
