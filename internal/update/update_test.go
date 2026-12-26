package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/uidir"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.2.3", "v1.2.3", 0},
		{"v1.2.4", "v1.2.3", 1},
		{"v1.10.0", "v1.9.9", 1},
		{"v2.0.0", "v10.0.0", -1},
		{"v1.2.3", "v1.2.3-rc.1", 1},
		{"v1.2.3-rc.2", "v1.2.3-rc.10", -1},
		{"v1.2.3-beta", "v1.2.3-alpha", 1},
		{"1.2", "v1.2.0", 0},
		{"v1.0.2.0725", "v1.0.1.0725", 1},
		{"v1.0.2.0801", "v1.0.2.0725", 1},
		{"v1.0.3", "v1.0.2.0725", 1},
		{"v1.0.2.0725", "v1.0.2", 1},
		// The fourth part is the build date (YYYYMMDD), so it orders across
		// years instead of wrapping in January.
		{"v1.7.0.20261213", "v1.7.0.20260101", 1},
		{"v1.7.0.20260101", "v1.7.0.20251231", 1},
		{"v1.7.0.20261213", "v1.7.0", 1},
		{"v1.7.1.20260101", "v1.7.0.20261213", 1},
	}
	for _, c := range cases {
		got, ok := compareVersions(c.a, c.b)
		if !ok || got != c.want {
			t.Errorf("compare(%q,%q) = %d,%v want %d", c.a, c.b, got, ok, c.want)
		}
	}
	if _, ok := compareVersions("dev", "v1.0.0"); ok {
		t.Error("dev should not parse")
	}
}

func TestAssetNameVariantForHeadless(t *testing.T) {
	if got := AssetNameVariant("v2.0.0", "windows", "amd64", false); got != "meowflix_v2.0.0_windows_amd64.zip" {
		t.Fatalf("standard asset name = %q", got)
	}
	if got := AssetNameVariant("v2.0.0", "windows", "amd64", true); got != "meowflix_v2.0.0_windows_amd64_headless.zip" {
		t.Fatalf("headless asset name = %q", got)
	}
	if got := AssetNameVariant("v2.0.0", "linux", "arm64", true); got != "meowflix_v2.0.0_linux_arm64_headless.tar.gz" {
		t.Fatalf("headless linux asset name = %q", got)
	}
}

func TestCheckHeadlessUsesHeadlessAsset(t *testing.T) {
	rel := &release{TagName: "v2.0.0"}
	opts := Options{CurrentVersion: "v1.0.0", GOOS: "windows", GOARCH: "amd64", Headless: true}
	if res := buildResult(opts, rel); res.AssetName != "meowflix_v2.0.0_windows_amd64_headless.zip" {
		t.Fatalf("headless check asset = %q", res.AssetName)
	}
	opts.Headless = false
	if res := buildResult(opts, rel); res.AssetName != "meowflix_v2.0.0_windows_amd64.zip" {
		t.Fatalf("standard check asset = %q", res.AssetName)
	}
}

func TestIsReleaseVersion(t *testing.T) {
	for v, want := range map[string]bool{
		"v1.2.3": true, "v1.2.3-rc.1": true, "v1.0.2.0725": true, "v1.7.0.20261213": true,
		"dev": false, "abc1234": false,
		"v1.2.3-4-gabc1234": false, "v1.2.3-4-gabc1234-dirty": false, "v1.2.3-dirty": false,
	} {
		if got := IsReleaseVersion(v); got != want {
			t.Errorf("IsReleaseVersion(%q) = %v want %v", v, got, want)
		}
	}
}

func TestIsDevVersion(t *testing.T) {
	for _, v := range []string{
		"", "dev", "abc1234",
		"v1.2.3-4-gabc1234", "v1.2.3-4-gabc1234-dirty", "v1.2.3-dirty",
		"v1.7.0-local", "v0.0.0-local", "v1.7.0-dev",
	} {
		if !IsDevVersion(v) {
			t.Errorf("IsDevVersion(%q) = false, want true", v)
		}
	}
	for _, v := range []string{"v1.2.3", "v1.2.3-rc.1", "v1.0.2.0725", "v1.7.0.20261213"} {
		if IsDevVersion(v) {
			t.Errorf("IsDevVersion(%q) = true, want false", v)
		}
	}
}

func TestMirrorURL(t *testing.T) {
	u := "https://github.com/o/r/releases/download/v1/a.zip"
	cases := map[string]string{
		"":                                  u,
		"https://proxy.example":             "https://proxy.example/" + u,
		"https://proxy.example/":            "https://proxy.example/" + u,
		"https://m.example/get?u={url}&x=1": "https://m.example/get?u=" + u + "&x=1",
	}
	for mirror, want := range cases {
		if got := MirrorURL(mirror, u); got != want {
			t.Errorf("MirrorURL(%q) = %q want %q", mirror, got, want)
		}
	}
}

// fakeGitHub serves a release API plus assets. Download URLs point at
// github.com; the test mirror template rewrites them onto the server.
func fakeGitHub(t *testing.T, tag string, archive []byte, sum string) *httptest.Server {
	t.Helper()
	asset := AssetName(tag, "windows", "amd64")
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":%q,"body":"notes","html_url":"https://github.com/o/r/releases/tag/%s","assets":[
			{"name":%q,"browser_download_url":"https://github.com/o/r/releases/download/%s/%s"},
			{"name":"SHA256SUMS.txt","browser_download_url":"https://github.com/o/r/releases/download/%s/SHA256SUMS.txt"}]}`,
			tag, tag, asset, tag, asset, tag)
	})
	mux.HandleFunc("/mirror", func(w http.ResponseWriter, r *http.Request) {
		u := r.URL.Query().Get("u")
		switch {
		case strings.HasSuffix(u, "/"+asset):
			w.Write(archive)
		case strings.HasSuffix(u, "/SHA256SUMS.txt"):
			fmt.Fprintf(w, "%s  %s\n%s  other.tar.gz\n", sum, asset, strings.Repeat("0", 64))
		default:
			http.NotFound(w, r)
		}
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func zipWith(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	return zipEntries(t, map[string][]byte{name: content})
}

func zipEntries(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestCheckAndInstall(t *testing.T) {
	smokeTestFn = func(context.Context, string) error { return nil }
	t.Cleanup(func() { smokeTestFn = smokeTest })

	archive := zipWith(t, "meowflix_v1.1.0_windows_amd64/meowflix.exe", []byte("NEW"))
	srv := fakeGitHub(t, "v1.1.0", archive, sha(archive))

	dir := t.TempDir()
	exe := filepath.Join(dir, "meowflix.exe")
	if err := os.WriteFile(exe, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Repo: "o/r", APIBase: srv.URL, Mirror: srv.URL + "/mirror?u={url}",
		CurrentVersion: "v1.0.0", GOOS: "windows", GOARCH: "amd64", ExePath: exe,
	}
	res, err := Check(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Available || !res.Installable || res.Latest != "v1.1.0" {
		t.Fatalf("unexpected result %+v", res)
	}
	if err := Install(context.Background(), opts, res); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "NEW" {
		t.Fatalf("exe = %q, want NEW", got)
	}
}

// TestInstallExtractsShell: the archive's ui-<tag>/ directory lands next to
// the new executable, so an update does not leave the shell behind.
func TestInstallExtractsShell(t *testing.T) {
	smokeTestFn = func(context.Context, string) error { return nil }
	t.Cleanup(func() { smokeTestFn = smokeTest })

	archive := zipEntries(t, map[string][]byte{
		"meowflix_v1.1.0_windows_amd64/meowflix.exe":                      []byte("NEW"),
		"meowflix_v1.1.0_windows_amd64/ui-v1.1.0/meowflix_ui.exe":         []byte("UI"),
		"meowflix_v1.1.0_windows_amd64/ui-v1.1.0/data/flutter_assets/app": []byte("DART"),
	})
	srv := fakeGitHub(t, "v1.1.0", archive, sha(archive))

	dir := t.TempDir()
	exe := filepath.Join(dir, "meowflix.exe")
	if err := os.WriteFile(exe, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Repo: "o/r", APIBase: srv.URL, Mirror: srv.URL + "/mirror?u={url}",
		CurrentVersion: "v1.0.0", GOOS: "windows", GOARCH: "amd64", ExePath: exe,
	}
	res, err := Check(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := Install(context.Background(), opts, res); err != nil {
		t.Fatal(err)
	}
	ui := filepath.Join(dir, "ui-v1.1.0")
	if got, err := os.ReadFile(filepath.Join(ui, "meowflix_ui.exe")); err != nil || string(got) != "UI" {
		t.Fatalf("shell binary: %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(ui, "data", "flutter_assets", "app")); err != nil || string(got) != "DART" {
		t.Fatalf("shell asset: %q, %v", got, err)
	}
}

// TestInstallRejectsShellTraversal: an entry that climbs out of ui-<tag>/ must
// not be written anywhere.
func TestInstallRejectsShellTraversal(t *testing.T) {
	smokeTestFn = func(context.Context, string) error { return nil }
	t.Cleanup(func() { smokeTestFn = smokeTest })

	archive := zipEntries(t, map[string][]byte{
		"meowflix_v1.1.0_windows_amd64/meowflix.exe":                    []byte("NEW"),
		"meowflix_v1.1.0_windows_amd64/ui-v1.1.0/../../escaped.txt":     []byte("EVIL"),
		"meowflix_v1.1.0_windows_amd64/ui-v1.1.0/data/flutter_assets/x": []byte("OK"),
	})
	srv := fakeGitHub(t, "v1.1.0", archive, sha(archive))
	dir := t.TempDir()
	exe := filepath.Join(dir, "meowflix.exe")
	os.WriteFile(exe, []byte("OLD"), 0o755)
	opts := Options{
		Repo: "o/r", APIBase: srv.URL, Mirror: srv.URL + "/mirror?u={url}",
		CurrentVersion: "v1.0.0", GOOS: "windows", GOARCH: "amd64", ExePath: exe,
	}
	res, err := Check(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := Install(context.Background(), opts, res); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped.txt")); !os.IsNotExist(err) {
		t.Fatalf("path traversal escaped the shell directory")
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "escaped.txt")); !os.IsNotExist(err) {
		t.Fatalf("path traversal escaped the install directory")
	}
}

// TestEnsureShellDownloadsCurrentVersion: the self-heal path fills in a
// missing ui-<tag>/ without touching the binary.
func TestEnsureShellDownloadsCurrentVersion(t *testing.T) {
	archive := zipEntries(t, map[string][]byte{
		"meowflix_v2.0.0_windows_amd64/meowflix.exe":              []byte("BIN"),
		"meowflix_v2.0.0_windows_amd64/ui-v2.0.0/meowflix_ui.exe": []byte("UI2"),
	})
	srv := fakeGitHub(t, "v2.0.0", archive, sha(archive))
	dir := t.TempDir()
	exe := filepath.Join(dir, "meowflix.exe")
	if err := os.WriteFile(exe, []byte("CURRENT"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Repo: "o/r", APIBase: srv.URL, Mirror: srv.URL + "/mirror?u={url}",
		CurrentVersion: "v2.0.0", GOOS: "windows", GOARCH: "amd64", ExePath: exe,
	}
	if err := EnsureShell(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "ui-v2.0.0", "meowflix_ui.exe")); err != nil || string(got) != "UI2" {
		t.Fatalf("shell binary: %q, %v", got, err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "CURRENT" {
		t.Fatalf("self-heal touched the binary: %q", got)
	}
	// A second call is a no-op once the directory exists.
	if err := EnsureShell(context.Background(), opts); err != nil {
		t.Fatalf("idempotent ensure: %v", err)
	}
}

// tarGzWith writes a .tar.gz with optional symlinks. Flutter's macOS app
// bundle relies on framework symlinks, so extraction must preserve them.
func tarGzWith(t *testing.T, files map[string]string, links map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range links {
		if err := tw.WriteHeader(&tar.Header{
			Name: name, Mode: 0o777, Typeflag: tar.TypeSymlink, Linkname: target,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "shell.tar.gz")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractShellPreservesSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs extra privileges on Windows")
	}
	archive := tarGzWith(t, map[string]string{
		"pkg/ui-v1.0.0/meowflix_ui.app/Contents/MacOS/meowflix_ui": "BIN",
	}, map[string]string{
		"pkg/ui-v1.0.0/meowflix_ui.app/Contents/Current": "../MacOS",
	})
	dst := t.TempDir()
	ok, err := extractShell(archive, "x.tar.gz", "v1.0.0", dst)
	if err != nil || !ok {
		t.Fatalf("extract: ok=%v err=%v", ok, err)
	}
	link := filepath.Join(dst, "ui-v1.0.0", "meowflix_ui.app", "Contents", "Current")
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("symlink missing: %v", err)
	}
	if target != "../MacOS" {
		t.Fatalf("symlink target = %q, want ../MacOS", target)
	}
}

func TestExtractShellRejectsEscapingSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs extra privileges on Windows")
	}
	archive := tarGzWith(t, map[string]string{
		"pkg/ui-v1.0.0/meowflix_ui": "BIN",
	}, map[string]string{
		"pkg/ui-v1.0.0/escape": "../../../etc/passwd",
	})
	if _, err := extractShell(archive, "x.tar.gz", "v1.0.0", t.TempDir()); err == nil {
		t.Fatal("a symlink escaping ui-<tag>/ must be refused")
	}
}

func TestInstallRejectsChecksumMismatch(t *testing.T) {
	smokeTestFn = func(context.Context, string) error { return nil }
	t.Cleanup(func() { smokeTestFn = smokeTest })

	archive := zipWith(t, "meowflix.exe", []byte("EVIL"))
	srv := fakeGitHub(t, "v1.1.0", archive, strings.Repeat("a", 64))
	dir := t.TempDir()
	exe := filepath.Join(dir, "meowflix.exe")
	os.WriteFile(exe, []byte("OLD"), 0o755)
	opts := Options{
		Repo: "o/r", APIBase: srv.URL, Mirror: srv.URL + "/mirror?u={url}",
		CurrentVersion: "v1.0.0", GOOS: "windows", GOARCH: "amd64", ExePath: exe,
	}
	res, err := Check(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := Install(context.Background(), opts, res); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("want checksum mismatch, got %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "OLD" {
		t.Fatalf("exe replaced despite bad checksum: %q", got)
	}
}

func TestCheckDevBuildNotInstallable(t *testing.T) {
	srv := fakeGitHub(t, "v1.1.0", nil, "")
	res, err := Check(context.Background(), Options{Repo: "o/r", APIBase: srv.URL, CurrentVersion: "dev", GOOS: "windows", GOARCH: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Installable || res.Reason == "" {
		t.Fatalf("dev build should not be installable: %+v", res)
	}
}

func TestCheckFallsBackToRedirect(t *testing.T) {
	// A plain handler: ServeMux would clean the "//" inside mirrored URLs.
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest":
			http.Error(w, "rate limited", http.StatusForbidden)
		case "/https://github.com/o/r/releases/latest":
			http.Redirect(w, r, "/https://github.com/o/r/releases/tag/v2.0.0", http.StatusFound)
		case "/https://github.com/o/r/releases/tag/v2.0.0":
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := Check(context.Background(), Options{Repo: "o/r", APIBase: srv.URL, Mirror: srv.URL, CurrentVersion: "v1.0.0", GOOS: "linux", GOARCH: "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Latest != "v2.0.0" || !res.Installable {
		t.Fatalf("unexpected %+v", res)
	}
	if want := "https://github.com/o/r/releases/download/v2.0.0/meowflix_v2.0.0_linux_arm64.tar.gz"; res.assetURL != want {
		t.Fatalf("asset url %q want %q", res.assetURL, want)
	}
}

func testExePath(dir string) string {
	p := filepath.Join(dir, "meowflix")
	if runtime.GOOS == "windows" {
		p += ".exe"
	}
	return p
}

// TestShellInstalledRequiresBinary: a partially extracted ui-<version>/ (no
// shell executable) must not count as installed, or self-heal would never run.
func TestShellInstalledRequiresBinary(t *testing.T) {
	dir := t.TempDir()
	exe := testExePath(dir)
	version := "v9.9.9-selftest"
	ui := filepath.Join(dir, uidir.DirName(version))
	if err := os.MkdirAll(filepath.Join(ui, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ShellInstalled(exe, version) {
		t.Fatal("a directory without the shell binary must not count as installed")
	}
	binary := filepath.Join(ui, uidir.ExecutablePaths()[0])
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !ShellInstalled(exe, version) {
		t.Fatal("a complete shell must count as installed")
	}
}

// TestPruneShellDirsKeepsUnrelatedDirs: only directories that contain a shell
// binary are shell builds; an unrelated ui-assets/ next to the executable is
// left alone.
func TestPruneShellDirsKeepsUnrelatedDirs(t *testing.T) {
	dir := t.TempDir()
	exe := testExePath(dir)
	oldDir := filepath.Join(dir, "ui-v1.0.0")
	binary := filepath.Join(oldDir, uidir.ExecutablePaths()[0])
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(dir, "ui-assets")
	if err := os.MkdirAll(unrelated, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unrelated, "style.css"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dir, "ui-v2.0.0")
	if err := os.MkdirAll(keep, 0o755); err != nil {
		t.Fatal(err)
	}

	if n := PruneShellDirs(exe, "v2.0.0"); n != 1 {
		t.Fatalf("removed %d directories, want 1", n)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatal("old shell directory should be removed")
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatal("unrelated ui-assets must be kept")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("the current version must be kept")
	}
}
