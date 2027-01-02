package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"droidshadow/server/internal/api"
)

// ToolDefinition describes an MCP tool returned by tools/list.
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema map[string]any  `json:"inputSchema"`
	Annotations *ToolAnnotation `json:"annotations,omitempty"`
}

// ToolAnnotation provides MCP client hints about side effects.
type ToolAnnotation struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

// ResourceDefinition describes an MCP resource returned by resources/list.
type ResourceDefinition struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ToolResultContent is a single text content block inside tools/call results.
type ToolResultContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ToolCallResult is the MCP tools/call result payload.
type ToolCallResult struct {
	Content []ToolResultContent `json:"content"`
	IsError bool                `json:"isError,omitempty"`
}

var (
	otpKeywordRe = regexp.MustCompile(`(?i)(验证码|校验码|动态码|安全码|口令|otp|verification\s*code|passcode|security\s*code|auth\s*code|login\s*code|pin\s*code|\bcode\b)`)
	otpDigitsRe  = regexp.MustCompile(`\b\d{4,8}\b`)
)

func redactOTP(text string) string {
	if !otpKeywordRe.MatchString(text) {
		return text
	}
	return otpDigitsRe.ReplaceAllString(text, "[REDACTED_OTP]")
}

func toolDefinitions() []ToolDefinition {
	readOnly := &ToolAnnotation{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}
	safeOp := &ToolAnnotation{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: false}

	return []ToolDefinition{
		{
			Name:        "droidshadow_status",
			Description: "[L0 Read-Only] Return DroidShadow server health, vault lock state, active backup/restore/verify jobs, and the current AI agent permission tier. Vault unlock always requires human input in the DroidShadow desktop UI.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
			Annotations: readOnly,
		},
		{
			Name:        "droidshadow_devices",
			Description: "[L0 Read-Only] List attached USB and Wireless ADB Android devices, paired mTLS wireless companion devices, ADB installation status, and optionally discover LAN Wireless Debugging endpoints via mDNS.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"include_mdns": map[string]any{
						"type":        "boolean",
						"description": "Also scan LAN Wireless Debugging mDNS endpoints (default false).",
					},
				},
			},
			Annotations: readOnly,
		},
		{
			Name:        "droidshadow_snapshots",
			Description: "[L0 Read-Only] List encrypted backup snapshots with timestamps, device IDs, file counts, deduplication savings, and available structured dataset names (never returns raw personal data).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"device_id": map[string]any{
						"type":        "string",
						"description": "Optional exact device_id filter.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Maximum number of newest snapshots to return (default 20, max 100).",
					},
				},
			},
			Annotations: readOnly,
		},
		{
			Name:        "droidshadow_search_files",
			Description: "[L0 Read-Only] Search file paths inside a snapshot by substring or glob pattern without exposing decrypted file contents.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"snapshot_id": map[string]any{
						"type":        "string",
						"description": "Snapshot ID or 'latest' (default 'latest').",
					},
					"query": map[string]any{
						"type":        "string",
						"description": "Case-insensitive substring or path glob (e.g. 'DCIM/Camera' or '*.jpg'). Empty lists the first N files.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Maximum matching files to return (default 50, max 200).",
					},
				},
			},
			Annotations: readOnly,
		},
		{
			Name:        "droidshadow_verify",
			Description: "[L0 Read-Only; cancel requires L1] Run zero-disk cryptographic vault/snapshot verification or a zero-write restore dry-run drill, and return the sanitized DRILL_REPORT.md (guaranteed zero PII).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"verify", "dry_run", "status", "cancel"},
						"description": "Action to perform (default 'verify').",
					},
					"snapshot_id": map[string]any{
						"type":        "string",
						"description": "Snapshot ID or 'latest'. Optional for 'verify' (empty checks entire vault); defaults to 'latest' for 'dry_run'.",
					},
					"wait": map[string]any{
						"type":        "boolean",
						"description": "Wait for the verification/dry-run job to finish and include sanitized markdown report (default true).",
					},
				},
			},
			Annotations: readOnly,
		},
		{
			Name:        "droidshadow_gc_preview",
			Description: "[L0 Read-Only] Run a dry-run garbage collection preview to calculate how many snapshots, chunks, and bytes would be reclaimed. Never deletes snapshots or mutates disk.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"keep_last": map[string]any{
						"type":        "integer",
						"description": "Number of newest snapshots to simulate keeping (0 keeps all snapshots and previews orphan chunk compaction only).",
					},
				},
			},
			Annotations: readOnly,
		},
		{
			Name:        "droidshadow_backup",
			Description: "[L1 Safe Operation] Start, poll, or cancel an incremental ADB backup from an attached Android device.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"start", "status", "cancel"},
						"description": "Action to perform (default 'start').",
					},
					"serial": map[string]any{
						"type":        "string",
						"description": "ADB device serial (optional when only one device is attached).",
					},
					"capture_homescreen": map[string]any{
						"type":        "boolean",
						"description": "Optionally override whether to capture unlocked launcher homescreen pages.",
					},
					"include_companion": map[string]any{
						"type":        "boolean",
						"description": "Also trigger Android Companion personal data sync after ADB pull (or enable Smart Hybrid Wireless Sync over LAN mTLS on paired Wi-Fi ADB devices).",
					},
					"hybrid_mode": map[string]any{
						"type":        "string",
						"enum":        []string{"auto", "adb_only"},
						"description": "Wireless transport mode: 'auto' (default, uses LAN mTLS + scoped Wi-Fi ADB when paired) or 'adb_only' (forces pure Wi-Fi ADB for diagnostics). Physical USB backups always stay wired.",
					},
					"wait": map[string]any{
						"type":        "boolean",
						"description": "When starting, wait up to 55s for completion before returning current status (default false).",
					},
				},
			},
			Annotations: safeOp,
		},
		{
			Name:        "droidshadow_sync_companion",
			Description: "[L1 Safe Operation] Configure adb reverse tunnel and trigger the Android Companion app to sync personal data or files.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "ADB device serial (optional when only one device is attached).",
					},
					"structured_only": map[string]any{
						"type":        "boolean",
						"description": "Sync only structured personal datasets (contacts, sms, call_logs, calendar) without rescanning /sdcard.",
					},
				},
			},
			Annotations: safeOp,
		},
		{
			Name:        "droidshadow_wifi_adb",
			Description: "[L1 Safe Operation] Connect or disconnect a Wireless ADB endpoint (IP:port) or restart the local ADB daemon.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"connect", "disconnect", "restart_server"},
						"description": "Wireless ADB action.",
					},
					"address": map[string]any{
						"type":        "string",
						"description": "Target host:port for connect or disconnect.",
					},
				},
				"required": []string{"action"},
			},
			Annotations: safeOp,
		},
		{
			Name:        "droidshadow_excludes",
			Description: "[L1 Safe Operation] Read or update unified backup exclude glob rules (synced to local server config and attached Android Companion).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"get", "set"},
						"description": "Action to perform (default 'get').",
					},
					"excludes": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Full list of glob exclude patterns when action='set'.",
					},
				},
			},
			Annotations: safeOp,
		},
		{
			Name:        "droidshadow_export",
			Description: "[L1 Safe Operation] Non-destructively export snapshot files either to a local PC folder (skip conflict policy by default) or to the confined Android Safe Sandbox (/sdcard/DroidShadow_TestRestore/<short-id> with .nomedia). Never overwrites live /sdcard directories.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"start", "status", "cancel"},
						"description": "Action to perform (default 'start').",
					},
					"snapshot_id": map[string]any{
						"type":        "string",
						"description": "Snapshot ID or 'latest' (default 'latest').",
					},
					"target": map[string]any{
						"type":        "string",
						"enum":        []string{"local", "sandbox"},
						"description": "'local' exports to dest_dir on this PC; 'sandbox' pushes into /sdcard/DroidShadow_TestRestore/<short-id> on an attached phone.",
					},
					"dest_dir": map[string]any{
						"type":        "string",
						"description": "Local destination directory (required when target='local').",
					},
					"serial": map[string]any{
						"type":        "string",
						"description": "ADB device serial (optional when target='sandbox' and only one device is attached).",
					},
					"paths": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optional list of file or folder paths to export (empty exports the full snapshot).",
					},
					"wait": map[string]any{
						"type":        "boolean",
						"description": "Wait up to 55s for export completion (default false).",
					},
				},
			},
			Annotations: safeOp,
		},
		{
			Name:        "droidshadow_query_personal_data",
			Description: "[L2 Opt-In Sensitive] Query bounded records (max 50) from decrypted personal datasets (contacts, sms, call_logs, calendar). Disabled by default; must be explicitly enabled per category in DroidShadow Settings -> AI Agents. SMS verification codes (OTP) are always masked.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind": map[string]any{
						"type":        "string",
						"enum":        []string{"contacts", "sms", "call_logs", "calendar"},
						"description": "Personal dataset category to query.",
					},
					"snapshot_id": map[string]any{
						"type":        "string",
						"description": "Snapshot ID or 'latest' (default 'latest').",
					},
					"query": map[string]any{
						"type":        "string",
						"description": "Optional case-insensitive substring filter across record fields.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Maximum matching records to return (default 20, max 50).",
					},
				},
				"required": []string{"kind"},
			},
			Annotations: readOnly,
		},
	}
}

func resourceDefinitions() []ResourceDefinition {
	return []ResourceDefinition{
		{
			URI:         "droidshadow://status",
			Name:        "DroidShadow Live Status",
			Description: "Current health, vault lock state, active background jobs, and AI agent permission policy.",
			MimeType:    "application/json",
		},
		{
			URI:         "droidshadow://devices",
			Name:        "Attached Android Devices",
			Description: "USB and Wireless ADB devices visible to DroidShadow.",
			MimeType:    "application/json",
		},
		{
			URI:         "droidshadow://policy",
			Name:        "AI Agent Permission Policy",
			Description: "Current L0-L3 access policy configured in DroidShadow Settings.",
			MimeType:    "application/json",
		},
		{
			URI:         "droidshadow://drill-report",
			Name:        "Sanitized Verification Report",
			Description: "Latest in-memory zero-PII DRILL_REPORT.md generated by vault verification or snapshot dry-run.",
			MimeType:    "text/markdown",
		},
	}
}

func okJSON(v any) ToolCallResult {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return errResult("marshal_error", err.Error())
	}
	return ToolCallResult{
		Content: []ToolResultContent{{Type: "text", Text: string(b)}},
	}
}

func errResultWithDetails(code, message string, details map[string]any) ToolCallResult {
	payload := map[string]any{
		"error": message,
		"code":  code,
	}
	if len(details) > 0 {
		payload["details"] = details
	}
	b, _ := json.MarshalIndent(payload, "", "  ")
	return ToolCallResult{
		Content: []ToolResultContent{{Type: "text", Text: string(b)}},
		IsError: true,
	}
}

func errResult(code, message string) ToolCallResult {
	return errResultWithDetails(code, message, nil)
}

func wrapDaemonErr(err error) ToolCallResult {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status == http.StatusLocked || apiErr.Code == "vault_locked" {
			return errResult("vault_locked", "DroidShadow vault is currently locked. For security, vault passphrases are never accepted over MCP; ask the user to unlock the vault in the DroidShadow desktop app.")
		}
		code := apiErr.Code
		if code == "" {
			code = fmt.Sprintf("http_%d", apiErr.Status)
		}
		return errResultWithDetails(code, apiErr.Message, apiErr.Details)
	}
	return errResult("server_unreachable", err.Error())
}

func (s *Server) checkPolicy(ctx context.Context, tier int, sensitiveKind string) (api.AgentPolicy, *ToolCallResult) {
	policy, err := s.client.FetchPolicy(ctx)
	if err != nil {
		res := wrapDaemonErr(err)
		return policy, &res
	}
	if !policy.Enabled {
		res := errResult("policy_denied", "AI agent access is disabled in DroidShadow Settings -> AI Agents.")
		return policy, &res
	}
	if tier == 1 && !policy.AllowOperations {
		res := errResult("policy_denied", "L1 safe operations are currently disabled (Read-Only mode). Ask the user to enable 'Allow Safe Operations' in DroidShadow Settings -> AI Agents.")
		return policy, &res
	}
	if tier == 2 {
		if !policy.AllowSensitiveRead {
			res := errResult("policy_denied", "L2 personal data access is disabled by default for privacy. Ask the user to explicitly opt in under DroidShadow Settings -> AI Agents.")
			return policy, &res
		}
		if !slices.Contains(policy.SensitiveKinds, sensitiveKind) {
			res := errResult("policy_denied", fmt.Sprintf("Access to personal dataset %q is not enabled. Ask the user to allow %q under DroidShadow Settings -> AI Agents.", sensitiveKind, sensitiveKind))
			return policy, &res
		}
	}
	return policy, nil
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) ToolCallResult {
	switch name {
	case "droidshadow_status":
		return s.toolStatus(ctx)
	case "droidshadow_devices":
		return s.toolDevices(ctx, rawArgs)
	case "droidshadow_snapshots":
		return s.toolSnapshots(ctx, rawArgs)
	case "droidshadow_search_files":
		return s.toolSearchFiles(ctx, rawArgs)
	case "droidshadow_verify":
		return s.toolVerify(ctx, rawArgs)
	case "droidshadow_gc_preview":
		return s.toolGCPreview(ctx, rawArgs)
	case "droidshadow_backup":
		return s.toolBackup(ctx, rawArgs)
	case "droidshadow_sync_companion":
		return s.toolSyncCompanion(ctx, rawArgs)
	case "droidshadow_wifi_adb":
		return s.toolWifiADB(ctx, rawArgs)
	case "droidshadow_excludes":
		return s.toolExcludes(ctx, rawArgs)
	case "droidshadow_export":
		return s.toolExport(ctx, rawArgs)
	case "droidshadow_query_personal_data":
		return s.toolQueryPersonalData(ctx, rawArgs)
	default:
		return errResult("unknown_tool", fmt.Sprintf("unknown tool %q", name))
	}
}

func (s *Server) toolStatus(ctx context.Context) ToolCallResult {
	policy, denied := s.checkPolicy(ctx, 0, "")
	if denied != nil {
		return *denied
	}

	var health, vaultStatus, adbBackup, restoreState, drillState map[string]any
	if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/health", nil, &health); err != nil {
		return wrapDaemonErr(err)
	}
	_ = s.client.DoJSON(ctx, http.MethodGet, "/api/v1/vault/status", nil, &vaultStatus)
	_ = s.client.DoJSON(ctx, http.MethodGet, "/api/v1/adb/backup/status", nil, &adbBackup)
	compactBackupStatus(adbBackup)
	_ = s.client.DoJSON(ctx, http.MethodGet, "/api/v1/restore/status", nil, &restoreState)
	_ = s.client.DoJSON(ctx, http.MethodGet, "/api/v1/drill/status", nil, &drillState)

	baseURL, _ := s.client.ResolveBaseURL(false)
	return okJSON(map[string]any{
		"server_url":    baseURL,
		"health":        health,
		"vault":         vaultStatus,
		"adb_backup":    adbBackup,
		"restore_job":   restoreState,
		"drill_job":     drillState,
		"agent_policy":  policy,
		"blocked_tier3": []string{"vault_unlock", "delete_snapshot", "destructive_gc", "live_sdcard_overwrite", "revoke_paired_device"},
	})
}

func (s *Server) toolDevices(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	if _, denied := s.checkPolicy(ctx, 0, ""); denied != nil {
		return *denied
	}
	var args struct {
		IncludeMDNS bool `json:"include_mdns"`
	}
	_ = decodeArgs(rawArgs, &args)

	var devices map[string]any
	if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/adb/devices", nil, &devices); err != nil {
		return wrapDaemonErr(err)
	}
	var pairedResp map[string]any
	if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/pair/devices", nil, &pairedResp); err == nil {
		devices["paired_mtls"] = pairedResp
	}
	if args.IncludeMDNS {
		var mdnsResp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/adb/mdns", nil, &mdnsResp); err == nil {
			devices["mdns"] = mdnsResp
		}
	}
	return okJSON(devices)
}

func (s *Server) toolSnapshots(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	if _, denied := s.checkPolicy(ctx, 0, ""); denied != nil {
		return *denied
	}
	var args struct {
		DeviceID string `json:"device_id"`
		Limit    int    `json:"limit"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var resp struct {
		Snapshots []map[string]any `json:"snapshots"`
	}
	if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/snapshots", nil, &resp); err != nil {
		return wrapDaemonErr(err)
	}

	filtered := make([]map[string]any, 0, min(len(resp.Snapshots), limit))
	wantDevice := strings.TrimSpace(args.DeviceID)
	for _, snap := range resp.Snapshots {
		if wantDevice != "" {
			if dev, _ := snap["device_id"].(string); dev != wantDevice {
				continue
			}
		}
		filtered = append(filtered, snap)
		if len(filtered) >= limit {
			break
		}
	}

	return okJSON(map[string]any{
		"total":     len(resp.Snapshots),
		"returned":  len(filtered),
		"snapshots": filtered,
	})
}

func (s *Server) toolSearchFiles(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	if _, denied := s.checkPolicy(ctx, 0, ""); denied != nil {
		return *denied
	}
	var args struct {
		SnapshotID string `json:"snapshot_id"`
		Query      string `json:"query"`
		Limit      int    `json:"limit"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	snapID := strings.TrimSpace(args.SnapshotID)
	if snapID == "" {
		snapID = "latest"
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}

	var snap struct {
		ID          string `json:"id"`
		DeviceID    string `json:"device_id"`
		DeviceModel string `json:"device_model"`
		CreatedAt   string `json:"created_at"`
		Files       []struct {
			Path    string `json:"path"`
			Size    int64  `json:"size"`
			MtimeNS int64  `json:"mtime_ns"`
			Mode    string `json:"mode"`
		} `json:"files"`
	}
	if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/snapshots/"+url.PathEscape(snapID), nil, &snap); err != nil {
		return wrapDaemonErr(err)
	}

	query := strings.TrimSpace(args.Query)
	lowerQuery := strings.ToLower(query)
	useGlob := strings.ContainsAny(query, "*?[")

	type fileHit struct {
		Path    string `json:"path"`
		Size    int64  `json:"size"`
		MtimeNS int64  `json:"mtime_ns"`
	}
	matches := make([]fileHit, 0, min(limit, len(snap.Files)))
	totalMatches := 0
	for _, f := range snap.Files {
		matched := query == ""
		if !matched {
			if useGlob {
				if ok, _ := path.Match(lowerQuery, strings.ToLower(f.Path)); ok {
					matched = true
				} else if ok, _ := path.Match(lowerQuery, strings.ToLower(path.Base(f.Path))); ok {
					matched = true
				}
			}
			if !matched && strings.Contains(strings.ToLower(f.Path), lowerQuery) {
				matched = true
			}
		}
		if matched {
			totalMatches++
			if len(matches) < limit {
				matches = append(matches, fileHit{
					Path:    f.Path,
					Size:    f.Size,
					MtimeNS: f.MtimeNS,
				})
			}
		}
	}

	return okJSON(map[string]any{
		"snapshot_id":   snap.ID,
		"device_id":     snap.DeviceID,
		"device_model":  snap.DeviceModel,
		"total_files":   len(snap.Files),
		"total_matches": totalMatches,
		"returned":      len(matches),
		"files":         matches,
	})
}

func (s *Server) toolVerify(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	var args struct {
		Action     string `json:"action"`
		SnapshotID string `json:"snapshot_id"`
		Wait       *bool  `json:"wait"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "verify"
	}
	wait := true
	if args.Wait != nil {
		wait = *args.Wait
	}

	if action == "cancel" {
		if _, denied := s.checkPolicy(ctx, 1, ""); denied != nil {
			return *denied
		}
		var resp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/drill/cancel", map[string]any{}, &resp); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(resp)
	}

	if _, denied := s.checkPolicy(ctx, 0, ""); denied != nil {
		return *denied
	}

	switch action {
	case "status":
		return s.fetchDrillWithReport(ctx)
	case "verify":
		body := map[string]any{}
		if sid := strings.TrimSpace(args.SnapshotID); sid != "" {
			body["snapshot_id"] = sid
		}
		var startResp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/vault/verify", body, &startResp); err != nil {
			return wrapDaemonErr(err)
		}
		if !wait {
			return okJSON(startResp)
		}
		return s.waitForDrill(ctx)
	case "dry_run":
		sid := strings.TrimSpace(args.SnapshotID)
		if sid == "" {
			sid = "latest"
		}
		body := map[string]any{
			"verify_chunks":     true,
			"verify_structured": true,
			"target":            "none",
		}
		var startResp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/snapshots/"+url.PathEscape(sid)+"/dry-run", body, &startResp); err != nil {
			return wrapDaemonErr(err)
		}
		if !wait {
			return okJSON(startResp)
		}
		return s.waitForDrill(ctx)
	default:
		return errResult("invalid_arguments", fmt.Sprintf("unsupported action %q", action))
	}
}

func (s *Server) waitForDrill(ctx context.Context) ToolCallResult {
	deadline := time.Now().Add(55 * time.Second)
	for {
		var st map[string]any
		if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/drill/status", nil, &st); err != nil {
			return wrapDaemonErr(err)
		}
		state, _ := st["state"].(string)
		if state != "running" || time.Now().After(deadline) {
			return s.attachDrillReport(ctx, st)
		}
		select {
		case <-ctx.Done():
			return s.attachDrillReport(ctx, st)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (s *Server) fetchDrillWithReport(ctx context.Context) ToolCallResult {
	var st map[string]any
	if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/drill/status", nil, &st); err != nil {
		return wrapDaemonErr(err)
	}
	return s.attachDrillReport(ctx, st)
}

func (s *Server) attachDrillReport(ctx context.Context, st map[string]any) ToolCallResult {
	if hasRep, _ := st["has_report"].(bool); hasRep {
		var rep struct {
			Markdown string `json:"markdown"`
		}
		if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/drill/preview/report", nil, &rep); err == nil && rep.Markdown != "" {
			st["report_markdown"] = rep.Markdown
		}
	}
	return okJSON(st)
}

func (s *Server) toolGCPreview(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	if _, denied := s.checkPolicy(ctx, 0, ""); denied != nil {
		return *denied
	}
	var args struct {
		KeepLast int `json:"keep_last"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	if args.KeepLast < 0 {
		return errResult("invalid_arguments", "keep_last must be >= 0")
	}

	// Strictly enforce dry_run=true; destructive GC is L3 human-only.
	var report map[string]any
	if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/vault/gc", map[string]any{
		"keep_last": args.KeepLast,
		"dry_run":   true,
	}, &report); err != nil {
		return wrapDaemonErr(err)
	}
	report["note"] = "Dry-run preview only. Destructive GC compaction must be run by the user in the DroidShadow desktop UI."
	return okJSON(report)
}

func (s *Server) toolBackup(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	var args struct {
		Action            string `json:"action"`
		Serial            string `json:"serial"`
		HybridMode        string `json:"hybrid_mode"`
		CaptureHomescreen *bool  `json:"capture_homescreen"`
		IncludeCompanion  *bool  `json:"include_companion"`
		Wait              bool   `json:"wait"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "start"
	}

	if action == "status" {
		if _, denied := s.checkPolicy(ctx, 0, ""); denied != nil {
			return *denied
		}
		var st map[string]any
		if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/adb/backup/status", nil, &st); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(compactBackupStatus(st))
	}

	if _, denied := s.checkPolicy(ctx, 1, ""); denied != nil {
		return *denied
	}

	switch action {
	case "cancel":
		var resp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/adb/backup/cancel", map[string]any{}, &resp); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(resp)
	case "start":
		req := map[string]any{}
		if s := strings.TrimSpace(args.Serial); s != "" {
			req["serial"] = s
		}
		if args.CaptureHomescreen != nil {
			req["capture_homescreen"] = *args.CaptureHomescreen
		}
		if args.IncludeCompanion != nil {
			req["include_companion"] = *args.IncludeCompanion
		}
		if hm := strings.ToLower(strings.TrimSpace(args.HybridMode)); hm != "" {
			req["hybrid_mode"] = hm
		}
		var resp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/adb/backup", req, &resp); err != nil {
			return wrapDaemonErr(err)
		}
		if !args.Wait {
			return okJSON(compactBackupStatus(resp))
		}
		deadline := time.Now().Add(55 * time.Second)
		for {
			var st map[string]any
			if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/adb/backup/status", nil, &st); err != nil {
				return wrapDaemonErr(err)
			}
			if state, _ := st["state"].(string); state != "running" || time.Now().After(deadline) {
				return okJSON(compactBackupStatus(st))
			}
			select {
			case <-ctx.Done():
				return okJSON(compactBackupStatus(st))
			case <-time.After(500 * time.Millisecond):
			}
		}
	default:
		return errResult("invalid_arguments", fmt.Sprintf("unsupported action %q", action))
	}
}

func (s *Server) toolSyncCompanion(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	if _, denied := s.checkPolicy(ctx, 1, ""); denied != nil {
		return *denied
	}
	var args struct {
		Serial         string `json:"serial"`
		StructuredOnly bool   `json:"structured_only"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	req := map[string]any{
		"structured_only": args.StructuredOnly,
	}
	if ser := strings.TrimSpace(args.Serial); ser != "" {
		req["serial"] = ser
	}
	var resp map[string]any
	if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/adb/sync-companion", req, &resp); err != nil {
		return wrapDaemonErr(err)
	}
	return okJSON(resp)
}

func (s *Server) toolWifiADB(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	if _, denied := s.checkPolicy(ctx, 1, ""); denied != nil {
		return *denied
	}
	var args struct {
		Action  string `json:"action"`
		Address string `json:"address"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "connect":
		if strings.TrimSpace(args.Address) == "" {
			return errResult("invalid_arguments", "address (host:port) is required for connect")
		}
		var resp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/adb/connect", map[string]any{"address": args.Address}, &resp); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(resp)
	case "disconnect":
		if strings.TrimSpace(args.Address) == "" {
			return errResult("invalid_arguments", "address (host:port) is required for disconnect")
		}
		var resp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/adb/disconnect", map[string]any{"address": args.Address}, &resp); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(resp)
	case "restart_server":
		var resp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/adb/restart-server", map[string]any{}, &resp); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(resp)
	default:
		return errResult("invalid_arguments", fmt.Sprintf("unsupported action %q", args.Action))
	}
}

func (s *Server) toolExcludes(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	var args struct {
		Action   string   `json:"action"`
		Excludes []string `json:"excludes"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "get"
	}

	if action == "get" {
		if _, denied := s.checkPolicy(ctx, 0, ""); denied != nil {
			return *denied
		}
		var resp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/adb/excludes", nil, &resp); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(resp)
	}
	if action == "set" {
		if _, denied := s.checkPolicy(ctx, 1, ""); denied != nil {
			return *denied
		}
		if args.Excludes == nil {
			args.Excludes = []string{}
		}
		var resp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPut, "/api/v1/adb/excludes", map[string]any{"excludes": args.Excludes}, &resp); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(resp)
	}
	return errResult("invalid_arguments", fmt.Sprintf("unsupported action %q", action))
}

func (s *Server) toolExport(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	var args struct {
		Action     string   `json:"action"`
		SnapshotID string   `json:"snapshot_id"`
		Target     string   `json:"target"`
		DestDir    string   `json:"dest_dir"`
		Serial     string   `json:"serial"`
		Paths      []string `json:"paths"`
		Wait       bool     `json:"wait"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "start"
	}

	if action == "status" {
		if _, denied := s.checkPolicy(ctx, 0, ""); denied != nil {
			return *denied
		}
		var st map[string]any
		if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/restore/status", nil, &st); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(st)
	}

	if _, denied := s.checkPolicy(ctx, 1, ""); denied != nil {
		return *denied
	}

	if action == "cancel" {
		var resp map[string]any
		if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/restore/cancel", map[string]any{}, &resp); err != nil {
			return wrapDaemonErr(err)
		}
		return okJSON(resp)
	}
	if action != "start" {
		return errResult("invalid_arguments", fmt.Sprintf("unsupported action %q", action))
	}

	snapID := strings.TrimSpace(args.SnapshotID)
	if snapID == "" {
		snapID = "latest"
	}
	target := strings.ToLower(strings.TrimSpace(args.Target))
	if target == "" {
		target = "local"
	}

	// Enforce non-destructive export: conflict="skip" always; ADB target strictly confined to Safe Sandbox.
	req := map[string]any{
		"conflict": "skip",
	}
	if len(args.Paths) > 0 {
		req["paths"] = args.Paths
	}

	switch target {
	case "local":
		dest := strings.TrimSpace(args.DestDir)
		if dest == "" {
			return errResult("invalid_arguments", "dest_dir is required when target='local'")
		}
		if err := validateSafeLocalExportDir(dest); err != nil {
			return errResult("invalid_arguments", err.Error())
		}
		req["target"] = "local"
		req["dest_dir"] = dest
	case "sandbox":
		// Resolve actual snapshot ID for deterministic short-id sandbox path.
		var snap struct {
			ID string `json:"id"`
		}
		if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/snapshots/"+url.PathEscape(snapID), nil, &snap); err != nil {
			return wrapDaemonErr(err)
		}
		shortID := sanitizeSandboxSegment(snap.ID)
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		if shortID == "" {
			shortID = "latest"
		}
		req["target"] = "adb"
		req["remote_root"] = "/sdcard/DroidShadow_TestRestore/" + shortID
		req["write_nomedia"] = true
		if ser := strings.TrimSpace(args.Serial); ser != "" {
			req["serial"] = ser
		}
	default:
		return errResult("invalid_arguments", "target must be 'local' or 'sandbox' (live /sdcard overwrite is forbidden via MCP)")
	}

	var startResp map[string]any
	if err := s.client.DoJSON(ctx, http.MethodPost, "/api/v1/snapshots/"+url.PathEscape(snapID)+"/restore", req, &startResp); err != nil {
		return wrapDaemonErr(err)
	}
	if !args.Wait {
		return okJSON(startResp)
	}

	deadline := time.Now().Add(55 * time.Second)
	for {
		var st map[string]any
		if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/restore/status", nil, &st); err != nil {
			return wrapDaemonErr(err)
		}
		if state, _ := st["state"].(string); state != "running" || time.Now().After(deadline) {
			return okJSON(st)
		}
		select {
		case <-ctx.Done():
			return okJSON(st)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (s *Server) toolQueryPersonalData(ctx context.Context, rawArgs json.RawMessage) ToolCallResult {
	var args struct {
		Kind       string `json:"kind"`
		SnapshotID string `json:"snapshot_id"`
		Query      string `json:"query"`
		Limit      int    `json:"limit"`
	}
	if err := decodeArgs(rawArgs, &args); err != nil {
		return errResult("invalid_arguments", err.Error())
	}
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if !slices.Contains(api.AllowedSensitiveKinds, kind) {
		return errResult("invalid_arguments", fmt.Sprintf("kind must be one of %v", api.AllowedSensitiveKinds))
	}

	if _, denied := s.checkPolicy(ctx, 2, kind); denied != nil {
		return *denied
	}

	snapID := strings.TrimSpace(args.SnapshotID)
	if snapID == "" {
		snapID = "latest"
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}

	var records []map[string]any
	endpoint := fmt.Sprintf("/api/v1/snapshots/%s/structured/%s", url.PathEscape(snapID), url.PathEscape(kind))
	if err := s.client.DoJSON(ctx, http.MethodGet, endpoint, nil, &records); err != nil {
		return wrapDaemonErr(err)
	}

	q := strings.ToLower(strings.TrimSpace(args.Query))
	matched := make([]map[string]any, 0, min(limit, len(records)))
	totalMatches := 0
	for _, rec := range records {
		if q != "" {
			raw, _ := json.Marshal(rec)
			if !strings.Contains(strings.ToLower(string(raw)), q) {
				continue
			}
		}
		totalMatches++
		if len(matched) < limit {
			if kind == "sms" {
				if body, ok := rec["body"].(string); ok {
					rec["body"] = redactOTP(body)
				}
			}
			matched = append(matched, rec)
		}
	}

	return okJSON(map[string]any{
		"snapshot_id":   snapID,
		"kind":          kind,
		"otp_redacted":  kind == "sms",
		"total_records": len(records),
		"total_matches": totalMatches,
		"returned":      len(matched),
		"records":       matched,
	})
}

func sanitizeSandboxSegment(raw string) string {
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func validateSafeLocalExportDir(raw string) error {
	expanded, err := api.ExpandHomePath(raw)
	if err != nil {
		return err
	}
	clean := filepath.Clean(expanded)
	if clean == string(filepath.Separator) || clean == "." {
		return errors.New("dest_dir cannot be filesystem root")
	}
	slashed := strings.ToLower(filepath.ToSlash(clean))
	blockedPrefixes := []string{"/etc", "/system", "/usr", "/bin", "/sbin", "/private/etc", "c:/windows"}
	for _, prefix := range blockedPrefixes {
		if slashed == prefix || strings.HasPrefix(slashed, prefix+"/") {
			return fmt.Errorf("dest_dir %q targets a protected system directory", raw)
		}
	}
	blockedSegments := []string{"/.ssh", "/.gnupg", "/.aws", "/.kube"}
	for _, seg := range blockedSegments {
		if strings.HasSuffix(slashed, seg) || strings.Contains(slashed, seg+"/") {
			return fmt.Errorf("dest_dir %q targets a protected credential directory", raw)
		}
	}
	return nil
}

func (s *Server) readResource(ctx context.Context, uri string) (string, string, error) {
	switch uri {
	case "droidshadow://status":
		res := s.toolStatus(ctx)
		if res.IsError {
			return "", "", errors.New(res.Content[0].Text)
		}
		return "application/json", res.Content[0].Text, nil
	case "droidshadow://devices":
		res := s.toolDevices(ctx, nil)
		if res.IsError {
			return "", "", errors.New(res.Content[0].Text)
		}
		return "application/json", res.Content[0].Text, nil
	case "droidshadow://policy":
		policy, err := s.client.FetchPolicy(ctx)
		if err != nil {
			return "", "", err
		}
		b, _ := json.MarshalIndent(policy, "", "  ")
		return "application/json", string(b), nil
	case "droidshadow://drill-report":
		if _, denied := s.checkPolicy(ctx, 0, ""); denied != nil {
			return "", "", errors.New(denied.Content[0].Text)
		}
		var rep struct {
			Markdown string `json:"markdown"`
		}
		if err := s.client.DoJSON(ctx, http.MethodGet, "/api/v1/drill/preview/report", nil, &rep); err != nil {
			return "", "", err
		}
		return "text/markdown", rep.Markdown, nil
	default:
		return "", "", fmt.Errorf("unknown resource URI %q", uri)
	}
}

func compactBackupStatus(st map[string]any) map[string]any {
	if st == nil {
		return nil
	}
	if snap, ok := st["snapshot"].(map[string]any); ok && snap != nil {
		if files, hasFiles := snap["files"].([]any); hasFiles {
			snap["files_count"] = len(files)
			delete(snap, "files")
		}
		if structured, ok := snap["structured"].(map[string]any); ok && len(structured) > 0 {
			kinds := make([]string, 0, len(structured))
			for k := range structured {
				kinds = append(kinds, k)
			}
			slices.Sort(kinds)
			snap["structured_kinds"] = kinds
			delete(snap, "structured")
		}
	}
	if warnings, ok := st["warnings"].([]any); ok {
		const maxWarnings = 20
		if len(warnings) > maxWarnings {
			st["warnings_total"] = len(warnings)
			st["warnings_truncated"] = len(warnings) - maxWarnings
			st["warnings"] = warnings[:maxWarnings]
		}
	}
	return st
}

func decodeArgs(raw json.RawMessage, dst any) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	return json.Unmarshal(raw, dst)
}
