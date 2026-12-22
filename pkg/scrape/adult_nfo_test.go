package scrape

import (
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const adultPayloadSnake = `{
  "num": "ABC-123",
  "title": "Example Adult Title",
  "original_title": "元のタイトル",
  "sort_title": "ABC-123",
  "outline": "outline text",
  "actors": ["Actor One", "Actor Two"],
  "director": "Director One",
  "studio": "Maker Studio",
  "label": "Label X",
  "publisher": "Publisher Y",
  "series": "Series Z",
  "tags": ["Tag1", "Tag2"],
  "release_date": "2021-05-01",
  "runtime": 120,
  "rating": 8.5,
  "trailer": "https://example.com/trailer.mp4",
  "provider": "metatube",
  "source_url": "https://internal.example/secret/ABC-123",
  "uniqueids": {"num": "ABC-123", "metatube#987": "secret-provider-id"}
}`

func TestMovieNFOAdultFields(t *testing.T) {
	it := &Item{
		Kind:      KindMovie,
		Title:     "Example Adult Title",
		Year:      2021,
		Overview:  "outline text",
		Genres:    []string{"Drama"},
		Adult:     true,
		AdultMeta: adultPayloadSnake,
		Paths:     []string{"/media/ABC-123/ABC-123.mkv"},
	}
	out := string(movieNFO(it))
	for _, want := range []string{
		"<num>ABC-123</num>",
		`<uniqueid type="num">ABC-123</uniqueid>`,
		"<originaltitle>元のタイトル</originaltitle>",
		"<sorttitle>ABC-123</sorttitle>",
		"<maker>Maker Studio</maker>",
		"<label>Label X</label>",
		"<publisher>Publisher Y</publisher>",
		"<set><name>Series Z</name></set>",
		"<premiered>2021-05-01</premiered>",
		"<trailer>https://example.com/trailer.mp4</trailer>",
		"<actor><name>Actor One</name></actor>",
		"<actor><name>Actor Two</name></actor>",
		"<director>Director One</director>",
		"<tag>Tag1</tag>",
		"<tag>Tag2</tag>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("adult movie NFO missing %q:\n%s", want, out)
		}
	}
	// Internal fields from adult_meta must never leak into the sidecar.
	for _, bad := range []string{"source_url", "internal.example", "secret", "metatube", "987"} {
		if strings.Contains(out, bad) {
			t.Errorf("adult movie NFO leaked internal value %q:\n%s", bad, out)
		}
	}
	// The genre list stays intact alongside adult tags.
	if !strings.Contains(out, "<genre>Drama</genre>") {
		t.Errorf("adult movie NFO lost genre:\n%s", out)
	}
}

func TestMovieNFOAdultFieldsGoFieldNames(t *testing.T) {
	// A payload marshalled from a Go struct without json tags uses field names.
	it := &Item{
		Kind:      KindMovie,
		Title:     "Go Named",
		Adult:     true,
		AdultMeta: `{"Num":"XYZ-999","OriginalTitle":"Orig","Studio":"Studio S","ReleaseDate":"2022-02-02","UniqueIDs":{"num":"XYZ-999","other#1":"id"}}`,
	}
	out := string(movieNFO(it))
	for _, want := range []string{
		"<num>XYZ-999</num>",
		`<uniqueid type="num">XYZ-999</uniqueid>`,
		"<originaltitle>Orig</originaltitle>",
		"<maker>Studio S</maker>",
		"<premiered>2022-02-02</premiered>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("adult movie NFO (Go field names) missing %q:\n%s", want, out)
		}
	}
	for _, bad := range []string{"other#1", `<uniqueid type="other`} {
		if strings.Contains(out, bad) {
			t.Errorf("adult movie NFO leaked provider uniqueid %q:\n%s", bad, out)
		}
	}
}

func TestMovieNFONoAdultFieldsForOrdinaryItems(t *testing.T) {
	adultTags := []string{"<num>", "<originaltitle>", "<sorttitle>", "<maker>", "<label>", "<publisher>",
		"<set>", `type="num"`, "<premiered>", "<trailer>", "<actor>", "<director>", "<tag>"}

	ordinary := &Item{
		Kind: KindMovie, Title: "Ordinary Movie", Year: 2020, Paths: []string{"/media/Ordinary.2020.mkv"},
		// A non-adult item's payload must be ignored even if it somehow exists.
		AdultMeta: adultPayloadSnake,
	}
	for _, tag := range adultTags {
		if strings.Contains(string(movieNFO(ordinary)), tag) {
			t.Errorf("ordinary movie NFO contains adult tag %q:\n%s", tag, movieNFO(ordinary))
		}
	}

	empty := &Item{Kind: KindMovie, Title: "Adult Without Meta", Adult: true, Paths: []string{"/media/ABC-123.mkv"}}
	for _, tag := range adultTags {
		if strings.Contains(string(movieNFO(empty)), tag) {
			t.Errorf("adult movie without meta contains %q:\n%s", tag, movieNFO(empty))
		}
	}

	invalid := &Item{Kind: KindMovie, Title: "Adult Bad JSON", Adult: true, AdultMeta: "{not json", Paths: []string{"/media/ABC-123.mkv"}}
	for _, tag := range adultTags {
		if strings.Contains(string(movieNFO(invalid)), tag) {
			t.Errorf("adult movie with invalid meta contains %q:\n%s", tag, movieNFO(invalid))
		}
	}

	private := &Item{Kind: KindMovie, Title: "Adult Private", Adult: true, Private: true, AdultMeta: adultPayloadSnake}
	for _, tag := range adultTags {
		if strings.Contains(string(movieNFO(private)), tag) {
			t.Errorf("private adult movie NFO contains %q:\n%s", tag, movieNFO(private))
		}
	}
}

func TestExportWritesAdultNFOOnlyWhenEnabled(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "ABC-123.mkv")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	it := &Item{
		Kind: KindMovie, Title: "Example Adult Title", Adult: true, State: MatchAuto,
		AdultMeta: adultPayloadSnake, Paths: []string{path},
	}

	// WriteNFO disabled: no sidecar at all.
	st := NewExporter(ExportOptions{NFO: false}).Export(context.Background(), []*Item{it}, nil)
	if st.NFO != 0 {
		t.Fatalf("NFO disabled stats = %+v, want no NFO", st)
	}
	nfoPath := filepath.Join(root, "ABC-123.nfo")
	if _, err := os.Stat(nfoPath); !os.IsNotExist(err) {
		t.Fatalf("NFO written with NFO disabled (err=%v)", err)
	}

	// WriteNFO enabled: the sidecar carries the adult fields.
	st = NewExporter(ExportOptions{NFO: true}).Export(context.Background(), []*Item{it}, nil)
	if st.NFO != 1 || st.Failed != 0 {
		t.Fatalf("NFO enabled stats = %+v, want NFO=1", st)
	}
	data, err := os.ReadFile(nfoPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<num>ABC-123</num>", "<maker>Maker Studio</maker>", `<uniqueid type="num">ABC-123</uniqueid>`, "<premiered>2021-05-01</premiered>", "<set><name>Series Z</name></set>"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("written NFO missing %q:\n%s", want, data)
		}
	}

	// A private adult item must not write a sidecar even with WriteNFO on.
	secretPath := filepath.Join(root, "secret", "ABC-124.mkv")
	if err := os.MkdirAll(filepath.Dir(secretPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secretPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := &Item{
		Kind: KindMovie, Title: "Secret Adult", Adult: true, Private: true, State: MatchAuto,
		AdultMeta: adultPayloadSnake, Paths: []string{secretPath},
	}
	st = NewExporter(ExportOptions{NFO: true}).Export(context.Background(), []*Item{secret}, nil)
	if st.NFO != 0 {
		t.Fatalf("private adult export stats = %+v, want 0 NFO", st)
	}
	if _, err := os.Stat(filepath.Join(root, "secret", "ABC-124.nfo")); !os.IsNotExist(err) {
		t.Fatalf("private adult NFO written (err=%v)", err)
	}
}

func TestReadNFOAdultFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ABC-123.nfo")
	writeNFO(t, path, `<movie>
  <title>Example</title>
  <num>ABC-123</num>
  <originaltitle>Orig</originaltitle>
  <sorttitle>ABC-123</sorttitle>
  <maker>Maker</maker>
  <label>Label</label>
  <publisher>Publisher</publisher>
  <set><name>Series</name></set>
  <uniqueid type="num">ABC-123</uniqueid>
  <premiered>2021-05-01</premiered>
  <trailer>https://example.com/trailer.mp4</trailer>
</movie>`)
	info, ok := ReadNFO(path)
	if !ok || info.Title != "Example" || info.Year != 2021 {
		t.Fatalf("ReadNFO = %+v ok=%v", info, ok)
	}

	// nfoXML decodes the adult tags for round-tripping through the reader.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc nfoXML
	if err := xml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal nfoXML: %v", err)
	}
	if doc.Num != "ABC-123" || doc.OriginalTitle != "Orig" || doc.SortTitle != "ABC-123" ||
		doc.Maker != "Maker" || doc.Label != "Label" || doc.Publisher != "Publisher" ||
		doc.Set == nil || doc.Set.Name != "Series" || doc.Premiered != "2021-05-01" ||
		doc.Trailer != "https://example.com/trailer.mp4" {
		t.Fatalf("nfoXML adult fields not decoded: %+v", doc)
	}
	foundNum := false
	for _, uid := range doc.UniqueIDs {
		if uid.Type == "num" && uid.Value == "ABC-123" {
			foundNum = true
		}
	}
	if !foundNum {
		t.Fatalf("nfoXML uniqueid type=num not decoded: %+v", doc.UniqueIDs)
	}
}

func TestEngineExportAttachesStoredAdultMeta(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ABC-123.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := &Engine{Store: st}

	// First pass indexes the file and marks it adult.
	res, err := eng.Run(context.Background(), RunOptions{Root: root, Kind: "movies", Adult: true, NoNFOReuse: true})
	if err != nil {
		t.Fatal(err)
	}
	itemID := itemIDByPath(t, st, res.Library.ID, "ABC-123.mkv")
	if err := st.SaveAdultMeta(itemID, "metatube", adultPayloadSnake); err != nil {
		t.Fatal(err)
	}
	// Pretend an adult scrape already matched the item; a rescan carries the
	// match state over and exports an NFO.
	if _, err := st.DB().Exec(`UPDATE items SET match_state='manual', match_score=1 WHERE id=?`, itemID); err != nil {
		t.Fatal(err)
	}

	if _, err := eng.Run(context.Background(), RunOptions{
		Root: root, Kind: "movies", Adult: true, NoNFOReuse: true,
		Exporter: NewExporter(ExportOptions{NFO: true}),
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "ABC-123.nfo"))
	if err != nil {
		t.Fatalf("NFO not written: %v", err)
	}
	for _, want := range []string{"<num>ABC-123</num>", "<maker>Maker Studio</maker>", `<uniqueid type="num">ABC-123</uniqueid>`, "<premiered>2021-05-01</premiered>", "<set><name>Series Z</name></set>"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("rescan NFO missing stored adult field %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "source_url") || strings.Contains(string(data), "internal.example") {
		t.Errorf("rescan NFO leaked internal adult meta fields:\n%s", data)
	}
}

func TestStoreAdultMeta(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Missing row is not an error: provider and payload are empty.
	provider, payload, err := st.AdultMeta(42)
	if err != nil || provider != "" || payload != "" {
		t.Fatalf("missing AdultMeta = %q/%q err=%v, want empty/empty/nil", provider, payload, err)
	}

	if err := st.SaveAdultMeta(42, "metatube", adultPayloadSnake); err != nil {
		t.Fatalf("SaveAdultMeta: %v", err)
	}
	provider, payload, err = st.AdultMeta(42)
	if err != nil || provider != "metatube" || payload != adultPayloadSnake {
		t.Fatalf("AdultMeta = %q/%q err=%v, want stored values", provider, payload, err)
	}

	// Saving again overwrites the single row for the item.
	if err := st.SaveAdultMeta(42, "custom", `{"num":"XYZ-999"}`); err != nil {
		t.Fatalf("SaveAdultMeta overwrite: %v", err)
	}
	provider, payload, err = st.AdultMeta(42)
	if err != nil || provider != "custom" || payload != `{"num":"XYZ-999"}` {
		t.Fatalf("AdultMeta after overwrite = %q/%q err=%v", provider, payload, err)
	}
	// Other items are unaffected.
	if provider, payload, err := st.AdultMeta(43); err != nil || provider != "" || payload != "" {
		t.Fatalf("AdultMeta(43) = %q/%q err=%v, want empty", provider, payload, err)
	}
}
