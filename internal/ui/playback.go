package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/EasyTidy/MeowFlix/pkg/skip"
)

var (
	// ErrPlaybackSessionNotFound means the id names no playback session.
	ErrPlaybackSessionNotFound = errors.New("playback session not found")
	// ErrPlaybackSessionStale means the session was replaced or already ended.
	ErrPlaybackSessionStale = errors.New("playback session is no longer active")
	// ErrBuiltinControlled means the active playback is the built-in player
	// and is driven by the desktop shell, not by remote transport commands.
	ErrBuiltinControlled = errors.New("playback is controlled by the built-in player")
	// ErrPlaybackSessionNoSkip means no skip marker covers the current item.
	ErrPlaybackSessionNoSkip = errors.New("playback: no skip marker for this item")
	// ErrPlaybackSessionNoSibling means there is no next/previous queue item.
	ErrPlaybackSessionNoSibling = errors.New("playback: no next or previous item")
)

// PlaybackSessionRequest starts a built-in playback session.
type PlaybackSessionRequest struct {
	ItemID     int64  `json:"item_id"`
	FromStart  bool   `json:"from_start,omitempty"`
	FromHere   bool   `json:"from_here,omitempty"`
	PlaylistID int64  `json:"playlist_id,omitempty"`
	Path       string `json:"path,omitempty"`
	Audio      int    `json:"audio,omitempty"`
}

// PlaybackChapter is one chapter of the current media file.
type PlaybackChapter struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Title string  `json:"title,omitempty"`
}

// ExternalSubtitle is one local subtitle file found beside the media.
type ExternalSubtitle struct {
	Path      string `json:"path"`       // original file (used as preference key)
	CachePath string `json:"cache_path"` // UTF-8 converted copy for libmpv
	Language  string `json:"language,omitempty"`
	Title     string `json:"title,omitempty"`
	Forced    bool   `json:"forced,omitempty"`
}

// PlaybackSession is what the Flutter player needs to open the media and
// report progress. The daemon remains the owner of the session state.
type PlaybackSession struct {
	ID                string             `json:"id"`
	ItemID            int64              `json:"item_id"`
	Title             string             `json:"title"`
	MediaURL          string             `json:"media_url"` // local file path
	Position          float64            `json:"position"`  // start offset in seconds
	Duration          float64            `json:"duration,omitempty"`
	Paused            bool               `json:"paused"`
	Player            string             `json:"player"` // "builtin"
	Skip              *skip.Status       `json:"skip,omitempty"`
	Chapters          []PlaybackChapter  `json:"chapters,omitempty"`
	AudioTrack        int                `json:"audio_track,omitempty"`
	SeriesKey         string             `json:"series_key,omitempty"`
	ExternalSubtitles []ExternalSubtitle `json:"external_subtitles,omitempty"`
	QueueLen          int                `json:"queue_len,omitempty"`
	QueueIndex        int                `json:"queue_index,omitempty"`
	Season            int                `json:"season,omitempty"`
	Episode           int                `json:"episode,omitempty"`
	// AutoNext and Next describe the built-in player's end-of-episode behavior
	// and the next playable queue item (for the "up next" prompt/notice).
	AutoNext bool              `json:"auto_next,omitempty"`
	Next     *PlaybackNextItem `json:"next,omitempty"`
	// HdrPassthrough remembers the external-mpv HDR preference across sessions.
	HdrPassthrough bool `json:"hdr_passthrough,omitempty"`
	// MpvConfigured reports whether an external mpv path is configured, so the
	// player only offers the HDR handoff button when it can actually work.
	MpvConfigured bool `json:"mpv_configured,omitempty"`
	// Phase is "preroll" while cinema-mode clips are playing before the main
	// feature; empty (or "feature") once the feature starts.
	Phase   string           `json:"phase,omitempty"`
	PreRoll *PlaybackPreRoll `json:"pre_roll,omitempty"`
}

// PlaybackNextItem is the next playable queue item, if any.
type PlaybackNextItem struct {
	ItemID  int64  `json:"item_id"`
	Title   string `json:"title,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Poster  string `json:"poster,omitempty"`
}

// PlaybackClip describes the main feature an upcoming pre-roll is leading into.
type PlaybackClip struct {
	Source string `json:"source,omitempty"`
	ID     string `json:"id,omitempty"`
	Title  string `json:"title,omitempty"`
	Kind   string `json:"kind,omitempty"`
}

// PlaybackPreRoll is the cinema-mode pre-roll state shown by the OSD.
type PlaybackPreRoll struct {
	Index    int           `json:"index"`
	Total    int           `json:"total"`
	Title    string        `json:"title,omitempty"`
	Kind     string        `json:"kind,omitempty"`
	Upcoming *PlaybackClip `json:"upcoming,omitempty"`
}

// PlaybackProgressRequest is one tick from the embedded player.
type PlaybackProgressRequest struct {
	Position float64 `json:"position"`
	Duration float64 `json:"duration,omitempty"`
	Paused   bool    `json:"paused,omitempty"`
	State    string  `json:"state,omitempty"` // "" | playing | paused | ended
}

// PlaybackSkipAction tells the player to jump over an intro or outro.
type PlaybackSkipAction struct {
	Kind   string  `json:"kind"`
	SeekTo float64 `json:"seek_to"`
	Notify string  `json:"notify,omitempty"`
}

// PlaybackProgressResult is the daemon's answer to one progress tick.
type PlaybackProgressResult struct {
	Skip   *PlaybackSkipAction `json:"skip,omitempty"`
	PollMS int                 `json:"poll_ms,omitempty"`
}

func (h *handler) playbackRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/playback/sessions", h.playbackSessionCreate)
	mux.HandleFunc("GET /api/playback/sessions/{id}", h.playbackSessionGet)
	mux.HandleFunc("POST /api/playback/sessions/{id}/progress", h.playbackSessionProgress)
	mux.HandleFunc("POST /api/playback/sessions/{id}/stop", h.playbackSessionStop)
	mux.HandleFunc("POST /api/playback/sessions/{id}/next", h.playbackSessionAdvance(1))
	mux.HandleFunc("POST /api/playback/sessions/{id}/previous", h.playbackSessionAdvance(-1))
	mux.HandleFunc("POST /api/playback/sessions/{id}/skip", h.playbackSessionSkip)
	mux.HandleFunc("POST /api/playback/sessions/{id}/skip-preroll", h.playbackSessionSkipPreRoll)
	mux.HandleFunc("POST /api/playback/sessions/{id}/external-hdr", h.playbackSessionExternalHdr)
}

func writePlaybackErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrPlaybackSessionNotFound):
		writeErr(w, r, http.StatusNotFound, err)
	case errors.Is(err, ErrPlaybackSessionStale):
		writeErr(w, r, http.StatusGone, err)
	case errors.Is(err, ErrBuiltinControlled), errors.Is(err, ErrPlaybackSessionNoSkip),
		errors.Is(err, ErrPlaybackSessionNoSibling):
		writeErr(w, r, http.StatusConflict, err)
	default:
		writeErr(w, r, http.StatusUnprocessableEntity, err)
	}
}

func (h *handler) playbackSessionCreate(w http.ResponseWriter, r *http.Request) {
	var req PlaybackSessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ItemID <= 0 {
		writeErr(w, r, http.StatusBadRequest, errInvalidID)
		return
	}
	if h.localItemLocked(req.ItemID) {
		writePrivateLocked(w, r)
		return
	}
	sess, err := h.b.CreatePlaybackSession(req)
	if err != nil {
		writePlaybackErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (h *handler) playbackSessionGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("missing session id"))
		return
	}
	sess, err := h.b.PlaybackSession(id)
	if err != nil {
		writePlaybackErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (h *handler) playbackSessionProgress(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req PlaybackProgressRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	switch req.State {
	case "", "playing", "paused", "ended":
	default:
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("unsupported state %q", req.State))
		return
	}
	res, err := h.b.ReportPlaybackProgress(id, req)
	if err != nil {
		writePlaybackErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *handler) playbackSessionStop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Position float64 `json:"position"`
		Duration float64 `json:"duration"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	if err := h.b.StopPlaybackSession(id, req.Position, req.Duration); err != nil {
		writePlaybackErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

func (h *handler) playbackSessionAdvance(delta int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var req struct {
			Position float64 `json:"position"`
			Duration float64 `json:"duration"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
			return
		}
		next, err := h.b.AdvancePlaybackSession(id, delta, req.Position, req.Duration)
		if err != nil {
			writePlaybackErr(w, r, err)
			return
		}
		if next == nil {
			writeJSON(w, http.StatusOK, map[string]bool{"done": true})
			return
		}
		writeJSON(w, http.StatusOK, next)
	}
}

func (h *handler) playbackSessionSkipPreRoll(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("missing session id"))
		return
	}
	sess, err := h.b.SkipPreRoll(id)
	if err != nil {
		writePlaybackErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (h *handler) playbackSessionExternalHdr(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Position float64 `json:"position"`
		Duration float64 `json:"duration"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	if err := h.b.HandoffPlaybackSession(id, req.Position, req.Duration); err != nil {
		writePlaybackErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"handoff": true})
}

func (h *handler) playbackSessionSkip(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Kind string `json:"kind"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	if req.Kind != "intro" && req.Kind != "outro" {
		writeErr(w, r, http.StatusBadRequest, fmt.Errorf("unsupported kind %q", req.Kind))
		return
	}
	action, err := h.b.SkipPlaybackSession(id, req.Kind)
	if err != nil {
		writePlaybackErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, action)
}
