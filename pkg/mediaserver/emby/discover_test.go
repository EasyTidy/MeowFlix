package emby

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeAddress(t *testing.T) {
	cases := map[string]string{
		"192.168.1.5:8096":              "http://192.168.1.5:8096",
		"http://nas/":                   "http://nas",
		"http://192.168.1.10:8096/":     "http://192.168.1.10:8096",
		"https://emby.example.com":      "https://emby.example.com",
		"https://emby.example.com:8920": "https://emby.example.com:8920",
		"":                              "",
		"   ":                           "",
	}
	for in, want := range cases {
		if got := NormalizeAddress(in); got != want {
			t.Errorf("NormalizeAddress(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProbeServerJellyfinWithPassword(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/System/Info/Public":
			w.Write([]byte(`{"ServerName":"Living Room","Version":"10.9.0","ProductName":"Jellyfin Server","Id":"abc"}`))
		case "/Users/Public":
			w.Write([]byte(`[{"Name":"alice","HasPassword":true},{"Name":"bob","HasPassword":false}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	got, err := ProbeServer(context.Background(), srv.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != "jellyfin" || got.Name != "Living Room" || got.Version != "10.9.0" {
		t.Fatalf("probe = %+v", got)
	}
	if got.NoAuthUser != "bob" || got.NeedsAuth {
		t.Fatalf("no-auth detection = %+v", got)
	}
	if len(got.Users) != 2 || got.Users[0].HasPassword != true || got.Users[1].HasPassword != false {
		t.Fatalf("users = %+v", got.Users)
	}
}

func TestProbeServerAllUsersPassworded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/System/Info/Public":
			// Emby's public info has no ProductName.
			w.Write([]byte(`{"ServerName":"Sugar-NAS","Version":"4.10.2.0","Id":"abc"}`))
		case "/Users/Public":
			w.Write([]byte(`[{"Name":"Rick","HasPassword":true,"HasConfiguredPassword":true}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	got, err := ProbeServer(context.Background(), srv.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != "emby" || !got.NeedsAuth || got.NoAuthUser != "" {
		t.Fatalf("probe = %+v", got)
	}
}

func TestProbeServerUsersEndpointProtected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/System/Info/Public" {
			w.Write([]byte(`{"ServerName":"Locked","Id":"abc"}`))
			return
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer srv.Close()

	got, err := ProbeServer(context.Background(), srv.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	if !got.NeedsAuth || len(got.Users) != 0 {
		t.Fatalf("probe = %+v", got)
	}
}

func TestProbeServerRejectsNonServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	if _, err := ProbeServer(context.Background(), srv.URL, false); err == nil {
		t.Fatal("non-server probe succeeded")
	}
}

func TestParseDiscoveryReplyKeepsCustomPort(t *testing.T) {
	cases := map[string]string{
		`{"Address":"http://192.168.1.5:9096","Id":"x","Name":"Custom"}`: "http://192.168.1.5:9096",
		`{"Address":"192.168.1.5:8096","Id":"x","Name":"Custom"}`:        "http://192.168.1.5:8096",
		`{"Address":"192.168.1.5","Id":"x","Name":"Custom"}`:             "http://192.168.1.5:8096",
		`not json`: "",
	}
	for in, want := range cases {
		if got := parseDiscoveryReply([]byte(in)); got != want {
			t.Errorf("parseDiscoveryReply(%s) = %q, want %q", in, got, want)
		}
	}
}
