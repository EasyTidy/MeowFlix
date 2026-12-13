package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPHandler(t *testing.T) {
	caller := &fakeCaller{text: `{"ok":true}`}
	h := HTTPHandler(NewCore(caller))
	srv := httptest.NewServer(h)
	defer srv.Close()

	post := func(body, accept string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(body))
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// Valid request + Accept -> 200 JSON.
	resp := post(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, "application/json, text/event-stream")
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("ping: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp.Body.Close()

	// Notification -> 202 no body.
	resp = post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, "application/json, text/event-stream")
	if resp.StatusCode != 202 {
		t.Fatalf("notification: %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Missing Accept -> 400; wrong Accept -> 400.
	resp = post(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, "")
	if resp.StatusCode != 400 {
		t.Fatalf("missing accept: %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = post(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, "text/html")
	if resp.StatusCode != 400 {
		t.Fatalf("bad accept: %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestHTTPHandlerGetAndVersion(t *testing.T) {
	h := HTTPHandler(NewCore(&fakeCaller{}))
	srv := httptest.NewServer(h)
	defer srv.Close()

	// GET -> 405.
	resp, err := http.Get(srv.URL + "/mcp")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 405 {
		t.Fatalf("GET: %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Unsupported MCP-Protocol-Version -> 400.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("MCP-Protocol-Version", "1999-01-01")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 400 {
		t.Fatalf("bad version: %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Mcp-Session-Id is ignored: no such header in response.
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mcp-Session-Id", "abc")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("Mcp-Session-Id") != "" {
		t.Fatalf("unexpected session id: %q", resp.Header.Get("Mcp-Session-Id"))
	}
	resp.Body.Close()
}
