package ui

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// imageLib answers GetItem with a fixed item so the edit-images handler can
// be exercised for matched and unmatched entries.
type imageLib struct {
	fixtureLib
	item *scrape.Item
}

func (l imageLib) GetItem(int64) (*scrape.Item, error) { return l.item, nil }

// TestLocalItemImagesUnmatched checks that opening the image picker on an
// unmatched item returns a dedicated, user-facing "not matched" error instead
// of the metadata-refresh wording and a generic 422 code.
func TestLocalItemImagesUnmatched(t *testing.T) {
	s, b := startTest(t)
	b.local = imageLib{item: &scrape.Item{ID: 7, Title: "未匹配影片", Kind: scrape.KindMovie}}

	code, body := do(t, "GET", s.URL()+"api/local/item/7/images", "", map[string]string{LangHeader: "zh"})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d: %s", code, http.StatusUnprocessableEntity, body)
	}
	var out errorBody
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("body = %s: %v", body, err)
	}
	if out.Code != "not_matched" {
		t.Fatalf("code = %q, want not_matched: %s", out.Code, body)
	}
	if out.Error != "该条目尚未匹配，无法获取 TMDB 图像，请先手动匹配该条目" {
		t.Fatalf("error = %q", out.Error)
	}
}

type episodeImageLib struct {
	fixtureLib
	episode *scrape.Item
	series  *scrape.Item
}

func (l episodeImageLib) GetItem(int64) (*scrape.Item, error) { return l.episode, nil }
func (l episodeImageLib) ItemByKey(scrape.Kind, string) (*scrape.Item, error) {
	return l.series, nil
}

// An episode's stills come from its parent series; an unmatched series reports
// the same dedicated not_matched code as an unmatched movie.
func TestLocalItemImagesEpisodeUnmatchedSeries(t *testing.T) {
	s, b := startTest(t)
	b.local = episodeImageLib{
		episode: &scrape.Item{ID: 9, Kind: scrape.KindEpisode, Season: 1, Episode: 2, SeriesKey: "s:show"},
		series:  &scrape.Item{ID: 3, Kind: scrape.KindSeries, SeriesKey: "s:show"},
	}
	code, body := do(t, "GET", s.URL()+"api/local/item/9/images", "", map[string]string{LangHeader: "zh"})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", code, body)
	}
	var out errorBody
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("body = %s: %v", body, err)
	}
	if out.Code != "not_matched" {
		t.Fatalf("code = %q, want not_matched: %s", out.Code, body)
	}
}

func TestLocalItemDelete(t *testing.T) {
	s, b := startTest(t)
	b.local = fixtureLib{}
	code, body := do(t, "DELETE", s.URL()+"api/local/item/7", "", nil)
	if code != http.StatusOK || b.deletedID != 7 {
		t.Fatalf("delete: %d body=%s deleted=%d", code, body, b.deletedID)
	}
	code, _ = do(t, "DELETE", s.URL()+"api/local/item/0", "", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid id status = %d, want 400", code)
	}
}
