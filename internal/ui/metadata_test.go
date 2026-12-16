package ui

import (
	"net/http"
	"testing"
)

func TestLocalItemMetadataRoute(t *testing.T) {
	s, b := startTest(t)
	b.local = fixtureLib{}
	hdr := map[string]string{"Content-Type": "application/json"}
	body := `{
		"id": 7,
		"title": "  New title  ",
		"year": 2001,
		"end_year": 2003,
		"status": " Ended ",
		"rating": 8.5,
		"runtime": 120,
		"certification": " PG-13 ",
		"overview": " new overview ",
		"tmdb_id": 42,
		"genres": ["Drama", " Drama ", "Action"],
		"people": [{"name": " Alice ", "role": " Hero "}, {"name": "  ", "role": "x"}]
	}`
	code, resp := do(t, "POST", s.URL()+"api/local/item/metadata", body, hdr)
	if code != http.StatusOK {
		t.Fatalf("status = %d: %s", code, resp)
	}
	m := b.editMeta
	if m.Title != "New title" || m.Year != 2001 || m.EndYear != 2003 ||
		m.Status != "Ended" || m.Rating != 8.5 || m.Runtime != 120 ||
		m.Certification != "PG-13" || m.Overview != "new overview" || m.TMDBID != 42 {
		t.Fatalf("meta = %+v", m)
	}
	if len(m.Genres) != 2 || m.Genres[0] != "Drama" || m.Genres[1] != "Action" {
		t.Fatalf("genres = %v", m.Genres)
	}
	if len(m.People) != 1 || m.People[0].Name != "Alice" || m.People[0].Role != "Hero" {
		t.Fatalf("people = %+v", m.People)
	}

	code, _ = do(t, "POST", s.URL()+"api/local/item/metadata", `{"id":7,"title":"  "}`, hdr)
	if code != http.StatusBadRequest {
		t.Fatalf("blank title status = %d", code)
	}
	code, _ = do(t, "POST", s.URL()+"api/local/item/metadata", `{"id":7,"title":"X","rating":11}`, hdr)
	if code != http.StatusBadRequest {
		t.Fatalf("bad rating status = %d", code)
	}
	code, _ = do(t, "POST", s.URL()+"api/local/item/metadata", `{"id":7,"title":"X","tmdb_id":-1}`, hdr)
	if code != http.StatusBadRequest {
		t.Fatalf("bad tmdb status = %d", code)
	}
}
