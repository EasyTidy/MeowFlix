//go:build windows

package window

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	webview "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// Title is the window title suffix (pages prefix it, e.g. "主页 · MeowFlix").
const Title = "MeowFlix"

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
	procSendMessage           = user32.NewProc("SendMessageW")
	procSetWindowLongPtr      = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProc        = user32.NewProc("CallWindowProcW")
	procDefWindowProc         = user32.NewProc("DefWindowProcW")
	procLoadImage             = user32.NewProc("LoadImageW")
	procGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	procEnumWindows           = user32.NewProc("EnumWindows")
	procGetClassName          = user32.NewProc("GetClassNameW")
	procGetWindowText         = user32.NewProc("GetWindowTextW")
	procShowWindow            = user32.NewProc("ShowWindow")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procIsIconic              = user32.NewProc("IsIconic")
	procCreateMutex           = kernel32.NewProc("CreateMutexW")
	procSetDpiAwareness       = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForSystem       = user32.NewProc("GetDpiForSystem")
)

const (
	dwmwaUseImmersiveDarkMode = 20 // Windows 10 20H1+
	dwmwaBorderColor          = 34 // Windows 11
	dwmwaCaptionColor         = 35 // Windows 11
	dwmwaTextColor            = 36 // Windows 11

	wmSetIcon      = 0x0080
	iconSmall      = 0
	iconBig        = 1
	imageIcon      = 1
	lrLoadFromFile = 0x0010
	smCxIcon       = 11
	smCxSmIcon     = 49
	swRestore      = 9

	gwlWndProc       = ^uintptr(3) // GWLP_WNDPROC (-4)
	wmNCLButtonDown  = 0x00A1
	htSysMenu        = 3
)

// Caption-icon toggle: a side-rail hamburger appears in the native title bar
// icon spot; clicking it expands/collapses the rail. The web page owns the
// collapse state; this only forwards the click.
var (
	captionProc     uintptr
	captionOldProc  uintptr
	captionNavOn    atomic.Bool
	captionWebview  webview.WebView
)

// Available reports whether the WebView2 runtime is installed.
func Available() bool {
	v, err := webviewloader.GetInstalledVersion()
	return err == nil && v != ""
}

// Run shows the window and blocks until it is closed. If another window for
// the same data dir is open it is brought to the front instead.
func Run(opts Options) error {
	if !Available() {
		return ErrUnavailable
	}
	if opts.DataDir == "" {
		opts.DataDir = filepath.Join(os.Getenv("LOCALAPPDATA"), "MeowFlixEmby", "webview")
	}
	release, first := singleInstance(opts.DataDir)
	defer release()
	if !first {
		if focusExisting() {
			return nil
		}
		// The holder has no window (yet); fall through and show one.
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Per-monitor DPI awareness keeps text sharp on scaled displays; the
	// window size is then in physical pixels, so scale it.
	const perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	_, _, _ = procSetDpiAwareness.Call(perMonitorAwareV2)
	scale := 1.0
	if dpi, _, _ := procGetDpiForSystem.Call(); dpi > 0 {
		scale = float64(dpi) / 96
	}
	px := func(n float64) uint { return uint(n * scale) }

	w := webview.NewWithOptions(webview.WebViewOptions{
		DataPath:  opts.DataDir,
		AutoFocus: true,
		WindowOptions: webview.WindowOptions{
			Title:  Title,
			Width:  px(1280),
			Height: px(860),
			Center: true,
		},
	})
	if w == nil {
		return ErrUnavailable
	}
	defer w.Destroy()
	hwnd := windows.HWND(uintptr(w.Window()))
	installCaptionToggle(hwnd, w)
	w.SetSize(int(px(900)), int(px(600)), webview.HintMin)
	// Show it explicitly: go-webview2's ShowWindow call is the process's
	// first one and can be overridden by a SW_HIDE start-up flag from the
	// parent, leaving the window invisible while the process stays alive.
	const swShow = 5
	_, _, _ = procShowWindow.Call(uintptr(hwnd), swShow)
	_, _, _ = procSetForegroundWindow.Call(uintptr(hwnd))

	c := &chrome{hwnd: hwnd, icon: opts.Icon}
	c.setIcon("classic")
	c.apply("#18181d", true)

	// meowChrome({color, dark, title, icon}) recolors the title bar, renames
	// the window and swaps the icon. Everything it does is cosmetic, so it
	// is harmless even if a foreign page ever ran here.
	_ = w.Bind("meowChrome", func(p struct {
		Color string `json:"color"`
		Dark  bool   `json:"dark"`
		Title string `json:"title"`
		Icon  string `json:"icon"`
		Nav   string `json:"nav"`
	}) {
		c.apply(p.Color, p.Dark)
		c.setNav(p.Nav)
		if t := strings.TrimSpace(p.Title); t != "" && len(t) < 200 {
			w.SetTitle(t)
		}
		if p.Icon != "" {
			c.setIcon(p.Icon)
		}
	})
	// meowRelogin() gets a fresh login link (after the daemon restarted and
	// the session cookie expired) and navigates to it. It never returns the
	// link to the page.
	if opts.Relogin != nil {
		_ = w.Bind("meowRelogin", func(next string) {
			if link, err := opts.Relogin(); err == nil {
				w.Dispatch(func() { w.Navigate(link + "&next=" + escapeQuery(next)) })
			}
		})
	}
	// meowOpenExternal(url) opens a GitHub link in the default browser
	// (release notes); the app window itself never leaves the page.
	if opts.OpenExternal != nil {
		_ = w.Bind("meowOpenExternal", func(u string) {
			if strings.HasPrefix(u, "https://github.com/") {
				opts.OpenExternal(u)
			}
		})
	}

	w.Navigate(opts.URL)
	w.Run()
	return nil
}

type chrome struct {
	hwnd    windows.HWND
	icon    func(string) []byte
	mu      sync.Mutex
	cur     string
	dark    bool
	navSide bool
}

// apply colors the caption (Windows 11) and picks the light/dark frame
// (Windows 10 20H1+). Unsupported attributes fail silently.
func (c *chrome) apply(color string, dark bool) {
	d := uint32(0)
	if dark {
		d = 1
	}
	setAttr(c.hwnd, dwmwaUseImmersiveDarkMode, d)
	c.mu.Lock()
	c.dark = dark
	c.mu.Unlock()
	text := uint32(0x00000000) // black
	if dark {
		text = 0x00FFFFFF
	}
	setAttr(c.hwnd, dwmwaTextColor, text)
	if rgb, ok := parseColor(color); ok {
		setAttr(c.hwnd, dwmwaCaptionColor, rgb)
		setAttr(c.hwnd, dwmwaBorderColor, rgb)
	}
	c.setCaptionIcon()
}

// setNav tells the caption whether the web page is in side-rail mode. Only
// then does the hamburger replace the caption icon; clicking it is handled by
// installCaptionToggle.
func (c *chrome) setNav(nav string) {
	side := nav == "side"
	c.mu.Lock()
	changed := c.navSide != side
	c.navSide = side
	c.mu.Unlock()
	captionNavOn.Store(side)
	if changed {
		c.setCaptionIcon()
	}
}

func setAttr(hwnd windows.HWND, attr uint32, value uint32) {
	_, _, _ = procDwmSetWindowAttribute.Call(uintptr(hwnd), uintptr(attr), uintptr(unsafe.Pointer(&value)), 4)
}

// parseColor turns "#rrggbb" into a COLORREF (0x00bbggrr).
func parseColor(s string) (uint32, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, false
	}
	r, g, b := uint32(v>>16)&0xFF, uint32(v>>8)&0xFF, uint32(v)&0xFF
	return b<<16 | g<<8 | r, true
}

// setIcon sets the big taskbar/Alt+Tab icon to a logo style.
func (c *chrome) setIcon(style string) {
	if c.icon == nil {
		return
	}
	c.mu.Lock()
	if style == c.cur {
		c.mu.Unlock()
		return
	}
	data := c.icon(style)
	c.mu.Unlock()
	if len(data) == 0 {
		return
	}
	c.setWindowIcon(iconBig, smCxIcon, data)
	c.mu.Lock()
	c.cur = style
	c.mu.Unlock()
}

// setCaptionIcon draws the side-rail hamburger in the small caption icon
// slot (or a transparent icon in top-nav mode).
func (c *chrome) setCaptionIcon() {
	c.mu.Lock()
	dark, side := c.dark, c.navSide
	c.mu.Unlock()
	var data []byte
	if side {
		data = hamburgerCaptionICO(dark)
	} else {
		data = transparentCaptionICO()
	}
	if len(data) > 0 {
		c.setWindowIcon(iconSmall, smCxSmIcon, data)
	}
}

// setWindowIcon writes an ICO to the temp dir and applies it to the window.
func (c *chrome) setWindowIcon(which, metric uintptr, data []byte) {
	if len(data) == 0 {
		return
	}
	sum := sha256.Sum256(data)
	path := filepath.Join(os.TempDir(), "meowflix-icon-"+hex.EncodeToString(sum[:6])+".ico")
	if _, err := os.Stat(path); err != nil {
		if os.WriteFile(path, data, 0o644) != nil {
			return
		}
	}
	p, _ := windows.UTF16PtrFromString(path)
	size, _, _ := procGetSystemMetrics.Call(metric)
	h, _, _ := procLoadImage.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, size, size, lrLoadFromFile)
	if h != 0 {
		_, _, _ = procSendMessage.Call(uintptr(c.hwnd), wmSetIcon, which, h)
	}
}

// installCaptionToggle subclasses the window to turn a left-click on the
// caption icon into a side-rail toggle while the page is in side mode.
func installCaptionToggle(hwnd windows.HWND, w webview.WebView) {
	captionWebview = w
	captionProc = windows.NewCallback(func(h, msg, wp, lp uintptr) uintptr {
		if msg == wmNCLButtonDown && wp == htSysMenu && captionNavOn.Load() {
			if wv := captionWebview; wv != nil {
				wv.Dispatch(func() { wv.Eval("window.meowToggleNav && window.meowToggleNav()") })
			}
			return 0
		}
		if captionOldProc != 0 {
			r, _, _ := procCallWindowProc.Call(captionOldProc, h, msg, wp, lp)
			return r
		}
		r, _, _ := procDefWindowProc.Call(h, msg, wp, lp)
		return r
	})
	old, _, _ := procSetWindowLongPtr.Call(uintptr(hwnd), gwlWndProc, captionProc)
	captionOldProc = old
}

func icoFromImage(img *image.RGBA) []byte {
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return nil
	}
	payload := pngBuf.Bytes()
	ico := make([]byte, 22+len(payload))
	ico[2] = 1 // ICONDIR.type = icon
	ico[4] = 1 // ICONDIR.count
	ico[6], ico[7] = 16, 16
	binary.LittleEndian.PutUint16(ico[10:], 1)  // planes
	binary.LittleEndian.PutUint16(ico[12:], 32) // bit count
	binary.LittleEndian.PutUint32(ico[14:], uint32(len(payload)))
	binary.LittleEndian.PutUint32(ico[18:], 22) // image offset
	copy(ico[22:], payload)
	return ico
}

func transparentCaptionICO() []byte {
	return icoFromImage(image.NewRGBA(image.Rect(0, 0, 16, 16)))
}

// hamburgerCaptionICO draws three 2px bars in the caption text colour.
func hamburgerCaptionICO(dark bool) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	col := color.RGBA{A: 255} // black
	if dark {
		col = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	for _, y := range []int{4, 8, 12} {
		for x := 3; x <= 12; x++ {
			img.SetRGBA(x, y, col)
			img.SetRGBA(x, y+1, col)
		}
	}
	return icoFromImage(img)
}

// singleInstance takes a per-data-dir mutex; first is false when another
// window process holds it.
func singleInstance(dataDir string) (release func(), first bool) {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dataDir))))
	name, _ := windows.UTF16PtrFromString(`Local\MeowFlix-Window-` + hex.EncodeToString(sum[:8]))
	h, _, err := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return func() {}, true
	}
	first = !errors.Is(err, windows.ERROR_ALREADY_EXISTS)
	return func() { _ = windows.CloseHandle(windows.Handle(h)) }, first
}

// focusExisting brings an open MeowFlix window to the front.
func focusExisting() bool {
	var found windows.HWND
	cb := windows.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		cls := make([]uint16, 64)
		n, _, _ := procGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), uintptr(len(cls)))
		if n == 0 || windows.UTF16ToString(cls[:n]) != "webview" {
			return 1
		}
		title := make([]uint16, 256)
		n, _, _ = procGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
		if strings.HasSuffix(windows.UTF16ToString(title[:n]), Title) {
			found = windows.HWND(hwnd)
			return 0
		}
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	if found == 0 {
		return false
	}
	if iconic, _, _ := procIsIconic.Call(uintptr(found)); iconic != 0 {
		_, _, _ = procShowWindow.Call(uintptr(found), swRestore)
	}
	_, _, _ = procSetForegroundWindow.Call(uintptr(found))
	return true
}

func escapeQuery(s string) string {
	var b strings.Builder
	for _, r := range []byte(s) {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.IndexByte("-_.~/", r) >= 0 {
			b.WriteByte(r)
		} else {
			b.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{r})))
		}
	}
	return b.String()
}
