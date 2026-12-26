package update

// Extracting, repairing and pruning the versioned Flutter shell directory.
//
// The release archive carries meowflix(.exe) and ui-<tag>/ side by side (see
// docs/zh-CN/06-flutter-ui-migration.md 6.1). The updater extracts both; at
// startup the daemon removes directories from other versions and, when an
// older updater only put the binary in place, downloads the current archive
// once to fill the gap.

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/uidir"
)

// ShellDirName is the versioned directory name of one shell build.
func ShellDirName(version string) string { return uidir.DirName(version) }

// ShellInstalled reports whether the shell executable of version exists beside
// the daemon executable or in the system install directory. Checking for the
// binary (not just the directory) lets a partially extracted ui-<version>/ be
// repaired instead of permanently blocking self-heal.
func ShellInstalled(exePath, version string) bool {
	exe, err := executablePath(exePath)
	if err != nil {
		return false
	}
	_, ok := uidir.Executable(exe, version)
	return ok
}

// ShellDirWritable reports whether a shell directory could be created next to
// the executable (system package installs are not updatable in place).
func ShellDirWritable(exePath string) bool {
	exe, err := executablePath(exePath)
	if err != nil {
		return false
	}
	return dirWritable(filepath.Dir(exe))
}

// PruneShellDirs deletes ui-*/ directories next to the executable except the
// one for keepVersion. A directory still in use fails to delete on Windows and
// is retried on the next start. The returned count is the number removed.
func PruneShellDirs(exePath, keepVersion string) int {
	exe, err := executablePath(exePath)
	if err != nil {
		return 0
	}
	dir := filepath.Dir(exe)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	keep := ShellDirName(keepVersion)
	removed := 0
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), uidir.Prefix) || e.Name() == keep {
			continue
		}
		target := filepath.Join(dir, e.Name())
		// Only touch directories that really are shell builds. A user may
		// unzip the daemon next to an unrelated ui-assets/ or ui-old/.
		uiExe, ok := uidir.ExecutableInDir(target)
		if !ok {
			continue
		}
		// Remove the shell binary first. On Windows a running shell keeps its
		// executable locked, so failing here leaves the directory intact
		// instead of deleting app.so/assets first and then failing on the exe
		// (which broke new player windows spawned from that old shell).
		if err := os.Remove(uiExe); err != nil {
			continue
		}
		if err := os.RemoveAll(target); err == nil {
			removed++
		}
	}
	return removed
}

// EnsureShell downloads the archive of the running version and extracts its
// ui-<version>/ directory. It is the self-heal path for upgrades performed by
// an updater that only knew about the single binary.
func EnsureShell(ctx context.Context, opts Options) error {
	opts.defaults()
	if err := requireSecureTransport(opts.APIBase, opts.Mirror); err != nil {
		return err
	}
	tag := opts.CurrentVersion
	if !IsReleaseVersion(tag) {
		return fmt.Errorf("update: %q is not a release version", tag)
	}
	exe, err := executablePath(opts.ExePath)
	if err != nil {
		return err
	}
	exeDir := filepath.Dir(exe)
	if ShellInstalled(exe, tag) {
		return nil
	}
	if !dirWritable(exeDir) {
		return fmt.Errorf("update: %s is not writable", exeDir)
	}

	tmp, err := os.MkdirTemp("", "meowflix-shell-*")
	if err != nil {
		return fmt.Errorf("update: temp dir: %w", err)
	}
	defer os.RemoveAll(tmp)

	asset := AssetName(tag, opts.GOOS, opts.GOARCH)
	base := fmt.Sprintf("https://github.com/%s/releases/download/%s/", opts.Repo, tag)
	sums, rawSums, err := fetchChecksums(ctx, opts, MirrorURL(opts.Mirror, base+ChecksumsAsset))
	if err != nil {
		return err
	}
	if TrustedPublicKeyHex != "" {
		if err := verifySignature(ctx, opts, base+SignatureAsset, rawSums); err != nil {
			return err
		}
	}
	want, ok := sums[asset]
	if !ok {
		return fmt.Errorf("update: %s does not list %s", ChecksumsAsset, asset)
	}
	archive := filepath.Join(tmp, "archive")
	got, err := download(ctx, opts.Client, MirrorURL(opts.Mirror, base+asset), archive)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("update: checksum mismatch for %s (got %s, want %s)", asset, got, want)
	}

	staged := filepath.Join(tmp, "staged")
	has, err := extractShell(archive, asset, tag, staged)
	if err != nil {
		return err
	}
	if !has {
		return fmt.Errorf("update: %s does not contain %s", asset, ShellDirName(tag))
	}
	return installShellDir(staged, tag, exeDir)
}

// extractShell writes the ui-<version>/ entries of archive into dstRoot. It
// reports whether any such entry existed. Paths are resolved relative to the
// ui-<version> segment, so entries may sit under a top-level staging
// directory (meowflix_<tag>_<os>_<arch>/ui-<version>/...).
func extractShell(archive, assetName, version, dstRoot string) (bool, error) {
	if strings.HasSuffix(assetName, ".zip") {
		return extractShellZip(archive, version, dstRoot)
	}
	return extractShellTarGz(archive, version, dstRoot)
}

func extractShellZip(archive, version, dstRoot string) (bool, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return false, fmt.Errorf("update: open zip: %w", err)
	}
	defer zr.Close()
	found := false
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rel, ok := shellEntry(f.Name, version)
		if !ok {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return false, fmt.Errorf("update: open %s: %w", f.Name, err)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			// Unix zip stores a symlink as its target path in the body.
			target, rerr := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if rerr != nil {
				return false, fmt.Errorf("update: read %s: %w", f.Name, rerr)
			}
			if err := writeShellSymlink(dstRoot, version, rel, string(target)); err != nil {
				return false, err
			}
			found = true
			continue
		}
		err = writeShellFile(dstRoot, version, rel, f.Mode(), rc)
		rc.Close()
		if err != nil {
			return false, err
		}
		found = true
	}
	return found, nil
}

func extractShellTarGz(archive, version, dstRoot string) (bool, error) {
	f, err := os.Open(archive)
	if err != nil {
		return false, fmt.Errorf("update: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return false, fmt.Errorf("update: open tar.gz: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	found := false
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return found, nil
		}
		if err != nil {
			return false, fmt.Errorf("update: read tar: %w", err)
		}
		if hdr.Typeflag == tar.TypeSymlink {
			rel, ok := shellEntry(hdr.Name, version)
			if !ok {
				continue
			}
			if err := writeShellSymlink(dstRoot, version, rel, hdr.Linkname); err != nil {
				return false, err
			}
			found = true
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		rel, ok := shellEntry(hdr.Name, version)
		if !ok {
			continue
		}
		if err := writeShellFile(dstRoot, version, rel, hdr.FileInfo().Mode(), tr); err != nil {
			return false, err
		}
		found = true
	}
}

// shellEntry returns the path of name relative to the ui-<version> segment,
// rejecting entries that would escape the destination.
func shellEntry(name, version string) (string, bool) {
	clean := path.Clean(strings.TrimPrefix(strings.ReplaceAll(name, `\`, "/"), "/"))
	if clean == "." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	parts := strings.Split(clean, "/")
	dir := ShellDirName(version)
	idx := -1
	for i, p := range parts {
		if p == dir {
			idx = i
			break
		}
	}
	if idx < 0 || idx == len(parts)-1 {
		return "", false
	}
	rel := parts[idx+1:]
	for _, p := range rel {
		if p == "" || p == "." || p == ".." {
			return "", false
		}
	}
	return strings.Join(rel, "/"), true
}

// writeShellSymlink recreates a relative symlink inside ui-<version>/. The
// macOS app bundle contains framework symlinks, so dropping them would make
// the shell unlaunchable. A target that resolves outside the directory is
// refused.
func writeShellSymlink(dstRoot, version, rel, target string) error {
	if target == "" || filepath.IsAbs(target) || path.IsAbs(strings.ReplaceAll(target, `\`, "/")) {
		return fmt.Errorf("update: refusing absolute symlink %q", rel)
	}
	base := filepath.Join(dstRoot, ShellDirName(version))
	link := filepath.Join(base, filepath.FromSlash(rel))
	resolved := filepath.Join(filepath.Dir(link), filepath.FromSlash(target))
	if resolved != base && !strings.HasPrefix(resolved, base+string(os.PathSeparator)) {
		return fmt.Errorf("update: refusing symlink %q -> %q", rel, target)
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	_ = os.Remove(link)
	if err := os.Symlink(target, link); err != nil {
		return fmt.Errorf("update: symlink %s: %w", rel, err)
	}
	return nil
}

func writeShellFile(dstRoot, version, rel string, mode os.FileMode, r io.Reader) error {
	base := filepath.Join(dstRoot, ShellDirName(version))
	dst := filepath.Join(base, filepath.FromSlash(rel))
	if !strings.HasPrefix(dst, base+string(os.PathSeparator)) {
		return fmt.Errorf("update: refusing to extract %q", rel)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	perm := os.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	n, err := io.Copy(out, io.LimitReader(r, maxDownload+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("update: extract: %w", err)
	}
	if n > maxDownload {
		return errors.New("update: extracted file too large")
	}
	return nil
}

// installShellDir moves the staged ui-<version>/ next to the executable. The
// copy goes to a temporary sibling first and is renamed into place, so an
// interrupted copy never leaves a partially populated directory that looks
// installed (and would block self-heal forever).
func installShellDir(stagedRoot, version, exeDir string) error {
	src := filepath.Join(stagedRoot, ShellDirName(version))
	if fi, err := os.Stat(src); err != nil || !fi.IsDir() {
		return fmt.Errorf("update: staged shell missing")
	}
	dst := filepath.Join(exeDir, ShellDirName(version))
	tmp := fmt.Sprintf("%s.tmp-%d", dst, time.Now().UnixNano())
	_ = os.RemoveAll(tmp)
	if err := copyTree(src, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("update: install shell: %w", err)
	}
	if err := os.RemoveAll(dst); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("update: clear old shell: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("update: install shell: %w", err)
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(p)
			if err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(linkTarget, target)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if info.Mode()&0o111 != 0 {
			perm = 0o755
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			in.Close()
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			in.Close()
			out.Close()
			return err
		}
		if err := in.Close(); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}
