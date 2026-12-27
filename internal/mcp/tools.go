package mcp

import "encoding/json"

// Tool is an MCP tool definition with a JSON Schema for its arguments.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

func schema(s string) json.RawMessage { return json.RawMessage(s) }

// Tools returns the fourteen agent tools, shared by stdio and HTTP transports.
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
			Name:        "list_play_targets",
			Description: "Read-only. Report which playback targets are available to the caller: server (agent.playback.enabled), device (agent.stream.enabled), whether agent.stream.public_base_url is configured, and hints. target=device in play_item returns a direct-play URL for the target device to open; playback starts on that device, not on the MeowFlix host. If the target device cannot reach MeowFlix on the same network, configure agent.stream.public_base_url.",
			InputSchema: schema(`{"type":"object","properties":{},"additionalProperties":false}`),
		},
		{
			Name:        "play_item",
			Description: "Write operation. Plays a library item by source and id on the selected target. target defaults to server: it starts server-side playback (local library requires a configured external player such as mpv/VLC; the desktop built-in player cannot be started via MCP) and from_start/replace apply; if something is already playing the call is refused with playback_busy unless replace=true. When no external player is configured the call returns code player_not_configured — tell the user to set the player executable path in MeowFlix → Settings → Playback (设置 → 播放 → 播放器路径), or use target=device instead. target=device does not start server playback and does not change now_playing: it returns a signed direct-play URL (stream_url plus subtitle URLs) for the target device to open, supports source=local only, and requires agent.stream.enabled. Never accepts a file path.",
			InputSchema: schema(`{"type":"object","properties":{"source":{"type":"string","enum":["local","emby"]},"id":{"type":"string"},"target":{"type":"string","enum":["server","device"],"default":"server","description":"server starts playback here; device returns a direct-play URL for the target device to open without starting server playback"},"from_start":{"type":"boolean","description":"ignore saved resume position (target=server only)"},"replace":{"type":"boolean","default":false,"description":"replace active playback (target=server only)"}},"required":["source","id"],"additionalProperties":false}`),
		},
		{
			Name:        "playback_control",
			Description: "Write operation. Control the active session: pause, resume, play_pause, stop or seek (position in seconds). Returns nothing_playing when no session is active.",
			InputSchema: schema(`{"type":"object","properties":{"command":{"type":"string","enum":["pause","resume","play_pause","stop","seek"]},"position":{"type":"number","minimum":0,"description":"seconds, required for seek"}},"required":["command"],"additionalProperties":false}`),
		},
		{
			Name:        "add_external_watch",
			Description: "Write operation. Record a title watched outside the local library (cinema/streaming/TV). title is required. Adding the same title/year/date or tmdb_id again returns the existing record with duplicate:true unless force:true. Do not invent unknown year/date/venue values; leave them empty or ask the user. Requires agent.watchlog.enabled (and allow_watchlog on LAN).",
			InputSchema: schema(`{"type":"object","properties":{"title":{"type":"string","description":"title (required)"},"year":{"type":"integer","minimum":0},"kind":{"type":"string","enum":["movie","series","unknown"],"default":"movie"},"tmdb_id":{"type":"integer","minimum":0},"watched_at":{"type":"string","description":"YYYY-MM-DD, may be empty"},"venue":{"type":"string","description":"cinema or streaming service name"},"venue_kind":{"type":"string","enum":["cinema","streaming","tv","other"]},"rating":{"type":"number","minimum":0,"maximum":10,"description":"personal rating, 0 = unrated"},"favorite":{"type":"boolean"},"note":{"type":"string"},"is_adult":{"type":"boolean"},"force":{"type":"boolean","default":false,"description":"create even when a duplicate exists"}},"required":["title"],"additionalProperties":false}`),
		},
		{
			Name:        "list_external_watches",
			Description: "Read-only. List recorded external watches with optional filters. Adult records are hidden unless agent.include_adult is enabled. Read-only tools stay available even when watchlog writes are disabled.",
			InputSchema: schema(`{"type":"object","properties":{"query":{"type":"string","description":"match title or note"},"year":{"type":"integer","minimum":0},"venue_kind":{"type":"string","enum":["cinema","streaming","tv","other"]},"favorite":{"type":"boolean"},"from":{"type":"string","description":"watched_at >= YYYY-MM-DD"},"to":{"type":"string","description":"watched_at <= YYYY-MM-DD"},"sort":{"type":"string","enum":["watched_at","rating","added"]},"limit":{"type":"integer","minimum":1,"maximum":200},"offset":{"type":"integer","minimum":0}},"additionalProperties":false}`),
		},
		{
			Name:        "update_external_watch",
			Description: "Write operation. Update fields of an existing watch record identified by id (favorite, rating, date, venue, note, title, etc.). Requires agent.watchlog.enabled (and allow_watchlog on LAN). Confirm the record id with the user before changing it.",
			InputSchema: schema(`{"type":"object","properties":{"id":{"type":"integer","minimum":1},"title":{"type":"string"},"year":{"type":"integer","minimum":0},"kind":{"type":"string","enum":["movie","series","unknown"]},"tmdb_id":{"type":"integer","minimum":0},"watched_at":{"type":"string","description":"YYYY-MM-DD, empty clears it"},"venue":{"type":"string"},"venue_kind":{"type":"string","enum":["cinema","streaming","tv","other",""]},"rating":{"type":"number","minimum":0,"maximum":10},"favorite":{"type":"boolean"},"note":{"type":"string"},"is_adult":{"type":"boolean"}},"required":["id"],"additionalProperties":false}`),
		},
		{
			Name:        "remove_external_watch",
			Description: "Write operation. Delete a watch record identified by id. Requires agent.watchlog.enabled (and allow_watchlog on LAN). Confirm the record id with the user before deleting it.",
			InputSchema: schema(`{"type":"object","properties":{"id":{"type":"integer","minimum":1}},"required":["id"],"additionalProperties":false}`),
		},
	}
}
