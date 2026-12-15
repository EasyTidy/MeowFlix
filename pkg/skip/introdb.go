package skip

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultIntroDBURL is the public IntroDB API (reads need no API key).
const DefaultIntroDBURL = "https://api.introdb.app"

// ExternalClient looks up skip markers in an external intro database.
type ExternalClient interface {
	Lookup(ctx context.Context, t Target) (Markers, error)
}

// IntroDBClient queries IntroDB's /segments endpoint. IntroDB addresses
// everything by IMDb id, so a target with only a TMDB id is resolved through
// ResolveIMDB first.
type IntroDBClient struct {
	BaseURL     string
	HTTPClient  *http.Client
	ResolveIMDB func(ctx context.Context, t Target) (string, error)
}

type introDBSegment struct {
	StartSec   *float64 `json:"start_sec"`
	EndSec     *float64 `json:"end_sec"`
	StartMs    *float64 `json:"start_ms"`
	EndMs      *float64 `json:"end_ms"`
	Confidence float64  `json:"confidence"`
}

func (s *introDBSegment) start() *float64 { return secOrMs(s.StartSec, s.StartMs) }
func (s *introDBSegment) end() *float64   { return secOrMs(s.EndSec, s.EndMs) }

func secOrMs(sec, ms *float64) *float64 {
	if sec != nil {
		v := *sec
		return &v
	}
	if ms != nil {
		v := *ms / 1000
		return &v
	}
	return nil
}

// Lookup queries IntroDB for the target. A target without an IMDb or TMDB id
// returns empty markers without a request.
func (c *IntroDBClient) Lookup(ctx context.Context, t Target) (Markers, error) {
	imdb := strings.TrimSpace(t.ImdbID)
	if imdb == "" && t.TMDBID > 0 && c.ResolveIMDB != nil {
		id, err := c.ResolveIMDB(ctx, t)
		if err != nil {
			return Markers{}, fmt.Errorf("introdb: resolve imdb: %w", err)
		}
		imdb = strings.TrimSpace(id)
	}
	if imdb == "" {
		return Markers{}, nil
	}
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultIntroDBURL
	}
	q := url.Values{}
	q.Set("imdb_id", imdb)
	if t.IsEpisode() {
		q.Set("season", fmt.Sprint(t.Season))
		q.Set("episode", fmt.Sprint(t.Episode))
	} else {
		q.Set("is_movie", "true")
	}
	endpoint := base + "/segments?" + q.Encode()
	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Markers{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MeowFlix")
	resp, err := hc.Do(req)
	if err != nil {
		return Markers{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Markers{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Markers{}, fmt.Errorf("introdb: HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Intro *introDBSegment `json:"intro"`
		Outro *introDBSegment `json:"outro"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return Markers{}, fmt.Errorf("introdb: decode: %w", err)
	}
	return markersFromIntroDB(doc.Intro, doc.Outro), nil
}

func markersFromIntroDB(intro, outro *introDBSegment) Markers {
	m := Markers{Sources: map[Field]string{}}
	if intro != nil {
		if intro.StartSec != nil || intro.StartMs != nil {
			m.IntroStart = intro.start()
			m.Sources[FieldIntroStart] = "external"
		}
		if intro.EndSec != nil || intro.EndMs != nil {
			m.IntroEnd = intro.end()
			m.Sources[FieldIntroEnd] = "external"
		}
		if intro.Confidence > m.Confidence {
			m.Confidence = intro.Confidence
		}
	}
	if outro != nil {
		if outro.StartSec != nil || outro.StartMs != nil {
			m.OutroStart = outro.start()
			m.Sources[FieldOutroStart] = "external"
		}
		if outro.EndSec != nil || outro.EndMs != nil {
			m.OutroEnd = outro.end()
			m.Sources[FieldOutroEnd] = "external"
		}
		if outro.Confidence > m.Confidence {
			m.Confidence = outro.Confidence
		}
	}
	return m
}

var _ ExternalClient = (*IntroDBClient)(nil)
