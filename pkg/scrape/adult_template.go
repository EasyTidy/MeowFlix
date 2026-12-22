package scrape

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Custom (template) adult provider.
//
// The custom provider maps an arbitrary JSON metadata API onto AdultDetail
// with a small JSON template:
//
//	{
//	  "search": {
//	    "method": "GET",              // GET (default) | POST | PUT | PATCH
//	    "path": "/api/search",        // relative path; supports {{.Query}}, {{.Number}}, {{.Title}}, {{.Language}}, {{.ID}}
//	    "query_params": {"q": "{{.Query}}", "lang": "{{.Language}}"},
//	    "body": {},                   // optional JSON body fields for POST-like methods
//	    "items_path": "data.items",   // dot/bracket path to the result array
//	    "id_path": "id",              // paths inside each result item
//	    "title_path": "title",
//	    "number_path": "number",      // optional
//	    "provider_path": "provider"   // optional; defaults to "custom"
//	  },
//	  "detail": {
//	    "method": "GET",
//	    "path": "/api/items/{{.ID}}", // path segments are path-escaped; query portion is query-escaped
//	    "query_params": {"id": "{{.ID}}"},
//	    "fields": {                   // AdultDetail JSON keys -> response paths
//	      "num": "data.number",
//	      "title": "data.title",
//	      "actors": "data.actors",
//	      ...
//	    }
//	  }
//	}
//
// Placeholders are substituted with url.PathEscape in path segments and
// url.QueryEscape in the query portion of a path template. Query parameter
// values and JSON body fields are substituted raw and then escaped exactly once
// by url.Values.Encode / encoding/json respectively. The response path syntax
// is dot/bracket dotted paths such as "data.items[0].name", `data["key"]` or
// ".a.b"; no third-party library is needed. No real site domains or sample data
// are embedded; APIBase supplies the endpoint.

// CustomConfig is the JSON mapping template of the "custom" provider.
type CustomConfig struct {
	Search CustomSearchConfig `json:"search"`
	Detail CustomDetailConfig `json:"detail"`
}

// CustomSearchConfig describes the search request and result mapping.
type CustomSearchConfig struct {
	Method       string            `json:"method,omitempty"`
	Path         string            `json:"path"`
	QueryParams  map[string]string `json:"query_params,omitempty"`
	Body         map[string]string `json:"body,omitempty"`
	ItemsPath    string            `json:"items_path,omitempty"`
	IDPath       string            `json:"id_path,omitempty"`
	TitlePath    string            `json:"title_path,omitempty"`
	NumberPath   string            `json:"number_path,omitempty"`
	ProviderPath string            `json:"provider_path,omitempty"`
}

// CustomDetailConfig describes the detail request and the field mapping from
// the response JSON to AdultDetail. Field keys are AdultDetail JSON keys
// ("num", "title", "original_title", "outline", "actors", "tags", "director",
// "studio", "label", "publisher", "series", "release_date", "runtime",
// "rating", "cover", "fanart", "trailer", "provider", "source_url",
// "uniqueids"); common aliases such as "maker"/"plot"/"premiered" are accepted.
type CustomDetailConfig struct {
	Method      string            `json:"method,omitempty"`
	Path        string            `json:"path"`
	QueryParams map[string]string `json:"query_params,omitempty"`
	Body        map[string]string `json:"body,omitempty"`
	Fields      map[string]string `json:"fields"`
}

// ExampleCustomTemplate is a placeholder custom template. Users copy it into
// their own configuration and point APIBase at their metadata service.
const ExampleCustomTemplate = `{
  "search": {
    "method": "GET",
    "path": "/api/search",
    "query_params": {"q": "{{.Query}}", "lang": "{{.Language}}"},
    "items_path": "data.items",
    "id_path": "id",
    "title_path": "title",
    "number_path": "number"
  },
  "detail": {
    "method": "GET",
    "path": "/api/items/{{.ID}}",
    "query_params": {"lang": "{{.Language}}"},
    "fields": {
      "num": "data.number",
      "title": "data.title",
      "original_title": "data.original_title",
      "outline": "data.outline",
      "actors": "data.actors",
      "tags": "data.tags",
      "director": "data.director",
      "studio": "data.studio",
      "label": "data.label",
      "publisher": "data.publisher",
      "series": "data.series",
      "release_date": "data.release_date",
      "runtime": "data.runtime",
      "rating": "data.rating",
      "cover": "data.cover",
      "fanart": "data.fanart",
      "trailer": "data.trailer",
      "uniqueids": "data.uniqueids"
    }
  }
}`

func (c CustomConfig) validate() error {
	check := func(name, method, path string, fields map[string]string, needFields bool) error {
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("scrape: adult custom template: %s.path is required", name)
		}
		switch strings.ToUpper(strings.TrimSpace(method)) {
		case "", http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch:
		default:
			return fmt.Errorf("scrape: adult custom template: %s.method %q is not supported", name, method)
		}
		if needFields && len(fields) == 0 {
			return fmt.Errorf("scrape: adult custom template: %s.fields is required", name)
		}
		return nil
	}
	if err := check("search", c.Search.Method, c.Search.Path, nil, false); err != nil {
		return err
	}
	return check("detail", c.Detail.Method, c.Detail.Path, c.Detail.Fields, true)
}

type customScraper struct {
	base     string
	key      string
	language string
	timeout  time.Duration
	hc       *http.Client
	cfg      CustomConfig
	cache    *adultDetailCache
}

func newCustomScraper(opts AdultOptions) (*customScraper, error) {
	base, err := adultValidateBase("custom", opts.APIBase, true)
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(opts.Template)
	if raw == "" && opts.Sites != nil {
		raw = strings.TrimSpace(opts.Sites["template"])
	}
	if raw == "" {
		return nil, fmt.Errorf("scrape: adult provider custom requires a template")
	}
	var cfg CustomConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		// Not inline JSON: treat Template as a path to a JSON file.
		b, ferr := os.ReadFile(raw)
		if ferr != nil {
			return nil, fmt.Errorf("scrape: adult custom template: %w", err)
		}
		if jerr := json.Unmarshal(b, &cfg); jerr != nil {
			return nil, fmt.Errorf("scrape: adult custom template %s: %w", raw, jerr)
		}
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	hc, timeout, err := adultClientAndTimeout(opts)
	if err != nil {
		return nil, err
	}
	return &customScraper{
		base:     base,
		key:      strings.TrimSpace(opts.APIKey),
		language: strings.TrimSpace(opts.Language),
		timeout:  timeout,
		hc:       hc,
		cfg:      cfg,
		cache:    newAdultDetailCache(),
	}, nil
}

func (c *customScraper) Name() string { return "custom" }

func (c *customScraper) headers() map[string]string {
	h := map[string]string{}
	if c.key != "" {
		h["Authorization"] = "Bearer " + c.key
	}
	if c.language != "" {
		h["Accept-Language"] = c.language
	}
	return h
}

type adultEscapeMode int

const (
	adultEscapeQuery adultEscapeMode = iota
	adultEscapePath
	adultEscapeRaw
)

var adultTemplateVarRE = regexp.MustCompile(`\{\{\s*\.([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

// expandAdultTemplate substitutes {{.Name}} placeholders. Unknown names are
// left untouched so configuration mistakes are visible in the request.
func expandAdultTemplate(tmpl string, vars map[string]string, mode adultEscapeMode) string {
	return adultTemplateVarRE.ReplaceAllStringFunc(tmpl, func(match string) string {
		sub := adultTemplateVarRE.FindStringSubmatch(match)
		if len(sub) != 2 {
			return match
		}
		val, ok := vars[sub[1]]
		if !ok {
			return match
		}
		switch mode {
		case adultEscapeRaw:
			return val
		case adultEscapePath:
			// Path segments are escaped for path context; the query part of a
			// path template is expanded with adultEscapeQuery instead.
			return url.PathEscape(val)
		case adultEscapeQuery:
			return url.QueryEscape(val)
		default:
			return url.QueryEscape(val)
		}
	})
}

// expandAdultPathTemplate expands placeholders in a path template: segments
// before the first '?' are path-escaped, the query portion is query-escaped.
// ID is the common path placeholder ("/items/{{.ID}}"), while {{.Query}} is
// typically used in the query portion ("/search?q={{.Query}}").
func expandAdultPathTemplate(tmpl string, vars map[string]string) string {
	if i := strings.IndexByte(tmpl, '?'); i >= 0 {
		return expandAdultTemplate(tmpl[:i], vars, adultEscapePath) +
			"?" + expandAdultTemplate(tmpl[i+1:], vars, adultEscapeQuery)
	}
	return expandAdultTemplate(tmpl, vars, adultEscapePath)
}

func (c *customScraper) do(ctx context.Context, method, pathTmpl string, queryParams, bodyParams map[string]string, vars map[string]string) ([]byte, error) {
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	renderedPath := expandAdultPathTemplate(pathTmpl, vars)
	if !strings.HasPrefix(renderedPath, "/") {
		renderedPath = "/" + renderedPath
	}
	rel, err := url.Parse(renderedPath)
	if err != nil {
		return nil, fmt.Errorf("invalid path %q: %w", renderedPath, err)
	}
	if rel.IsAbs() || rel.Host != "" {
		return nil, fmt.Errorf("template path %q must be relative", pathTmpl)
	}
	endpoint, err := url.Parse(c.base + renderedPath)
	if err != nil {
		return nil, fmt.Errorf("invalid request URL: %w", err)
	}
	if len(queryParams) > 0 {
		q := endpoint.Query()
		for k, v := range queryParams {
			// Values are substituted unescaped here: url.Values.Encode applies
			// the query escaping exactly once when the URL is built.
			q.Set(k, expandAdultTemplate(v, vars, adultEscapeRaw))
		}
		endpoint.RawQuery = q.Encode()
	}
	var bodyBytes []byte
	if len(bodyParams) > 0 {
		body := make(map[string]string, len(bodyParams))
		for k, v := range bodyParams {
			body[k] = expandAdultTemplate(v, vars, adultEscapeRaw)
		}
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyBytes = b
	}
	headers := c.headers()
	if len(bodyBytes) > 0 {
		headers["Content-Type"] = "application/json"
	}
	return adultDoJSON(ctx, c.hc, c.timeout, adultHTTPRequest{
		Method:  method,
		URL:     endpoint.String(),
		Headers: headers,
		Body:    bodyBytes,
	}, c.key)
}

func (c *customScraper) Search(ctx context.Context, q AdultQuery) ([]AdultCandidate, error) {
	vars := c.vars("")
	vars["Query"] = q.QueryText()
	vars["Number"] = q.Number
	vars["Title"] = q.Title
	raw, err := c.do(ctx, c.cfg.Search.Method, c.cfg.Search.Path, c.cfg.Search.QueryParams, c.cfg.Search.Body, vars)
	if err != nil {
		return nil, fmt.Errorf("scrape: custom search: %w", err)
	}
	doc, err := decodeAdultJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("scrape: custom search: decode response: %s", adultSanitizeText(err.Error(), c.key))
	}
	var items []any
	if strings.TrimSpace(c.cfg.Search.ItemsPath) == "" {
		arr, ok := doc.([]any)
		if !ok {
			return nil, fmt.Errorf("scrape: custom search: response is not an array (set items_path)")
		}
		items = arr
	} else {
		val := lookupJSONPath(doc, c.cfg.Search.ItemsPath)
		if val == nil {
			return nil, fmt.Errorf("scrape: custom search: items_path %q not found", c.cfg.Search.ItemsPath)
		}
		arr, ok := val.([]any)
		if !ok {
			return nil, fmt.Errorf("scrape: custom search: items_path %q is not an array", c.cfg.Search.ItemsPath)
		}
		items = arr
	}
	idPath := orDefault(c.cfg.Search.IDPath, ".id")
	titlePath := orDefault(c.cfg.Search.TitlePath, ".title")
	numberPath := orDefault(c.cfg.Search.NumberPath, ".number")
	providerPath := orDefault(c.cfg.Search.ProviderPath, ".provider")
	cands := make([]AdultCandidate, 0, len(items))
	for _, item := range items {
		id := adultValueString(lookupJSONPath(item, idPath))
		if id == "" {
			continue
		}
		title := adultValueString(lookupJSONPath(item, titlePath))
		number := adultValueString(lookupJSONPath(item, numberPath))
		provider := adultValueString(lookupJSONPath(item, providerPath))
		if provider == "" {
			provider = "custom"
		}
		if title == "" {
			title = number
		}
		cands = append(cands, AdultCandidate{Provider: provider, ID: id, Title: title, Number: number})
	}
	return cands, nil
}

func (c *customScraper) Detail(ctx context.Context, id string) (AdultDetail, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return AdultDetail{}, fmt.Errorf("scrape: custom detail: empty id")
	}
	if d, ok := c.cache.get(id); ok {
		return d, nil
	}
	vars := c.vars(id)
	raw, err := c.do(ctx, c.cfg.Detail.Method, c.cfg.Detail.Path, c.cfg.Detail.QueryParams, c.cfg.Detail.Body, vars)
	if err != nil {
		return AdultDetail{}, fmt.Errorf("scrape: custom detail: %w", err)
	}
	doc, err := decodeAdultJSON(raw)
	if err != nil {
		return AdultDetail{}, fmt.Errorf("scrape: custom detail: decode response: %s", adultSanitizeText(err.Error(), c.key))
	}
	d := AdultDetail{}
	for key, path := range c.cfg.Detail.Fields {
		val := lookupJSONPath(doc, path)
		if val == nil {
			continue
		}
		applyCustomAdultField(&d, key, val)
	}
	if d.Provider == "" {
		d.Provider = "custom"
	}
	if d.Num == "" && d.UniqueIDs != nil {
		d.Num = d.UniqueIDs["num"]
	}
	if d.UniqueIDs == nil {
		d.UniqueIDs = map[string]string{}
	}
	if d.Num != "" {
		if _, ok := d.UniqueIDs["num"]; !ok {
			d.UniqueIDs["num"] = d.Num
		}
	}
	d.UniqueIDs[d.Provider+"#"+id] = id
	c.cache.set(id, d)
	return d, nil
}

func (c *customScraper) vars(id string) map[string]string {
	return map[string]string{
		"ID":       id,
		"Language": c.language,
		"Provider": "custom",
	}
}

func applyCustomAdultField(d *AdultDetail, key string, v any) {
	switch normalizeAdultPayloadKey(key) {
	case "num", "number":
		d.Num = adultValueString(v)
	case "title":
		d.Title = adultValueString(v)
	case "originaltitle":
		d.OriginalTitle = adultValueString(v)
	case "outline", "plot":
		d.Outline = adultValueString(v)
	case "actors", "actress", "actresses", "cast":
		d.Actors = adultValueStrings(v)
	case "tags", "genres":
		d.Tags = adultValueStrings(v)
	case "director":
		d.Director = adultValueJoined(v)
	case "studio", "maker":
		d.Studio = adultValueJoined(v)
	case "label":
		d.Label = adultValueString(v)
	case "publisher":
		d.Publisher = adultValueString(v)
	case "series":
		d.Series = adultValueString(v)
	case "releasedate", "premiered", "release":
		d.ReleaseDate = adultValueString(v)
	case "runtime", "duration":
		d.Runtime = adultValueFloat(v)
	case "rating", "score":
		d.Rating = adultValueFloat(v)
	case "cover", "poster":
		d.Cover = adultValueString(v)
	case "fanart", "backdrop", "background":
		d.Fanart = adultValueString(v)
	case "trailer":
		d.Trailer = adultValueString(v)
	case "provider":
		d.Provider = adultValueString(v)
	case "sourceurl", "source":
		d.SourceURL = adultValueString(v)
	case "uniqueids", "uniqueid":
		if ids := adultValueStringMap(v); len(ids) > 0 {
			if d.UniqueIDs == nil {
				d.UniqueIDs = map[string]string{}
			}
			for k, val := range ids {
				d.UniqueIDs[k] = val
			}
		}
	}
}

func adultValueJoined(v any) string {
	if list := adultValueStrings(v); len(list) > 0 {
		return strings.Join(list, ", ")
	}
	return adultValueString(v)
}

// lookupJSONPath resolves a dot/bracket path against a decoded JSON value:
// "a.b", ".a.b", "$.a.b", "a.items[0].name", `a["weird key"]`, "a['k']".
// Missing keys, out-of-range indexes and type mismatches return nil.
func lookupJSONPath(doc any, path string) any {
	p := strings.TrimSpace(path)
	if p == "" || p == "." || p == "$" {
		return doc
	}
	if strings.HasPrefix(p, "$") {
		p = p[1:]
	}
	cur := doc
	i := 0
	for i < len(p) {
		switch p[i] {
		case '.':
			i++
			if i >= len(p) {
				return nil
			}
			key, next, ok := readJSONPathKey(p, i)
			if !ok {
				return nil
			}
			i = next
			m, ok := cur.(map[string]any)
			if !ok {
				return nil
			}
			cur, ok = m[key]
			if !ok {
				return nil
			}
		case '[':
			i++
			if i >= len(p) {
				return nil
			}
			if p[i] == '"' || p[i] == '\'' {
				quote := p[i]
				i++
				var b strings.Builder
				closed := false
				for i < len(p) {
					if p[i] == '\\' && i+1 < len(p) {
						i++
						b.WriteByte(p[i])
						i++
						continue
					}
					if p[i] == quote {
						closed = true
						i++
						break
					}
					b.WriteByte(p[i])
					i++
				}
				if !closed {
					return nil
				}
				for i < len(p) && p[i] == ' ' {
					i++
				}
				if i >= len(p) || p[i] != ']' {
					return nil
				}
				i++
				m, ok := cur.(map[string]any)
				if !ok {
					return nil
				}
				cur, ok = m[b.String()]
				if !ok {
					return nil
				}
				continue
			}
			start := i
			for i < len(p) && p[i] != ']' {
				i++
			}
			if i >= len(p) {
				return nil
			}
			idxStr := strings.TrimSpace(p[start:i])
			i++
			idx, err := strconv.Atoi(idxStr)
			if err != nil || idx < 0 {
				return nil
			}
			arr, ok := cur.([]any)
			if !ok || idx >= len(arr) {
				return nil
			}
			cur = arr[idx]
		default:
			key, next, ok := readJSONPathKey(p, i)
			if !ok {
				return nil
			}
			i = next
			m, ok := cur.(map[string]any)
			if !ok {
				return nil
			}
			cur, ok = m[key]
			if !ok {
				return nil
			}
		}
	}
	return cur
}

func readJSONPathKey(p string, start int) (key string, next int, ok bool) {
	i := start
	for i < len(p) && p[i] != '.' && p[i] != '[' {
		i++
	}
	if i == start {
		return "", start, false
	}
	return p[start:i], i, true
}
