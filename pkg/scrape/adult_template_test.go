package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testCustomTemplate = `{
  "search": {
    "method": "GET",
    "path": "/api/v1/search",
    "query_params": {"q": "{{.Query}}", "lang": "{{.Language}}"},
    "items_path": "data.results",
    "id_path": "id",
    "title_path": "title",
    "number_path": "code"
  },
  "detail": {
    "method": "GET",
    "path": "/api/v1/items/{{.ID}}",
    "query_params": {"lang": "{{.Language}}"},
    "fields": {
      "num": "data.number",
      "title": "data.name",
      "original_title": "data['original name']",
      "outline": "data.plot.summary",
      "actors": "data.cast[0].list",
      "tags": "data.tags",
      "director": "data.crew[1].name",
      "studio": "data.maker",
      "label": "data.label",
      "publisher": "data.publisher",
      "series": "data.series",
      "release_date": "data.released",
      "runtime": "data.runtime",
      "rating": "data.rating",
      "cover": "data.images[0].url",
      "fanart": "data.images[1].url",
      "trailer": "data.trailer",
      "uniqueids": "data.ids"
    }
  }
}`

func TestCustomTemplateMapping(t *testing.T) {
	var mu sync.Mutex
	var lastAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastAuth = r.Header.Get("Authorization")
		mu.Unlock()
		switch r.URL.Path {
		case "/api/v1/search":
			q := r.URL.Query()
			if q.Get("q") != "ABC 123" || q.Get("lang") != "zh-CN" {
				t.Errorf("search query = %v", q)
			}
			if strings.Contains(r.URL.RawQuery, "ABC%2B123") {
				t.Errorf("query value looks double-escaped: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"data":{"results":[
				{"id":"item-1","title":"First Result","code":"ABC-123"},
				{"id":"item-2","title":"Second Result","code":"XYZ-999"}
			]}}`)
		case "/api/v1/items/item-1":
			if got := r.URL.Query().Get("lang"); got != "zh-CN" {
				t.Errorf("detail lang = %q", got)
			}
			fmt.Fprint(w, `{"data":{
				"number":"ABC-123","name":"Mapped Title","original name":"Original Name",
				"plot":{"summary":"Mapped outline"},
				"cast":[{"list":["Actor One",{"name":"Actor Two"}]}],
				"tags":["Tag One","Tag Two"],
				"crew":[{"name":"Writer"},{"name":"Director Name"}],
				"maker":"Maker Name","label":"Label Name","publisher":"Publisher Name","series":"Series Name",
				"released":"2020-02-02","runtime":95,"rating":"7.5",
				"images":[{"url":"https://img.example.com/cover.jpg"},{"url":"https://img.example.com/fanart.jpg"}],
				"trailer":"https://example.com/t.mp4",
				"ids":{"num":"ABC-123","extra#1":"e1"}
			}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	sc, err := NewAdultScraper(AdultOptions{
		Provider:   "custom",
		APIBase:    srv.URL,
		APIKey:     "custom-token",
		Language:   "zh-CN",
		Template:   testCustomTemplate,
		Timeout:    2 * time.Second,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Name() != "custom" {
		t.Fatalf("name = %q", sc.Name())
	}

	cands, err := sc.Search(context.Background(), AdultQuery{Number: "ABC 123"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 2 {
		t.Fatalf("candidates = %+v", cands)
	}
	if cands[0].Provider != "custom" || cands[0].ID != "item-1" || cands[0].Title != "First Result" || cands[0].Number != "ABC-123" {
		t.Fatalf("first candidate = %+v", cands[0])
	}
	if cands[1].ID != "item-2" || cands[1].Number != "XYZ-999" {
		t.Fatalf("second candidate = %+v", cands[1])
	}
	mu.Lock()
	gotAuth := lastAuth
	mu.Unlock()
	if gotAuth != "Bearer custom-token" {
		t.Fatalf("Authorization = %q", gotAuth)
	}

	d, err := sc.Detail(context.Background(), cands[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Num != "ABC-123" || d.Title != "Mapped Title" || d.OriginalTitle != "Original Name" ||
		d.Outline != "Mapped outline" || d.Director != "Director Name" || d.Studio != "Maker Name" ||
		d.Label != "Label Name" || d.Publisher != "Publisher Name" || d.Series != "Series Name" ||
		d.ReleaseDate != "2020-02-02" || d.Runtime != 95 || d.Rating != 7.5 ||
		d.Cover != "https://img.example.com/cover.jpg" || d.Fanart != "https://img.example.com/fanart.jpg" ||
		d.Trailer != "https://example.com/t.mp4" {
		t.Fatalf("detail = %+v", d)
	}
	if d.Provider != "custom" {
		t.Fatalf("provider = %q", d.Provider)
	}
	if len(d.Actors) != 2 || d.Actors[0] != "Actor One" || d.Actors[1] != "Actor Two" {
		t.Fatalf("actors = %v", d.Actors)
	}
	if len(d.Tags) != 2 || d.Tags[0] != "Tag One" {
		t.Fatalf("tags = %v", d.Tags)
	}
	if d.UniqueIDs["num"] != "ABC-123" || d.UniqueIDs["extra#1"] != "e1" || d.UniqueIDs["custom#item-1"] != "item-1" {
		t.Fatalf("uniqueids = %v", d.UniqueIDs)
	}
}

func TestCustomTemplatePathQueryPlaceholder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/q" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("term"); got != "hello world" {
			t.Errorf("term = %q", got)
		}
		fmt.Fprint(w, `{"items":[{"id":"9","title":"Found"}]}`)
	}))
	defer srv.Close()
	tpl := `{
	  "search": {
	    "path": "/api/q?term={{.Query}}",
	    "items_path": "items",
	    "id_path": "id",
	    "title_path": "title"
	  },
	  "detail": {"path": "/item/{{.ID}}", "fields": {"title": "title"}}
	}`
	sc, err := NewAdultScraper(AdultOptions{
		Provider: "custom", APIBase: srv.URL, Template: tpl,
		Timeout: time.Second, HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := sc.Search(context.Background(), AdultQuery{Title: "hello world"})
	if err != nil || len(cands) != 1 || cands[0].ID != "9" || cands[0].Title != "Found" {
		t.Fatalf("candidates = %+v err=%v", cands, err)
	}
}

func TestCustomTemplateExampleValid(t *testing.T) {
	sc, err := NewAdultScraper(AdultOptions{
		Provider: "custom", APIBase: "http://127.0.0.1:1", Template: ExampleCustomTemplate,
		Timeout: time.Second,
	})
	if err != nil || sc.Name() != "custom" {
		t.Fatalf("example template: %v %v", sc, err)
	}
	if _, err := decodeAdultJSON([]byte(ExampleCustomTemplate)); err != nil {
		t.Fatalf("example template is not valid JSON: %v", err)
	}
}

func TestCustomTemplatePathSegmentEscaping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.EscapedPath(); got != "/api/seg/a%2Fb%20c/items" {
			t.Errorf("escaped path = %q, want /api/seg/a%%2Fb%%20c/items", got)
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer srv.Close()
	tpl := `{
	  "search": {"path": "/api/seg/{{.Query}}/items", "items_path": "items", "id_path": "id", "title_path": "title"},
	  "detail": {"path": "/item/{{.ID}}", "fields": {"title": "title"}}
	}`
	sc, err := NewAdultScraper(AdultOptions{
		Provider: "custom", APIBase: srv.URL, Template: tpl,
		Timeout: time.Second, HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sc.Search(context.Background(), AdultQuery{Title: "a/b c"}); err != nil {
		t.Fatal(err)
	}
}

func TestCustomTemplateFileLoading(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "custom.json")
	if err := os.WriteFile(path, []byte(testCustomTemplate), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"results":[]}}`)
	}))
	defer srv.Close()
	sc, err := NewAdultScraper(AdultOptions{
		Provider: "custom", APIBase: srv.URL, Template: path,
		Timeout: time.Second, HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cands, err := sc.Search(context.Background(), AdultQuery{Number: "ABC-123"})
	if err != nil || len(cands) != 0 {
		t.Fatalf("candidates = %+v err=%v", cands, err)
	}
}

func TestCustomTemplateInvalidConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	base := AdultOptions{Provider: "custom", APIBase: srv.URL, HTTPClient: srv.Client(), Timeout: time.Second}

	if _, err := NewAdultScraper(base); err == nil {
		t.Fatal("custom without template must fail")
	}
	bad := base
	bad.Template = "not json"
	if _, err := NewAdultScraper(bad); err == nil {
		t.Fatal("custom with malformed template must fail")
	}
	for _, tpl := range []string{
		`{"search":{"path":""},"detail":{"path":"/d","fields":{"title":"t"}}}`,
		`{"search":{"path":"/s","items_path":"items"},"detail":{"path":"","fields":{"title":"t"}}}`,
		`{"search":{"path":"/s","items_path":"items"},"detail":{"path":"/d","fields":{}}}`,
	} {
		bad = base
		bad.Template = tpl
		if _, err := NewAdultScraper(bad); err == nil {
			t.Fatalf("invalid template %s must fail", tpl)
		}
	}
}

func TestCustomTemplateResponseErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/search") {
			http.Error(w, "denied "+r.Header.Get("Authorization"), http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":{"results":[{"id":"item-1","title":"x"}]}}`)
	}))
	defer srv.Close()

	// Non-200 error must not leak the api key.
	sc, err := NewAdultScraper(AdultOptions{
		Provider: "custom", APIBase: srv.URL, APIKey: "secret-token", Template: testCustomTemplate,
		Timeout: time.Second, HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sc.Search(context.Background(), AdultQuery{Number: "ABC-123"}); err == nil {
		t.Fatal("non-200 must fail")
	} else if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("error leaked token: %v", err)
	}

	// A missing items_path is a schema/configuration error, not an empty result.
	tpl := strings.Replace(testCustomTemplate, `"items_path": "data.results"`, `"items_path": "data.missing"`, 1)
	if tpl == testCustomTemplate {
		t.Fatal("test template did not contain items_path")
	}
	sc2, err := NewAdultScraper(AdultOptions{
		Provider: "custom", APIBase: srv.URL, Template: tpl,
		Timeout: time.Second, HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sc2.Search(context.Background(), AdultQuery{Number: "ABC-123"}); err == nil {
		t.Fatal("missing items_path must fail")
	}
}

func TestLookupJSONPath(t *testing.T) {
	doc, err := decodeAdultJSON([]byte(`{
		"a": {"b": 7, "weird key": "ok", "items": [{"name": "first"}, {"name": "second"}], "empty": null},
		"arr": ["x", "y", {"v": true}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path string
		want string // valueString of the result; "<nil>" for missing
	}{
		{".a.b", "7"},
		{"a.b", "7"},
		{"$.a.b", "7"},
		{`a["weird key"]`, "ok"},
		{`a['weird key']`, "ok"},
		{"a.items[0].name", "first"},
		{"a.items[1].name", "second"},
		{"arr[2].v", "true"},
		{"", "<self>"},
		{"a.missing", "<nil>"},
		{"a.items[5].name", "<nil>"},
		{"arr[-1]", "<nil>"},
		{"a.b.c", "<nil>"},
		{"a.items[0", "<nil>"},
		{`a["unterminated]`, "<nil>"},
	}
	for _, tc := range cases {
		got := lookupJSONPath(doc, tc.path)
		var s string
		switch tc.want {
		case "<nil>":
			if got != nil {
				t.Errorf("lookup(%q) = %#v, want nil", tc.path, got)
			}
			continue
		case "<self>":
			if _, ok := got.(map[string]any); !ok {
				t.Errorf("lookup(%q) = %#v, want whole document", tc.path, got)
			}
			continue
		default:
			s = adultValueString(got)
		}
		if s != tc.want {
			t.Errorf("lookup(%q) = %q, want %q", tc.path, s, tc.want)
		}
	}
}
