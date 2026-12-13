package agent

import (
	"net/url"
	"strings"
	"testing"
)

func TestParseParamsDefaults(t *testing.T) {
	p, err := ParseParams(url.Values{}, "unwatched")
	if err != nil {
		t.Fatal(err)
	}
	if p.Source != "all" || p.Kind != "any" || p.Watched != "unwatched" || p.Sort != "rating" ||
		p.Dir != "desc" || p.Limit != DefaultLimit || p.Offset != 0 || p.Fields != "basic" || p.Fresh {
		t.Fatalf("defaults = %+v", p)
	}
}

func TestParseParamsRejects(t *testing.T) {
	for _, tc := range []struct{ name, query, param string }{
		{"source", "source=nas", "source"},
		{"kind", "kind=episode", "kind"},
		{"watched", "watched=maybe", "watched"},
		{"sort", "sort=random", "sort"},
		{"dir", "dir=up", "dir"},
		{"fields", "fields=fuller", "fields"},
		{"limit0", "limit=0", "limit"},
		{"limit51", "limit=51", "limit"},
		{"offset", "offset=-1", "offset"},
		{"rating", "rating_min=11", "rating_min"},
		{"runtime", "runtime_max=0", "runtime_max"},
		{"years", "year_from=2020&year_to=2010", "year_from"},
		{"fresh", "fresh=maybe", "fresh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, _ := url.ParseQuery(tc.query)
			_, err := ParseParams(q, "all")
			if err == nil || !strings.Contains(err.Error(), tc.param) {
				t.Fatalf("err = %v, want one naming %q", err, tc.param)
			}
		})
	}
}

func TestParseParamsAccepts(t *testing.T) {
	q, _ := url.ParseQuery("source=local&kind=movie&genre=%E7%A7%91%E5%B9%BB&year_from=2000&year_to=2010&rating_min=7.5&runtime_max=150&watched=watched&sort=year&dir=asc&limit=50&offset=20&fields=full&fresh=true")
	p, err := ParseParams(q, "all")
	if err != nil {
		t.Fatal(err)
	}
	if p.Source != "local" || p.Kind != "movie" || p.Genre != "科幻" || p.YearFrom != 2000 || p.YearTo != 2010 ||
		p.RatingMin != 7.5 || p.RuntimeMax != 150 || p.Watched != "watched" || p.Sort != "year" ||
		p.Dir != "asc" || p.Limit != 50 || p.Offset != 20 || p.Fields != "full" || !p.Fresh {
		t.Fatalf("parsed = %+v", p)
	}
}
