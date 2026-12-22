package main

// `meowflix lib` queries a running daemon's agent API. It never starts a
// daemon of its own, and prints stable JSON by default for AI clients.

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/EasyTidy/MeowFlix/internal/agentclient"
	"github.com/EasyTidy/MeowFlix/internal/i18n"
)

func writeLibError(w io.Writer, err error) int {
	code := "internal"
	message := err.Error()
	if e, ok := err.(*agentclient.Error); ok {
		code = e.Code
		message = e.Message
		if message == "" {
			message = code
		}
	}
	raw, _ := json.Marshal(map[string]string{"error": message, "code": code})
	fmt.Fprintln(w, string(raw))
	return agentclient.CodeExit(code)
}

func libClient(configPath, remote, token string) (*agentclient.Client, error) {
	if remote != "" {
		if token == "" {
			token = os.Getenv("MEOWFLIX_AGENT_TOKEN")
		}
		return agentclient.NewRemote(remote, token), nil
	}
	if remote = os.Getenv("MEOWFLIX_AGENT_URL"); remote != "" {
		if token == "" {
			token = os.Getenv("MEOWFLIX_AGENT_TOKEN")
		}
		return agentclient.NewRemote(remote, token), nil
	}
	return agentclient.New(configPath)
}

// gateLocalCLI refuses to serve a local CLI call while agent.skills.enabled is
// off, with a message that tells the AI to confirm with the user and how to
// enable it.
func gateLocalCLI(c *agentclient.Client) error {
	enabled, err := c.SkillsEnabled(context.Background())
	if err != nil {
		return err
	}
	if enabled {
		return nil
	}
	link := strings.TrimRight(c.Base(), "/") + "/open-settings/agent"
	return &agentclient.Error{
		Code:    "skills_disabled",
		Message: i18n.T(i18n.Default(), i18n.KeyAgentSkillsDisabled, link),
	}
}

func printLib(raw []byte, table bool) error {
	if !table {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, raw, "", "  "); err != nil {
			return err
		}
		fmt.Println(pretty.String())
		return nil
	}
	var doc struct {
		Items []struct {
			Source string  `json:"source"`
			Title  string  `json:"title"`
			Year   int     `json:"year"`
			Rating float64 `json:"rating"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Items) == 0 {
		fmt.Println(strings.TrimSpace(string(raw)))
		return nil
	}
	for _, it := range doc.Items {
		fmt.Printf("%-5s  %4d  %4.1f  %s\n", it.Source, it.Year, it.Rating, it.Title)
	}
	return nil
}

// libOptions is one parsed `meowflix lib` invocation. Every flag is declared
// once, in newLibOptions, so a duplicated name fails a unit test instead of
// panicking when the CLI runs.
type libOptions struct {
	fs *flag.FlagSet

	configPath, remote, token string
	table                     bool
	source, kind, genre       string
	watched, sortKey, dir     string
	fromYear, toYear          int
	ratingMin                 float64
	runtimeMax                int
	limit, offset, page       int
	fresh, fromStart, replace bool
	person                    bool
	id                        string
	target                    string
	position                  float64
}

func newLibOptions() *libOptions {
	fs := flag.NewFlagSet("lib", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o := &libOptions{fs: fs}
	fs.StringVar(&o.configPath, "config", "meowflix.yaml", "config file used to find the running daemon")
	fs.StringVar(&o.remote, "remote", "", "remote agent base URL")
	fs.StringVar(&o.token, "token", "", "remote agent token")
	fs.BoolVar(&o.table, "table", false, "human-readable table output")
	fs.Bool("json", true, "JSON output (default)") // accepted for symmetry; output is JSON unless --table
	fs.StringVar(&o.source, "source", "all", "local | emby | all")
	fs.StringVar(&o.kind, "kind", "any", "movie | series | any")
	fs.StringVar(&o.genre, "genre", "", "genre name")
	fs.BoolVar(&o.person, "person", false, "treat the search query as a person name")
	fs.IntVar(&o.fromYear, "year-from", 0, "earliest year")
	fs.IntVar(&o.toYear, "year-to", 0, "latest year")
	fs.Float64Var(&o.ratingMin, "rating-min", 0, "minimum rating")
	fs.IntVar(&o.runtimeMax, "runtime-max", 0, "maximum runtime in minutes")
	fs.StringVar(&o.watched, "watched", "", "unwatched | watched | all")
	fs.StringVar(&o.sortKey, "sort", "rating", "title | year | rating | added | runtime")
	fs.StringVar(&o.dir, "dir", "desc", "asc | desc")
	fs.IntVar(&o.limit, "limit", 0, "page size (1-50)")
	fs.IntVar(&o.offset, "offset", 0, "page offset")
	fs.IntVar(&o.page, "page", 0, "Trakt history page")
	fs.BoolVar(&o.fresh, "fresh", false, "bypass the Trakt read cache")
	fs.BoolVar(&o.fromStart, "from-start", false, "start playback from the beginning")
	fs.BoolVar(&o.replace, "replace", false, "replace the current playback")
	fs.StringVar(&o.id, "id", "", "library item id")
	fs.StringVar(&o.target, "target", "server", "playback target: server | device")
	fs.Float64Var(&o.position, "position", 0, "seek target in seconds")
	return o
}

// parse accepts flags before or after the subcommand and the query words.
// flag.Parse stops at the first non-flag word, so `lib search "Heat" --limit 5`
// needs to be scanned in rounds: every round consumes the flags up to the next
// positional word, which is then kept as the command or part of the query.
func (o *libOptions) parse(args []string) (cmd string, tail []string, err error) {
	cur := args
	for len(cur) > 0 {
		if err := o.fs.Parse(cur); err != nil {
			return "", nil, err
		}
		rest := o.fs.Args()
		if len(rest) == 0 {
			break
		}
		if cmd == "" {
			cmd = rest[0]
		} else {
			tail = append(tail, rest[0])
		}
		cur = rest[1:]
	}
	return cmd, tail, nil
}

func runLib(args []string) int {
	o := newLibOptions()
	cmd, tail, err := o.parse(args)
	if err != nil {
		return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: err.Error()})
	}
	if cmd == "" {
		return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "usage: meowflix lib <overview|search|candidates|taste|history|item|now-playing|play|control>"})
	}
	c, err := libClient(o.configPath, o.remote, o.token)
	if err != nil {
		return writeLibError(os.Stderr, err)
	}
	// Local CLI access is gated by the daemon's "Enable AI features" switch;
	// remote clients go through the LAN listener, which has its own switch.
	if o.remote == "" && os.Getenv("MEOWFLIX_AGENT_URL") == "" {
		if err := gateLocalCLI(c); err != nil {
			return writeLibError(os.Stderr, err)
		}
	}
	q := url.Values{}
	add := func(key, value string) {
		if value != "" {
			q.Set(key, value)
		}
	}
	add("source", o.source)
	add("kind", o.kind)
	add("genre", o.genre)
	add("watched", o.watched)
	add("sort", o.sortKey)
	add("dir", o.dir)
	if o.fromYear > 0 {
		add("year_from", strconv.Itoa(o.fromYear))
	}
	if o.toYear > 0 {
		add("year_to", strconv.Itoa(o.toYear))
	}
	if o.ratingMin > 0 {
		add("rating_min", strconv.FormatFloat(o.ratingMin, 'f', -1, 64))
	}
	if o.runtimeMax > 0 {
		add("runtime_max", strconv.Itoa(o.runtimeMax))
	}
	if o.limit > 0 {
		add("limit", strconv.Itoa(o.limit))
	}
	if o.offset > 0 {
		add("offset", strconv.Itoa(o.offset))
	}
	if o.page > 0 {
		add("page", strconv.Itoa(o.page))
	}
	if o.fresh {
		q.Set("fresh", "true")
	}
	var endpoint string
	var body any
	switch cmd {
	case "overview":
		endpoint = "api/agent/overview"
	case "search":
		if len(tail) == 0 {
			return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "search requires a query"})
		}
		if o.person {
			add("person", strings.Join(tail, " "))
		} else {
			add("search", strings.Join(tail, " "))
		}
		endpoint = "api/agent/search"
	case "candidates":
		endpoint = "api/agent/candidates"
	case "taste":
		endpoint = "api/agent/taste"
	case "history":
		endpoint = "api/agent/history"
	case "item":
		if o.id == "" || (o.source != "local" && o.source != "emby") {
			return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "item requires --id and --source local|emby"})
		}
		add("id", o.id)
		endpoint = "api/agent/item"
	case "now-playing":
		endpoint = "api/agent/now_playing"
	case "play":
		if o.target != "server" && o.target != "device" {
			return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: `--target must be "server" or "device"`})
		}
		if o.id == "" || (o.source != "local" && o.source != "emby") {
			return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "play requires --id and --source local|emby"})
		}
		endpoint = "api/agent/play"
		body = map[string]any{"source": o.source, "id": o.id, "target": o.target, "from_start": o.fromStart, "replace": o.replace}
	case "control":
		if len(tail) == 0 {
			return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "control requires pause|resume|play-pause|stop|seek"})
		}
		endpoint = "api/agent/playback"
		body = map[string]any{"command": strings.ReplaceAll(tail[0], "-", "_"), "position": o.position}
	default:
		return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "unknown lib command " + cmd})
	}
	var raw []byte
	if body != nil {
		raw, err = c.Post(context.Background(), endpoint, body)
	} else {
		raw, err = c.Get(context.Background(), endpoint, q)
	}
	if err != nil {
		return writeLibError(os.Stderr, err)
	}
	if err := printLib(raw, o.table); err != nil {
		return writeLibError(os.Stderr, err)
	}
	return 0
}
