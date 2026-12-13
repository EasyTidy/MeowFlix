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
	"time"
	"unsafe"

	"github.com/EasyTidy/MeowFlix/internal/install"
	webview "github.com/EasyTidy/MeowFlix/internal/webview2"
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
	procGetWindowLongPtr      = user32.NewProc("GetWindowLongPtrW")
	procGetWindowRect         = user32.NewProc("GetWindowRect")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procCallWindowProc        = user32.NewProc("CallWindowProcW")
	procDefWindowProc         = user32.NewProc("DefWindowProcW")
	procGetClientRect         = user32.NewProc("GetClientRect")
	procClientToScreen        = user32.NewProc("ClientToScreen")
	procGetDpiForWindow       = user32.NewProc("GetDpiForWindow")
	procMonitorFromWindow     = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfo        = user32.NewProc("GetMonitorInfoW")
	procGetCursorPos          = user32.NewProc("GetCursorPos")
	procReleaseCapture        = user32.NewProc("ReleaseCapture")
	procGetAsyncKeyState      = user32.NewProc("GetAsyncKeyState")
	procKeybdEvent            = user32.NewProc("keybd_event")
	procIsZoomed              = user32.NewProc("IsZoomed")
	procPostMessage           = user32.NewProc("PostMessageW")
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
	dwmwaUseImmersiveDarkMode   = 20 // Windows 10 20H1+
	dwmwaBorderColor            = 34 // Windows 11
	dwmwaCaptionColor           = 35 // Windows 11
	dwmwaTextColor              = 36 // Windows 11
	dwmwaWindowCornerPreference = 33 // Windows 11
	dwmwaSystemBackdropType     = 38 // Windows 11 22H2+
	dwmwaColorNone              = 0xFFFFFFFE
	dwmsbtMainWindow            = 2 // DWMSBT_MAINWINDOW (Mica)
	dwmcpRound                  = 2 // DWMWCP_ROUND

	wmSetIcon      = 0x0080
	iconSmall      = 0
	iconBig        = 1
	imageIcon      = 1
	lrLoadFromFile = 0x0010
	smCxIcon       = 11
	smCxSmIcon     = 49
	swRestore      = 9

	gwlWndProc      = ^uintptr(3)  // GWLP_WNDPROC (-4)
	gwlStyle        = ^uintptr(15) // GWL_STYLE (-16)
	wmNCLButtonDown = 0x00A1
	htSysMenu       = 3

	wsCaption     = uintptr(0x00C00000)
	wsThickFrame  = uintptr(0x00040000)
	wsSysMenu     = uintptr(0x00080000)
	wsMinimize    = uintptr(0x00020000)
	wsMaximize    = uintptr(0x00010000)
	swpNoSize     = uintptr(0x0001)
	swpNoMove     = uintptr(0x0002)
	swpNoZOrder   = uintptr(0x0004)
	swpNoActivate = uintptr(0x0010)
	swpFrame      = uintptr(0x0020)
	vkLButton     = 0x01
	vkEscape      = 0x1B
	vkLWin        = 0x5B
	vkZ           = 0x5A
	keyEventUp    = 0x0002

	wmClose         = 0x0010
	wmSize          = 0x0005
	wmGetMinMaxInfo = 0x0024
	wmNCCalcSize    = 0x0083
	wmNCHitTest     = 0x0084
	htClient        = 1
	htCaption       = 2
	htLeft          = 10
	htRight         = 11
	htTop           = 12
	htTopLeft       = 13
	htTopRight      = 14
	htBottom        = 15
	htBottomLeft    = 16
	htBottomRight   = 17
	swMinimize      = 6
	swMaximize      = 3
)

type winRect struct {
	Left, Top, Right, Bottom int32
}
type winPoint struct {
	X, Y int32
}
type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

// minMaxInfo is MINMAXINFO for WM_GETMINMAXINFO.
type minMaxInfo struct {
	PtReserved     winPoint
	PtMaxSize      winPoint
	PtMaxPosition  winPoint
	PtMinTrackSize winPoint
	PtMaxTrackSize winPoint
}

// Caption-icon toggle: a side-rail hamburger appears in the native title bar
// icon spot; clicking it expands/collapses the rail. The web page owns the
// collapse state; this only forwards the click.
var (
	captionProc     uintptr
	captionOldProc  uintptr
	captionNavOn    atomic.Bool
	captionNavWidth atomic.Int32
	captionWebview  webview.WebView
	dragMu          sync.Mutex
	dragging        bool
	lastMax         atomic.Bool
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
		if dir, err := install.LocalDataDir(); err == nil {
			opts.DataDir = filepath.Join(dir, "webview")
		}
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
			Title:     Title,
			Width:     px(1280),
			Height:    px(860),
			Center:    true,
			Frameless: true, // the page draws the title bar and window buttons
		},
	})
	if w == nil {
		return ErrUnavailable
	}
	defer w.Destroy()
	if opts.Close != nil {
		hwnd := windows.HWND(uintptr(w.Window()))
		go func() {
			<-opts.Close
			_, _, _ = procPostMessage.Call(uintptr(hwnd), wmClose, 0, 0)
			w.Terminate()
		}()
	}
	hwnd := windows.HWND(uintptr(w.Window()))
	installCaptionToggle(hwnd, w)
	// Re-run NC calculation after installing the subclass: WM_NCCALCSIZE
	// removes the thick frame's invisible border from the client area.
	_, _, _ = procSetWindowPos.Call(uintptr(hwnd), 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpFrame)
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
		Color    string `json:"color"`
		Dark     bool   `json:"dark"`
		Title    string `json:"title"`
		Icon     string `json:"icon"`
		Nav      string `json:"nav"`
		NavWidth int    `json:"navWidth"`
	}) {
		c.apply(p.Color, p.Dark)
		c.setNav(p.Nav)
		captionNavWidth.Store(int32(p.NavWidth))
		if t := strings.TrimSpace(p.Title); t != "" && len(t) < 200 {
			w.SetTitle(t)
		}
		if p.Icon != "" {
			c.setIcon(p.Icon)
		}
	})
	// meowWindow("minimize"|"maximize"|"close") drives the custom title bar's
	// window buttons from the page.
	_ = w.Bind("meowWindow", func(action string) {
		switch action {
		case "minimize":
			_, _, _ = procShowWindow.Call(uintptr(hwnd), swMinimize)
		case "maximize":
			if z, _, _ := procIsZoomed.Call(uintptr(hwnd)); z != 0 {
				_, _, _ = procShowWindow.Call(uintptr(hwnd), swRestore)
			} else {
				_, _, _ = procShowWindow.Call(uintptr(hwnd), swMaximize)
			}
			notifyWindowState(hwnd)
		case "close":
			_, _, _ = procPostMessage.Call(uintptr(hwnd), wmClose, 0, 0)
		case "drag":
			startWindowDrag(hwnd)
		case "snapClose":
			// Dismiss the native Snap Layouts flyout.
			_, _, _ = procKeybdEvent.Call(vkEscape, 0, 0, 0)
			_, _, _ = procKeybdEvent.Call(vkEscape, 0, keyEventUp, 0)
		case "snap":
			// Win+Z is the system Snap Layouts shortcut; custom caption
			// buttons cannot show the native hover flyout directly.
			_, _, _ = procKeybdEvent.Call(vkLWin, 0, 0, 0)
			_, _, _ = procKeybdEvent.Call(vkZ, 0, 0, 0)
			_, _, _ = procKeybdEvent.Call(vkZ, 0, keyEventUp, 0)
			_, _, _ = procKeybdEvent.Call(vkLWin, 0, keyEventUp, 0)
		default:
			if strings.HasPrefix(action, "resize:") {
				startWindowResize(hwnd, strings.TrimPrefix(action, "resize:"))
			} else if strings.HasPrefix(action, "snap:") {
				snapWindow(hwnd, strings.TrimPrefix(action, "snap:"))
			}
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
	setAttr(c.hwnd, dwmwaWindowCornerPreference, dwmcpRound)
	if rgb, ok := parseColor(color); ok {
		setAttr(c.hwnd, dwmwaCaptionColor, rgb)
	}
	// No 1px DWM frame: in the light theme the border colour is a white line
	// around the whole window. Corners and the drop shadow stay intact.
	setAttr(c.hwnd, dwmwaBorderColor, dwmwaColorNone)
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
		if msg == wmGetMinMaxInfo && lp != 0 {
			// Maximize to the monitor work area, not the full monitor. With a
			// bottom taskbar the default would make the window one taskbar
			// taller than the client area, leaving a black strip below it.
			if mon, _, _ := procMonitorFromWindow.Call(h, 2); mon != 0 {
				mi := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
				if ok, _, _ := procGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
					mm := (*minMaxInfo)(unsafe.Pointer(lp))
					mm.PtMaxPosition.X = mi.RcWork.Left - mi.RcMonitor.Left
					mm.PtMaxPosition.Y = mi.RcWork.Top - mi.RcMonitor.Top
					mm.PtMaxSize.X = mi.RcWork.Right - mi.RcWork.Left
					mm.PtMaxSize.Y = mi.RcWork.Bottom - mi.RcWork.Top
					if mm.PtMaxTrackSize.X < mm.PtMaxSize.X {
						mm.PtMaxTrackSize.X = mm.PtMaxSize.X
					}
					if mm.PtMaxTrackSize.Y < mm.PtMaxSize.Y {
						mm.PtMaxTrackSize.Y = mm.PtMaxSize.Y
					}
					return 0
				}
			}
		}
		if msg == wmNCCalcSize && wp != 0 {
			// A maximized thick-framed window extends a few pixels past the
			// screen; returning 0 there would push the top of the page (and
			// the logo) off-screen. Use the monitor work area instead.
			if z, _, _ := procIsZoomed.Call(h); z != 0 {
				if mon, _, _ := procMonitorFromWindow.Call(h, 2); mon != 0 {
					mi := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
					if ok, _, _ := procGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
						r := (*winRect)(unsafe.Pointer(lp))
						r.Left, r.Top, r.Right, r.Bottom = mi.RcWork.Left, mi.RcWork.Top, mi.RcWork.Right, mi.RcWork.Bottom
						return 0
					}
				}
			}
			return 0 // client area = whole window
		}
		if msg == wmNCHitTest {
			return captionHitTest(h, lp)
		}
		if msg == wmNCLButtonDown && wp == htSysMenu && captionNavOn.Load() {
			if wv := captionWebview; wv != nil {
				wv.Dispatch(func() { wv.Eval("window.meowToggleNav && window.meowToggleNav()") })
			}
			return 0
		}
		if msg == wmSize {
			defer notifyWindowState(windows.HWND(h))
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

// snapWindow moves the window to a zone of the monitor work area.
func snapWindow(hwnd windows.HWND, zone string) {
	if z, _, _ := procIsZoomed.Call(uintptr(hwnd)); z != 0 {
		_, _, _ = procShowWindow.Call(uintptr(hwnd), swRestore)
	}
	var mi monitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	mon, _, _ := procMonitorFromWindow.Call(uintptr(hwnd), 2)
	if mon == 0 {
		return
	}
	if ok, _, _ := procGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return
	}
	wl, wt := mi.RcWork.Left, mi.RcWork.Top
	ww, wh := mi.RcWork.Right-mi.RcWork.Left, mi.RcWork.Bottom-mi.RcWork.Top
	x, y, w, h := wl, wt, ww, wh
	switch zone {
	case "left":
		w = ww / 2
	case "right":
		x, w = wl+ww/2, ww-ww/2
	case "top":
		h = wh / 2
	case "bottom":
		y, h = wt+wh/2, wh-wh/2
	case "tl":
		w, h = ww/2, wh/2
	case "tr":
		x, w, h = wl+ww/2, ww-ww/2, wh/2
	case "bl":
		y, w, h = wt+wh/2, ww/2, wh-wh/2
	case "br":
		x, y, w, h = wl+ww/2, wt+wh/2, ww-ww/2, wh-wh/2
	case "l3":
		w = ww / 3
	case "c3":
		x, w = wl+ww/3, ww/3
	case "r3":
		x, w = wl+2*ww/3, ww-2*ww/3
	default:
		return
	}
	_, _, _ = procSetWindowPos.Call(uintptr(hwnd), 0, uintptr(x), uintptr(y),
		uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate)
	notifyWindowState(hwnd)
}

// notifyWindowState pushes the maximize/restore state to the page so the
// custom caption button can swap its glyph.
func notifyWindowState(hwnd windows.HWND) {
	wv := captionWebview
	if wv == nil {
		return
	}
	z, _, _ := procIsZoomed.Call(uintptr(hwnd))
	max := z != 0
	if lastMax.Swap(max) == max {
		return
	}
	js := "window.meowWindowState && window.meowWindowState(false)"
	if max {
		js = "window.meowWindowState && window.meowWindowState(true)"
	}
	wv.Dispatch(func() { wv.Eval(js) })
}

// startWindowDrag moves the window by polling the cursor while the left
// mouse button is down. The WebView2 child owns the mouse capture, so the
// standard HTCAPTION move loop does not work here.
func startWindowDrag(hwnd windows.HWND) {
	dragMu.Lock()
	if dragging {
		dragMu.Unlock()
		return
	}
	dragging = true
	dragMu.Unlock()

	// A maximized window must be restored before a caption drag can move it,
	// otherwise SetWindowPos only moves the hidden normal rect.
	if z, _, _ := procIsZoomed.Call(uintptr(hwnd)); z != 0 {
		_, _, _ = procShowWindow.Call(uintptr(hwnd), swRestore)
	}

	var start, cur winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&start)))
	var wr winRect
	_, _, _ = procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&wr)))

	go func() {
		defer func() {
			dragMu.Lock()
			dragging = false
			dragMu.Unlock()
		}()
		for {
			b, _, _ := procGetAsyncKeyState.Call(vkLButton)
			if int16(b) >= 0 {
				return
			}
			_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
			x := wr.Left + (cur.X - start.X)
			y := wr.Top + (cur.Y - start.Y)
			_, _, _ = procSetWindowPos.Call(uintptr(hwnd), 0, uintptr(x), uintptr(y),
				0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
			time.Sleep(8 * time.Millisecond)
		}
	}()
}

// startWindowResize resizes the frameless window from a page edge. The
// direction is a combination of n/s/e/w (e.g. "se").
func startWindowResize(hwnd windows.HWND, dir string) {
	if dir == "" {
		return
	}
	dragMu.Lock()
	if dragging {
		dragMu.Unlock()
		return
	}
	dragging = true
	dragMu.Unlock()

	// A maximized window must be restored before a caption drag can move it,
	// otherwise SetWindowPos only moves the hidden normal rect.
	if z, _, _ := procIsZoomed.Call(uintptr(hwnd)); z != 0 {
		_, _, _ = procShowWindow.Call(uintptr(hwnd), swRestore)
	}

	var start, cur winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&start)))
	var wr winRect
	_, _, _ = procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&wr)))
	dpi, _, _ := procGetDpiForWindow.Call(uintptr(hwnd))
	scale := 1.0
	if dpi > 0 {
		scale = float64(dpi) / 96
	}
	minW := int32(640 * scale)
	minH := int32(480 * scale)

	go func() {
		defer func() {
			dragMu.Lock()
			dragging = false
			dragMu.Unlock()
		}()
		for {
			b, _, _ := procGetAsyncKeyState.Call(vkLButton)
			if int16(b) >= 0 {
				return
			}
			_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
			dx, dy := cur.X-start.X, cur.Y-start.Y
			l, t, r, btm := wr.Left, wr.Top, wr.Right, wr.Bottom
			if strings.Contains(dir, "w") {
				l = wr.Left + dx
				if r-l < minW {
					l = r - minW
				}
			}
			if strings.Contains(dir, "e") {
				r = wr.Right + dx
				if r-l < minW {
					r = l + minW
				}
			}
			if strings.Contains(dir, "n") {
				t = wr.Top + dy
				if btm-t < minH {
					t = btm - minH
				}
			}
			if strings.Contains(dir, "s") {
				btm = wr.Bottom + dy
				if btm-t < minH {
					btm = t + minH
				}
			}
			_, _, _ = procSetWindowPos.Call(uintptr(hwnd), 0, uintptr(l), uintptr(t),
				uintptr(r-l), uintptr(btm-t), swpNoZOrder|swpNoActivate)
			time.Sleep(8 * time.Millisecond)
		}
	}()
}

// makeFrameless removes the native caption and keeps a resizable frame. The
// web page draws its own top row (logo + hamburger) and window buttons.
func makeFrameless(hwnd windows.HWND) {
	style, _, _ := procGetWindowLongPtr.Call(uintptr(hwnd), gwlStyle)
	style &^= wsCaption
	style |= wsThickFrame | wsSysMenu | wsMinimize | wsMaximize
	_, _, _ = procSetWindowLongPtr.Call(uintptr(hwnd), gwlStyle, style)
	_, _, _ = procSetWindowPos.Call(uintptr(hwnd), 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpFrame)
}

// captionHitTest implements the custom drag/resize regions for the frameless
// window. Everything else is passed back to the original window procedure.
func captionHitTest(h uintptr, lp uintptr) uintptr {
	var wr winRect
	_, _, _ = procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&wr)))
	x := int32(int16(lp & 0xffff))
	y := int32(int16((lp >> 16) & 0xffff))
	scale := 1.0
	if dpi, _, _ := procGetDpiForWindow.Call(h); dpi > 0 {
		scale = float64(dpi) / 96
	}
	edge := int32(6 * scale)
	left, right := x < wr.Left+edge, x >= wr.Right-edge
	top, bottom := y < wr.Top+edge, y >= wr.Bottom-edge
	switch {
	case top && left:
		return htTopLeft
	case top && right:
		return htTopRight
	case bottom && left:
		return htBottomLeft
	case bottom && right:
		return htBottomRight
	case top:
		return htTop
	case bottom:
		return htBottom
	case left:
		return htLeft
	case right:
		return htRight
	}

	var cr winRect
	_, _, _ = procGetClientRect.Call(h, uintptr(unsafe.Pointer(&cr)))
	var origin winPoint
	_, _, _ = procClientToScreen.Call(h, uintptr(unsafe.Pointer(&origin)))
	if y < origin.Y+int32(48*scale) {
		dragRight := int32(220 * scale)
		if captionNavOn.Load() {
			w := captionNavWidth.Load()
			if w <= 0 {
				w = 252
			}
			dragRight = int32(float64(w) * scale)
		}
		leftLimit := origin.X + int32(44*scale)
		rightLimit := origin.X + cr.Right - int32(150*scale)
		if x >= leftLimit && x < origin.X+dragRight && x < rightLimit {
			return htCaption
		}
	}

	if captionOldProc != 0 {
		r, _, _ := procCallWindowProc.Call(captionOldProc, h, wmNCHitTest, 0, lp)
		return r
	}
	r, _, _ := procDefWindowProc.Call(h, wmNCHitTest, 0, lp)
	return r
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
