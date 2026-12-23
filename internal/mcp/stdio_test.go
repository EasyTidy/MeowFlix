package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// fakeCaller returns canned results for tool calls.
type fakeCaller struct {
	text string
	err  error
	last string
}

func (c *fakeCaller) Call(_ context.Context, name string, _ map[string]any) (string, error) {
	c.last = name
	if c.err != nil {
		return "", c.err
	}
	return c.text, nil
}

// rpc sends one JSON-RPC line to ServeStdio and returns the response lines.
func rpc(t *testing.T, caller ToolCaller, in string) []string {
	t.Helper()
	var out, log bytes.Buffer
	if err := ServeStdio(context.Background(), strings.NewReader(in), &out, &log, NewCore(caller)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "banner") || log.Len() > 0 {
		t.Fatalf("stdout polluted: %q log: %q", out.String(), log.String())
	}
	lines := []string{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestStdioInitialize(t *testing.T) {
	lines := rpc(t, &fakeCaller{}, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`+"\n")
	if len(lines) != 1 {
		t.Fatalf("responses = %v", lines)
	}
	var resp struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(lines[0]), &resp)
	if resp.Result.ProtocolVersion != "2025-06-18" {
		t.Fatalf("protocolVersion = %q", resp.Result.ProtocolVersion)
	}
}

func TestStdioInitializeBadVersion(t *testing.T) {
	lines := rpc(t, &fakeCaller{}, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`+"\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"error"`) {
		t.Fatalf("bad version responses = %v", lines)
	}
}

func TestStdioToolsList(t *testing.T) {
	lines := rpc(t, &fakeCaller{}, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n")
	if len(lines) != 1 {
		t.Fatalf("responses = %v", lines)
	}
	var resp struct {
		Result struct {
			Tools []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				InputSchema json.RawMessage `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(lines[0]), &resp)
	want := []string{"library_overview", "search_titles", "list_candidates", "taste_profile", "watch_history", "item_detail", "now_playing", "list_play_targets", "play_item", "playback_control", "add_external_watch", "list_external_watches", "update_external_watch", "remove_external_watch"}
	if len(resp.Result.Tools) != len(want) {
		t.Fatalf("tools = %d, want %d", len(resp.Result.Tools), len(want))
	}
	for i, tool := range resp.Result.Tools {
		if tool.Name != want[i] || tool.Description == "" || len(tool.InputSchema) == 0 {
			t.Fatalf("tool %d = %+v", i, tool)
		}
	}
}

func TestStdioToolsCall(t *testing.T) {
	caller := &fakeCaller{text: `{"playing":false}`}
	lines := rpc(t, caller, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"now_playing","arguments":{}}}`+"\n")
	var resp struct {
		Result struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(lines[0]), &resp)
	if len(resp.Result.Content) != 1 || resp.Result.Content[0].Type != "text" || resp.Result.Content[0].Text != caller.text || resp.Result.IsError {
		t.Fatalf("call result = %+v", resp.Result)
	}
}

func TestStdioToolsCallError(t *testing.T) {
	caller := &fakeCaller{err: errors.New("playback_disabled: turn it on in settings")}
	lines := rpc(t, caller, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"play_item","arguments":{}}}`+"\n")
	var resp struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(lines[0]), &resp)
	if !resp.Result.IsError || len(resp.Result.Content) == 0 || !strings.Contains(resp.Result.Content[0].Text, "playback_disabled") {
		t.Fatalf("error call result = %+v", resp.Result)
	}
}

func TestStdioNotificationAndParseError(t *testing.T) {
	// A notification produces no response; a bad request produces a JSON-RPC error.
	lines := rpc(t, &fakeCaller{}, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	if len(lines) != 0 {
		t.Fatalf("notification responses = %v", lines)
	}
	lines = rpc(t, &fakeCaller{}, `not-json`+"\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"error"`) {
		t.Fatalf("parse error responses = %v", lines)
	}
}

func TestStdioPingUnknownMethod(t *testing.T) {
	lines := rpc(t, &fakeCaller{}, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"result"`) {
		t.Fatalf("ping = %v", lines)
	}
	lines = rpc(t, &fakeCaller{}, `{"jsonrpc":"2.0","id":2,"method":"no/such"}`+"\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "-32601") {
		t.Fatalf("unknown method = %v", lines)
	}
}
