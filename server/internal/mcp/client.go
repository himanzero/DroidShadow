// Package mcp implements a pure-Go Model Context Protocol (MCP) stdio server
// that bridges local AI agents to a running DroidShadow loopback daemon under
// strict L0-L3 privacy and safety guardrails.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"droidshadow/server/internal/api"
	"droidshadow/server/internal/launcher"
)

// APIError represents an HTTP error returned by the local DroidShadow daemon.
type APIError struct {
	Status  int            `json:"status"`
	Code    string         `json:"code,omitempty"`
	Message string         `json:"error"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s (%s, HTTP %d)", e.Message, e.Code, e.Status)
	}
	return fmt.Sprintf("%s (HTTP %d)", e.Message, e.Status)
}

// DaemonClient talks to a running DroidShadow loopback HTTP v1 server.
type DaemonClient struct {
	explicitAddr string
	runtimePath  string
	authToken    string
	httpClient   *http.Client

	mu      sync.Mutex
	baseURL string
}

// ClientOptions configures DaemonClient.
type ClientOptions struct {
	ServerAddr  string
	RuntimePath string
	AuthToken   string
	HTTPClient  *http.Client
}

// NewDaemonClient constructs a DaemonClient that auto-discovers the active loopback server.
func NewDaemonClient(opts ClientOptions) *DaemonClient {
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	return &DaemonClient{
		explicitAddr: strings.TrimSpace(opts.ServerAddr),
		runtimePath:  strings.TrimSpace(opts.RuntimePath),
		authToken:    strings.TrimSpace(opts.AuthToken),
		httpClient:   hc,
	}
}

// ResolveBaseURL returns the cached healthy server URL or discovers a running instance.
func (c *DaemonClient) ResolveBaseURL(forceRefresh bool) (string, error) {
	c.mu.Lock()
	cached := c.baseURL
	c.mu.Unlock()

	if cached != "" && !forceRefresh {
		return cached, nil
	}

	found, err := launcher.DiscoverRunningServer(c.explicitAddr, c.runtimePath, 5*time.Second)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.baseURL = found
	c.mu.Unlock()
	return found, nil
}

// DoJSON issues a JSON HTTP request to path on the local DroidShadow server.
func (c *DaemonClient) DoJSON(ctx context.Context, method, path string, reqBody any, out any) error {
	base, err := c.ResolveBaseURL(false)
	if err != nil {
		return err
	}

	err = c.doJSONOnce(ctx, base, method, path, reqBody, out)
	if err != nil && isTransportFailure(err) {
		// Re-discover once in case desktop app restarted on a different fallback port.
		if refreshed, dErr := c.ResolveBaseURL(true); dErr == nil && refreshed != base {
			return c.doJSONOnce(ctx, refreshed, method, path, reqBody, out)
		}
	}
	return err
}

func isTransportFailure(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return false
	}
	return !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

func (c *DaemonClient) doJSONOnce(ctx context.Context, base, method, path string, reqBody any, out any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, base+path, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.authToken)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if err != nil {
		return err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var parsed struct {
			Error   string         `json:"error"`
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		}
		_ = json.Unmarshal(rawResp, &parsed)
		msg := strings.TrimSpace(parsed.Error)
		if msg == "" {
			msg = strings.TrimSpace(string(rawResp))
		}
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &APIError{
			Status:  resp.StatusCode,
			Code:    parsed.Code,
			Message: msg,
			Details: parsed.Details,
		}
	}

	if out != nil && len(bytes.TrimSpace(rawResp)) > 0 {
		if err := json.Unmarshal(rawResp, out); err != nil {
			return fmt.Errorf("decode response from %s: %w", path, err)
		}
	}
	return nil
}

// FetchPolicy reads the current desktop AgentPolicy from GET /api/v1/agent/policy.
func (c *DaemonClient) FetchPolicy(ctx context.Context) (api.AgentPolicy, error) {
	var resp struct {
		Policy api.AgentPolicy `json:"policy"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, "/api/v1/agent/policy", nil, &resp); err != nil {
		return api.AgentPolicy{}, err
	}
	return resp.Policy, nil
}
