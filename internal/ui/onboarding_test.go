package ui

import (
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/config"
)

func TestOnboardingRoutes(t *testing.T) {
	srv, _ := startTest(t)
	url := srv.URL() + "api/onboarding"
	hdr := map[string]string{"Content-Type": "application/json"}
	if code, body := do(t, "GET", url, "", hdr); code != 200 {
		t.Fatalf("GET %d %s", code, body)
	}
	for _, bad := range []string{`{}`, `{"state":"pending"}`, `{"state":"verified","other":1}`, `{"state":"verified"}{}`} {
		if code, body := do(t, "PUT", url, bad, hdr); code != 400 {
			t.Fatalf("%s: %d %s", bad, code, body)
		}
	}
	if code, body := do(t, "PUT", url, `{"state":"skipped"}`, hdr); code != 200 {
		t.Fatalf("PUT %d %s", code, body)
	}
}

func TestOnboardingPlayerPatchPreservesConfig(t *testing.T) {
	srv, b := startTest(t)
	hdr := map[string]string{"Content-Type": "application/json"}
	for _, body := range []string{
		`{"server":{"enabled":false,"username":"alice","password":"test-only"},"players":{"cast":"auto","default":"builtin","exe":{"mpv":"existing"},"by_path":[{"player":"mpv","match":[".iso"]}]}}`,
		`{"players":{"cast":"vlc","exe":{"vlc":"manual"}}}`,
	} {
		if code, result := do(t, "PUT", srv.URL()+"api/config", body, hdr); code != 200 {
			t.Fatalf("%d %s", code, result)
		}
	}
	c, err := config.Parse(b.path, false)
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Username != "alice" || c.Server.Password != "test-only" || c.Players.Default != "builtin" || c.Players.Cast != "vlc" || c.Players.Exe["mpv"] != "existing" || c.Players.Exe["vlc"] != "manual" || len(c.Players.ByPath) != 1 {
		t.Fatal("partial player patch lost unrelated fields")
	}
}
