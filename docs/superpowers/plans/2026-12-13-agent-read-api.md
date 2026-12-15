# AI Agent 只读接口 Implementation Plan（阶段 1/4）

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 AI agent 通过 `GET /api/agent/*` 与 `meowflix lib` 只读地查询本地库、Emby/Jellyfin 与 Trakt 观看历史/评分，并拿到口味画像。

**Architecture:** 在 daemon 现有的 `ui.Server` 上新增一组只读端点；参数校验、DTO 与画像统计放纯逻辑包 `internal/agent`；HTTP 层在 `internal/ui/agent.go`；客户端 `internal/agentclient` 用 instance record 的 launch key 换 Bearer token；CLI `meowflix lib` 复用客户端。播放控制、MCP、局域网分别是阶段 2/3/4 的计划，本计划不含。

**Tech Stack:** Go（`go.mod` 声明 `go 1.26.0`），标准库 `net/http` / `flag` / `encoding/json`，现有依赖 `modernc.org/sqlite`、`gopkg.in/yaml.v3`。不新增第三方依赖。

## Global Constraints

- 只读：本计划只注册 `GET /api/agent/*`；不新增写端点，不触碰播放。
- 响应不得包含：文件路径（`scrape.Item.Paths`、`scrape.Library.Root`）、Emby 地址与凭据、Trakt token、图片 URL、配置原文。
- `limit` 取值 1–50，默认 20；`offset` ≥ 0；响应体上限 1 MiB，超出时截断 `items` 并置 `truncated: true`。
- `fields=basic`（默认）不含 `overview` 与 `people`；`fields=full` 才带，`overview` 截断到 1000 个字符（rune）。
- agent 接口的 message 为英文固定文案，不走 `internal/i18n`。
- 鉴权沿用现有 `requireSession`（Bearer token 或 session cookie）；网络仅回环，`guard` 的 Host 校验照常生效。
- 不新增第三方依赖；每步结束 `go build ./...` 与 `go test ./...` 必须通过。
- 提交信息用仓库现有风格（Conventional Commits，如 `feat(agent): ...`、`test(agent): ...`）。
- 规格来源：`docs/superpowers/specs/2026-12-13-agent-mcp-cli-design.md` 第 1–5、7–12 节。

## File Structure

| 文件 | 责任 |
|---|---|
| `internal/config/config.go`（改） | 新增 `agent` 段与校验 |
| `internal/ui/server.go`（改） | `Backend` 接口加 4 个方法；`putConfig` 的 section switch 加 `"agent"`；`routes()` 挂 `agentRoutes` |
| `internal/ui/server_test.go`（改） | `fakeBackend` 补 4 个方法 |
| `pkg/mediaserver/library.go`（改） | `ItemQuery` 加 `Played` / `Favorite` / `YearFrom` / `YearTo` / `RatingMin`；`LibraryItem` 加 `ProviderIDs` |
| `pkg/mediaserver/emby/browse.go`（改） | `Items` 映射 `Filters`、年份与评分；`baseItem` 读 `ProviderIds`；`listFields` 补 `ProviderIds` |
| `pkg/scrape/model.go`、`pkg/scrape/store.go`（改） | `Query` 加 `RuntimeMax` 并在 `queryWhere` 生效 |
| `internal/trakt/trakt.go`（改） | 新增 `History` / `Ratings` 只读方法与返回类型 |
| `internal/daemon/agent.go`（新） | Trakt 读取的 TTL 单飞缓存、播放开关、本地 now-playing 探针 |
| `pkg/playback/session.go`（改） | `nowPlaying()` 补 `Paused` |
| `internal/agent/params.go`（新） | 查询参数解析、校验、默认值 |
| `internal/agent/dto.go`（新） | 响应 DTO、截断、列表体积上限 |
| `internal/agent/taste.go`（新） | 口味画像统计 |
| `internal/ui/agent.go`（新） | 7 个只读端点 |
| `internal/agentclient/client.go`（新） | 定位 daemon、换 token、调用、错误映射 |
| `cmd/meowflix/lib.go`（新） | `meowflix lib` 子命令 |
| `cmd/meowflix/main.go`（改） | `lib` 早分发 |

---

### Task 1: config 的 agent 段

**Files:**
- Modify: `internal/config/config.go`
- Modify: `internal/ui/server.go`（`putConfig` 的 section switch）
- Test: `internal/config/agent_test.go`（新）

**Interfaces:**
- Consumes: 无
- Produces: `config.AgentConfig{Playback AgentPlaybackConfig}`、`config.AgentPlaybackConfig{Enabled bool}`、`(AgentConfig).Validate() error`；`Config.Agent` 字段；`PUT /api/config` 接受 `"agent"` 段。阶段 4 会在 `AgentConfig` 上再加 `LAN` 字段，本任务不加。

- [ ] **Step 1: 写失败测试**

```go
package config

import "testing"

func TestAgentValidate(t *testing.T) {
	if err := (AgentConfig{}).Validate(); err != nil {
		t.Fatalf("empty agent section: %v", err)
	}
	if err := (AgentConfig{Playback: AgentPlaybackConfig{Enabled: true}}).Validate(); err != nil {
		t.Fatalf("playback enabled: %v", err)
	}
}

func TestAgentDefaultsOff(t *testing.T) {
	if Default().Agent.Playback.Enabled {
		t.Fatal("agent.playback.enabled must default to false")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/config -run TestAgent -v`
Expected: FAIL，`undefined: AgentConfig`

- [ ] **Step 3: 实现 agent 段**

在 `internal/config/config.go` 的 `Config` 结构体加字段：

```go
	Agent    AgentConfig    `yaml:"agent" json:"agent"`
```

在同文件追加类型与校验：

```go
// AgentConfig is the AI agent surface. The read-only endpoints are always on;
// playback is opt-in.
type AgentConfig struct {
	Playback AgentPlaybackConfig `yaml:"playback" json:"playback"`
}

// AgentPlaybackConfig gates the agent's playback tools.
type AgentPlaybackConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}

// Validate checks the agent section on its own.
func (a AgentConfig) Validate() error { return nil }
```

在 `Default()` 的返回字面量里加 `Agent: AgentConfig{},`；在 `(*Config).Validate()` 的 `c.Library.Validate()` 之后加：

```go
	if err := c.Agent.Validate(); err != nil {
		return err
	}
```

- [ ] **Step 4: 让设置页能保存 agent 段**

在 `internal/ui/server.go` 的 `putConfig` section switch 里，与 `case "library":` 同级追加：

```go
		case "agent":
			derr = json.Unmarshal(val, &base.Agent)
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./internal/config ./internal/ui -v`
Expected: PASS

- [ ] **Step 6: 补一个保存往返测试**

在 `internal/ui/server_test.go` 的 `TestPutConfig` 里，把 `valid` 这个 JSON 字符串末尾加上 `,"agent":{"playback":{"enabled":true}}`，并在读取文件之后追加断言：

```go
	if !strings.Contains(string(raw), "agent:") {
		t.Fatalf("agent section not written: %s", raw)
	}
```

Run: `go test ./internal/ui -run TestPutConfig -v`
Expected: PASS

- [ ] **Step 7: 提交**

```bash
git add internal/config/config.go internal/config/agent_test.go internal/ui/server.go internal/ui/server_test.go
git commit -m "feat(config): add agent section with playback switch"
```

---

### Task 2: 查询扩展（Emby 已看/收藏/年份/评分 + 本地时长上限）

**Files:**
- Modify: `pkg/mediaserver/library.go`（`ItemQuery`）
- Modify: `pkg/mediaserver/emby/browse.go`（`Items`）
- Modify: `pkg/scrape/model.go`（`Query`）
- Modify: `pkg/scrape/store.go`（`queryWhere`）
- Test: `pkg/mediaserver/emby/agent_query_test.go`（新）、`pkg/scrape/runtime_max_test.go`（新）

**Interfaces:**
- Consumes: 无
- Produces:
  - `mediaserver.ItemQuery` 新增 `Played *bool`、`Favorite *bool`、`YearFrom int`、`YearTo int`、`RatingMin float64`（nil / 0 = 不过滤）。
  - `scrape.Query` 新增 `RuntimeMax int`（0 = 不过滤）。

- [ ] **Step 1: 写失败测试（Emby）**

```go
package emby

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
)

func TestItemsMapsAgentFilters(t *testing.T) {
	var queries []string
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		w.Write([]byte(`{"Items":[],"TotalRecordCount":0}`))
	})
	played, unplayed, fav := true, false, true
	if _, err := c.Items(context.Background(), mediaserver.ItemQuery{Played: &played, Favorite: &fav}); err != nil {
		t.Fatalf("items: %v", err)
	}
	if _, err := c.Items(context.Background(), mediaserver.ItemQuery{
		Played: &unplayed, YearFrom: 2010, YearTo: 2019, RatingMin: 7.5,
	}); err != nil {
		t.Fatalf("items: %v", err)
	}
	if !strings.Contains(queries[0], "Filters=IsPlayed%2CIsFavorite") {
		t.Errorf("played+favorite query = %q", queries[0])
	}
	for _, want := range []string{"Filters=IsUnplayed", "MinPremiereDate=2010-01-01", "MaxPremiereDate=2019-12-31", "MinCommunityRating=7.5"} {
		if !strings.Contains(queries[1], want) {
			t.Errorf("query %q missing %q", queries[1], want)
		}
	}
}
```

- [ ] **Step 2: 写失败测试（本地时长上限）**

```go
package scrape

import (
	"path/filepath"
	"testing"
)

func TestListItemsRuntimeMax(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "idx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libID, err := st.AddLibrary(Library{Name: "l", Root: t.TempDir(), Kind: "movies", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range []Item{
		{LibraryID: libID, Key: "a", Kind: KindMovie, Title: "short", Runtime: 90, State: MatchAuto},
		{LibraryID: libID, Key: "b", Kind: KindMovie, Title: "long", Runtime: 200, State: MatchAuto},
	} {
		if _, err := st.UpsertItem(it); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := st.ListItems(Query{Kind: KindMovie, RuntimeMax: 120})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].Title != "short" {
		t.Fatalf("runtime_max: total=%d items=%+v", total, items)
	}
}
```

（若 `Store` 没有 `UpsertItem` 或 `AddLibrary` 的签名不同，按 `pkg/scrape/store.go` 现有写法调整这两个调用，其余断言不变。）

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./pkg/mediaserver/emby ./pkg/scrape -run 'TestItemsMapsAgentFilters|TestListItemsRuntimeMax' -v`
Expected: FAIL（`unknown field Played` / `unknown field RuntimeMax`）

- [ ] **Step 4: 扩展 ItemQuery**

在 `pkg/mediaserver/library.go` 的 `ItemQuery` 里追加：

```go
	// Played / Favorite narrow the listing by the signed-in user's own flags;
	// nil means "no filter".
	Played   *bool
	Favorite *bool
	// YearFrom / YearTo bound the production year (0 = no bound).
	YearFrom int
	YearTo   int
	// RatingMin keeps items rated at least this high (0 = no bound).
	RatingMin float64
```

- [ ] **Step 5: 在 emby 客户端映射**

在 `pkg/mediaserver/emby/browse.go` 的 `Items` 里，`if iq.PersonID != ""` 之后追加：

```go
	var filters []string
	if iq.Played != nil {
		if *iq.Played {
			filters = append(filters, "IsPlayed")
		} else {
			filters = append(filters, "IsUnplayed")
		}
	}
	if iq.Favorite != nil {
		filters = append(filters, "IsFavorite")
	}
	if len(filters) > 0 {
		q.Set("Filters", strings.Join(filters, ","))
	}
	if iq.YearFrom > 0 {
		q.Set("MinPremiereDate", fmt.Sprintf("%04d-01-01", iq.YearFrom))
	}
	if iq.YearTo > 0 {
		q.Set("MaxPremiereDate", fmt.Sprintf("%04d-12-31", iq.YearTo))
	}
	if iq.RatingMin > 0 {
		q.Set("MinCommunityRating", strconv.FormatFloat(iq.RatingMin, 'f', -1, 64))
	}
```

（`fmt` 与 `strconv` 已在该文件导入。）

- [ ] **Step 6: 在本地库加时长上限**

在 `pkg/scrape/model.go` 的 `Query` 里，`RatingMin` 之后追加：

```go
	// RuntimeMax keeps items no longer than this many minutes (0 = no bound).
	RuntimeMax int
```

在 `pkg/scrape/store.go` 的 `queryWhere` 里，`RatingMin` 分支之后追加：

```go
	if q.RuntimeMax > 0 {
		where = append(where, "runtime <= ?")
		args = append(args, q.RuntimeMax)
	}
```

- [ ] **Step 7: 运行测试确认通过**

Run: `go test ./pkg/mediaserver/emby ./pkg/scrape -v`
Expected: PASS

- [ ] **Step 8: 提交**

```bash
git add pkg/mediaserver/library.go pkg/mediaserver/emby/browse.go pkg/mediaserver/emby/agent_query_test.go pkg/scrape/model.go pkg/scrape/store.go pkg/scrape/runtime_max_test.go
git commit -m "feat(query): add played/favorite/year/rating/runtime filters for agent queries"
```

---

### Task 3: 条目的 provider id

**Files:**
- Modify: `pkg/mediaserver/library.go`（`LibraryItem`）
- Modify: `pkg/mediaserver/emby/browse.go`（`baseItem`、`toDomain`、`listFields`）
- Test: `pkg/mediaserver/emby/agent_query_test.go`（追加）

**Interfaces:**
- Consumes: 无
- Produces: `mediaserver.LibraryItem.ProviderIDs map[string]string`（键统一小写：`tmdb`、`imdb`）。

- [ ] **Step 1: 写失败测试**

追加到 `pkg/mediaserver/emby/agent_query_test.go`：

```go
func TestItemsReadsProviderIds(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"Items":[{"Id":"1","Name":"Inception","Type":"Movie",
			"ProviderIds":{"Tmdb":"27205","Imdb":"tt1375666"}}],"TotalRecordCount":1}`))
	})
	page, err := c.Items(context.Background(), mediaserver.ItemQuery{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("items: %+v %v", page, err)
	}
	ids := page.Items[0].ProviderIDs
	if ids["tmdb"] != "27205" || ids["imdb"] != "tt1375666" {
		t.Fatalf("provider ids = %v", ids)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./pkg/mediaserver/emby -run TestItemsReadsProviderIds -v`
Expected: FAIL（`page.Items[0].ProviderIDs` undefined）

- [ ] **Step 3: 实现**

`pkg/mediaserver/library.go` 的 `LibraryItem` 里，`Studios` 之后追加：

```go
	// ProviderIDs are the external ids the server knows, lower-cased keys
	// (tmdb, imdb, ...). Used to line Trakt history up with library items.
	ProviderIDs map[string]string `json:"provider_ids,omitempty"`
```

`pkg/mediaserver/emby/browse.go`：

1. `baseItem` 加字段 `ProviderIds map[string]string \`json:"ProviderIds"\``。
2. `toDomain` 在 `for _, s := range b.Studios` 之前追加：

```go
	if len(b.ProviderIds) > 0 {
		it.ProviderIDs = make(map[string]string, len(b.ProviderIds))
		for k, v := range b.ProviderIds {
			it.ProviderIDs[strings.ToLower(k)] = v
		}
	}
```

3. `listFields` 改为 `"Overview,Genres,ProductionYear,PremiereDate,CommunityRating,OfficialRating,ChildCount,Status,ProviderIds"`。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./pkg/mediaserver/emby -v`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add pkg/mediaserver/library.go pkg/mediaserver/emby/browse.go pkg/mediaserver/emby/agent_query_test.go
git commit -m "feat(emby): expose provider ids on library items"
```

---

### Task 4: Trakt 的只读 History / Ratings

**Files:**
- Modify: `internal/trakt/trakt.go`
- Test: `internal/trakt/agent_read_test.go`（新）

**Interfaces:**
- Consumes: 现有 `(*Client).send(ctx, method, path, body, auth) (int, []byte, error)`
- Produces:

```go
type HistoryItem struct {
	WatchedAt time.Time
	Type      string // movie | episode | show
	Title     string
	Year      int
	MovieTMDB int64
	ShowTMDB  int64
	Season    int
	Episode   int
}

type RatingItem struct {
	RatedAt   time.Time
	Rating    int // 1-10
	Type      string
	Title     string
	Year      int
	MovieTMDB int64
	ShowTMDB  int64
}

func (c *Client) History(ctx context.Context, page, limit int) ([]HistoryItem, error)
func (c *Client) Ratings(ctx context.Context, page, limit int) ([]RatingItem, error)
```

- [ ] **Step 1: 写失败测试**

```go
package trakt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHistoryAndRatings(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/sync/history":
			w.Write([]byte(`[{"watched_at":"2026-01-02T03:04:05.000Z","type":"movie",
				"movie":{"title":"Inception","year":2010,"ids":{"tmdb":27205}}},
				{"watched_at":"2026-01-03T00:00:00.000Z","type":"episode",
				"show":{"title":"Severance","ids":{"tmdb":95396}},
				"episode":{"season":1,"number":3}}]`))
		case "/sync/ratings":
			w.Write([]byte(`[{"rated_at":"2026-02-01T00:00:00.000Z","rating":9,"type":"movie",
				"movie":{"title":"Inception","year":2010,"ids":{"tmdb":27205}}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New("cid", "csecret", Tokens{AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour)}, nil)
	c.SetBase(srv.URL)

	h, err := c.History(context.Background(), 2, 50)
	if err != nil || len(h) != 2 {
		t.Fatalf("history = %+v (%v)", h, err)
	}
	if h[0].MovieTMDB != 27205 || h[0].Type != "movie" || h[0].Year != 2010 || h[0].WatchedAt.IsZero() {
		t.Errorf("movie entry = %+v", h[0])
	}
	if h[1].ShowTMDB != 95396 || h[1].Season != 1 || h[1].Episode != 3 {
		t.Errorf("episode entry = %+v", h[1])
	}

	r, err := c.Ratings(context.Background(), 1, 50)
	if err != nil || len(r) != 1 || r[0].Rating != 9 || r[0].MovieTMDB != 27205 {
		t.Fatalf("ratings = %+v (%v)", r, err)
	}
	if paths[0] != "/sync/history?limit=50&page=2" {
		t.Errorf("history request = %q", paths[0])
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/trakt -run TestHistoryAndRatings -v`
Expected: FAIL（`c.History undefined`）

- [ ] **Step 3: 实现**

`internal/trakt/trakt.go` 顶部 import 加 `"net/url"`（`strconv`、`encoding/json`、`fmt`、`time` 已有）。追加：

```go
// syncPage builds a paged /sync path. Trakt caps limit at 100.
func syncPage(path string, page, limit int) string {
	if page < 1 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	q := url.Values{"page": {strconv.Itoa(page)}, "limit": {strconv.Itoa(limit)}}
	return path + "?" + q.Encode()
}

type syncIDs struct {
	TMDB int64 `json:"tmdb"`
}

type syncMedia struct {
	Title string  `json:"title"`
	Year  int     `json:"year"`
	IDs   syncIDs `json:"ids"`
}

type syncEpisode struct {
	Season int `json:"season"`
	Number int `json:"number"`
}

// History returns one page of the user's watched history, newest first.
func (c *Client) History(ctx context.Context, page, limit int) ([]HistoryItem, error) {
	status, data, err := c.send(ctx, http.MethodGet, syncPage("/sync/history", page, limit), nil, true)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError(status, data)
	}
	var raw []struct {
		WatchedAt time.Time   `json:"watched_at"`
		Type      string      `json:"type"`
		Movie     *syncMedia  `json:"movie"`
		Show      *syncMedia  `json:"show"`
		Episode   *syncEpisode `json:"episode"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("trakt: decode history: %w", err)
	}
	out := make([]HistoryItem, 0, len(raw))
	for _, e := range raw {
		it := HistoryItem{WatchedAt: e.WatchedAt, Type: e.Type}
		switch {
		case e.Movie != nil:
			it.Title, it.Year, it.MovieTMDB = e.Movie.Title, e.Movie.Year, e.Movie.IDs.TMDB
		case e.Show != nil:
			it.Title, it.Year, it.ShowTMDB = e.Show.Title, e.Show.Year, e.Show.IDs.TMDB
		}
		if e.Episode != nil {
			it.Season, it.Episode = e.Episode.Season, e.Episode.Number
		}
		out = append(out, it)
	}
	return out, nil
}

// Ratings returns one page of the user's own ratings (1-10), newest first.
func (c *Client) Ratings(ctx context.Context, page, limit int) ([]RatingItem, error) {
	status, data, err := c.send(ctx, http.MethodGet, syncPage("/sync/ratings", page, limit), nil, true)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiError(status, data)
	}
	var raw []struct {
		RatedAt time.Time  `json:"rated_at"`
		Rating  int        `json:"rating"`
		Type    string     `json:"type"`
		Movie   *syncMedia `json:"movie"`
		Show    *syncMedia `json:"show"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("trakt: decode ratings: %w", err)
	}
	out := make([]RatingItem, 0, len(raw))
	for _, e := range raw {
		it := RatingItem{RatedAt: e.RatedAt, Rating: e.Rating, Type: e.Type}
		switch {
		case e.Movie != nil:
			it.Title, it.Year, it.MovieTMDB = e.Movie.Title, e.Movie.Year, e.Movie.IDs.TMDB
		case e.Show != nil:
			it.Title, it.Year, it.ShowTMDB = e.Show.Title, e.Show.Year, e.Show.IDs.TMDB
		}
		out = append(out, it)
	}
	return out, nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/trakt -v`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add internal/trakt/trakt.go internal/trakt/agent_read_test.go
git commit -m "feat(trakt): add read-only history and ratings"
```

---

### Task 5: Backend 方法、Trakt 缓存与 Paused

**Files:**
- Modify: `internal/ui/server.go`（`Backend` 接口）
- Modify: `internal/ui/server_test.go`（`fakeBackend`）
- Create: `internal/daemon/agent.go`
- Modify: `internal/daemon/daemon.go`（`Daemon` 结构体加缓存字段并在 `New` 初始化）
- Modify: `pkg/playback/session.go`（`nowPlaying()`）
- Test: `internal/daemon/agent_test.go`（新）、`pkg/playback/session_test.go`（新）

**Interfaces:**
- Consumes: Task 4 的 `trakt.HistoryItem` / `trakt.RatingItem`；现有 `d.config()`、`d.local.Load()`、`d.curApp.Load()`、`d.traktClient(st)`
- Produces（`ui.Backend` 新增四个方法）：

```go
	TraktHistory(ctx context.Context, page, limit int, fresh bool) ([]trakt.HistoryItem, error)
	TraktRatings(ctx context.Context, page, limit int, fresh bool) ([]trakt.RatingItem, error)
	AgentPlaybackEnabled() bool
	LocalNowPlaying() *playback.NowPlaying
```

  错误约定：本地库未启用返回 `i18n.Errorf(i18n.KeyLibraryLocalDisabled)`；Trakt 未连接返回 `trakt.ErrNotConnected`；其余为上游错误。

- [ ] **Step 1: 写失败测试（缓存）**

```go
package daemon

import (
	"errors"
	"testing"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/trakt"
)

func TestAgentTraktCacheTTL(t *testing.T) {
	c := newAgentTraktCache()
	calls := 0
	load := func() ([]trakt.HistoryItem, []trakt.RatingItem, error) {
		calls++
		return []trakt.HistoryItem{{Title: "A"}}, nil, nil
	}
	for i := 0; i < 3; i++ {
		hist, _, err := c.fetch("h:1:50", load)
		if err != nil || len(hist) != 1 {
			t.Fatalf("fetch %d: %+v %v", i, hist, err)
		}
	}
	if calls != 1 {
		t.Fatalf("load called %d times, want 1", calls)
	}
	c.entries["h:1:50"].at = time.Now().Add(-2 * agentTraktTTL)
	if _, _, err := c.fetch("h:1:50", load); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("after expiry load called %d times, want 2", calls)
	}
	boom := errors.New("boom")
	if _, _, err := c.fetch("h:2:50", func() ([]trakt.HistoryItem, []trakt.RatingItem, error) {
		return nil, nil, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}
```

- [ ] **Step 2: 写失败测试（Paused）**

```go
package playback

import "testing"

func TestNowPlayingReportsPaused(t *testing.T) {
	s := &session{queue: []string{"a"}, paused: true}
	if np := s.nowPlaying(); !np.Paused {
		t.Fatalf("paused not reported: %+v", np)
	}
}
```

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./internal/daemon ./pkg/playback -run 'TestAgentTraktCacheTTL|TestNowPlayingReportsPaused' -v`
Expected: FAIL（`undefined: newAgentTraktCache` / `np.Paused` 不存在）

- [ ] **Step 4: 实现缓存与 daemon 方法**

新建 `internal/daemon/agent.go`：

```go
package daemon

// Agent read side: Trakt history/ratings behind a short TTL cache, the
// playback switch and the local now-playing probe used by /api/agent/*.

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/trakt"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
)

// agentTraktTTL bounds how often the agent can hit the Trakt API.
const agentTraktTTL = 5 * time.Minute

type agentTraktEntry struct {
	loading bool
	ready   chan struct{}
	at      time.Time
	hist    []trakt.HistoryItem
	rates   []trakt.RatingItem
	err     error
}

// agentTraktCache is a TTL cache with single-flight per key: several agent
// calls in a row must not turn into several Trakt requests.
type agentTraktCache struct {
	mu      sync.Mutex
	entries map[string]*agentTraktEntry
}

func newAgentTraktCache() *agentTraktCache {
	return &agentTraktCache{entries: map[string]*agentTraktEntry{}}
}

func (c *agentTraktCache) fetch(key string, load func() ([]trakt.HistoryItem, []trakt.RatingItem, error)) ([]trakt.HistoryItem, []trakt.RatingItem, error) {
	c.mu.Lock()
	if e, ok := c.entries[key]; ok {
		if e.loading {
			c.mu.Unlock()
			<-e.ready
			return e.hist, e.rates, e.err
		}
		if time.Since(e.at) < agentTraktTTL {
			c.mu.Unlock()
			return e.hist, e.rates, e.err
		}
	}
	e := &agentTraktEntry{loading: true, ready: make(chan struct{})}
	c.entries[key] = e
	c.mu.Unlock()

	e.hist, e.rates, e.err = load()

	c.mu.Lock()
	e.at, e.loading = time.Now(), false
	close(e.ready)
	c.mu.Unlock()
	return e.hist, e.rates, e.err
}

// AgentPlaybackEnabled implements ui.Backend.
func (d *Daemon) AgentPlaybackEnabled() bool {
	cfg := d.config()
	return cfg != nil && cfg.Agent.Playback.Enabled
}

// LocalNowPlaying implements ui.Backend.
func (d *Daemon) LocalNowPlaying() *playback.NowPlaying {
	if a := d.curApp.Load(); a != nil {
		return a.LocalNowPlaying()
	}
	return nil
}

// TraktHistory implements ui.Backend.
func (d *Daemon) TraktHistory(ctx context.Context, page, limit int, fresh bool) ([]trakt.HistoryItem, error) {
	hist, _, err := d.agentTrakt(ctx, "h", page, limit, fresh)
	return hist, err
}

// TraktRatings implements ui.Backend.
func (d *Daemon) TraktRatings(ctx context.Context, page, limit int, fresh bool) ([]trakt.RatingItem, error) {
	_, rates, err := d.agentTrakt(ctx, "r", page, limit, fresh)
	return rates, err
}

func (d *Daemon) agentTrakt(ctx context.Context, kind string, page, limit int, fresh bool) ([]trakt.HistoryItem, []trakt.RatingItem, error) {
	st := d.local.Load()
	if st == nil {
		return nil, nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	c := d.traktClient(st)
	if c == nil || !c.Connected() {
		return nil, nil, trakt.ErrNotConnected
	}
	key := fmt.Sprintf("%s:%d:%d", kind, page, limit)
	if fresh {
		return d.loadAgentTrakt(ctx, c, kind, page, limit)
	}
	return d.agentTraktCache.fetch(key, func() ([]trakt.HistoryItem, []trakt.RatingItem, error) {
		return d.loadAgentTrakt(ctx, c, kind, page, limit)
	})
}

func (d *Daemon) loadAgentTrakt(ctx context.Context, c *trakt.Client, kind string, page, limit int) ([]trakt.HistoryItem, []trakt.RatingItem, error) {
	if kind == "h" {
		hist, err := c.History(ctx, page, limit)
		return hist, nil, err
	}
	rates, err := c.Ratings(ctx, page, limit)
	return nil, rates, err
}
```

在 `internal/daemon/daemon.go` 的 `Daemon` 结构体加字段 `agentTraktCache *agentTraktCache`，并在 `New` 返回的 `&Daemon{...}` 上设置 `agentTraktCache: newAgentTraktCache()`（打开 `func New` 确认构造位置；若该函数不构造字面量，则在 `Run` 开头加 `if d.agentTraktCache == nil { d.agentTraktCache = newAgentTraktCache() }`）。

- [ ] **Step 5: 补 Paused**

`pkg/playback/session.go` 的 `nowPlaying()` 改为：

```go
func (s *session) nowPlaying() *NowPlaying {
	s.mu.Lock()
	np := &NowPlaying{ItemID: s.itemID, Title: s.title, Player: s.playerName, QueueIndex: s.curIndex, QueueLen: len(s.queue)}
	h := s.handle
	s.mu.Unlock()
	if h != nil {
		if pos, dur, ok := h.Progress(); ok {
			np.Position, np.Duration = pos, dur
		}
	}
	np.Paused = s.isPaused()
	return np
}
```

- [ ] **Step 6: 扩展 Backend 接口与 fake**

`internal/ui/server.go` 的 `Backend` 接口里，`TraktDisconnect() error` 之后追加（文件需 import `"github.com/EasyTidy/MeowFlix/internal/trakt"`）：

```go
	// Agent read side (see internal/ui/agent.go).
	TraktHistory(ctx context.Context, page, limit int, fresh bool) ([]trakt.HistoryItem, error)
	TraktRatings(ctx context.Context, page, limit int, fresh bool) ([]trakt.RatingItem, error)
	AgentPlaybackEnabled() bool
	LocalNowPlaying() *playback.NowPlaying
```

`internal/ui/server_test.go` 的 `fakeBackend` 追加（import 加 `"github.com/EasyTidy/MeowFlix/internal/trakt"`）：

```go
func (f *fakeBackend) TraktHistory(context.Context, int, int, bool) ([]trakt.HistoryItem, error) {
	return nil, nil
}
func (f *fakeBackend) TraktRatings(context.Context, int, int, bool) ([]trakt.RatingItem, error) {
	return nil, nil
}
func (f *fakeBackend) AgentPlaybackEnabled() bool              { return false }
func (f *fakeBackend) LocalNowPlaying() *playback.NowPlaying   { return nil }
```

- [ ] **Step 7: 运行测试确认通过**

Run: `go build ./... && go test ./internal/daemon ./internal/ui ./pkg/playback -v`
Expected: PASS

- [ ] **Step 8: 提交**

```bash
git add internal/daemon/agent.go internal/daemon/agent_test.go internal/daemon/daemon.go internal/ui/server.go internal/ui/server_test.go pkg/playback/session.go pkg/playback/session_test.go
git commit -m "feat(agent): add trakt read cache, playback switch and now-playing probes"
```

### Task 6: internal/agent 的参数与 DTO

**Files:**
- Create: `internal/agent/params.go`
- Create: `internal/agent/dto.go`
- Test: `internal/agent/params_test.go`（新）、`internal/agent/dto_test.go`（新）

**Interfaces:**
- Consumes: 无
- Produces:
  - 常量 `DefaultLimit = 20`、`MaxLimit = 50`、`MaxOverviewRunes = 1000`、`MaxResponseBytes = 1 << 20`
  - `type Params struct{ Source, Kind, Genre, Person, Search string; YearFrom, YearTo int; RatingMin float64; RuntimeMax int; Watched, Sort, Dir string; Limit, Offset int; Fields string; Fresh bool }`
  - `func ParseParams(q url.Values, defaultWatched string) (Params, error)`
  - `type ParamError struct{ Param, Value, Reason string }`，`func (e *ParamError) Error() string`
  - `type Person struct{ Name, Role string }`、`type Item struct{...}`、`type SourceState struct{ OK bool; Code, Error, Note string }`、`type List struct{ Items []Item; Total, Limit, Offset int; Truncated bool; Sources map[string]SourceState }`、`type NowPlaying struct{...}`
  - `func Truncate(s string, n int) string`、`func CapList(l *List, maxBytes int)`

- [ ] **Step 1: 写失败测试（参数）**

```go
package agent

import (
	"net/url"
	"strings"
	"testing"
)

func TestParseParamsDefaults(t *testing.T) {
	p, err := ParseParams(url.Values{}, "unwatched")
	if err != nil {
		t.Fatal(err)
	}
	if p.Source != "all" || p.Kind != "any" || p.Watched != "unwatched" || p.Sort != "rating" ||
		p.Dir != "desc" || p.Limit != DefaultLimit || p.Offset != 0 || p.Fields != "basic" || p.Fresh {
		t.Fatalf("defaults = %+v", p)
	}
}

func TestParseParamsRejects(t *testing.T) {
	for _, tc := range []struct{ name, query, param string }{
		{"source", "source=nas", "source"},
		{"kind", "kind=episode", "kind"},
		{"watched", "watched=maybe", "watched"},
		{"sort", "sort=random", "sort"},
		{"dir", "dir=up", "dir"},
		{"fields", "fields=fuller", "fields"},
		{"limit0", "limit=0", "limit"},
		{"limit51", "limit=51", "limit"},
		{"offset", "offset=-1", "offset"},
		{"rating", "rating_min=11", "rating_min"},
		{"runtime", "runtime_max=0", "runtime_max"},
		{"years", "year_from=2020&year_to=2010", "year_from"},
		{"fresh", "fresh=maybe", "fresh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, _ := url.ParseQuery(tc.query)
			_, err := ParseParams(q, "all")
			if err == nil || !strings.Contains(err.Error(), tc.param) {
				t.Fatalf("err = %v, want one naming %q", err, tc.param)
			}
		})
	}
}

func TestParseParamsAccepts(t *testing.T) {
	q, _ := url.ParseQuery("source=local&kind=movie&genre=%E7%A7%91%E5%B9%BB&year_from=2000&year_to=2010&rating_min=7.5&runtime_max=150&watched=watched&sort=year&dir=asc&limit=50&offset=20&fields=full&fresh=true")
	p, err := ParseParams(q, "all")
	if err != nil {
		t.Fatal(err)
	}
	if p.Source != "local" || p.Kind != "movie" || p.Genre != "科幻" || p.YearFrom != 2000 || p.YearTo != 2010 ||
		p.RatingMin != 7.5 || p.RuntimeMax != 150 || p.Watched != "watched" || p.Sort != "year" ||
		p.Dir != "asc" || p.Limit != 50 || p.Offset != 20 || p.Fields != "full" || !p.Fresh {
		t.Fatalf("parsed = %+v", p)
	}
}
```

- [ ] **Step 2: 写失败测试（DTO）**

```go
package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTruncateCountsRunes(t *testing.T) {
	if got := Truncate("一二三四五", 3); got != "一二三" {
		t.Fatalf("truncate = %q", got)
	}
	if got := Truncate("短", 10); got != "短" {
		t.Fatalf("short string changed: %q", got)
	}
}

func TestCapListTruncates(t *testing.T) {
	l := &List{Items: make([]Item, 0, 200), Limit: 50}
	for i := 0; i < 200; i++ {
		l.Items = append(l.Items, Item{Source: "local", ID: "1", Title: strings.Repeat("片", 200)})
	}
	CapList(l, 4096)
	if !l.Truncated || len(l.Items) == 0 {
		t.Fatalf("truncated=%v items=%d", l.Truncated, len(l.Items))
	}
	raw, err := json.Marshal(l)
	if err != nil || len(raw) > 4096 {
		t.Fatalf("encoded size = %d (%v)", len(raw), err)
	}
}

func TestItemJSONHasNoPaths(t *testing.T) {
	raw, _ := json.Marshal(Item{Source: "local", ID: "7", Title: "T"})
	for _, banned := range []string{"paths", "poster", "backdrop", "url"} {
		if strings.Contains(string(raw), banned) {
			t.Fatalf("item JSON leaks %q: %s", banned, raw)
		}
	}
}
```

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./internal/agent -v`
Expected: FAIL（包不存在 / 未定义符号）

- [ ] **Step 4: 实现 params.go**

```go
// Package agent holds the pure logic of the AI agent API: query parsing,
// response shapes and the taste profile. It imports no daemon or HTTP handler
// type, so every rule here is unit-testable on its own.
package agent

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	DefaultLimit     = 20
	MaxLimit         = 50
	MaxOverviewRunes = 1000
	MaxResponseBytes = 1 << 20
)

var (
	allowedSources = []string{"local", "emby", "all"}
	allowedKinds   = []string{"movie", "series", "any"}
	allowedWatched = []string{"unwatched", "watched", "all"}
	allowedSorts   = []string{"title", "year", "rating", "added", "runtime"}
	allowedDirs    = []string{"asc", "desc"}
	allowedFields  = []string{"basic", "full"}
)

// Params is one validated read query.
type Params struct {
	Source     string
	Kind       string
	Genre      string
	Person     string
	Search     string
	YearFrom   int
	YearTo     int
	RatingMin  float64
	RuntimeMax int
	Watched    string
	Sort       string
	Dir        string
	Limit      int
	Offset     int
	Fields     string
	Fresh      bool
}

// ParamError names the offending query parameter.
type ParamError struct {
	Param  string
	Value  string
	Reason string
}

func (e *ParamError) Error() string {
	return fmt.Sprintf("invalid %s %q: %s", e.Param, e.Value, e.Reason)
}

func oneOf(name, value string, allowed []string) error {
	for _, a := range allowed {
		if value == a {
			return nil
		}
	}
	return &ParamError{Param: name, Value: value, Reason: "must be one of " + strings.Join(allowed, "|")}
}

// ParseParams validates a query. defaultWatched is used when "watched" is
// absent: "unwatched" for candidates, "all" everywhere else.
func ParseParams(q url.Values, defaultWatched string) (Params, error) {
	p := Params{
		Source: "all", Kind: "any", Watched: defaultWatched,
		Sort: "rating", Dir: "desc", Limit: DefaultLimit, Fields: "basic",
	}
	if v := q.Get("source"); v != "" {
		p.Source = v
	}
	if err := oneOf("source", p.Source, allowedSources); err != nil {
		return Params{}, err
	}
	if v := q.Get("kind"); v != "" {
		p.Kind = v
	}
	if err := oneOf("kind", p.Kind, allowedKinds); err != nil {
		return Params{}, err
	}
	p.Genre = strings.TrimSpace(q.Get("genre"))
	p.Person = strings.TrimSpace(q.Get("person"))
	p.Search = strings.TrimSpace(q.Get("search"))
	if v := q.Get("watched"); v != "" {
		p.Watched = v
	}
	if err := oneOf("watched", p.Watched, allowedWatched); err != nil {
		return Params{}, err
	}
	if v := q.Get("sort"); v != "" {
		p.Sort = v
	}
	if err := oneOf("sort", p.Sort, allowedSorts); err != nil {
		return Params{}, err
	}
	if v := q.Get("dir"); v != "" {
		p.Dir = v
	}
	if err := oneOf("dir", p.Dir, allowedDirs); err != nil {
		return Params{}, err
	}
	if v := q.Get("fields"); v != "" {
		p.Fields = v
	}
	if err := oneOf("fields", p.Fields, allowedFields); err != nil {
		return Params{}, err
	}
	if v := q.Get("year_from"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Params{}, &ParamError{Param: "year_from", Value: v, Reason: "must be a year"}
		}
		p.YearFrom = n
	}
	if v := q.Get("year_to"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Params{}, &ParamError{Param: "year_to", Value: v, Reason: "must be a year"}
		}
		p.YearTo = n
	}
	if p.YearFrom > 0 && p.YearTo > 0 && p.YearFrom > p.YearTo {
		return Params{}, &ParamError{Param: "year_from", Value: q.Get("year_from"), Reason: "must not be after year_to"}
	}
	if v := q.Get("rating_min"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || f > 10 {
			return Params{}, &ParamError{Param: "rating_min", Value: v, Reason: "must be between 0 and 10"}
		}
		p.RatingMin = f
	}
	if v := q.Get("runtime_max"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return Params{}, &ParamError{Param: "runtime_max", Value: v, Reason: "must be minutes > 0"}
		}
		p.RuntimeMax = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxLimit {
			return Params{}, &ParamError{Param: "limit", Value: v, Reason: fmt.Sprintf("must be between 1 and %d", MaxLimit)}
		}
		p.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Params{}, &ParamError{Param: "offset", Value: v, Reason: "must be >= 0"}
		}
		p.Offset = n
	}
	if v := q.Get("fresh"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Params{}, &ParamError{Param: "fresh", Value: v, Reason: "must be true or false"}
		}
		p.Fresh = b
	}
	return p, nil
}
```

- [ ] **Step 5: 实现 dto.go**

```go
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
	TMDBID        int64    `json:"tmdb_id,omitempty"`
	Overview      string   `json:"overview,omitempty"`
	People        []Person `json:"people,omitempty"`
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

// NowPlaying is the playback snapshot.
type NowPlaying struct {
	Playing  bool    `json:"playing"`
	Source   string  `json:"source,omitempty"`
	ID       string  `json:"id,omitempty"`
	Title    string  `json:"title,omitempty"`
	Position float64 `json:"position,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Paused   bool    `json:"paused,omitempty"`
	Player   string  `json:"player,omitempty"`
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
```

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./internal/agent -v`
Expected: PASS

- [ ] **Step 7: 提交**

```bash
git add internal/agent/params.go internal/agent/dto.go internal/agent/params_test.go internal/agent/dto_test.go
git commit -m "feat(agent): add query parsing and response DTOs"
```

---

### Task 7: 口味画像

**Files:**
- Create: `internal/agent/taste.go`
- Test: `internal/agent/taste_test.go`（新）

**Interfaces:**
- Consumes: Task 6 的 `Person`
- Produces:
  - 常量 `MinWatchedForProfile = 5`、`ProfileTopN = 10`、`GemRatingMin = 8.0`、`MaxGems = 20`
  - `type Watched struct{ Genres []string; Year, Runtime int; Rating float64; People []Person }`
  - `type Bucket struct{ Name string; Count int; Share float64 }`、`type DecadeBucket struct{ Decade, Count int; Share float64 }`、`type PersonBucket struct{ Name, Role string; Count int }`、`type RatingStat struct{ Avg, TraktAvg float64; RatedCount int }`、`type RuntimeStat struct{ AvgMinutes int }`、`type Gem struct{ Source, ID, Title string; Rating float64 }`、`type Profile struct{...}`
  - `func BuildProfile(watched, favorites []Watched, traktRatings []int, gems []Gem, sampled bool, sampleLimit int) Profile`

- [ ] **Step 1: 写失败测试**

```go
package agent

import (
	"math"
	"testing"
)

func watchedSet() []Watched {
	return []Watched{
		{Genres: []string{"科幻", "冒险"}, Year: 2010, Runtime: 148, Rating: 8.4, People: []Person{{Name: "诺兰", Role: "Director"}}},
		{Genres: []string{"科幻"}, Year: 2014, Runtime: 169, Rating: 8.0, People: []Person{{Name: "诺兰", Role: "Director"}}},
		{Genres: []string{"剧情"}, Year: 1994, Runtime: 142, Rating: 9.3, People: []Person{{Name: "其他", Role: "Actor"}}},
		{Genres: []string{"科幻"}, Year: 2017, Runtime: 120, Rating: 7.0},
		{Genres: []string{"喜剧"}, Year: 2008, Runtime: 100, Rating: 6.5},
	}
}

func TestBuildProfileInsufficient(t *testing.T) {
	p := BuildProfile([]Watched{{Genres: []string{"科幻"}}}, nil, nil, nil, false, 0)
	if !p.InsufficientData || p.WatchedCount != 1 {
		t.Fatalf("profile = %+v", p)
	}
	if p.Genres == nil || p.Decades == nil || p.People == nil || p.GemsUnwatched == nil {
		t.Fatal("slices must be empty arrays, not nil")
	}
}

func TestBuildProfileCounts(t *testing.T) {
	p := BuildProfile(watchedSet(), []Watched{{}}, []int{9, 8}, nil, false, 0)
	if p.InsufficientData || p.WatchedCount != 5 || p.FavoriteCount != 1 {
		t.Fatalf("counts = %+v", p)
	}
	if len(p.Genres) == 0 || p.Genres[0].Name != "科幻" || p.Genres[0].Count != 3 {
		t.Fatalf("genres = %+v", p.Genres)
	}
	if math.Abs(p.Genres[0].Share-0.6) > 1e-9 {
		t.Fatalf("share = %v", p.Genres[0].Share)
	}
	if len(p.Decades) != 3 || p.Decades[0].Decade != 1990 {
		t.Fatalf("decades = %+v", p.Decades)
	}
	if len(p.People) == 0 || p.People[0].Name != "诺兰" || p.People[0].Count != 2 {
		t.Fatalf("people = %+v", p.People)
	}
	if p.Rating.TraktAvg != 8.5 || p.Rating.RatedCount != 2 {
		t.Fatalf("rating = %+v", p.Rating)
	}
	if p.Runtime.AvgMinutes != (148+169+142+120+100)/5 {
		t.Fatalf("runtime = %+v", p.Runtime)
	}
}

func TestBuildProfileGems(t *testing.T) {
	gems := []Gem{
		{Source: "local", ID: "1", Title: "A", Rating: 8.7},
		{Source: "local", ID: "2", Title: "B", Rating: 7.9},
		{Source: "emby", ID: "3", Title: "C", Rating: 9.1},
	}
	p := BuildProfile(watchedSet(), nil, nil, gems, true, 2000)
	if len(p.GemsUnwatched) != 2 || p.GemsUnwatched[0].Title != "C" {
		t.Fatalf("gems = %+v", p.GemsUnwatched)
	}
	if !p.Sampled || p.SampleLimit != 2000 {
		t.Fatalf("sampled = %v/%d", p.Sampled, p.SampleLimit)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/agent -run TestBuildProfile -v`
Expected: FAIL（`undefined: BuildProfile`）

- [ ] **Step 3: 实现**

```go
package agent

import (
	"math"
	"sort"
)

const (
	MinWatchedForProfile = 5
	ProfileTopN          = 10
	GemRatingMin         = 8.0
	MaxGems              = 20
)

// Watched is one entry of the watched or favourite set.
type Watched struct {
	Genres  []string
	Year    int
	Runtime int
	Rating  float64
	People  []Person
}

type Bucket struct {
	Name  string  `json:"name"`
	Count int     `json:"count"`
	Share float64 `json:"share"`
}

type DecadeBucket struct {
	Decade int     `json:"decade"`
	Count  int     `json:"count"`
	Share  float64 `json:"share"`
}

type PersonBucket struct {
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Count int    `json:"count"`
}

type RatingStat struct {
	Avg        float64 `json:"avg"`
	TraktAvg   float64 `json:"trakt_avg,omitempty"`
	RatedCount int     `json:"rated_count"`
}

type RuntimeStat struct {
	AvgMinutes int `json:"avg_minutes"`
}

type Gem struct {
	Source string  `json:"source"`
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Rating float64 `json:"rating"`
}

// Profile is the taste summary. It is statistics, not a recommendation.
type Profile struct {
	WatchedCount     int            `json:"watched_count"`
	FavoriteCount    int            `json:"favorite_count"`
	InsufficientData bool           `json:"insufficient_data,omitempty"`
	Sampled          bool           `json:"sampled,omitempty"`
	SampleLimit      int            `json:"sample_limit,omitempty"`
	Genres           []Bucket       `json:"genres"`
	Decades          []DecadeBucket `json:"decades"`
	People           []PersonBucket `json:"people"`
	Rating           RatingStat     `json:"rating"`
	Runtime          RuntimeStat    `json:"runtime"`
	GemsUnwatched    []Gem          `json:"gems_unwatched"`
}

// BuildProfile summarises the watched set. traktRatings are the user's own
// 1-10 ratings; gems are unwatched library items, filtered and capped here.
func BuildProfile(watched, favorites []Watched, traktRatings []int, gems []Gem, sampled bool, sampleLimit int) Profile {
	p := Profile{
		WatchedCount:  len(watched),
		FavoriteCount: len(favorites),
		Sampled:       sampled,
		SampleLimit:   sampleLimit,
		Genres:        []Bucket{},
		Decades:       []DecadeBucket{},
		People:        []PersonBucket{},
		GemsUnwatched: []Gem{},
	}
	if len(watched) < MinWatchedForProfile {
		p.InsufficientData = true
	}
	p.Genres = topBuckets(countGenres(watched), len(watched), ProfileTopN)
	p.Decades = decadeBuckets(countDecades(watched), len(watched))
	p.People = topPeople(watched, ProfileTopN)
	p.Rating = ratingStat(watched, traktRatings)
	p.Runtime = runtimeStat(watched)
	p.GemsUnwatched = pickGems(gems)
	return p
}

func share(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) / float64(total)
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func countGenres(watched []Watched) map[string]int {
	out := map[string]int{}
	for _, w := range watched {
		seen := map[string]bool{}
		for _, g := range w.Genres {
			if g == "" || seen[g] {
				continue
			}
			seen[g] = true
			out[g]++
		}
	}
	return out
}

func countDecades(watched []Watched) map[int]int {
	out := map[int]int{}
	for _, w := range watched {
		if w.Year > 0 {
			out[w.Year/10*10]++
		}
	}
	return out
}

func topBuckets(counts map[string]int, total, top int) []Bucket {
	out := make([]Bucket, 0, len(counts))
	for name, n := range counts {
		out = append(out, Bucket{Name: name, Count: n, Share: share(n, total)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if top > 0 && len(out) > top {
		out = out[:top]
	}
	return out
}

func decadeBuckets(counts map[int]int, total int) []DecadeBucket {
	out := make([]DecadeBucket, 0, len(counts))
	for d, n := range counts {
		out = append(out, DecadeBucket{Decade: d, Count: n, Share: share(n, total)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Decade < out[j].Decade })
	return out
}

func topPeople(watched []Watched, top int) []PersonBucket {
	type key struct{ name, role string }
	counts := map[key]int{}
	for _, w := range watched {
		seen := map[key]bool{}
		for _, p := range w.People {
			k := key{p.Name, p.Role}
			if p.Name == "" || seen[k] {
				continue
			}
			seen[k] = true
			counts[k]++
		}
	}
	out := make([]PersonBucket, 0, len(counts))
	for k, n := range counts {
		out = append(out, PersonBucket{Name: k.name, Role: k.role, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if top > 0 && len(out) > top {
		out = out[:top]
	}
	return out
}

func ratingStat(watched []Watched, traktRatings []int) RatingStat {
	st := RatingStat{RatedCount: len(traktRatings)}
	var sum float64
	var n int
	for _, w := range watched {
		if w.Rating > 0 {
			sum += w.Rating
			n++
		}
	}
	if n > 0 {
		st.Avg = round1(sum / float64(n))
	}
	if len(traktRatings) > 0 {
		total := 0
		for _, r := range traktRatings {
			total += r
		}
		st.TraktAvg = round1(float64(total) / float64(len(traktRatings)))
	}
	return st
}

func runtimeStat(watched []Watched) RuntimeStat {
	var sum, n int
	for _, w := range watched {
		if w.Runtime > 0 {
			sum += w.Runtime
			n++
		}
	}
	if n == 0 {
		return RuntimeStat{}
	}
	return RuntimeStat{AvgMinutes: sum / n}
}

func pickGems(gems []Gem) []Gem {
	out := make([]Gem, 0, len(gems))
	for _, g := range gems {
		if g.Rating >= GemRatingMin {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rating != out[j].Rating {
			return out[i].Rating > out[j].Rating
		}
		return out[i].Title < out[j].Title
	})
	if len(out) > MaxGems {
		out = out[:MaxGems]
	}
	return out
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/agent -v`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add internal/agent/taste.go internal/agent/taste_test.go
git commit -m "feat(agent): add taste profile statistics"
```

---

### Task 8: 只读端点 overview / search / candidates / item / now_playing

**Files:**
- Create: `internal/ui/agent.go`
- Modify: `internal/ui/server.go`（`routes()` 里挂 `h.agentRoutes(mux)`）
- Modify: `internal/ui/server_test.go`（`fakeBackend` 加 `lib mediaserver.Browser` 字段，`Library()` 返回它）
- Test: `internal/ui/agent_test.go`（新）

**Interfaces:**
- Consumes: Task 1 的 `config.Agent`；Task 2 的查询扩展；Task 3 的 `ProviderIDs`；Task 5 的四个 `Backend` 方法；Task 6 的 `agent.Params` / `agent.Item` / `agent.List` / `agent.NowPlaying` / `Truncate` / `CapList`
- Produces: `func (h *handler) agentRoutes(mux *http.ServeMux)`；五个端点 `GET /api/agent/overview`、`/search`、`/candidates`、`/item`、`/now_playing`；错误统一走 `writeAgentErr(w, status, code, msg)`（英文固定文案，不走 i18n）

- [ ] **Step 1: 写失败测试**

```go
package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// agentLib is a local library with two movies; id 2 counts as watched.
type agentLib struct {
	fixtureLib
	items []scrape.Item
}

func (l agentLib) ListItems(q scrape.Query) ([]scrape.Item, int, error) {
	out := []scrape.Item{}
	for _, it := range l.items {
		if q.PlayStatus == "unplayed" && it.ID == 2 {
			continue
		}
		out = append(out, it)
	}
	return out, len(out), nil
}

func (l agentLib) GetItem(id int64) (*scrape.Item, error) {
	for _, it := range l.items {
		if it.ID == id {
			c := it
			return &c, nil
		}
	}
	return nil, nil
}

func (l agentLib) Counts(int64) (map[scrape.Kind]int, error) {
	return map[scrape.Kind]int{scrape.KindMovie: len(l.items)}, nil
}

func (l agentLib) GenreCounts(int64) ([]scrape.GenreCount, error) {
	return []scrape.GenreCount{{Name: "科幻", Count: 2}}, nil
}

func (l agentLib) ProgressBatch([]int64) (map[int64]scrape.WatchInfo, error) {
	return map[int64]scrape.WatchInfo{2: {Position: 900, Duration: 1000}}, nil
}

func (l agentLib) Progress(id int64) (float64, float64, bool) { return 900, 1000, id == 2 }

// agentBrowser is a media server with one movie.
type agentBrowser struct {
	items []mediaserver.LibraryItem
	views []mediaserver.LibraryView
}

func (b agentBrowser) Views(context.Context) ([]mediaserver.LibraryView, error) {
	return b.views, nil
}
func (b agentBrowser) Resume(context.Context, int) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) NextUp(context.Context, int) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) Latest(context.Context, string, int) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) Items(context.Context, mediaserver.ItemQuery) (*mediaserver.ItemPage, error) {
	return &mediaserver.ItemPage{Items: b.items, Total: len(b.items)}, nil
}
func (b agentBrowser) Persons(context.Context, string, int) ([]mediaserver.Person, error) {
	return nil, nil
}
func (b agentBrowser) Item(context.Context, string) (*mediaserver.LibraryItem, error) {
	if len(b.items) == 0 {
		return nil, nil
	}
	return &b.items[0], nil
}
func (b agentBrowser) Seasons(context.Context, string) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) Episodes(context.Context, string, string) ([]mediaserver.LibraryItem, error) {
	return nil, nil
}
func (b agentBrowser) Image(context.Context, mediaserver.ImageRef, int, int, int) (*mediaserver.Image, error) {
	return nil, nil
}

func agentFixture(b *fakeBackend) {
	b.local = agentLib{items: []scrape.Item{
		{ID: 1, Kind: scrape.KindMovie, Title: "未看", Year: 2010, Rating: 8.4, Runtime: 148,
			Genres: []string{"科幻"}, Paths: []string{"/secret/path.mkv"}},
		{ID: 2, Kind: scrape.KindMovie, Title: "看过", Year: 2010, Rating: 7.0, Runtime: 120},
	}}
	b.lib = agentBrowser{items: []mediaserver.LibraryItem{
		{ID: "e1", Name: "Emby 片", Type: "Movie", Year: 2019, Rating: 8.0,
			ProviderIDs: map[string]string{"tmdb": "27205"}},
	}}
}

func TestAgentCandidates(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)

	code, body := do(t, "GET", s.URL()+"api/agent/candidates?source=local", "", nil)
	if code != 200 {
		t.Fatalf("candidates: %d %s", code, body)
	}
	if strings.Contains(body, "/secret/path.mkv") || strings.Contains(body, "paths") {
		t.Fatalf("response leaks a file path: %s", body)
	}
	if !strings.Contains(body, "未看") || strings.Contains(body, "看过") {
		t.Fatalf("unwatched default broken: %s", body)
	}
	if code, body = do(t, "GET", s.URL()+"api/agent/candidates?source=all", "", nil); code != 200 || !strings.Contains(body, "Emby 片") {
		t.Fatalf("all sources: %d %s", code, body)
	}
	if code, _ = do(t, "GET", s.URL()+"api/agent/candidates?limit=51", "", nil); code != 400 {
		t.Fatalf("limit 51: %d, want 400", code)
	}
	if code, _ = do(t, "POST", s.URL()+"api/agent/candidates", "{}", map[string]string{"Content-Type": "application/json"}); code != 405 {
		t.Fatalf("POST on a read endpoint: %d, want 405", code)
	}
}

func TestAgentOverviewItemAndNowPlaying(t *testing.T) {
	s, b := startTest(t)
	agentFixture(b)

	code, body := do(t, "GET", s.URL()+"api/agent/overview", "", nil)
	if code != 200 || !strings.Contains(body, `"playback_control":"disabled"`) {
		t.Fatalf("overview: %d %s", code, body)
	}
	if strings.Contains(body, "root") {
		t.Fatalf("overview leaks a library root: %s", body)
	}
	if code, body = do(t, "GET", s.URL()+"api/agent/now_playing", "", nil); code != 200 || !strings.Contains(body, `"playing":false`) {
		t.Fatalf("now_playing: %d %s", code, body)
	}
	if code, _ = do(t, "GET", s.URL()+"api/agent/item?source=local&id=1", "", nil); code != 200 {
		t.Fatalf("item: %d", code)
	}
	if code, _ = do(t, "GET", s.URL()+"api/agent/item?source=local&id=99", "", nil); code != 404 {
		t.Fatalf("missing item: %d, want 404", code)
	}
	if code, _ = do(t, "GET", s.URL()+"api/agent/search", "", nil); code != 400 {
		t.Fatalf("search without a query: %d, want 400", code)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/ui -run TestAgent -v`
Expected: FAIL（`b.lib` 不存在 / 404）

- [ ] **Step 3: 让 fakeBackend 能带一个 Browser**

`internal/ui/server_test.go`：在 `fakeBackend` 结构体里加字段 `lib mediaserver.Browser`，并把

```go
func (f *fakeBackend) Library() mediaserver.Browser        { return nil }
```

改为

```go
func (f *fakeBackend) Library() mediaserver.Browser        { return f.lib }
```

- [ ] **Step 4: 实现 internal/ui/agent.go**

```go
package ui

// The AI agent API: read-only endpoints under /api/agent/*. Handlers stay thin
// and delegate parsing, shaping and statistics to internal/agent. Responses
// never carry file paths, credentials, tokens or image URLs, and messages are
// fixed English so a model can read them.

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/agent"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver"
	"github.com/EasyTidy/MeowFlix/pkg/mediaserver/emby"
	"github.com/EasyTidy/MeowFlix/pkg/playback"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func (h *handler) agentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/agent/overview", h.agentOverview)
	mux.HandleFunc("GET /api/agent/search", h.agentSearch)
	mux.HandleFunc("GET /api/agent/candidates", h.agentCandidates)
	mux.HandleFunc("GET /api/agent/item", h.agentItem)
	mux.HandleFunc("GET /api/agent/now_playing", h.agentNowPlaying)
}

func writeAgentErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorBody{Error: msg, Code: code})
}

func (h *handler) agentParams(w http.ResponseWriter, r *http.Request, defaultWatched string) (agent.Params, bool) {
	p, err := agent.ParseParams(r.URL.Query(), defaultWatched)
	if err != nil {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return agent.Params{}, false
	}
	return p, true
}

// ---- shaping ----------------------------------------------------------------

func idsOf(items []scrape.Item) []int64 {
	out := make([]int64, 0, len(items))
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func localToAgent(it scrape.Item, w scrape.WatchInfo, fields string) agent.Item {
	item := agent.Item{
		Source: "local", ID: strconv.FormatInt(it.ID, 10), Kind: string(it.Kind),
		Title: it.Title, Year: it.Year, Rating: it.Rating, Runtime: it.Runtime,
		Genres: it.Genres, Certification: it.Certification, Favorite: it.Favorite,
		TMDBID: it.TMDBID, Watched: w.Played(),
	}
	if w.Duration > 0 {
		item.Progress = w.Position / w.Duration
	}
	if fields == "full" {
		item.Overview = agent.Truncate(it.Overview, agent.MaxOverviewRunes)
		for _, p := range it.People {
			item.People = append(item.People, agent.Person{Name: p.Name, Role: p.Role})
		}
	}
	return item
}

func embyToAgent(it mediaserver.LibraryItem, fields string) agent.Item {
	item := agent.Item{
		Source: "emby", ID: it.ID, Kind: strings.ToLower(it.Type),
		Title: it.Name, Year: it.Year, Rating: it.Rating,
		Certification: it.OfficialRating, Watched: it.Played, Favorite: it.Favorite,
		Progress: it.PlayedPercentage / 100, Genres: it.Genres,
	}
	if it.RunTimeTicks > 0 {
		item.Runtime = int(it.RunTimeTicks / (60 * 10_000_000))
	}
	if v, ok := it.ProviderIDs["tmdb"]; ok {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			item.TMDBID = n
		}
	}
	if fields == "full" {
		item.Overview = agent.Truncate(it.Overview, agent.MaxOverviewRunes)
		for _, p := range it.People {
			item.People = append(item.People, agent.Person{Name: p.Name, Role: p.Role})
		}
	}
	return item
}

func localQuery(p agent.Params) scrape.Query {
	q := scrape.Query{
		Genre: p.Genre, Person: p.Person, Search: p.Search,
		YearFrom: p.YearFrom, YearTo: p.YearTo, RatingMin: p.RatingMin,
		RuntimeMax: p.RuntimeMax, Start: p.Offset, Limit: p.Limit, Dir: p.Dir,
	}
	switch p.Kind {
	case "movie":
		q.Kind = scrape.KindMovie
	case "series":
		q.Kind = scrape.KindSeries
	default:
		q.Kind = scrape.KindAny
	}
	switch p.Watched {
	case "unwatched":
		q.PlayStatus = "unplayed"
	case "watched":
		q.PlayStatus = "played"
	}
	switch p.Sort {
	case "title":
		q.Sort = scrape.SortTitle
	case "year":
		q.Sort = scrape.SortYear
	case "rating":
		q.Sort = scrape.SortRating
	case "added":
		q.Sort = scrape.SortUpdated
	case "runtime":
		q.Sort = scrape.SortRuntime
	}
	return q
}

// ---- sources ----------------------------------------------------------------

func (h *handler) agentLocal(p agent.Params) ([]agent.Item, int, *agent.SourceState) {
	st := h.b.LocalLibrary()
	if st == nil {
		return nil, 0, &agent.SourceState{Code: "local_disabled", Error: "local library is disabled"}
	}
	items, total, err := st.ListItems(localQuery(p))
	if err != nil {
		return nil, 0, &agent.SourceState{Code: "upstream_failed", Error: err.Error()}
	}
	progress, _ := st.ProgressBatch(idsOf(items))
	out := make([]agent.Item, 0, len(items))
	for _, it := range items {
		out = append(out, localToAgent(it, progress[it.ID], p.Fields))
	}
	return out, total, nil
}

func (h *handler) agentEmby(ctx context.Context, p agent.Params) ([]agent.Item, int, *agent.SourceState) {
	lib := h.b.Library()
	if lib == nil {
		return nil, 0, &agent.SourceState{Code: "emby_not_connected", Error: "media server is not connected"}
	}
	iq := mediaserver.ItemQuery{
		Search: p.Search, Genre: p.Genre, Start: p.Offset, Limit: p.Limit,
		YearFrom: p.YearFrom, YearTo: p.YearTo, RatingMin: p.RatingMin,
	}
	switch p.Kind {
	case "movie":
		iq.Types = []string{"Movie"}
	case "series":
		iq.Types = []string{"Series"}
	default:
		iq.Types = []string{"Movie", "Series"}
	}
	switch p.Watched {
	case "unwatched":
		v := false
		iq.Played = &v
	case "watched":
		v := true
		iq.Played = &v
	}
	switch p.Sort {
	case "title":
		iq.SortBy = "SortName"
	case "year":
		iq.SortBy = "ProductionYear"
	case "rating":
		iq.SortBy = "CommunityRating"
	case "added":
		iq.SortBy = "DateCreated"
	default: // the server has no runtime sort; the merged list is re-sorted below
		iq.SortBy = "SortName"
	}
	if p.Dir == "asc" {
		iq.SortOrder = "Ascending"
	} else {
		iq.SortOrder = "Descending"
	}
	if p.Person != "" {
		people, err := lib.Persons(ctx, p.Person, 1)
		if err != nil {
			return nil, 0, &agent.SourceState{Code: "upstream_failed", Error: err.Error()}
		}
		if len(people) == 0 {
			return nil, 0, nil
		}
		iq.PersonID = people[0].ID
	}
	page, err := lib.Items(ctx, iq)
	if err != nil {
		code := "upstream_failed"
		if errors.Is(err, emby.ErrNoUser) {
			code = "emby_no_user"
		}
		return nil, 0, &agent.SourceState{Code: code, Error: err.Error()}
	}
	out := make([]agent.Item, 0, len(page.Items))
	for _, it := range page.Items {
		if p.RuntimeMax > 0 && it.RunTimeTicks > int64(p.RuntimeMax)*60*10_000_000 {
			continue // the server cannot filter by runtime
		}
		out = append(out, embyToAgent(it, p.Fields))
	}
	if p.RuntimeMax > 0 {
		return out, page.Total, &agent.SourceState{OK: true, Note: "runtime_max applied client-side"}
	}
	return out, page.Total, nil
}

func sortAgentItems(items []agent.Item, sortKey, dir string) {
	less := func(a, b agent.Item) bool {
		switch sortKey {
		case "title":
			return a.Title < b.Title
		case "year":
			return a.Year < b.Year
		case "runtime":
			return a.Runtime < b.Runtime
		case "added":
			return false // the DTO carries no added timestamp; keep source order
		default:
			return a.Rating < b.Rating
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if dir == "asc" {
			return less(items[i], items[j])
		}
		return less(items[j], items[i])
	})
}

// ---- handlers ---------------------------------------------------------------

func (h *handler) agentList(w http.ResponseWriter, r *http.Request, p agent.Params) {
	list := agent.List{
		Items: []agent.Item{}, Limit: p.Limit, Offset: p.Offset,
		Sources: map[string]agent.SourceState{},
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	total := 0
	if p.Source == "local" || p.Source == "all" {
		items, n, st := h.agentLocal(p)
		switch {
		case st != nil && !st.OK:
			list.Sources["local"] = *st
		case st != nil:
			list.Items = append(list.Items, items...)
			total += n
			list.Sources["local"] = *st
		default:
			list.Items = append(list.Items, items...)
			total += n
			list.Sources["local"] = agent.SourceState{OK: true}
		}
	}
	if p.Source == "emby" || p.Source == "all" {
		items, n, st := h.agentEmby(ctx, p)
		switch {
		case st != nil && !st.OK:
			list.Sources["emby"] = *st
		case st != nil:
			list.Items = append(list.Items, items...)
			total += n
			list.Sources["emby"] = *st
		default:
			list.Items = append(list.Items, items...)
			total += n
			list.Sources["emby"] = agent.SourceState{OK: true}
		}
	}
	list.Total = total
	sortAgentItems(list.Items, p.Sort, p.Dir)
	agent.CapList(&list, agent.MaxResponseBytes)
	writeJSON(w, http.StatusOK, list)
}

func (h *handler) agentCandidates(w http.ResponseWriter, r *http.Request) {
	p, ok := h.agentParams(w, r, "unwatched")
	if !ok {
		return
	}
	h.agentList(w, r, p)
}

func (h *handler) agentSearch(w http.ResponseWriter, r *http.Request) {
	p, ok := h.agentParams(w, r, "all")
	if !ok {
		return
	}
	if p.Search == "" && p.Person == "" {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", "search or person is required")
		return
	}
	h.agentList(w, r, p)
}

func (h *handler) agentItem(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	source, id := q.Get("source"), strings.TrimSpace(q.Get("id"))
	if (source != "local" && source != "emby") || id == "" {
		writeAgentErr(w, http.StatusBadRequest, "bad_request", `source must be "local" or "emby" and id is required`)
		return
	}
	switch source {
	case "local":
		st := h.b.LocalLibrary()
		if st == nil {
			writeAgentErr(w, http.StatusServiceUnavailable, "local_disabled", "local library is disabled")
			return
		}
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			writeAgentErr(w, http.StatusBadRequest, "bad_request", "id must be a number for source=local")
			return
		}
		it, err := st.GetItem(n)
		if err != nil || it == nil {
			writeAgentErr(w, http.StatusNotFound, "not_found", "no such item")
			return
		}
		pos, dur, ok := st.Progress(it.ID)
		w2 := scrape.WatchInfo{}
		if ok {
			w2 = scrape.WatchInfo{Position: pos, Duration: dur}
		}
		writeJSON(w, http.StatusOK, localToAgent(*it, w2, "full"))
	case "emby":
		lib := h.b.Library()
		if lib == nil {
			writeAgentErr(w, http.StatusServiceUnavailable, "emby_not_connected", "media server is not connected")
			return
		}
		it, err := lib.Item(r.Context(), id)
		if err != nil || it == nil {
			writeAgentErr(w, http.StatusNotFound, "not_found", "no such item")
			return
		}
		writeJSON(w, http.StatusOK, embyToAgent(*it, "full"))
	}
}

func (h *handler) agentNowPlaying(w http.ResponseWriter, r *http.Request) {
	var np *playback.NowPlaying
	source := ""
	if pl := h.b.Player(); pl != nil {
		if cast := pl.NowPlaying(); cast != nil {
			np, source = cast, "emby"
		}
	}
	if np == nil {
		if local := h.b.LocalNowPlaying(); local != nil {
			np, source = local, "local"
		}
	}
	if np == nil {
		writeJSON(w, http.StatusOK, agent.NowPlaying{})
		return
	}
	writeJSON(w, http.StatusOK, agent.NowPlaying{
		Playing: true, Source: source, ID: np.ItemID, Title: np.Title,
		Position: np.Position, Duration: np.Duration, Paused: np.Paused, Player: np.Player,
	})
}

type agentSourceOverview struct {
	OK    bool   `json:"ok"`
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
}

type agentLocalOverview struct {
	agentSourceOverview
	Counts map[string]int      `json:"counts,omitempty"`
	Genres []scrape.GenreCount `json:"genres,omitempty"`
}

type agentView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"collection_type,omitempty"`
}

type agentEmbyOverview struct {
	agentSourceOverview
	Views []agentView `json:"views,omitempty"`
}

type agentTraktOverview struct {
	Configured bool `json:"configured"`
	Connected  bool `json:"connected"`
}

type agentOverview struct {
	Local           agentLocalOverview `json:"local"`
	Emby            agentEmbyOverview  `json:"emby"`
	Trakt           agentTraktOverview `json:"trakt"`
	PlaybackControl string             `json:"playback_control"`
}

func (h *handler) agentOverview(w http.ResponseWriter, r *http.Request) {
	out := agentOverview{PlaybackControl: "disabled"}
	if h.b.AgentPlaybackEnabled() {
		out.PlaybackControl = "enabled"
	}
	if st := h.b.LocalLibrary(); st != nil {
		out.Local.OK = true
		if counts, err := st.Counts(0); err == nil {
			out.Local.Counts = map[string]int{}
			for k, v := range counts {
				out.Local.Counts[string(k)] = v
			}
		}
		if genres, err := st.GenreCounts(0); err == nil {
			out.Local.Genres = genres
		}
	} else {
		out.Local.Code, out.Local.Error = "local_disabled", "local library is disabled"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if lib := h.b.Library(); lib != nil {
		views, err := lib.Views(ctx)
		if err != nil {
			out.Emby.Code, out.Emby.Error = "upstream_failed", err.Error()
		} else {
			out.Emby.OK = true
			for _, v := range views {
				out.Emby.Views = append(out.Emby.Views, agentView{ID: v.ID, Name: v.Name, Type: v.CollectionType})
			}
		}
	} else {
		out.Emby.Code, out.Emby.Error = "emby_not_connected", "media server is not connected"
	}
	ts := h.b.TraktStatus()
	out.Trakt = agentTraktOverview{Configured: ts.Configured, Connected: ts.Connected}
	writeJSON(w, http.StatusOK, out)
}
```

- [ ] **Step 5: 挂路由**

`internal/ui/server.go` 的 `routes()` 里，在 `h.traktRoutes(mux)` 之后加：

```go
	h.agentRoutes(mux)
```

- [ ] **Step 6: 运行测试确认通过**

Run: `go build ./... && go test ./internal/ui -run TestAgent -v`
Expected: PASS

- [ ] **Step 7: 提交**

```bash
git add internal/ui/agent.go internal/ui/agent_test.go internal/ui/server.go internal/ui/server_test.go
git commit -m "feat(agent): add read-only agent endpoints"
```

<!-- PLAN-CHUNK-MARKER -->

