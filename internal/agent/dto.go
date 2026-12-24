package agent

import (
	"encoding/json"
	"unicode/utf8"
)

// Person is one cast or crew member.
type Person struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

// Item is one library entry. It never carries file paths, image URLs or
// credentials.
type Item struct {
	Source        string   `json:"source"`
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Title         string   `json:"title"`
	Year          int      `json:"year,omitempty"`
	Rating        float64  `json:"rating,omitempty"`
	Runtime       int      `json:"runtime,omitempty"`
	Genres        []string `json:"genres,omitempty"`
	Certification string   `json:"certification,omitempty"`
	Watched       bool     `json:"watched"`
	Progress      float64  `json:"progress,omitempty"`
	Favorite      bool     `json:"favorite,omitempty"`
	// Adult marks an adult-library item. It is only present when
	// agent.include_adult is enabled; adult items are hidden otherwise.
	Adult    bool     `json:"adult,omitempty"`
	TMDBID   int64    `json:"tmdb_id,omitempty"`
	Overview string   `json:"overview,omitempty"`
	People   []Person `json:"people,omitempty"`
}

// SourceState tells the caller whether one source answered.
type SourceState struct {
	OK    bool   `json:"ok"`
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
	Note  string `json:"note,omitempty"`
}

// List is the envelope of every listing endpoint.
type List struct {
	Items     []Item                 `json:"items"`
	Total     int                    `json:"total"`
	Limit     int                    `json:"limit"`
	Offset    int                    `json:"offset"`
	Truncated bool                   `json:"truncated,omitempty"`
	Sources   map[string]SourceState `json:"sources,omitempty"`
}

// NowPlayingClip is the current cinema pre-roll clip reported to AI clients.
type NowPlayingClip struct {
	Title string `json:"title,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Index int    `json:"index"`
	Total int    `json:"total"`
}

// NowPlayingUpcoming names the main feature a pre-roll is leading into.
type NowPlayingUpcoming struct {
	Source string `json:"source,omitempty"`
	ID     string `json:"id,omitempty"`
	Title  string `json:"title,omitempty"`
	Kind   string `json:"kind,omitempty"`
}

// NowPlaying is the playback snapshot. Private marks a masked private item:
// ID and Title are then empty and must not be inferred.
type NowPlaying struct {
	Playing  bool    `json:"playing"`
	Private  bool    `json:"private,omitempty"`
	Source   string  `json:"source,omitempty"`
	ID       string  `json:"id,omitempty"`
	Title    string  `json:"title,omitempty"`
	Position float64 `json:"position,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Paused   bool    `json:"paused,omitempty"`
	Player   string  `json:"player,omitempty"`
	// Cinema-mode pre-roll: Phase is "preroll", Clip is the current clip and
	// Upcoming is the main feature. A private/hidden upcoming masks the whole
	// snapshot to {playing:true, private:true}.
	Phase    string              `json:"phase,omitempty"`
	Clip     *NowPlayingClip     `json:"clip,omitempty"`
	Upcoming *NowPlayingUpcoming `json:"upcoming,omitempty"`
}

// Truncate cuts s to at most n runes.
func Truncate(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

// CapList drops trailing items until the encoded list fits maxBytes.
func CapList(l *List, maxBytes int) {
	for len(l.Items) > 0 {
		raw, err := json.Marshal(l)
		if err == nil && len(raw) <= maxBytes {
			return
		}
		l.Items = l.Items[:len(l.Items)-1]
		l.Truncated = true
	}
}
