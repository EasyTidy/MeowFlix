package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// metatubeScraper talks to a self-hosted Metatube-compatible metadata service:
//
//	GET {base}/v1/movies/search?q=...
//	GET {base}/v1/movies/{provider}/{id}?lazy=false
//
// The optional API key is sent as a Bearer token and never appears in errors
// or logs. Detail results are cached in memory for a short TTL.
type metatubeScraper struct {
	base      string
	key       string
	providers map[string]bool
	language  string
	timeout   time.Duration
	hc        *http.Client
	cache     *adultDetailCache
}

func newMetatubeScraper(opts AdultOptions) (*metatubeScraper, error) {
	base, err := adultValidateBase("metatube", opts.APIBase, true)
	if err != nil {
		return nil, err
	}
	hc, timeout, err := adultClientAndTimeout(opts)
	if err != nil {
		return nil, err
	}
	m := &metatubeScraper{
		base:     base,
		key:      strings.TrimSpace(opts.APIKey),
		language: strings.TrimSpace(opts.Language),
		timeout:  timeout,
		hc:       hc,
		cache:    newAdultDetailCache(),
	}
	if len(opts.Providers) > 0 {
		m.providers = make(map[string]bool, len(opts.Providers))
		for _, p := range opts.Providers {
			if p = strings.ToUpper(strings.TrimSpace(p)); p != "" {
				m.providers[p] = true
			}
		}
	}
	return m, nil
}

// adultValidateBase normalizes a provider base URL. When required is false an
// empty value is allowed and "" is returned.
func adultValidateBase(provider, raw string, required bool) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	if base == "" {
		if required {
			return "", fmt.Errorf("scrape: adult provider %s requires api_base", provider)
		}
		return "", nil
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return "", fmt.Errorf("scrape: adult provider %s api_base must start with http:// or https://", provider)
	}
	return base, nil
}

func (m *metatubeScraper) Name() string { return "metatube" }

func (m *metatubeScraper) headers() map[string]string {
	h := map[string]string{}
	if m.key != "" {
		h["Authorization"] = "Bearer " + m.key
	}
	if m.language != "" {
		h["Accept-Language"] = m.language
	}
	return h
}

func (m *metatubeScraper) Search(ctx context.Context, q AdultQuery) ([]AdultCandidate, error) {
	query := q.QueryText()
	if query == "" {
		return nil, nil
	}
	params := url.Values{"q": {query}}
	endpoint := m.base + "/v1/movies/search?" + params.Encode()
	body, err := adultDoJSON(ctx, m.hc, m.timeout, adultHTTPRequest{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: m.headers(),
	}, m.key)
	if err != nil {
		return nil, fmt.Errorf("scrape: metatube search: %w", err)
	}
	doc, err := decodeAdultJSON(body)
	if err != nil {
		return nil, fmt.Errorf("scrape: metatube search: decode response: %s", adultSanitizeText(err.Error(), m.key))
	}
	items := metatubeList(doc)
	cands := make([]AdultCandidate, 0, len(items))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		provider := adultObjString(obj, "provider", "site")
		id := adultObjString(obj, "id")
		if provider == "" || id == "" {
			continue
		}
		if !m.providerAllowed(provider) {
			continue
		}
		cands = append(cands, AdultCandidate{
			Provider: provider,
			ID:       provider + "#" + id,
			Title:    adultObjString(obj, "title", "name"),
			Number:   adultObjString(obj, "number", "num", "code"),
		})
	}
	return cands, nil
}

func (m *metatubeScraper) providerAllowed(provider string) bool {
	if len(m.providers) == 0 {
		return true
	}
	return m.providers[strings.ToUpper(strings.TrimSpace(provider))]
}

func (m *metatubeScraper) Detail(ctx context.Context, id string) (AdultDetail, error) {
	provider, rawID, err := splitMetatubeID(id)
	if err != nil {
		return AdultDetail{}, err
	}
	cacheKey := provider + "#" + rawID
	if d, ok := m.cache.get(cacheKey); ok {
		return d, nil
	}
	endpoint := m.base + "/v1/movies/" + url.PathEscape(provider) + "/" + url.PathEscape(rawID) + "?lazy=false"
	body, err := adultDoJSON(ctx, m.hc, m.timeout, adultHTTPRequest{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: m.headers(),
	}, m.key)
	if err != nil {
		return AdultDetail{}, fmt.Errorf("scrape: metatube detail: %w", err)
	}
	doc, err := decodeAdultJSON(body)
	if err != nil {
		return AdultDetail{}, fmt.Errorf("scrape: metatube detail: decode response: %s", adultSanitizeText(err.Error(), m.key))
	}
	d := mapMetatubeDetail(doc, provider, rawID)
	m.cache.set(cacheKey, d)
	return d, nil
}

func splitMetatubeID(id string) (provider, rawID string, err error) {
	parts := strings.SplitN(strings.TrimSpace(id), "#", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("scrape: metatube detail id %q must be PROVIDER#ID", id)
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}

// metatubeList extracts the result array from a search response. The expected
// shape is {"data":[...]}; a few common wrapper names and a bare array are
// accepted as well.
func metatubeList(doc any) []any {
	switch x := doc.(type) {
	case []any:
		return x
	case map[string]any:
		for _, key := range []string{"data", "results", "items", "movies", "hits"} {
			if arr, ok := x[key].([]any); ok {
				return arr
			}
		}
	}
	return nil
}

// metatubeDetailObject unwraps a possible {"data":{...}} wrapper.
func metatubeDetailObject(doc any) map[string]any {
	obj, ok := doc.(map[string]any)
	if !ok {
		return nil
	}
	_, hasTitle := obj["title"]
	_, hasNumber := obj["number"]
	_, hasNum := obj["num"]
	if hasTitle || hasNumber || hasNum {
		return obj
	}
	for _, key := range []string{"data", "movie", "result"} {
		if inner, ok := obj[key].(map[string]any); ok {
			return inner
		}
	}
	return obj
}

// mapMetatubeDetail converts a Metatube movie detail object into AdultDetail.
// Known field names are read first, with a few common aliases as fallback.
func mapMetatubeDetail(doc any, provider, rawID string) AdultDetail {
	obj := metatubeDetailObject(doc)
	d := AdultDetail{}
	if obj != nil {
		d.Num = adultObjString(obj, "number", "num", "code")
		d.Title = adultObjString(obj, "title", "name")
		d.OriginalTitle = adultObjString(obj, "original_title", "originaltitle", "original_name")
		d.Outline = adultObjString(obj, "outline", "plot", "summary", "description", "overview")
		d.Actors = adultObjStrings(obj, "actors", "actresses", "actress", "cast")
		d.Tags = adultObjStrings(obj, "tags", "genres", "categories")
		d.Director = adultObjString(obj, "director", "directors")
		d.Studio = adultObjString(obj, "studio", "maker", "makers", "brand", "manufacturer")
		d.Label = adultObjString(obj, "label")
		d.Publisher = adultObjString(obj, "publisher")
		d.Series = adultObjString(obj, "series", "set")
		d.ReleaseDate = adultObjString(obj, "release_date", "releasedate", "premiered", "release", "date")
		d.Runtime = adultObjFloat(obj, "runtime", "duration", "length")
		d.Rating = adultObjFloat(obj, "rating", "score")
		d.Cover = adultObjString(obj, "cover", "cover_url", "coverurl", "poster", "poster_url", "image", "img", "thumb")
		d.Fanart = adultObjString(obj, "fanart", "fanart_url", "fanarturl", "backdrop", "backdrop_url", "background", "background_url")
		d.Trailer = adultObjString(obj, "trailer", "trailer_url")
		d.SourceURL = adultObjString(obj, "source_url", "sourceurl", "url", "homepage", "source")
		d.Provider = adultObjString(obj, "provider", "site")
		if ids := adultObjValue(obj, "uniqueids", "unique_ids"); ids != nil {
			d.UniqueIDs = adultValueStringMap(ids)
		}
		if respID := adultObjString(obj, "id"); respID != "" {
			rawID = respID
		}
	}
	if d.Provider == "" {
		d.Provider = provider
	}
	if d.Num == "" && d.UniqueIDs != nil {
		d.Num = d.UniqueIDs["num"]
	}
	if d.Num != "" || rawID != "" {
		if d.UniqueIDs == nil {
			d.UniqueIDs = map[string]string{}
		}
		if d.Num != "" {
			if _, ok := d.UniqueIDs["num"]; !ok {
				d.UniqueIDs["num"] = d.Num
			}
		}
		if rawID != "" {
			d.UniqueIDs[d.Provider+"#"+rawID] = rawID
		}
	}
	return d
}

func adultObjValue(obj map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := obj[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

func adultObjString(obj map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := obj[k]; ok {
			if s := adultValueString(v); s != "" {
				return s
			}
		}
	}
	return ""
}

func adultObjFloat(obj map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := obj[k]; ok {
			if f := adultValueFloat(v); f != 0 {
				return f
			}
		}
	}
	return 0
}

func adultObjStrings(obj map[string]any, keys ...string) []string {
	for _, k := range keys {
		if v, ok := obj[k]; ok {
			if list := adultValueStrings(v); len(list) > 0 {
				return list
			}
		}
	}
	return nil
}
