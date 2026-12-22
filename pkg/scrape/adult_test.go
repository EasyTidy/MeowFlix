package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeAdultScraper struct {
	name      string
	search    func(ctx context.Context, q AdultQuery) ([]AdultCandidate, error)
	detail    func(ctx context.Context, id string) (AdultDetail, error)
	gotQuery  AdultQuery
	gotDetail string
}

func (f *fakeAdultScraper) Name() string { return f.name }

func (f *fakeAdultScraper) Search(ctx context.Context, q AdultQuery) ([]AdultCandidate, error) {
	f.gotQuery = q
	if f.search != nil {
		return f.search(ctx, q)
	}
	return nil, nil
}

func (f *fakeAdultScraper) Detail(ctx context.Context, id string) (AdultDetail, error) {
	f.gotDetail = id
	if f.detail != nil {
		return f.detail(ctx, id)
	}
	return AdultDetail{}, nil
}

func TestMatchAdultItemPrefersExactNumber(t *testing.T) {
	f := &fakeAdultScraper{
		name: "fake",
		search: func(ctx context.Context, q AdultQuery) ([]AdultCandidate, error) {
			if q.Number != "ABC-123" {
				t.Errorf("search number = %q, want ABC-123", q.Number)
			}
			return []AdultCandidate{
				{Provider: "PROV1", ID: "first", Title: "Wrong Release", Number: "XYZ-999"},
				{Provider: "PROV1", ID: "second", Title: "Right Release", Number: "abc123"},
			}, nil
		},
		detail: func(ctx context.Context, id string) (AdultDetail, error) {
			if id != "second" {
				t.Errorf("detail id = %q, want second", id)
			}
			return AdultDetail{Title: "Detail Title", Provider: "PROV1"}, nil
		},
	}
	it := &Item{Title: "Some Release", Paths: []string{"/media/ABC-123/ABC-123.mkv"}}
	d, err := MatchAdultItem(context.Background(), f, it)
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Detail Title" || d.Num != "ABC-123" {
		t.Fatalf("detail = %+v", d)
	}
	if d.UniqueIDs["num"] != "ABC-123" {
		t.Fatalf("uniqueids = %v", d.UniqueIDs)
	}
	if f.gotDetail != "second" {
		t.Fatalf("detail id = %q", f.gotDetail)
	}
}

func TestMatchAdultItemFallsBackToFirstAndUsesTitle(t *testing.T) {
	f := &fakeAdultScraper{
		name: "fake",
		search: func(ctx context.Context, q AdultQuery) ([]AdultCandidate, error) {
			if q.Number != "" || q.Title != "Some Movie" {
				t.Errorf("query = %+v", q)
			}
			return []AdultCandidate{
				{Provider: "PROV1", ID: "one", Title: "First Match"},
				{Provider: "PROV1", ID: "two", Title: "Second Match"},
			}, nil
		},
		detail: func(ctx context.Context, id string) (AdultDetail, error) {
			return AdultDetail{Title: "First Match"}, nil
		},
	}
	it := &Item{Title: "Some Movie", Paths: []string{"/media/Some Movie.mkv"}}
	d, err := MatchAdultItem(context.Background(), f, it)
	if err != nil {
		t.Fatal(err)
	}
	if f.gotDetail != "one" {
		t.Fatalf("detail id = %q, want one", f.gotDetail)
	}
	if d.Title != "First Match" || d.Provider != "PROV1" {
		// Provider falls back to the chosen candidate's provider when Detail
		// leaves it blank.
		t.Fatalf("detail = %+v", d)
	}
	if d.Num != "" || d.UniqueIDs["num"] != "" {
		t.Fatalf("title-only match must not invent a number: %+v", d)
	}
}

func TestMatchAdultItemErrors(t *testing.T) {
	it := &Item{Title: "Some Movie", Paths: []string{"/media/Some Movie.mkv"}}
	if _, err := MatchAdultItem(context.Background(), nil, it); err == nil {
		t.Fatal("nil scraper must fail")
	}
	if _, err := MatchAdultItem(context.Background(), &fakeAdultScraper{name: "fake"}, nil); err == nil {
		t.Fatal("nil item must fail")
	}
	if _, err := MatchAdultItem(context.Background(), &fakeAdultScraper{name: "fake"}, &Item{}); err == nil {
		t.Fatal("item without any hint must fail")
	}

	wantErr := errors.New("boom")
	f := &fakeAdultScraper{name: "fake", search: func(context.Context, AdultQuery) ([]AdultCandidate, error) {
		return nil, wantErr
	}}
	if _, err := MatchAdultItem(context.Background(), f, it); !errors.Is(err, wantErr) {
		t.Fatalf("search error = %v", err)
	}

	empty := &fakeAdultScraper{name: "fake"}
	if _, err := MatchAdultItem(context.Background(), empty, it); err == nil {
		t.Fatal("empty search result must fail")
	}

	dErr := errors.New("detail boom")
	f = &fakeAdultScraper{
		name: "fake",
		search: func(context.Context, AdultQuery) ([]AdultCandidate, error) {
			return []AdultCandidate{{ID: "1", Title: "x"}}, nil
		},
		detail: func(context.Context, string) (AdultDetail, error) { return AdultDetail{}, dErr },
	}
	if _, err := MatchAdultItem(context.Background(), f, it); !errors.Is(err, dErr) {
		t.Fatalf("detail error = %v", err)
	}
}

func TestMatchAdultItemPassesCandidateIDThrough(t *testing.T) {
	f := &fakeAdultScraper{
		name: "fake",
		search: func(context.Context, AdultQuery) ([]AdultCandidate, error) {
			return []AdultCandidate{
				{Provider: "PROV1", ID: "PROV1#abc123", Title: "Release ABC-123", Number: ""},
			}, nil
		},
	}
	it := &Item{Title: "ABC-123", Paths: []string{"/media/ABC-123.mkv"}}
	if _, err := MatchAdultItem(context.Background(), f, it); err != nil {
		t.Fatal(err)
	}
	if f.gotDetail != "PROV1#abc123" {
		t.Fatalf("detail id = %q", f.gotDetail)
	}
}

func TestMatchAdultItemProviderFallsBackToScraperName(t *testing.T) {
	f := &fakeAdultScraper{
		name: "fake",
		search: func(context.Context, AdultQuery) ([]AdultCandidate, error) {
			return []AdultCandidate{{ID: "1", Title: "Release"}}, nil
		},
		detail: func(context.Context, string) (AdultDetail, error) {
			return AdultDetail{Title: "Release"}, nil
		},
	}
	it := &Item{Title: "Some Movie", Paths: []string{"/media/Some Movie.mkv"}}
	d, err := MatchAdultItem(context.Background(), f, it)
	if err != nil {
		t.Fatal(err)
	}
	if d.Provider != "fake" {
		t.Fatalf("provider = %q, want fake", d.Provider)
	}
}

func TestMatchAdultItemPrivateMasked(t *testing.T) {
	f := &fakeAdultScraper{name: "fake"}
	it := &Item{Title: "Secret Title ABC-123", Private: true, Paths: []string{"/media/ABC-123/ABC-123.mkv"}}
	_, err := MatchAdultItem(context.Background(), f, it)
	if err == nil {
		t.Fatal("empty candidate list must fail")
	}
	msg := err.Error()
	if !strings.Contains(msg, "[私密]") {
		t.Fatalf("private error must mask the hint with [私密]: %v", err)
	}
	for _, leak := range []string{"Secret Title", "ABC-123", "/media"} {
		if strings.Contains(msg, leak) {
			t.Fatalf("private error leaked %q: %v", leak, msg)
		}
	}
}

func TestNewAdultScraperValidation(t *testing.T) {
	if _, err := NewAdultScraper(AdultOptions{}); err == nil {
		t.Fatal("empty provider must fail")
	}
	if _, err := NewAdultScraper(AdultOptions{Provider: "bogus"}); err == nil {
		t.Fatal("unknown provider must fail")
	}
	if _, err := NewAdultScraper(AdultOptions{Provider: "metatube"}); err == nil {
		t.Fatal("metatube without api_base must fail")
	}
	if _, err := NewAdultScraper(AdultOptions{Provider: "metatube", APIBase: "ftp://bad"}); err == nil {
		t.Fatal("metatube with non-http api_base must fail")
	}
	if _, err := NewAdultScraper(AdultOptions{Provider: "custom", APIBase: "http://127.0.0.1:1"}); err == nil {
		t.Fatal("custom without template must fail")
	}
	if _, err := NewAdultScraper(AdultOptions{Provider: "tmdb"}); err == nil {
		t.Fatal("tmdb without api key must fail")
	}
	sc, err := NewAdultScraper(AdultOptions{Provider: "metatube", APIBase: "http://127.0.0.1:1"})
	if err != nil || sc.Name() != "metatube" {
		t.Fatalf("metatube scraper = %v %v", sc, err)
	}
	sc, err = NewAdultScraper(AdultOptions{Provider: "tmdb", APIKey: "k"})
	if err != nil || sc.Name() != "tmdb" {
		t.Fatalf("tmdb scraper = %v %v", sc, err)
	}
	sc, err = NewAdultScraper(AdultOptions{Provider: "custom", APIBase: "http://127.0.0.1:1", Template: testCustomTemplate})
	if err != nil || sc.Name() != "custom" {
		t.Fatalf("custom scraper = %v %v", sc, err)
	}
}

func TestAdultDetailJSONMatchesNFOPayload(t *testing.T) {
	d := AdultDetail{
		Num: "ABC-123", Title: "Example", OriginalTitle: "Original", Outline: "Outline text",
		Actors: []string{"Actor One"}, Tags: []string{"Tag One"}, Director: "Director One",
		Studio: "Studio One", Label: "Label One", Publisher: "Publisher One", Series: "Series One",
		ReleaseDate: "2021-05-01", Runtime: 120, Rating: 8.5, Trailer: "https://example.com/t.mp4",
		Provider: "metatube", SourceURL: "https://internal.example/x",
		UniqueIDs: map[string]string{"num": "ABC-123", "PROV1#abc123": "abc123"},
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(b)
	meta, ok := parseAdultNFOPayload(raw)
	if !ok {
		t.Fatalf("payload not parseable: %s", raw)
	}
	if meta.Num != "ABC-123" || meta.OriginalTitle != "Original" || meta.Outline != "Outline text" ||
		meta.Maker != "Studio One" || meta.Label != "Label One" || meta.Publisher != "Publisher One" ||
		meta.Series != "Series One" || meta.Premiered != "2021-05-01" || meta.Runtime != 120 ||
		meta.Rating != 8.5 || meta.Trailer != "https://example.com/t.mp4" || meta.Director != "Director One" {
		t.Fatalf("parsed payload = %+v", meta)
	}
	if len(meta.Actors) != 1 || meta.Actors[0] != "Actor One" || len(meta.Tags) != 1 || meta.Tags[0] != "Tag One" {
		t.Fatalf("parsed lists = %+v", meta)
	}
	if !strings.Contains(raw, `"original_title":"Original"`) || !strings.Contains(raw, `"release_date":"2021-05-01"`) {
		t.Fatalf("payload keys = %s", raw)
	}
}
