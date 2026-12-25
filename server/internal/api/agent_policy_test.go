package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAgentPolicyEndpoints(t *testing.T) {
	dataDir := t.TempDir()
	srv := NewServerWithOptions(nil, "", WithDataDir(dataDir))
	defer srv.Close()

	// 1. Default policy works even when vault is locked.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agent/policy", nil)
	req.RemoteAddr = "127.0.0.1:51234"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/agent/policy expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var getResp struct {
		Policy AgentPolicy `json:"policy"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("decode policy: %v", err)
	}
	if !getResp.Policy.Enabled || !getResp.Policy.AllowOperations || getResp.Policy.AllowSensitiveRead {
		t.Fatalf("unexpected default policy: %+v", getResp.Policy)
	}

	// 2. Non-loopback requests are rejected.
	remoteReq := httptest.NewRequest(http.MethodGet, "/api/v1/agent/policy", nil)
	remoteReq.RemoteAddr = "192.168.1.42:51234"
	remoteRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(remoteRec, remoteReq)
	if remoteRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback request, got %d", remoteRec.Code)
	}

	// 3. PUT policy sanitizes unknown sensitive kinds and persists.
	body := bytes.NewBufferString(`{"enabled":true,"allow_operations":false,"allow_sensitive_read":true,"sensitive_kinds":["contacts","SMS","unknown_kind","contacts"]}`)
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/agent/policy", body)
	putReq.RemoteAddr = "127.0.0.1:51234"
	putRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/agent/policy expected 200, got %d: %s", putRec.Code, putRec.Body.String())
	}

	loaded := srv.LoadAgentPolicy()
	if !loaded.Enabled || loaded.AllowOperations || !loaded.AllowSensitiveRead {
		t.Fatalf("unexpected persisted policy: %+v", loaded)
	}
	if len(loaded.SensitiveKinds) != 2 || loaded.SensitiveKinds[0] != "contacts" || loaded.SensitiveKinds[1] != "sms" {
		t.Fatalf("expected sanitized [contacts sms], got %v", loaded.SensitiveKinds)
	}

	// 4. GET /api/v1/agent/config returns MCP JSON snippet and CLI command.
	cfgReq := httptest.NewRequest(http.MethodGet, "/api/v1/agent/config", nil)
	cfgReq.RemoteAddr = "127.0.0.1:51234"
	cfgRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(cfgRec, cfgReq)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/agent/config expected 200, got %d", cfgRec.Code)
	}
	var cfgResp struct {
		BinaryPath           string `json:"binary_path"`
		MCPHTTPURL           string `json:"mcp_http_url"`
		MCPHTTPJSON          string `json:"mcp_http_json"`
		MCPJSON              string `json:"mcp_json"`
		ClaudeCLICommand     string `json:"claude_cli_command"`
		ClaudeHTTPCLICommand string `json:"claude_http_cli_command"`
	}
	if err := json.Unmarshal(cfgRec.Body.Bytes(), &cfgResp); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if cfgResp.BinaryPath == "" || cfgResp.MCPJSON == "" || cfgResp.ClaudeCLICommand == "" || cfgResp.MCPHTTPURL == "" || cfgResp.MCPHTTPJSON == "" || cfgResp.ClaudeHTTPCLICommand == "" {
		t.Fatalf("expected populated agent config, got %+v", cfgResp)
	}

	// 5. Corrupt agent_policy.json must fail closed (all tiers disabled).
	if err := os.WriteFile(filepath.Join(dataDir, "agent_policy.json"), []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatalf("write corrupt policy: %v", err)
	}
	corruptPolicy := srv.LoadAgentPolicy()
	if corruptPolicy.Enabled || corruptPolicy.AllowOperations || corruptPolicy.AllowSensitiveRead || len(corruptPolicy.SensitiveKinds) != 0 {
		t.Fatalf("expected corrupt policy file to fail closed, got %+v", corruptPolicy)
	}
}
