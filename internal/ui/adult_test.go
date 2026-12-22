package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestManualAdultScrapeDisabled(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	// Disabled: 403 with the stable adult_scraper_disabled code.
	b.adultScrapeErr = ErrAdultScraperDisabled
	code, body := do(t, "POST", s.URL()+"api/local/adult-scrape", `{}`, hdr)
	if code != http.StatusForbidden {
		t.Fatalf("disabled status = %d body=%s, want 403", code, body)
	}
	var errResp struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(body), &errResp); err != nil || errResp.Code != "adult_scraper_disabled" {
		t.Fatalf("disabled body = %s, want code adult_scraper_disabled", body)
	}

	// The route is a local route: it requires a session.
	req, _ := http.NewRequest(http.MethodPost, s.URL()+"api/local/adult-scrape", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", resp.StatusCode)
	}

	// Enabled: 200 with the processed/failed counts and the requested ids.
	b.adultScrapeErr = nil
	b.adultScrapeProcessed, b.adultScrapeFailed = 2, 1
	code, body = do(t, "POST", s.URL()+"api/local/adult-scrape", `{"item_ids":[5,6]}`, hdr)
	if code != http.StatusOK {
		t.Fatalf("enabled status = %d body=%s, want 200", code, body)
	}
	var res struct {
		Processed int `json:"processed"`
		Failed    int `json:"failed"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil || res.Processed != 2 || res.Failed != 1 {
		t.Fatalf("enabled body = %s, want processed=2 failed=1", body)
	}
	if len(b.adultScrapeIDs) == 0 {
		t.Fatal("backend adult scrape was not called")
	}
	last := b.adultScrapeIDs[len(b.adultScrapeIDs)-1]
	if len(last) != 2 || last[0] != 5 || last[1] != 6 {
		t.Fatalf("backend item_ids = %v, want last call [5 6]", b.adultScrapeIDs)
	}

	// The LAN listener must not serve the local route.
	lan := lanTestServer(t, LANOptions{Token: "tok"})
	defer lan.Close()
	code, lanBody, _ := lanDo(t, lan.URL+"/api/local/adult-scrape", "POST", "tok", "", nil)
	if code != http.StatusNotFound {
		t.Fatalf("LAN status = %d body=%s, want 404", code, lanBody)
	}
}

func TestLocalItemFlags(t *testing.T) {
	s, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}

	code, body := do(t, "POST", s.URL()+"api/local/item/flags", `{"ids":[3,4],"adult":true}`, hdr)
	if code != http.StatusOK {
		t.Fatalf("flags status = %d body=%s, want 200", code, body)
	}
	if len(b.flagIDs) != 2 || b.flagIDs[0] != 3 || b.flagIDs[1] != 4 {
		t.Fatalf("flag ids = %v, want [3 4]", b.flagIDs)
	}
	if b.flagAdult == nil || !*b.flagAdult {
		t.Fatalf("flag adult = %v, want true", b.flagAdult)
	}
	if b.flagPrivate != nil {
		t.Fatalf("flag private = %v, want nil (untouched)", *b.flagPrivate)
	}

	// Empty ids are a bad request.
	if code, _ := do(t, "POST", s.URL()+"api/local/item/flags", `{"ids":[]}`, hdr); code != http.StatusBadRequest {
		t.Fatalf("empty ids status = %d, want 400", code)
	}
}

func TestLocalImageProxyAbsoluteURL(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cover.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("ABSOLUTEJPEG"))
		case "/cover.txt":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("not an image"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	s, b := startTest(t)
	// The configured TMDB image base is unreachable: an absolute provider URL
	// must be proxied directly instead of being appended to it.
	b.imageBase = "http://127.0.0.1:1"
	abs := upstream.URL + "/cover.jpg"
	code, body := do(t, "GET", s.URL()+"api/local/image?size=w342&path="+url.QueryEscape(abs)+"&v=2", "", nil)
	if code != http.StatusOK || body != "ABSOLUTEJPEG" {
		t.Fatalf("absolute image proxy: %d %q, want 200 ABSOLUTEJPEG", code, body)
	}

	// A non-image response is still rejected.
	code, _ = do(t, "GET", s.URL()+"api/local/image?size=w342&path="+url.QueryEscape(upstream.URL+"/cover.txt")+"&v=2", "", nil)
	if code != http.StatusBadGateway {
		t.Fatalf("non-image response status = %d, want 502", code)
	}

	// Non-http(s) and malformed URLs are rejected; no local file is read.
	for _, bad := range []string{
		"file:///etc/passwd", "ftp://example.com/a.jpg", "javascript:alert(1)",
		"http://", "https://user:pass@example.com/a.jpg", "//evil.example/a.jpg",
	} {
		code, _ := do(t, "GET", s.URL()+"api/local/image?size=w342&path="+url.QueryEscape(bad)+"&v=2", "", nil)
		if code != http.StatusBadRequest {
			t.Fatalf("invalid image URL %q status = %d, want 400", bad, code)
		}
	}
}

func TestLocalItemDetailReportsAdultFlag(t *testing.T) {
	fx := privateTestStore(t)
	s, b := startTest(t)
	b.local = fx.st

	code, body := do(t, "GET", s.URL()+"api/local/item/"+strconv.FormatInt(fx.adult, 10), "", nil)
	if code != http.StatusOK {
		t.Fatalf("adult detail status = %d body=%s, want 200", code, body)
	}
	if !strings.Contains(body, `"adult":true`) {
		t.Fatalf("adult detail body = %s, want adult:true", body)
	}

	code, body = do(t, "GET", s.URL()+"api/local/item/"+strconv.FormatInt(fx.pub, 10), "", nil)
	if code != http.StatusOK {
		t.Fatalf("public detail status = %d body=%s, want 200", code, body)
	}
	if strings.Contains(body, `"adult":true`) {
		t.Fatalf("public detail body = %s, must not be adult", body)
	}
}

func TestScrapeStatusReportsAdultUnscraped(t *testing.T) {
	s, b := startTest(t)
	b.adultUnscraped = 7
	code, body := do(t, "GET", s.URL()+"api/scrape/status", "", nil)
	if code != http.StatusOK {
		t.Fatalf("status = %d body=%s, want 200", code, body)
	}
	var res struct {
		AdultUnscraped int `json:"adult_unscraped"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil || res.AdultUnscraped != 7 {
		t.Fatalf("status body = %s, want adult_unscraped=7 (err=%v)", body, err)
	}
}
