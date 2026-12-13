// Package mcp implements a minimal, dependency-free MCP (Model Context
// Protocol) server shared by the stdio and streamable-HTTP transports. Only
// the JSON-RPC 2.0 core and the tool registry live here; transport adapters
// call Core.Handle and write whatever it returns.
package mcp

import (
	"context"
	"encoding/json"
)

// JSON-RPC error codes used by this server.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// ToolCaller dispatches a tool name + arguments to the agent API. It is
// implemented by internal/agentclient so MCP never depends on net/http.
type ToolCaller interface {
	Call(ctx context.Context, name string, args map[string]any) (string, error)
}

// RPCError is a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Response is a JSON-RPC 2.0 response. ID is a raw message so string and
// numeric IDs round-trip unchanged.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// Core handles one JSON-RPC message at a time. It holds no per-client state:
// initialize is acknowledged but no session is allocated.
type Core struct {
	caller ToolCaller
}

// NewCore builds a Core backed by caller.
func NewCore(caller ToolCaller) *Core { return &Core{caller: caller} }

// supportedVersions are the MCP protocol revisions this server negotiates.
var supportedVersions = map[string]bool{
	"2024-11-05": true,
	"2025-06-18": true,
	"2025-11-25": true,
}

// request is the minimal shape needed to classify an incoming message.
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (r request) isNotification() bool { return len(r.ID) == 0 }

func idOrNull(id json.RawMessage) json.RawMessage {
	if len(id) == 0 {
		return json.RawMessage("null")
	}
	return id
}

func errorResponse(id json.RawMessage, code int, msg string) []byte {
	raw, _ := json.Marshal(Response{JSONRPC: "2.0", ID: idOrNull(id), Error: &RPCError{Code: code, Message: msg}})
	return raw
}

func resultResponse(id json.RawMessage, result any) []byte {
	raw, _ := json.Marshal(Response{JSONRPC: "2.0", ID: idOrNull(id), Result: result})
	return raw
}

// Handle parses and dispatches one raw JSON-RPC message. The boolean result
// is false when nothing should be written (notifications / responses).
func (c *Core) Handle(ctx context.Context, raw []byte) ([]byte, bool) {
	var req request
	if err := json.Unmarshal(raw, &req); err != nil {
		return errorResponse(nil, codeParseError, "parse error"), true
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return errorResponse(idOrNull(req.ID), codeInvalidRequest, "invalid request"), true
	}
	// A response to a server-initiated request has no method; nothing to do.
	// (Caught above as invalid request; kept explicit for future use.)

	switch req.Method {
	case "initialize":
		return c.initialize(req)
	case "notifications/initialized":
		return nil, false
	case "ping":
		if req.isNotification() {
			return nil, false
		}
		return resultResponse(req.ID, map[string]any{}), true
	case "tools/list":
		if req.isNotification() {
			return nil, false
		}
		return resultResponse(req.ID, map[string]any{"tools": Tools()}), true
	case "tools/call":
		return c.toolsCall(ctx, req)
	default:
		if req.isNotification() {
			return nil, false
		}
		return errorResponse(req.ID, codeMethodNotFound, "method not found"), true
	}
}

func (c *Core) initialize(req request) ([]byte, bool) {
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(req.Params) > 0 {
		_ = json.Unmarshal(req.Params, &params)
	}
	version := params.ProtocolVersion
	if version == "" {
		version = "2025-03-26"
	}
	if !supportedVersions[version] {
		return errorResponse(req.ID, codeInvalidParams, "unsupported protocol version: "+version), true
	}
	if req.isNotification() {
		return nil, false
	}
	result := map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": "meowflix", "version": "1.0.0"},
	}
	return resultResponse(req.ID, result), true
}

func (c *Core) toolsCall(ctx context.Context, req request) ([]byte, bool) {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
		if req.isNotification() {
			return nil, false
		}
		return errorResponse(req.ID, codeInvalidParams, "invalid tool call"), true
	}
	result := map[string]any{"content": []any{}}
	if c.caller == nil {
		result["content"] = []any{map[string]any{"type": "text", "text": "internal: no tool caller"}}
		result["isError"] = true
	} else if text, err := c.caller.Call(ctx, params.Name, params.Arguments); err != nil {
		result["content"] = []any{map[string]any{"type": "text", "text": err.Error()}}
		result["isError"] = true
	} else {
		result["content"] = []any{map[string]any{"type": "text", "text": text}}
	}
	if req.isNotification() {
		return nil, false
	}
	return resultResponse(req.ID, result), true
}
