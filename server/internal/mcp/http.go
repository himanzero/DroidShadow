package mcp

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
)

type inProcessTransport struct {
	handler http.Handler
}

func (t inProcessTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.RemoteAddr = "127.0.0.1:0"
	if clone.Host == "" {
		clone.Host = "127.0.0.1"
	}
	clone.RequestURI = clone.URL.RequestURI()
	rec := httptest.NewRecorder()
	t.handler.ServeHTTP(rec, clone)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

// NewInProcessClient creates a DaemonClient that dispatches API calls directly
// to an in-process http.Handler without opening loopback TCP sockets.
func NewInProcessClient(handler http.Handler, authToken string) *DaemonClient {
	c := NewDaemonClient(ClientOptions{
		ServerAddr: "http://127.0.0.1",
		AuthToken:  authToken,
		HTTPClient: &http.Client{Transport: inProcessTransport{handler: handler}},
	})
	c.baseURL = "http://127.0.0.1"
	return c
}

// NewHTTPHandler exposes srv as a loopback-only MCP Streamable HTTP endpoint (/mcp)
// protected against non-loopback access, DNS rebinding (Host check), and browser CSRF (Origin check).
func NewHTTPHandler(srv *Server, authToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil || !isLoopbackRemoteAddr(r.RemoteAddr) {
			writeHTTPError(w, http.StatusForbidden, "MCP HTTP endpoint is restricted to localhost")
			return
		}
		if !isLoopbackHostHeader(r.Host) {
			writeHTTPError(w, http.StatusForbidden, "invalid Host header for localhost MCP endpoint")
			return
		}
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !isLoopbackOrigin(origin) {
			writeHTTPError(w, http.StatusForbidden, "cross-origin MCP requests are forbidden")
			return
		}
		if authToken != "" {
			const prefix = "Bearer "
			auth := r.Header.Get("Authorization")
			if !strings.HasPrefix(auth, prefix) {
				writeHTTPError(w, http.StatusUnauthorized, "missing or invalid bearer token")
				return
			}
			provided := strings.TrimPrefix(auth, prefix)
			if subtle.ConstantTimeCompare([]byte(provided), []byte(authToken)) != 1 {
				writeHTTPError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
		}

		switch r.Method {
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
			return
		case http.MethodPost:
			// Handled below.
		default:
			w.Header().Set("Allow", "POST, DELETE")
			writeHTTPError(w, http.StatusMethodNotAllowed, "method not allowed; send JSON-RPC 2.0 via POST /mcp")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxRPCMessageBytes)
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			writeHTTPError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("read request body: %v", err))
			return
		}
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			writeRPCJSON(w, http.StatusBadRequest, rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "empty JSON-RPC body"},
			})
			return
		}

		var req rpcRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeRPCJSON(w, http.StatusBadRequest, rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: fmt.Sprintf("parse error: %v", err)},
			})
			return
		}

		// JSON-RPC notifications omit "id" and receive 202 Accepted with empty body per Streamable HTTP spec.
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}

		resp := srv.handleRequest(r.Context(), req)
		w.Header().Set("MCP-Protocol-Version", defaultProtocolVersion)
		writeRPCJSON(w, http.StatusOK, resp)
	})
}

func writeRPCJSON(w http.ResponseWriter, status int, resp rpcResponse) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func writeHTTPError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func isLoopbackHostname(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "" || h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func isLoopbackHostHeader(hostHeader string) bool {
	h := strings.TrimSpace(hostHeader)
	if h == "" {
		return true
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		return isLoopbackHostname(host)
	}
	return isLoopbackHostname(h)
}

func isLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return isLoopbackHostname(u.Hostname())
}
