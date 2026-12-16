package scrape

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTMDBEpisodeImages(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Write([]byte(`{"id":42,"stills":[
			{"file_path":"/s1.jpg","width":1920,"height":1080,"vote_average":5.5},
			{"file_path":"/s2.jpg","width":1920,"height":1080}
		]}`))
	}))
	defer srv.Close()

	c, err := NewTMDB(TMDBOptions{APIKey: "k", APIBase: srv.URL, Delay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	stills, err := c.EpisodeImages(context.Background(), 42, 2, 7)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/tv/42/season/2/episode/7/images" {
		t.Fatalf("path = %q", gotPath)
	}
	if len(stills) != 2 || stills[0].FilePath != "/s1.jpg" || stills[1].FilePath != "/s2.jpg" {
		t.Fatalf("stills = %+v", stills)
	}
}
