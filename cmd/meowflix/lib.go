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

func runLib(args []string) int {
	fs := flag.NewFlagSet("lib", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", "meowflix.yaml", "config file used to find the running daemon")
	remote := fs.String("remote", "", "remote agent base URL")
	token := fs.String("token", "", "remote agent token")
	table := fs.Bool("table", false, "human-readable table output")
	_ = fs.Bool("json", true, "JSON output (default)")
	source := fs.String("source", "all", "local | emby | all")
	kind := fs.String("kind", "any", "movie | series | any")
	genre := fs.String("genre", "", "genre name")
	person := fs.String("person", "", "cast or crew name")
	personFlag := fs.Bool("person", false, "treat the search query as a person name")
	fromYear := fs.Int("year-from", 0, "earliest year")
	toYear := fs.Int("year-to", 0, "latest year")
	ratingMin := fs.Float64("rating-min", 0, "minimum rating")
	runtimeMax := fs.Int("runtime-max", 0, "maximum runtime in minutes")
	watched := fs.String("watched", "", "unwatched | watched | all")
	sortKey := fs.String("sort", "rating", "title | year | rating | added | runtime")
	dir := fs.String("dir", "desc", "asc | desc")
	limit := fs.Int("limit", 0, "page size (1-50)")
	offset := fs.Int("offset", 0, "page offset")
	page := fs.Int("page", 0, "Trakt history page")
	fresh := fs.Bool("fresh", false, "bypass the Trakt read cache")
	fromStart := fs.Bool("from-start", false, "start playback from the beginning")
	replace := fs.Bool("replace", false, "replace the current playback")
	id := fs.String("id", "", "library item id")
	position := fs.Float64("position", 0, "seek target in seconds")
	if err := fs.Parse(args); err != nil {
		return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: err.Error()})
	}
	rest := fs.Args()
	if len(rest) == 0 {
		return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "usage: meowflix lib <overview|search|candidates|taste|history|item|now-playing|play|control>"})
	}
	cmd, tail := rest[0], rest[1:]
	c, err := libClient(*configPath, *remote, *token)
	if err != nil {
		return writeLibError(os.Stderr, err)
	}
	q := url.Values{}
	add := func(key, value string) {
		if value != "" {
			q.Set(key, value)
		}
	}
	add("source", *source)
	add("kind", *kind)
	add("genre", *genre)
	add("person", *person)
	add("watched", *watched)
	add("sort", *sortKey)
	add("dir", *dir)
	if *fromYear > 0 {
		add("year_from", strconv.Itoa(*fromYear))
	}
	if *toYear > 0 {
		add("year_to", strconv.Itoa(*toYear))
	}
	if *ratingMin > 0 {
		add("rating_min", strconv.FormatFloat(*ratingMin, 'f', -1, 64))
	}
	if *runtimeMax > 0 {
		add("runtime_max", strconv.Itoa(*runtimeMax))
	}
	if *limit > 0 {
		add("limit", strconv.Itoa(*limit))
	}
	if *offset > 0 {
		add("offset", strconv.Itoa(*offset))
	}
	if *page > 0 {
		add("page", strconv.Itoa(*page))
	}
	if *fresh {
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
		if *personFlag {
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
		if *id == "" || (*source != "local" && *source != "emby") {
			return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "item requires --id and --source local|emby"})
		}
		add("id", *id)
		endpoint = "api/agent/item"
	case "now-playing":
		endpoint = "api/agent/now_playing"
	case "play":
		if *id == "" || (*source != "local" && *source != "emby") {
			return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "play requires --id and --source local|emby"})
		}
		endpoint = "api/agent/play"
		body = map[string]any{"source": *source, "id": *id, "from_start": *fromStart, "replace": *replace}
	case "control":
		if len(tail) == 0 {
			return writeLibError(os.Stderr, &agentclient.Error{Code: "bad_request", Message: "control requires pause|resume|play-pause|stop|seek"})
		}
		endpoint = "api/agent/playback"
		body = map[string]any{"command": strings.ReplaceAll(tail[0], "-", "_"), "position": *position}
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
	if err := printLib(raw, *table); err != nil {
		return writeLibError(os.Stderr, err)
	}
	return 0
}
