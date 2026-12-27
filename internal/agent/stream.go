package agent

import (
	"errors"
	"time"
)

// ErrNotFound is returned when a stream target does not exist for the agent.
// Private items and adult items with agent.include_adult disabled are reported
// with this same error so their existence is never revealed. Callers map it to
// the API not_found response.
var ErrNotFound = errors.New("agent: not found")

// ErrStreamNotPlayable is returned when a visible item cannot be turned into
// a direct-play link (no playable file, unsupported kind, source unavailable).
// Callers map it to not_playable without echoing internal paths.
var ErrStreamNotPlayable = errors.New("agent: item is not playable")

// ErrStreamClientIPRequired is returned when agent.stream.bind_client_ip is
// enabled but the caller did not supply a usable client IP to bind the link
// to. Issuing an unbound token in that case would fail open, so it is refused.
var ErrStreamClientIPRequired = errors.New("agent: client IP is required to bind stream links")

// StreamSubtitle is one sidecar subtitle offered with a direct-play link.
// URL is a signed short-lived stream URL; Label and Language never contain a
// host file path.
type StreamSubtitle struct {
	URL      string `json:"url"`
	Language string `json:"language,omitempty"`
	Label    string `json:"label"`
	Format   string `json:"format"`
}

// StreamLink is the target=device result of playing a local item: a single
// item direct-play descriptor with signed stream and subtitle URLs. It never
// carries host directory paths, source addresses or credentials; the stream
// URLs end with the file's base name so players show a real file name and
// pick the right media type.
type StreamLink struct {
	Target        string           `json:"target"`
	Item          Item             `json:"item"`
	StreamURL     string           `json:"stream_url"`
	Subtitles     []StreamSubtitle `json:"subtitles"`
	ExpiresAt     time.Time        `json:"expires_at"`
	DirectPlay    bool             `json:"direct_play"`
	ReachableFrom string           `json:"reachable_from"`
}
