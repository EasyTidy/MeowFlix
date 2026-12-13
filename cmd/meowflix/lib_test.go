package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/EasyTidy/MeowFlix/internal/agentclient"
)

func TestLibErrorJSONOnStderr(t *testing.T) {
	var buf bytes.Buffer
	err := &agentclient.Error{Code: "playback_busy", Message: "something is playing", Status: 409}
	code := writeLibError(&buf, err)
	if code != 3 {
		t.Fatalf("exit = %d, want 3", code)
	}
	if !strings.Contains(buf.String(), `"code":"playback_busy"`) || !strings.Contains(buf.String(), "something is playing") {
		t.Fatalf("stderr = %s", buf.String())
	}
}
