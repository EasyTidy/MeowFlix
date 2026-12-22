package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestToolsPlayTargetsSchema(t *testing.T) {
	tools := Tools()
	if len(tools) != 10 {
		t.Fatalf("tools = %d, want 10", len(tools))
	}
	byName := map[string]Tool{}
	for _, tool := range tools {
		byName[tool.Name] = tool
	}

	targets, ok := byName["list_play_targets"]
	if !ok {
		t.Fatal("missing list_play_targets tool")
	}
	if !strings.HasPrefix(targets.Description, "Read-only.") {
		t.Fatalf("list_play_targets should be read-only: %q", targets.Description)
	}
	assertNoArgSchema(t, targets)

	var play struct {
		Properties map[string]struct {
			Type    string   `json:"type"`
			Enum    []string `json:"enum"`
			Default any      `json:"default"`
		} `json:"properties"`
		Required             []string `json:"required"`
		AdditionalProperties *bool    `json:"additionalProperties"`
	}
	playTool, ok := byName["play_item"]
	if !ok {
		t.Fatal("missing play_item tool")
	}
	if err := json.Unmarshal(playTool.InputSchema, &play); err != nil {
		t.Fatalf("play_item schema: %v", err)
	}
	if play.AdditionalProperties == nil || *play.AdditionalProperties {
		t.Fatalf("play_item must forbid additional properties: %s", playTool.InputSchema)
	}
	target, ok := play.Properties["target"]
	if !ok || target.Type != "string" || strings.Join(target.Enum, ",") != "server,device" {
		t.Fatalf("play_item target schema = %+v", target)
	}
	if target.Default != "server" {
		t.Fatalf("play_item target default = %v, want server", target.Default)
	}
	for _, name := range []string{"source", "id", "from_start", "replace"} {
		if _, ok := play.Properties[name]; !ok {
			t.Fatalf("play_item missing property %q", name)
		}
	}
	if strings.Join(play.Required, ",") != "source,id" {
		t.Fatalf("play_item required = %v", play.Required)
	}
	desc := strings.ToLower(playTool.Description)
	for _, want := range []string{"device", "direct-play", "now_playing", "local", "url"} {
		if !strings.Contains(desc, want) {
			t.Fatalf("play_item description should mention %q: %s", want, playTool.Description)
		}
	}
}

func assertNoArgSchema(t *testing.T, tool Tool) {
	t.Helper()
	var s struct {
		Type                 string                     `json:"type"`
		Properties           map[string]json.RawMessage `json:"properties"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	if err := json.Unmarshal(tool.InputSchema, &s); err != nil {
		t.Fatalf("%s schema: %v", tool.Name, err)
	}
	if s.Type != "object" || len(s.Properties) != 0 || s.AdditionalProperties == nil || *s.AdditionalProperties {
		t.Fatalf("%s should take no arguments: %s", tool.Name, tool.InputSchema)
	}
}
