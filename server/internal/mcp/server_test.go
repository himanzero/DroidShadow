package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"droidshadow/server/internal/api"
	"droidshadow/server/internal/repo"
)

func setupTestServer(t *testing.T, unlocked bool) (*httptest.Server, *api.Server) {
	t.Helper()
	dataDir := t.TempDir()
	var r *repo.Repo
	if unlocked {
		vaultDir := filepath.Join(t.TempDir(), "vault")
		var err error
		r, err = repo.Init(vaultDir, "test-passphrase", nil)
		if err != nil {
			t.Fatalf("repo.Init: %v", err)
		}
		t.Cleanup(func() { _ = r.Close() })

		// Seed a local folder backup and attach contacts + SMS with an OTP code.
		srcDir := filepath.Join(t.TempDir(), "src")
		if err := os.MkdirAll(filepath.Join(srcDir, "DCIM", "Camera"), 0o755); err != nil {
			t.Fatalf("mkdir src: %v", err)
		}
		if err := os.WriteFile(filepath.Join(srcDir, "DCIM", "Camera", "kyoto_01.jpg"), []byte("fake-jpeg-bytes"), 0o644); err != nil {
			t.Fatalf("write sample file: %v", err)
		}
		snap, err := repo.BackupDir(r, srcDir, "pixel-9-pro", "")
		if err != nil {
			t.Fatalf("BackupDir: %v", err)
		}

		// Store structured contacts & sms blobs on a follow-up snapshot.
		contactsJSON := `[{"id":"c1","display_name":"Alice Chen","phones":["+1-555-0100"]}]`
		cRes, err := r.PutStream(strings.NewReader(contactsJSON))
		if err != nil {
			t.Fatalf("PutStream contacts: %v", err)
		}
		smsJSON := `[{"id":"m1","thread_id":1,"address":"BankAlert","body":"Your verification code is 482910. Do not share.","date_ms":1700000000000,"type":"inbox","read":true},{"id":"m2","thread_id":2,"address":"Alice","body":"See you in Kyoto at 18:00!","date_ms":1700000005000,"type":"inbox","read":true}]`
		sRes, err := r.PutStream(strings.NewReader(smsJSON))
		if err != nil {
			t.Fatalf("PutStream sms: %v", err)
		}
		fullSnap := &repo.Snapshot{
			ParentID:    snap.ID,
			DeviceID:    "pixel-9-pro",
			DeviceModel: "Pixel 9 Pro",
			Source:      "protocol-v1",
			Files:       snap.Files,
			Structured: map[string]repo.BlobRef{
				"contacts": {Name: "contacts.json", Size: cRes.TotalBytes, Chunks: cRes.Chunks, ContentHash: cRes.ContentHash},
				"sms":      {Name: "sms.json", Size: sRes.TotalBytes, Chunks: sRes.Chunks, ContentHash: sRes.ContentHash},
			},
			Stats: snap.Stats,
		}
		if err := r.WriteSnapshot(fullSnap); err != nil {
			t.Fatalf("WriteSnapshot: %v", err)
		}
	}

	apiSrv := api.NewServerWithOptions(r, "", api.WithDataDir(dataDir))
	t.Cleanup(func() { apiSrv.Close() })
	httpSrv := httptest.NewServer(apiSrv.Handler())
	t.Cleanup(httpSrv.Close)
	return httpSrv, apiSrv
}

func runRPC(t *testing.T, srv *Server, reqs ...string) []rpcResponse {
	t.Helper()
	input := strings.Join(reqs, "\n") + "\n"
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	resps := make([]rpcResponse, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var resp rpcResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("unmarshal response %q: %v", line, err)
		}
		resps = append(resps, resp)
	}
	return resps
}

func TestMCPHandshakeAndL0Tools(t *testing.T) {
	httpSrv, _ := setupTestServer(t, true)
	client := NewDaemonClient(ClientOptions{ServerAddr: httpSrv.URL})
	mcpSrv := NewServer(client)

	resps := runRPC(t, mcpSrv,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"droidshadow_status","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"droidshadow_search_files","arguments":{"query":"kyoto"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"droidshadow_verify","arguments":{"action":"verify","wait":true}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"droidshadow_gc_preview","arguments":{"keep_last":1}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{"uri":"droidshadow://drill-report"}}`,
	)

	// Notification produces no response -> 7 responses expected.
	if len(resps) != 7 {
		t.Fatalf("expected 7 responses, got %d", len(resps))
	}
	for i, r := range resps {
		if r.Error != nil {
			t.Fatalf("response[%d] unexpected RPC error: %+v", i, r.Error)
		}
	}

	// Verify search_files found kyoto_01.jpg.
	searchRaw, _ := json.Marshal(resps[3].Result)
	if !strings.Contains(string(searchRaw), "DCIM/Camera/kyoto_01.jpg") {
		t.Fatalf("expected search_files to match kyoto_01.jpg, got %s", string(searchRaw))
	}

	// Verify zero-disk verify succeeded and returned sanitized report.
	verifyRaw, _ := json.Marshal(resps[4].Result)
	if !strings.Contains(string(verifyRaw), "passed") || !strings.Contains(string(verifyRaw), "report_markdown") {
		t.Fatalf("expected verify passed with report_markdown, got %s", string(verifyRaw))
	}

	// Verify resources/read returned drill report markdown.
	resRaw, _ := json.Marshal(resps[6].Result)
	if !strings.Contains(string(resRaw), "text/markdown") {
		t.Fatalf("expected drill-report markdown resource, got %s", string(resRaw))
	}
}

func TestMCPPolicyGatesAndOTPRedaction(t *testing.T) {
	httpSrv, _ := setupTestServer(t, true)
	client := NewDaemonClient(ClientOptions{ServerAddr: httpSrv.URL})
	mcpSrv := NewServer(client)

	// 1. Default policy blocks L2 personal data queries.
	resps := runRPC(t, mcpSrv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"droidshadow_query_personal_data","arguments":{"kind":"sms"}}}`,
	)
	raw, _ := json.Marshal(resps[0].Result)
	if !strings.Contains(string(raw), "policy_denied") {
		t.Fatalf("expected L2 query to be denied by default, got %s", string(raw))
	}

	// 2. Enable L2 for sms only, disable L1 operations.
	policyBody := `{"enabled":true,"allow_operations":false,"allow_sensitive_read":true,"sensitive_kinds":["sms"]}`
	req, _ := http.NewRequest(http.MethodPut, httpSrv.URL+"/api/v1/agent/policy", strings.NewReader(policyBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT policy failed: err=%v resp=%v", err, resp)
	}
	resp.Body.Close()

	// L1 set excludes & verify cancel must now be denied; L2 sms succeeds with OTP redacted even if LLM passes redact_otp=false; L2 contacts still denied.
	resps = runRPC(t, mcpSrv,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"droidshadow_excludes","arguments":{"action":"set","excludes":["*.tmp"]}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"droidshadow_query_personal_data","arguments":{"kind":"sms","redact_otp":false}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"droidshadow_query_personal_data","arguments":{"kind":"contacts"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"droidshadow_verify","arguments":{"action":"cancel"}}}`,
	)

	rawL1, _ := json.Marshal(resps[0].Result)
	if !strings.Contains(string(rawL1), "policy_denied") {
		t.Fatalf("expected L1 excludes set to be denied, got %s", string(rawL1))
	}

	rawSMS, _ := json.Marshal(resps[1].Result)
	if strings.Contains(string(rawSMS), "482910") {
		t.Fatalf("expected OTP 482910 to be unconditionally redacted from SMS, got %s", string(rawSMS))
	}
	if !strings.Contains(string(rawSMS), "[REDACTED_OTP]") || !strings.Contains(string(rawSMS), "Kyoto") {
		t.Fatalf("expected redacted OTP + normal SMS content, got %s", string(rawSMS))
	}

	rawContacts, _ := json.Marshal(resps[2].Result)
	if !strings.Contains(string(rawContacts), "policy_denied") {
		t.Fatalf("expected contacts to remain denied when only sms is allowed, got %s", string(rawContacts))
	}

	rawVerifyCancel, _ := json.Marshal(resps[3].Result)
	if !strings.Contains(string(rawVerifyCancel), "policy_denied") {
		t.Fatalf("expected verify cancel to require L1 allow_operations, got %s", string(rawVerifyCancel))
	}

	// 3. Re-enable L1 and verify sensitive local export destinations are rejected.
	enableL1 := `{"enabled":true,"allow_operations":true,"allow_sensitive_read":false,"sensitive_kinds":[]}`
	req2, _ := http.NewRequest(http.MethodPut, httpSrv.URL+"/api/v1/agent/policy", strings.NewReader(enableL1))
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("PUT policy L1 failed: err=%v resp=%v", err, resp2)
	}
	resp2.Body.Close()

	resps = runRPC(t, mcpSrv,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"droidshadow_export","arguments":{"target":"local","dest_dir":"~/.ssh"}}}`,
	)
	rawExport, _ := json.Marshal(resps[0].Result)
	if !strings.Contains(string(rawExport), "invalid_arguments") {
		t.Fatalf("expected export to ~/.ssh to be rejected, got %s", string(rawExport))
	}
}

func TestMCPLockedVaultFailClosed(t *testing.T) {
	httpSrv, _ := setupTestServer(t, false)
	client := NewDaemonClient(ClientOptions{ServerAddr: httpSrv.URL})
	mcpSrv := NewServer(client)

	resps := runRPC(t, mcpSrv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"droidshadow_snapshots","arguments":{}}}`,
	)
	raw, _ := json.Marshal(resps[0].Result)
	if !strings.Contains(string(raw), "vault_locked") {
		t.Fatalf("expected vault_locked error when vault is locked, got %s", string(raw))
	}
}

func TestMCPForwardsStructuredErrorDetails(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/health":
			_, _ = w.Write([]byte(`{"status":"ok","version":"0.4.0","vault_state":"unlocked"}`))
		case "/api/v1/agent/policy":
			_, _ = w.Write([]byte(`{"policy":{"enabled":true,"allow_operations":true,"allow_sensitive_read":false,"sensitive_kinds":[]}}`))
		case "/api/v1/adb/connect":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"adb connect 192.168.5.205:41491: failed to connect","code":"pairing_required","details":{"address":"192.168.5.205:41491","pairing_address":"192.168.5.205:44123","tcp_reachable":true}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	client := NewDaemonClient(ClientOptions{ServerAddr: ts.URL})
	mcpSrv := NewServer(client)

	resps := runRPC(t, mcpSrv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"droidshadow_wifi_adb","arguments":{"action":"connect","address":"192.168.5.205:41491"}}}`,
	)
	raw, _ := json.Marshal(resps[0].Result)
	if !strings.Contains(string(raw), "pairing_required") || !strings.Contains(string(raw), "192.168.5.205:44123") {
		t.Fatalf("expected pairing_required and pairing_address in MCP error details, got %s", string(raw))
	}
}
