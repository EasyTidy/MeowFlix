package config

import "testing"

func TestScrapeProxyAndNFODefaults(t *testing.T) {
	c := Default()
	if !c.Scrape.ReuseNFO {
		t.Fatal("ReuseNFO should default to true")
	}
	if c.Scrape.Proxy.Mode != "system" {
		t.Fatalf("Proxy.Mode = %q, want system", c.Scrape.Proxy.Mode)
	}
	sc := Default().Scrape
	sc.Proxy.Mode = "http"
	sc.Proxy.URL = ""
	if err := sc.Validate(); err == nil {
		t.Fatal("manual proxy without URL must fail validation")
	}
	sc.Proxy.URL = "127.0.0.1:7890"
	if err := sc.Validate(); err != nil {
		t.Fatalf("manual proxy valid: %v", err)
	}
	sc.Proxy.Mode = "bogus"
	if err := sc.Validate(); err == nil {
		t.Fatal("unknown proxy mode must fail validation")
	}
}
