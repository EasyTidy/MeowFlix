package scrape

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/source"
)

func TestScanSourceGroupsAndEngineIndexes(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Movies"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Movies", "Inception.2010.1080p.mkv"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	src, err := source.New(source.Config{Kind: "local", Root: root})
	if err != nil {
		t.Fatal(err)
	}
	res, err := ScanSource(context.Background(), src, "/", "movies", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Movies) != 1 || len(res.Movies[0].Paths) != 1 || res.Movies[0].Paths[0] != "/Movies/Inception.2010.1080p.mkv" {
		t.Fatalf("movies = %+v", res.Movies)
	}
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}
	out, err := eng.Run(context.Background(), RunOptions{
		Root: "source://7/", Kind: "movies", Source: src, ScanRoot: "/", SourceID: 7,
		NoNFOReuse: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Library == nil || out.Library.SourceID != 7 {
		t.Fatalf("library = %+v", out.Library)
	}
	items, _, err := st.ListItems(Query{Kind: KindMovie, Limit: 10})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v err=%v", items, err)
	}
}
