package scrape

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// artworkDirs shares the NFO directory conventions (including discs and show
// folders), but an episode may only use its own sidecar, not a season poster.
func artworkDirs(it *Item) []string {
	var dirs []string
	seen := map[string]bool{}
	add := func(dir string) {
		dir = filepath.Clean(dir)
		if !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	for _, p := range nfoCandidates(it) {
		add(filepath.Dir(p))
	}
	for _, p := range it.Paths {
		if it.Kind == KindSeries {
			add(p)
		} else {
			add(filepath.Dir(p))
		}
	}
	return dirs
}

func artworkRel(dir, p string) (string, bool) {
	a, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	b, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(a, b)
	return rel, err == nil && filepath.IsLocal(rel)
}

func artworkExtension(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	}
	return ""
}

const maxSidecarArtworkBytes = 20 << 20

// OpenLocalArtwork only opens stored artwork under the item's allowed media
// directories and library root. os.Root also blocks symlink escapes at open time.
func OpenLocalArtwork(root *os.Root, it *Item, path string) (*os.File, os.FileInfo, string, error) {
	mime := artworkExtension(path)
	if root == nil || mime == "" || path == "" {
		return nil, nil, "", os.ErrNotExist
	}
	for _, dir := range artworkDirs(it) {
		rel, ok := artworkRel(dir, path)
		if !ok || rel == "." {
			continue
		}
		f, info, err := openArtworkInDir(root, dir, rel)
		if err == nil {
			var header [512]byte
			n, _ := io.ReadFull(f, header[:])
			if http.DetectContentType(header[:n]) != mime {
				_ = f.Close()
				return nil, nil, "", os.ErrNotExist
			}
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				_ = f.Close()
				return nil, nil, "", err
			}
			return f, info, mime, nil
		}
		// Do not retry against a broader parent after a symlink escape.
		return nil, nil, "", err
	}
	return nil, nil, "", os.ErrNotExist
}

func openArtworkInDir(root *os.Root, dir, rel string) (*os.File, os.FileInfo, error) {
	dirRel, ok := artworkRel(root.Name(), dir)
	if !ok {
		return nil, nil, os.ErrNotExist
	}
	scope, err := root.OpenRoot(dirRel)
	if err != nil {
		return nil, nil, err
	}
	defer scope.Close()
	info, err := scope.Stat(rel)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxSidecarArtworkBytes {
		return nil, nil, os.ErrNotExist
	}
	f, err := scope.Open(rel)
	if err != nil {
		return nil, nil, err
	}
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxSidecarArtworkBytes {
		_ = f.Close()
		return nil, nil, errors.Join(os.ErrNotExist, err)
	}
	return f, info, nil
}

type artworkDirCache struct {
	mu    sync.Mutex
	files map[string]map[string]string
}

func newArtworkDirCache() *artworkDirCache {
	return &artworkDirCache{files: make(map[string]map[string]string)}
}

func (c *artworkDirCache) list(root *os.Root, dir string) map[string]string {
	c.mu.Lock()
	files, ok := c.files[root.Name()+"\x00"+dir]
	c.mu.Unlock()
	if ok {
		return files
	}
	dirRel, ok := artworkRel(root.Name(), dir)
	if !ok {
		return nil
	}
	f, err := root.Open(dirRel)
	if err != nil {
		return nil
	}
	entries, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return nil
	}
	files = map[string]string{}
	for _, entry := range entries {
		if !entry.IsDir() && artworkExtension(entry.Name()) != "" {
			files[strings.ToLower(entry.Name())] = entry.Name()
		}
	}
	c.mu.Lock()
	if len(c.files) >= 256 {
		clear(c.files)
	}
	c.files[root.Name()+"\x00"+dir] = files
	c.mu.Unlock()
	return files
}

func discoverLocalArtwork(root *os.Root, it *Item, nfo *NFOInfo, dirs *artworkDirCache) {
	if root == nil {
		return
	}
	use := func(dst *string, path string) {
		if *dst != "" {
			return
		}
		f, _, _, err := OpenLocalArtwork(root, it, path)
		if err == nil {
			_ = f.Close()
			*dst, _ = filepath.Abs(path)
		}
	}
	if nfo != nil {
		dir := filepath.Dir(nfo.path)
		thumb := func(dst *string, entry nfoThumb) {
			ref := strings.TrimSpace(entry.Value)
			if ref == "" || strings.Contains(ref, "://") {
				return
			}
			if !filepath.IsAbs(ref) {
				ref = filepath.Join(dir, ref)
			}
			if _, ok := artworkRel(dir, ref); ok {
				use(dst, ref)
			}
		}
		for _, entry := range nfo.thumbs {
			switch strings.ToLower(entry.Aspect) {
			case "fanart", "backdrop":
				if it.Kind != KindEpisode {
					thumb(&it.LocalBackdrop, entry)
				}
			case "clearlogo", "logo":
				if it.Kind != KindEpisode {
					thumb(&it.LocalLogo, entry)
				}
			case "poster", "thumb", "still", "":
				thumb(&it.LocalPoster, entry)
			}
		}
		if it.Kind != KindEpisode {
			for _, entry := range nfo.fanart {
				thumb(&it.LocalBackdrop, entry)
			}
		}
	}
	// A single directory listing per folder avoids probing every extension
	// over a network share. Use the real casing for case-sensitive filesystems.
	for _, dir := range artworkDirs(it) {
		if it.LocalPoster != "" && (it.Kind == KindEpisode || it.LocalBackdrop != "" && it.LocalLogo != "") {
			break
		}
		files := dirs.list(root, dir)
		find := func(dst *string, names ...string) {
			for _, name := range names {
				for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
					if file := files[strings.ToLower(name)+ext]; file != "" {
						use(dst, filepath.Join(dir, file))
					}
					if *dst != "" {
						return
					}
				}
			}
		}
		for _, p := range it.Paths {
			if filepath.Dir(p) != dir || it.Kind == KindSeries {
				continue
			}
			stem := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
			if it.Kind == KindEpisode {
				find(&it.LocalPoster, stem+"-thumb", stem+"-poster")
			} else {
				find(&it.LocalPoster, stem+"-poster", stem+"-thumb")
				find(&it.LocalBackdrop, stem+"-fanart", stem+"-backdrop")
				find(&it.LocalLogo, stem+"-clearlogo", stem+"-logo")
			}
		}
		if it.Kind != KindEpisode {
			find(&it.LocalPoster, "poster", "folder")
			find(&it.LocalBackdrop, "fanart", "backdrop")
			find(&it.LocalLogo, "clearlogo", "logo")
		}
	}
}
