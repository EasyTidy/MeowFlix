package emby

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// signedIn returns a client already holding a token + user id, which is what
// the flag endpoints need.
func signedIn(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	c, _ := newTestClient(t, h)
	c.token, c.userID = "tok-xyz", "user-1"
	return c
}

func TestSetFavoriteUsesPostToAddAndDeleteToRemove(t *testing.T) {
	var calls []string
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.EscapedPath())
		w.WriteHeader(http.StatusOK)
	})

	if err := c.SetFavorite(context.Background(), "item 7", true); err != nil {
		t.Fatalf("SetFavorite(true): %v", err)
	}
	if err := c.SetFavorite(context.Background(), "item 7", false); err != nil {
		t.Fatalf("SetFavorite(false): %v", err)
	}

	want := []string{
		"POST /Users/user-1/FavoriteItems/item%207",
		"DELETE /Users/user-1/FavoriteItems/item%207",
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Errorf("call %d = %q, want %q", i, calls[i], want[i])
		}
	}
}

func TestSetPlayedUsesThePlayedItemsEndpoint(t *testing.T) {
	var calls []string
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusOK)
	})

	if err := c.SetPlayed(context.Background(), "abc", true); err != nil {
		t.Fatalf("SetPlayed(true): %v", err)
	}
	if err := c.SetPlayed(context.Background(), "abc", false); err != nil {
		t.Fatalf("SetPlayed(false): %v", err)
	}

	if calls[0] != "POST /Users/user-1/PlayedItems/abc" {
		t.Errorf("mark played = %q", calls[0])
	}
	if calls[1] != "DELETE /Users/user-1/PlayedItems/abc" {
		t.Errorf("mark unplayed = %q", calls[1])
	}
}

func TestUserFlagsNeedAUser(t *testing.T) {
	// API-key mode authenticates without a user id, so the per-user endpoints
	// cannot be called: report that instead of a misleading 404 from the server.
	c := New(Options{Address: "http://127.0.0.1:1", APIKey: "key", DeviceID: "d"})
	if err := c.SetFavorite(context.Background(), "x", true); !errors.Is(err, ErrNoUser) {
		t.Fatalf("err = %v, want ErrNoUser", err)
	}
}

func TestUserFlagsSurfaceTheServerError(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	})
	err := c.SetPlayed(context.Background(), "abc", true)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("err = %v, want a 403", err)
	}
}
