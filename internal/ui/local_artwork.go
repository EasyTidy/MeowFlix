package ui

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func artworkPaths(it scrape.Item, role string) (local, provider string) {
	switch role {
	case "poster":
		if it.ManualImages&1 == 0 {
			local = it.LocalPoster
		}
		return local, it.Poster
	case "backdrop":
		if it.ManualImages&2 == 0 {
			local = it.LocalBackdrop
		}
		return local, it.Backdrop
	case "logo":
		return it.LocalLogo, it.Logo
	}
	return "", ""
}

func (h *handler) itemArtworkURL(it scrape.Item, role, size string) string {
	local, provider := artworkPaths(it, role)
	if local != "" && it.ID > 0 {
		return fmt.Sprintf("/api/local/artwork/%d/%s?size=%s&v=%d", it.ID, role, size, it.UpdatedAt.Unix())
	}
	return h.localImageURL(provider, size)
}

func (h *handler) localArtwork(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	size := r.URL.Query().Get("size")
	st := h.b.LocalLibrary()
	if err != nil || id <= 0 || st == nil || !localImageSize.MatchString(size) {
		http.NotFound(w, r)
		return
	}
	it, err := st.GetItem(id)
	vis := h.vis(r)
	if err != nil || it == nil || it.Private && !vis.IncludePrivate || it.Adult && !vis.IncludeAdult {
		http.NotFound(w, r)
		return
	}
	local, provider := artworkPaths(*it, r.PathValue("role"))
	if local != "" && h.serveArtworkFile(w, r, it, local) {
		return
	}
	if provider != "" {
		// Use only the recorded provider path and validate it again in the proxy.
		// This keeps a deleted/unmounted sidecar from hiding a cached TMDB image.
		q := url.Values{"path": {provider}, "size": {size}}
		fallback := r.Clone(r.Context())
		fallback.URL.RawQuery = q.Encode()
		h.localImage(noStoreArtwork{w}, fallback)
		return
	}
	http.NotFound(w, r)
}

type noStoreArtwork struct{ http.ResponseWriter }

func (w noStoreArtwork) WriteHeader(code int) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.ResponseWriter.WriteHeader(code)
}

func (w noStoreArtwork) Write(b []byte) (int, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	return w.ResponseWriter.Write(b)
}

func (h *handler) serveArtworkFile(w http.ResponseWriter, r *http.Request, it *scrape.Item, path string) bool {
	libs, err := h.b.Libraries()
	if err != nil {
		return false
	}
	for _, lib := range libs {
		if lib.ID != it.LibraryID || lib.SourceID != 0 || !lib.Enabled {
			continue
		}
		root, err := os.OpenRoot(lib.Root)
		if err != nil {
			return false
		}
		defer root.Close()
		f, info, wantType, err := scrape.OpenLocalArtwork(root, it, path)
		if err != nil {
			return false
		}
		defer f.Close()
		w.Header().Set("Content-Type", wantType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
		return true
	}
	return false
}
