package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

type artworkTestBackend struct {
	fakeBackend
	store    *scrape.Store
	unlocked atomic.Bool
}

func (b *artworkTestBackend) Libraries() ([]scrape.Library, error) { return b.store.Libraries() }
func (b *artworkTestBackend) PrivateUnlocked() bool                { return b.unlocked.Load() }

func TestFirstScanServesLocalArtwork(t *testing.T) {
	root := t.TempDir()
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"Example.mkv": []byte("test"),
		"cover.png":   pngData.Bytes(),
		"movie.nfo":   []byte(`<movie><title>Example</title><tmdbid>42</tmdbid><thumb aspect="poster">cover.png</thumb></movie>`),
	} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	store, err := scrape.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	engine := scrape.Engine{Store: store}
	if _, err := engine.Run(context.Background(), scrape.RunOptions{Root: root, Kind: "movies"}); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/w342/fallback.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngData.Bytes())
	}))
	t.Cleanup(upstream.Close)
	b := &artworkTestBackend{fakeBackend: fakeBackend{local: store, imageBase: upstream.URL}, store: store}
	auth := NewAuth()
	server, err := Start("127.0.0.1:0", b, auth, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	token := auth.NewSession()
	get := func(path string, authenticate bool) (int, http.Header, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, strings.TrimRight(server.URL(), "/")+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if authenticate {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, resp.Header, body
	}
	var list struct{ Items []localItem }
	code, _, body := get("/api/local/items?kind=movie", true)
	if err := json.Unmarshal(body, &list); code != 200 || err != nil || len(list.Items) != 1 {
		t.Fatalf("list: %d, %v: %s", code, err, body)
	}
	item := list.Items[0]
	path := item.PrimaryURL
	if !strings.HasPrefix(path, fmt.Sprintf("/api/local/artwork/%d/poster?", item.ID)) {
		t.Fatalf("poster URL missing after first scan: %q", path)
	}
	code, _, body = get(fmt.Sprintf("/api/local/item/%d", item.ID), true)
	var detail struct{ Item localItem }
	if err := json.Unmarshal(body, &detail); code != 200 || err != nil || !strings.HasPrefix(detail.Item.PrimaryURL, fmt.Sprintf("/api/local/artwork/%d/poster?", item.ID)) {
		t.Fatalf("detail: %d, %v: %s", code, err, body)
	}
	if code, _, _ := get(path, false); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated image: %d", code)
	}
	checkImage := func(path string) {
		t.Helper()
		code, header, body := get(path, true)
		if code != 200 || header.Get("Content-Type") != "image/png" || header.Get("Cache-Control") != "private, no-store" || !bytes.Equal(body, pngData.Bytes()) {
			t.Fatalf("artwork: %d, %v, %d bytes", code, header, len(body))
		}
	}
	checkImage(path)
	checkImage(detail.Item.PrimaryURL)
	if err := store.SetPrivate([]int64{item.ID}, true); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := get(path, true); code != http.StatusNotFound {
		t.Fatalf("locked private image: %d", code)
	}
	b.unlocked.Store(true)
	checkImage(path)
	if err := store.UpdateMatch(item.ID, scrape.MatchUpdate{Title: "Example", TMDBID: 42, Poster: "/fallback.png"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "cover.png")); err != nil {
		t.Fatal(err)
	}
	checkImage(path)
}
