//go:build windows

package tray

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/tray/systray"
)

var used atomic.Bool

type winTray struct {
	tooltip string

	mu      sync.Mutex
	status  *systray.MenuItem
	install *systray.MenuItem
	version string                         // shown in the install item
	labels  map[*systray.MenuItem]i18n.Key // item -> i18n key, re-rendered on language change
	closed  bool
}

// Start shows the tray icon. The systray message loop runs on its own locked
// OS thread, so Start returns once the menu is built.
func Start(opts Options) (Tray, error) {
	// Only latch after a successful start: a failed attempt (no shell access,
	// a timed-out message loop) must not disable the tray for the rest of the
	// process. Closing a running tray still needs a restart (the library owns
	// one locked OS thread), which the daemon surfaces separately.
	if used.Load() {
		return nil, ErrRestartRequired
	}
	// Per-monitor DPI awareness (V2) keeps the native menu and icon sharp on
	// scaled displays. The daemon process has no window of its own, so this is
	// set here, before the tray icon is created.
	const perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	u32 := windows.NewLazySystemDLL("user32.dll")
	_, _, _ = u32.NewProc("SetProcessDpiAwarenessContext").Call(perMonitorAwareV2)
	t := &winTray{tooltip: opts.Tooltip}
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		systray.Run(func() { t.build(opts); close(ready) }, nil)
	}()
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		// The message loop never came up (e.g. no interactive desktop).
		systray.Quit()
		return nil, errTimeout
	}
	used.Store(true)
	return t, nil
}

var errTimeout = errors.New("tray: timed out creating the tray icon")

func (t *winTray) build(opts Options) {
	systray.SetIcon(Icon(opts.Icon))
	systray.SetTitle(opts.Tooltip)
	systray.SetTooltip(opts.Tooltip)

	t.status = systray.AddMenuItem(opts.Tooltip, "")
	t.status.Disable()
	systray.AddSeparator()

	t.labels = map[*systray.MenuItem]i18n.Key{}
	lang := i18n.Default()
	add := func(title i18n.Key, fn func()) *systray.MenuItem {
		if fn == nil {
			return nil
		}
		item := systray.AddMenuItem(i18n.T(lang, title), "")
		t.labels[item] = title
		go func() {
			for range item.ClickedCh {
				fn()
			}
		}()
		return item
	}
	add(i18n.KeyTrayOpenSettings, opts.OnOpenSettings)
	t.install = add(i18n.KeyTrayInstallUpdate, opts.OnInstallUpdate)
	if t.install != nil {
		t.install.Hide()
	}
	add(i18n.KeyTrayCheckUpdate, opts.OnCheckUpdate)
	add(i18n.KeyTrayReload, opts.OnReload)
	add(i18n.KeyTrayOpenLog, opts.OnOpenLog)
	systray.AddSeparator()
	add(i18n.KeyTrayQuit, opts.OnQuit)

	if fn := opts.OnOpenSettings; fn != nil {
		// Runs on the message-loop thread: never block it.
		systray.SetOnTapped(func() { go fn() })
	}
}

func (t *winTray) SetStatus(status string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.status.SetTitle(status)
	systray.SetTooltip(t.tooltip + " - " + status)
}

func (t *winTray) SetUpdate(version string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.install == nil {
		return
	}
	if version == "" {
		t.install.Hide()
		return
	}
	t.version = version
	t.install.SetTitle(i18n.T(i18n.Default(), i18n.KeyTrayInstallVersion, version))
	t.install.Show()
}

func (t *winTray) Relabel(lang string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	for item, key := range t.labels {
		if item == t.install && t.version != "" {
			item.SetTitle(i18n.T(lang, i18n.KeyTrayInstallVersion, t.version))
			continue
		}
		item.SetTitle(i18n.T(lang, key))
	}
}

func (t *winTray) SetIcon(style string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.closed {
		systray.SetIcon(Icon(style))
	}
}

func (t *winTray) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.closed = true
	systray.Quit()
}
