package mcp

import "encoding/json"

// Tool is an MCP tool definition with a JSON Schema for its arguments.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

func schema(s string) json.RawMessage { return json.RawMessage(s) }

// Tools returns the nine agent tools, shared by stdio and HTTP transports.
// Descriptions are in English, aimed at models, and encode the semantics that
// prevent misuse (read-only, watched default, write side effects).
func Tools() []Tool {
	return []Tool{
		{
			Name:        "library_overview",
			Description: "Read-only. Survey available media sources, item counts, connection status of local/Emby/Trakt, and whether playback control is enabled.",
			InputSchema: schema(`{"type":"object","properties":{},"additionalProperties":false}`),
		},
		{
			Name:        "search_titles",
			Description: "Read-only. Search across all libraries by title or by cast/crew person name.",
			InputSchema: schema(`{"type":"object","properties":{"search":{"type":"string","description":"title keywords"},"person":{"type":"string","description":"cast or crew name"},"source":{"type":"string","enum":["local","emby","all"]},"limit":{"type":"integer","minimum":1,"maximum":50}},"additionalProperties":false}`),
		},
		{
			Name:        "list_candidates",
			Description: "Read-only. Filter recommendation candidates by source, kind, genre, year, rating, runtime and watched state. The watched parameter defaults to unwatched.",
			InputSchema: schema(`{"type":"object","properties":{"source":{"type":"string","enum":["local","emby","all"]},"kind":{"type":"string","enum":["movie","series","any"]},"genre":{"type":"string"},"watched":{"type":"string","enum":["unwatched","watched","all"],"default":"unwatched"},"sort":{"type":"string"},"dir":{"type":"string"},"limit":{"type":"integer","minimum":1,"maximum":50},"offset":{"type":"integer","minimum":0}},"additionalProperties":false}`),
		},
		{
			Name:        "taste_profile",
			Description: "Read-only. Build a taste profile from watched/favorite items and Trakt ratings, including top genres, decades, people and high-rated unwatched gaps.",
			InputSchema: schema(`{"type":"object","properties":{"source":{"type":"string","enum":["local","emby","all"]},"fresh":{"type":"boolean","description":"bypass the Trakt read cache"}},"additionalProperties":false}`),
		},
		{
			Name:        "watch_history",
			Description: "Read-only. Show the watch timeline and personal ratings from Trakt, aligned to library items when possible.",
			InputSchema: schema(`{"type":"object","properties":{"page":{"type":"integer","minimum":1},"limit":{"type":"integer","minimum":1,"maximum":50},"fresh":{"type":"boolean"}},"additionalProperties":false}`),
		},
		{
			Name:        "item_detail",
			Description: "Read-only. Fetch full details for a single library item identified by source and id.",
			InputSchema: schema(`{"type":"object","properties":{"source":{"type":"string","enum":["local","emby"]},"id":{"type":"string"}},"required":["source","id"],"additionalProperties":false}`),
		},
		{
			Name:        "now_playing",
			Description: "Read-only. Report what is currently playing and its progress, or an idle state.",
			InputSchema: schema(`{"type":"object","properties":{},"additionalProperties":false}`),
		},
		{
			Name:        "play_item",
			Description: "Write operation. Starts local playback of a library item by source and id; it launches the local player. replace defaults to false: if something is already playing the call is refused with playback_busy unless replace=true. Never accepts a file path.",
			InputSchema: schema(`{"type":"object","properties":{"source":{"type":"string","enum":["local","emby"]},"id":{"type":"string"},"from_start":{"type":"boolean","description":"ignore saved resume position"},"replace":{"type":"boolean","default":false}},"required":["source","id"],"additionalProperties":false}`),
		},
		{
			Name:        "playback_control",
			Description: "Write operation. Control the active session: pause, resume, play_pause, stop or seek (position in seconds). Returns nothing_playing when no session is active.",
			InputSchema: schema(`{"type":"object","properties":{"command":{"type":"string","enum":["pause","resume","play_pause","stop","seek"]},"position":{"type":"number","minimum":0,"description":"seconds, required for seek"}},"required":["command"],"additionalProperties":false}`),
		},
	}
}
