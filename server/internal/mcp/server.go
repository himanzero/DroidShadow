package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
)

const (
	defaultProtocolVersion = "2025-03-26"
	serverName             = "droidshadow"
	serverVersion          = "0.3.0"
	maxRPCMessageBytes     = 10 * 1024 * 1024
)

var supportedProtocolVersions = map[string]bool{
	"2025-03-26": true,
	"2024-11-05": true,
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Server serves the Model Context Protocol (MCP) over newline-delimited JSON-RPC 2.0 stdio streams.
type Server struct {
	client *DaemonClient
	writeMu sync.Mutex
}

// NewServer constructs an MCP stdio server backed by client.
func NewServer(client *DaemonClient) *Server {
	return &Server{client: client}
}

// Serve processes incoming JSON-RPC 2.0 requests from in and writes responses to out until EOF or ctx cancellation.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), maxRPCMessageBytes)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = s.writeResponse(out, rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: fmt.Sprintf("parse error: %v", err)},
			})
			continue
		}

		// JSON-RPC notifications omit "id" and must not receive a response.
		if len(req.ID) == 0 {
			continue
		}

		resp := s.handleRequest(ctx, req)
		if err := s.writeResponse(out, resp); err != nil {
			return err
		}
	}

	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

func (s *Server) writeResponse(out io.Writer, resp rpcResponse) error {
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err = out.Write(data)
	return err
}

func (s *Server) handleRequest(ctx context.Context, req rpcRequest) rpcResponse {
	base := rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = decodeArgs(req.Params, &params)
		protoVer := defaultProtocolVersion
		if supportedProtocolVersions[params.ProtocolVersion] {
			protoVer = params.ProtocolVersion
		}
		base.Result = map[string]any{
			"protocolVersion": protoVer,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    serverName,
				"version": serverVersion,
			},
			"instructions": "DroidShadow local encrypted Android backup server. Start with droidshadow_status to check whether the vault is unlocked and which L0/L1/L2 permission tiers are enabled. Never ask the user for their vault passphrase in chat; if vault_locked is returned, ask them to unlock DroidShadow directly in the desktop app.",
		}
		return base

	case "ping":
		base.Result = map[string]any{}
		return base

	case "tools/list":
		base.Result = map[string]any{
			"tools": toolDefinitions(),
		}
		return base

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := decodeArgs(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			base.Error = &rpcError{Code: -32602, Message: "invalid tools/call params: name is required"}
			return base
		}
		base.Result = s.callTool(ctx, params.Name, params.Arguments)
		return base

	case "resources/list":
		base.Result = map[string]any{
			"resources": resourceDefinitions(),
		}
		return base

	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := decodeArgs(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
			base.Error = &rpcError{Code: -32602, Message: "invalid resources/read params: uri is required"}
			return base
		}
		mimeType, text, err := s.readResource(ctx, params.URI)
		if err != nil {
			base.Error = &rpcError{Code: -32002, Message: err.Error()}
			return base
		}
		base.Result = map[string]any{
			"contents": []map[string]any{
				{
					"uri":      params.URI,
					"mimeType": mimeType,
					"text":     text,
				},
			},
		}
		return base

	default:
		base.Error = &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
		return base
	}
}
