package emby

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
)

func TestItemsMapsAgentFilters(t *testing.T) {
	var queries []string
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		w.Write([]byte(`{"Items":[],"TotalRecordCount":0}`))
	})
	played, unplayed, fav := true, false, true
	if _, err := c.Items(context.Background(), mediaserver.ItemQuery{Played: &played, Favorite: &fav}); err != nil {
		t.Fatalf("items: %v", err)
	}
	if _, err := c.Items(context.Background(), mediaserver.ItemQuery{
		Played: &unplayed, YearFrom: 2010, YearTo: 2019, RatingMin: 7.5,
	}); err != nil {
		t.Fatalf("items: %v", err)
	}
	if !strings.Contains(queries[0], "Filters=IsPlayed%2CIsFavorite") {
		t.Errorf("played+favorite query = %q", queries[0])
	}
	for _, want := range []string{"Filters=IsUnplayed", "MinPremiereDate=2010-01-01", "MaxPremiereDate=2019-12-31", "MinCommunityRating=7.5"} {
		if !strings.Contains(queries[1], want) {
			t.Errorf("query %q missing %q", queries[1], want)
		}
	}
}

func TestItemsReadsProviderIds(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"Items":[{"Id":"1","Name":"Inception","Type":"Movie",
			"ProviderIds":{"Tmdb":"27205","Imdb":"tt1375666"}}],"TotalRecordCount":1}`))
	})
	page, err := c.Items(context.Background(), mediaserver.ItemQuery{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("items: %+v %v", page, err)
	}
	ids := page.Items[0].ProviderIDs
	if ids["tmdb"] != "27205" || ids["imdb"] != "tt1375666" {
		t.Fatalf("provider ids = %v", ids)
	}
}
