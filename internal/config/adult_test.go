package config

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAdultConfigDefaultsAndValidate(t *testing.T) {
	c := Default()
	c.Server.Enabled = false // keep the server section out of this test
	if c.Scrape.Adult.Enabled || c.Scrape.Adult.Provider != "" || c.Scrape.Adult.TimeoutSeconds != 15 || c.Scrape.Adult.Concurrency != 1 {
		t.Fatalf("unexpected adult defaults: %+v", c.Scrape.Adult)
	}
	if c.Scrape.Adult.Language != "zh-CN" {
		t.Fatalf("adult language default = %q, want zh-CN", c.Scrape.Adult.Language)
	}
	if c.Agent.IncludeAdult {
		t.Fatal("agent.include_adult default must be false")
	}

	// Disabled with defaults is valid.
	if err := c.Validate(); err != nil {
		t.Fatalf("default config: %v", err)
	}

	c.Scrape.Adult.Enabled = true
	c.Scrape.Adult.Provider = "metatube" // api_base is empty -> error
	if err := c.Validate(); err == nil {
		t.Fatal("enabled metatube without api_base must fail validation")
	}
	c.Scrape.Adult.APIBase = "http://127.0.0.1:8080"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Scrape.Adult.Sites = map[string]string{"site1": "ftp://bad"}
	if err := c.Validate(); err == nil {
		t.Fatal("ftp sites value must fail validation")
	}
	c.Scrape.Adult.Sites = map[string]string{"site1": "https://127.0.0.1:8080", "site2": ""}
	if err := c.Validate(); err != nil {
		t.Fatalf("https/blank sites should pass: %v", err)
	}
	c.Scrape.Adult.Sites = nil

	c.Scrape.Adult.TimeoutSeconds = 0
	if err := c.Validate(); err == nil {
		t.Fatal("timeout_seconds=0 must fail validation")
	}
	c.Scrape.Adult.TimeoutSeconds = 61
	if err := c.Validate(); err == nil {
		t.Fatal("timeout_seconds=61 must fail validation")
	}
	c.Scrape.Adult.TimeoutSeconds = 15
	c.Scrape.Adult.Concurrency = 5
	if err := c.Validate(); err == nil {
		t.Fatal("concurrency=5 must fail validation")
	}
	c.Scrape.Adult.Concurrency = 0
	if err := c.Validate(); err == nil {
		t.Fatal("concurrency=0 must fail validation")
	}
	c.Scrape.Adult.Concurrency = 4

	// Provider rules.
	for _, provider := range []string{"", "bogus"} {
		c.Scrape.Adult.Provider = provider
		if err := c.Validate(); err == nil {
			t.Fatalf("enabled provider %q must fail validation", provider)
		}
	}
	c.Scrape.Adult.Provider = "tmdb"
	c.Scrape.Adult.APIBase = ""
	if err := c.Validate(); err != nil {
		t.Fatalf("tmdb provider needs no api_base: %v", err)
	}
	c.Scrape.Adult.Provider = "custom"
	c.Scrape.Adult.APIBase = ""
	if err := c.Validate(); err == nil {
		t.Fatal("custom provider without api_base must fail validation")
	}
	c.Scrape.Adult.APIBase = "ftp://bad"
	if err := c.Validate(); err == nil {
		t.Fatal("non-http api_base must fail validation")
	}
	c.Scrape.Adult.APIBase = "https://127.0.0.1:8080"
	if err := c.Validate(); err == nil {
		t.Fatal("custom provider without template must fail validation")
	}
	c.Scrape.Adult.Template = `{"search":{"path":"/search"},"detail":{"path":"/item/{{.ID}}","fields":{"title":"title"}}}`
	if err := c.Validate(); err != nil {
		t.Fatalf("custom provider with https api_base and template: %v", err)
	}
}

func TestAdultConfigYAMLRoundTrip(t *testing.T) {
	c := Default()
	c.Scrape.Roots = []ScrapeRoot{{Path: "/media/adult", Kind: "movies", Adult: true}, {Path: "/media/kids", Kind: "movies"}}
	c.Scrape.Adult = ScrapeAdultConfig{
		Enabled: true, Provider: "custom", APIBase: "https://127.0.0.1:8080",
		APIKey: "k", Language: "zh-CN", Providers: []string{"custom"},
		Sites:          map[string]string{"site1": "https://127.0.0.1:9000"},
		TimeoutSeconds: 20, Concurrency: 2,
	}
	c.Agent.IncludeAdult = true

	raw, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"adult:", "include_adult: true", "timeout_seconds: 20", "concurrency: 2", "api_base: https://127.0.0.1:8080"} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("serialized config missing %q:\n%s", key, raw)
		}
	}
	parsed, err := ParseBytes(raw, "adult.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Agent.IncludeAdult != true || len(parsed.Scrape.Roots) != 2 || !parsed.Scrape.Roots[0].Adult || parsed.Scrape.Roots[1].Adult {
		t.Fatalf("roots/include_adult did not round-trip: %+v / %+v", parsed.Scrape.Roots, parsed.Agent)
	}
	if parsed.Scrape.Adult.Enabled != true || parsed.Scrape.Adult.Provider != "custom" ||
		parsed.Scrape.Adult.TimeoutSeconds != 20 || parsed.Scrape.Adult.Concurrency != 2 ||
		parsed.Scrape.Adult.Sites["site1"] != "https://127.0.0.1:9000" || len(parsed.Scrape.Adult.Providers) != 1 {
		t.Fatalf("adult config did not round-trip: %+v", parsed.Scrape.Adult)
	}
	if cp := c.Clone(); cp.Scrape.Adult.Sites["site1"] != "https://127.0.0.1:9000" || !cp.Agent.IncludeAdult {
		t.Fatalf("clone lost adult config: %+v / %+v", cp.Scrape.Adult, cp.Agent)
	}

	// A config without the adult section keeps the safe defaults.
	bare, err := ParseBytes([]byte("server:\n  enabled: false\n"), "bare.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if bare.Scrape.Adult.Enabled || bare.Scrape.Adult.TimeoutSeconds != 15 || bare.Scrape.Adult.Concurrency != 1 || bare.Scrape.Adult.Language != "zh-CN" {
		t.Fatalf("bare adult defaults = %+v", bare.Scrape.Adult)
	}
	if bare.Agent.IncludeAdult {
		t.Fatal("bare agent.include_adult must default to false")
	}
}

func TestAdultConfigTrimsAPIBase(t *testing.T) {
	c := Default()
	c.Server.Enabled = false
	c.Scrape.Adult = ScrapeAdultConfig{
		Enabled: true, Provider: "metatube", APIBase: "  https://127.0.0.1:8080  ",
		TimeoutSeconds: 15, Concurrency: 1,
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("padded api_base should validate: %v", err)
	}
	c.Scrape.Adult.APIBase = "  ftp://bad  "
	if err := c.Validate(); err == nil {
		t.Fatal("padded non-http api_base must fail validation")
	}
}

func TestAdultConfigCustomTemplateValidation(t *testing.T) {
	c := Default()
	c.Server.Enabled = false
	c.Scrape.Adult = ScrapeAdultConfig{
		Enabled: true, Provider: "custom", APIBase: "https://meta.example",
		TimeoutSeconds: 15, Concurrency: 1,
	}
	if err := c.Validate(); err == nil {
		t.Fatal("enabled custom without template must fail validation")
	}
	// A site-level template is the documented fallback.
	c.Scrape.Adult.Sites = map[string]string{"template": `{"search":{"path":"/s"},"detail":{"path":"/d/{{.ID}}","fields":{"title":"title"}}}`}
	if err := c.Validate(); err != nil {
		t.Fatalf("sites.template fallback should validate: %v", err)
	}
	c.Scrape.Adult.Sites = nil

	valid := `{"search":{"path":"/search"},"detail":{"path":"/item/{{.ID}}","fields":{"title":"data.title"}}}`
	c.Scrape.Adult.Template = valid
	if err := c.Validate(); err != nil {
		t.Fatalf("valid template: %v", err)
	}
	// A non-JSON value is treated as a template file path.
	c.Scrape.Adult.Template = "/etc/meowflix/template.json"
	if err := c.Validate(); err != nil {
		t.Fatalf("template file path should validate: %v", err)
	}
	for name, tpl := range map[string]string{
		"missing search.path":  `{"search":{},"detail":{"path":"/d","fields":{"title":"t"}}}`,
		"missing detail.path":  `{"search":{"path":"/s"},"detail":{"fields":{"title":"t"}}}`,
		"missing detail.fields": `{"search":{"path":"/s"},"detail":{"path":"/d","fields":{}}}`,
		"not an object":        `[]`,
		"malformed json":       `{"search":`,
	} {
		c.Scrape.Adult.Template = tpl
		if err := c.Validate(); err == nil {
			t.Fatalf("%s: template %s must fail validation", name, tpl)
		}
	}
	// Disabled custom needs no template.
	c.Scrape.Adult.Enabled = false
	c.Scrape.Adult.Template = ""
	if err := c.Validate(); err != nil {
		t.Fatalf("disabled custom without template should validate: %v", err)
	}
}

func TestAdultConfigTemplateRoundTrip(t *testing.T) {
	c := Default()
	const tpl = `{"search":{"path":"/search"},"detail":{"path":"/item/{{.ID}}","fields":{}}}`
	c.Scrape.Adult.Template = tpl
	raw, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "template:") {
		t.Fatalf("serialized config missing template:\n%s", raw)
	}
	parsed, err := ParseBytes(raw, "template.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scrape.Adult.Template != tpl {
		t.Fatalf("template = %q, want %q", parsed.Scrape.Adult.Template, tpl)
	}
	if cp := c.Clone(); cp.Scrape.Adult.Template != tpl {
		t.Fatalf("clone lost template: %q", cp.Scrape.Adult.Template)
	}
}

