# Vendored go-webview2

Source: `github.com/jchv/go-webview2` (MIT, see LICENSE in this directory).

This copy exists because the Windows host needs to create a **frameless**
WebView2 window from the start (`WindowOptions.Frameless`). Changing the
window style after the controller is embedded leaves the WebView2 surface
blank, so the window must be born without `WS_CAPTION`.

The only behavioural change from upstream is the `Frameless` option and the
window style selection in `CreateWithOptions`. Keep the rest in sync when
upgrading the upstream module.
