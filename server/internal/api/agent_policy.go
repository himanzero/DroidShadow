package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"droidshadow/server/internal/launcher"
)

// AllowedSensitiveKinds lists the L2 personal datasets that may be opt-in enabled for AI agents.
var AllowedSensitiveKinds = []string{"contacts", "sms", "call_logs", "calendar"}

// AgentPolicy controls what local AI agents (MCP / daemon-attached CLI) are allowed to access.
//
// Tiers:
//   - L0 (Enabled): Read-only diagnostics, devices, snapshot metadata, file path search, zero-disk verify & dry-run.
//   - L1 (AllowOperations): Non-destructive operations (ADB backup, companion sync, Wi-Fi ADB, excludes, local/sandbox export).
//   - L2 (AllowSensitiveRead + SensitiveKinds): Opt-in bounded query of decrypted personal datasets (default OFF).
//   - L3 (Never exposed): Vault passphrase unlock, snapshot deletion, destructive GC, live /sdcard overwrite, device revocation.
type AgentPolicy struct {
	Enabled            bool     `json:"enabled"`
	AllowOperations    bool     `json:"allow_operations"`
	AllowSensitiveRead bool     `json:"allow_sensitive_read"`
	SensitiveKinds     []string `json:"sensitive_kinds"`
	UpdatedAt          string   `json:"updated_at,omitempty"`
}

// DefaultAgentPolicy returns the safe default policy: L0 + L1 enabled, L2 strictly disabled.
func DefaultAgentPolicy() AgentPolicy {
	return AgentPolicy{
		Enabled:            true,
		AllowOperations:    true,
		AllowSensitiveRead: false,
		SensitiveKinds:     []string{},
	}
}

func sanitizeSensitiveKinds(in []string) []string {
	out := make([]string, 0, len(AllowedSensitiveKinds))
	for _, allowed := range AllowedSensitiveKinds {
		for _, raw := range in {
			if strings.EqualFold(strings.TrimSpace(raw), allowed) {
				if !slices.Contains(out, allowed) {
					out = append(out, allowed)
				}
				break
			}
		}
	}
	return out
}

func (s *Server) agentPolicyFilePath() string {
	return filepath.Join(s.dataDir, "agent_policy.json")
}

// LoadAgentPolicy reads the persisted AgentPolicy from dataDir or returns DefaultAgentPolicy.
func (s *Server) LoadAgentPolicy() AgentPolicy {
	s.agentPolicyMu.Lock()
	defer s.agentPolicyMu.Unlock()
	return s.loadAgentPolicyLocked()
}

func (s *Server) loadAgentPolicyLocked() AgentPolicy {
	raw, err := os.ReadFile(s.agentPolicyFilePath())
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultAgentPolicy()
		}
		// Fail closed if an existing policy file cannot be read.
		return AgentPolicy{SensitiveKinds: []string{}}
	}
	var p AgentPolicy
	if err := json.Unmarshal(raw, &p); err != nil {
		// Fail closed if policy file is corrupted or truncated.
		return AgentPolicy{SensitiveKinds: []string{}}
	}
	p.SensitiveKinds = sanitizeSensitiveKinds(p.SensitiveKinds)
	if !p.Enabled {
		p.AllowOperations = false
		p.AllowSensitiveRead = false
	}
	return p
}

func (s *Server) saveAgentPolicyLocked(p AgentPolicy) (AgentPolicy, error) {
	p.SensitiveKinds = sanitizeSensitiveKinds(p.SensitiveKinds)
	if !p.Enabled {
		p.AllowOperations = false
		p.AllowSensitiveRead = false
	}
	p.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	path := s.agentPolicyFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return p, err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return p, err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return p, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return p, err
	}
	return p, nil
}

func isStrictLoopbackRequest(r *http.Request) bool {
	if r.TLS != nil {
		return false
	}
	return isLoopbackRemote(r.RemoteAddr)
}

func (s *Server) handleAgentPolicyGet(w http.ResponseWriter, r *http.Request) {
	if !isStrictLoopbackRequest(r) {
		writeError(w, http.StatusForbidden, "agent policy is restricted to localhost")
		return
	}
	policy := s.LoadAgentPolicy()
	writeJSON(w, http.StatusOK, map[string]any{
		"policy":                  policy,
		"allowed_sensitive_kinds": AllowedSensitiveKinds,
	})
}

func (s *Server) handleAgentPolicyPut(w http.ResponseWriter, r *http.Request) {
	if !isStrictLoopbackRequest(r) {
		writeError(w, http.StatusForbidden, "agent policy is restricted to localhost")
		return
	}
	var req AgentPolicy
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	s.agentPolicyMu.Lock()
	saved, err := s.saveAgentPolicyLocked(req)
	s.agentPolicyMu.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("save agent policy: %v", err))
		return
	}
	if !testing.Testing() {
		if saved.Enabled {
			_, _, _ = launcher.SyncStableBinaryLink("", "")
		} else {
			launcher.RemoveStableBinaryLink("")
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                      true,
		"policy":                  saved,
		"allowed_sensitive_kinds": AllowedSensitiveKinds,
	})
}

func (s *Server) handleAgentConfigGet(w http.ResponseWriter, r *http.Request) {
	if !isStrictLoopbackRequest(r) {
		writeError(w, http.StatusForbidden, "agent config is restricted to localhost")
		return
	}

	rawExe := "droidshadow"
	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
			rawExe = resolved
		} else {
			rawExe = exe
		}
	}

	policy := s.LoadAgentPolicy()
	stableExe := rawExe
	isEphemeral := launcher.IsEphemeralExecutable(rawExe)
	if policy.Enabled && !testing.Testing() {
		if synced, eph, _ := launcher.SyncStableBinaryLink(rawExe, ""); strings.TrimSpace(synced) != "" {
			stableExe = synced
			isEphemeral = eph
		}
	}

	mcpConfigObj := map[string]any{
		"mcpServers": map[string]any{
			"droidshadow": map[string]any{
				"command": stableExe,
				"args":    []string{"mcp"},
			},
		},
	}
	mcpJSONBytes, _ := json.MarshalIndent(mcpConfigObj, "", "  ")

	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "127.0.0.1:8765"
	}
	mcpHTTPURL := "http://" + host + "/mcp"
	mcpHTTPConfigObj := map[string]any{
		"mcpServers": map[string]any{
			"droidshadow": map[string]any{
				"url": mcpHTTPURL,
			},
		},
	}
	mcpHTTPJSONBytes, _ := json.MarshalIndent(mcpHTTPConfigObj, "", "  ")

	quotedExe := stableExe
	if strings.ContainsAny(stableExe, " \t\"'") {
		quotedExe = fmt.Sprintf("%q", stableExe)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"binary_path":             stableExe,
		"executable_path":         rawExe,
		"is_ephemeral_binary":     isEphemeral && stableExe == rawExe,
		"policy":                  policy,
		"allowed_sensitive_kinds": AllowedSensitiveKinds,
		"mcp_http_url":            mcpHTTPURL,
		"mcp_http_json":           string(mcpHTTPJSONBytes),
		"mcp_json":                string(mcpJSONBytes),
		"claude_cli_command":      fmt.Sprintf("claude mcp add droidshadow -- %s mcp", quotedExe),
		"claude_http_cli_command": fmt.Sprintf("claude mcp add --transport http droidshadow %s", mcpHTTPURL),
	})
}
