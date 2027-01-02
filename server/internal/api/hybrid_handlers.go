package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/chunker"
	"droidshadow/server/internal/repo"
)

const (
	defaultHybridHandshakeTimeout  = 12 * time.Second
	defaultHybridInactivityTimeout = 5 * time.Minute
	maxHybridWarnings              = 200
)

var defaultHybridScopedSubtrees = []string{"Android/data", "Android/obb"}

type hybridAckReq struct {
	DeviceID     string   `json:"device_id"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type hybridAckResp struct {
	SessionID     string         `json:"session_id"`
	RepoID        string         `json:"repo_id"`
	BaselineID    string         `json:"baseline_id"`
	Chunker       chunker.Config `json:"chunker"`
	HashAlgorithm string         `json:"hash_algorithm"`
	Excludes      []string       `json:"excludes"`
}

type hybridDeclineReq struct {
	Reason string `json:"reason"`
}

type hybridCompleteReq struct {
	Warnings     []string `json:"warnings,omitempty"`
	SkippedFiles int      `json:"skipped_files,omitempty"`
}

func (s *Server) setActiveHybridSession(sess *Session) {
	s.activeHybridMu.Lock()
	s.activeHybridSession = sess
	s.activeHybridMu.Unlock()
}

func (s *Server) getActiveHybridSession() *Session {
	s.activeHybridMu.Lock()
	sess := s.activeHybridSession
	s.activeHybridMu.Unlock()
	return sess
}

func (s *Server) clearActiveHybridSession(sess *Session) {
	s.activeHybridMu.Lock()
	if s.activeHybridSession == sess {
		s.activeHybridSession = nil
	}
	s.activeHybridMu.Unlock()
}

func (s *Server) cancelActiveHybridSession() {
	if sess := s.getActiveHybridSession(); sess != nil {
		sess.MarkHybridCanceled()
	}
}

func (s *Server) hybridTimeouts() (handshake, inactivity time.Duration) {
	handshake = s.hybridHandshakeTimeout
	if handshake <= 0 {
		handshake = defaultHybridHandshakeTimeout
	}
	inactivity = s.hybridInactivityTimeout
	if inactivity <= 0 {
		inactivity = defaultHybridInactivityTimeout
	}
	return handshake, inactivity
}

func (s *Server) handleHybridAck(w http.ResponseWriter, r *http.Request) {
	active := s.requireRepo(w)
	if active == nil {
		return
	}

	certFP, ok := s.isAuthorizedMTLS(r)
	if !ok {
		writeCodeError(w, http.StatusUnauthorized, "authenticated LAN mTLS client certificate is required for hybrid sync", "mtls_required")
		return
	}

	sess, err := s.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	var req hybridAckReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	reqDeviceID := strings.TrimSpace(req.DeviceID)
	if reqDeviceID == "" {
		writeError(w, http.StatusBadRequest, "device_id is required")
		return
	}

	sess.mu.Lock()
	if !sess.IsHybrid {
		sess.mu.Unlock()
		writeError(w, http.StatusBadRequest, "session is not a managed hybrid session")
		return
	}
	if sess.HybridState == "canceled" || sess.HybridState == "declined" || sess.HybridState == "expired" || sess.HybridState == "completed" {
		sess.mu.Unlock()
		writeCodeError(w, http.StatusConflict, "hybrid session is no longer active", "session_canceled")
		return
	}
	if reqDeviceID != sess.ExpectedDeviceID {
		sess.mu.Unlock()
		writeCodeError(w, http.StatusForbidden, "hardware device_id does not match target hybrid session", "device_id_mismatch")
		return
	}
	if sess.HybridState == "active" && sess.PinnedCertFP != "" && sess.PinnedCertFP != certFP {
		sess.mu.Unlock()
		writeCodeError(w, http.StatusForbidden, "client certificate does not match pinned hybrid session peer", "cert_mismatch")
		return
	}
	sess.PinnedCertFP = certFP
	sess.HybridState = "active"
	sess.LastActivity = time.Now().UTC()
	excludesCopy := append([]string(nil), sess.Excludes...)
	baselineID := sess.BaselineID
	sessID := sess.ID
	sess.mu.Unlock()

	sess.SignalHybrid()
	s.updateHybridADBProgress(sess, "hybrid_mtls", 0, 0, "", true)

	writeJSON(w, http.StatusOK, hybridAckResp{
		SessionID:     sessID,
		RepoID:        active.RepoID(),
		BaselineID:    baselineID,
		Chunker:       active.Chunker().Config(),
		HashAlgorithm: "blake3",
		Excludes:      excludesCopy,
	})
}

func (s *Server) handleHybridDecline(w http.ResponseWriter, r *http.Request) {
	if s.requireRepo(w) == nil {
		return
	}

	certFP, ok := s.isAuthorizedMTLS(r)
	if !ok {
		writeCodeError(w, http.StatusUnauthorized, "authenticated LAN mTLS client certificate is required for hybrid sync", "mtls_required")
		return
	}

	sess, err := s.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	var req hybridDeclineReq
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}
	reason := sanitizeHybridReason(req.Reason)
	if reason == "" {
		reason = "companion_declined"
	}

	sess.mu.Lock()
	if !sess.IsHybrid {
		sess.mu.Unlock()
		writeError(w, http.StatusBadRequest, "session is not a managed hybrid session")
		return
	}
	if sess.PinnedCertFP != "" && sess.PinnedCertFP != certFP {
		sess.mu.Unlock()
		writeCodeError(w, http.StatusForbidden, "client certificate does not match pinned hybrid session peer", "cert_mismatch")
		return
	}
	if sess.HybridState == "pending_ack" || sess.HybridState == "active" {
		sess.HybridState = "declined"
		sess.HybridDeclineReason = reason
		sess.LastActivity = time.Now().UTC()
	}
	sess.mu.Unlock()

	sess.SignalHybrid()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"reason": reason,
	})
}

func (s *Server) handleHybridComplete(w http.ResponseWriter, r *http.Request) {
	if s.requireRepo(w) == nil {
		return
	}

	certFP, ok := s.isAuthorizedMTLS(r)
	if !ok {
		writeCodeError(w, http.StatusUnauthorized, "authenticated LAN mTLS client certificate is required for hybrid sync", "mtls_required")
		return
	}

	sess, err := s.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	var req hybridCompleteReq
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}

	sess.mu.Lock()
	if !sess.IsHybrid {
		sess.mu.Unlock()
		writeError(w, http.StatusBadRequest, "session is not a managed hybrid session")
		return
	}
	if sess.HybridState == "canceled" || sess.HybridState == "declined" || sess.HybridState == "expired" {
		sess.mu.Unlock()
		writeCodeError(w, http.StatusConflict, "hybrid session is no longer active", "session_canceled")
		return
	}
	if sess.HybridState == "pending_ack" {
		sess.mu.Unlock()
		writeCodeError(w, http.StatusConflict, "hybrid session not acknowledged", "hybrid_not_active")
		return
	}
	if sess.PinnedCertFP == "" || sess.PinnedCertFP != certFP {
		sess.mu.Unlock()
		writeCodeError(w, http.StatusForbidden, "client certificate does not match pinned hybrid session peer", "cert_mismatch")
		return
	}
	if sess.HybridState == "active" {
		sess.HybridState = "completed"
		sess.LastActivity = time.Now().UTC()
		if req.SkippedFiles > 0 {
			sess.HybridSkippedFiles = req.SkippedFiles
		}
		if len(req.Warnings) > 0 {
			limit := len(req.Warnings)
			if limit > maxHybridWarnings {
				limit = maxHybridWarnings
			}
			for _, wMsg := range req.Warnings[:limit] {
				if trimmed := strings.TrimSpace(wMsg); trimmed != "" {
					sess.HybridWarnings = append(sess.HybridWarnings, trimmed)
				}
			}
		}
	}
	sess.mu.Unlock()

	sess.SignalHybrid()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"state": "completed",
	})
}

func sanitizeHybridReason(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 80 {
		trimmed = trimmed[:80]
	}
	var b strings.Builder
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == ':' || r == ' ' {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func (s *Server) updateHybridADBProgress(sess *Session, phase string, current, total int, relPath string, immediate bool) {
	now := time.Now().UTC()
	var payload *ADBBackupState

	s.adbMu.Lock()
	if s.adbState.State == "running" {
		if phase != "" {
			s.adbState.Phase = phase
		}
		if total > 0 || current > 0 || phase == "hybrid_mtls" {
			s.adbState.Current = current
			if total > 0 {
				s.adbState.Total = total
			}
		}
		if relPath != "" {
			s.adbState.Path = relPath
		}
		s.adbState.Retry = nil
		if immediate || now.Sub(s.hybridProgressLastEmit) >= 250*time.Millisecond {
			s.hybridProgressLastEmit = now
			cp := copyADBState(s.adbState)
			payload = &cp
		}
	}
	s.adbMu.Unlock()

	if payload != nil {
		s.publishEvent("adb_backup", *payload)
	}
}

func (s *Server) setADBTransportMode(mode, fallbackReason string, phase string) {
	var payload *ADBBackupState
	s.adbMu.Lock()
	if s.adbState.State == "running" {
		s.adbState.TransportMode = mode
		s.adbState.FallbackReason = fallbackReason
		if phase != "" {
			s.adbState.Phase = phase
		}
		cp := copyADBState(s.adbState)
		payload = &cp
	}
	s.adbMu.Unlock()
	if payload != nil {
		s.publishEvent("adb_backup", *payload)
	}
}

type hybridRunOutcome struct {
	handled        bool
	fallbackReason string
	result         *adb.BackupResult
	err            error
}

// tryHybridWirelessBackup attempts Stage 1.6 Smart Hybrid Wireless Sync for a wireless ADB device:
// Phase A (Companion LAN mTLS for non-sandbox /sdcard + personal data) followed by
// Phase B (scoped Wi-Fi ADB for Android/data, Android/obb, installed_apps, homescreen_pages)
// merged into a single atomic snapshot.
//
// Returns handled=false when prerequisites are not met or Companion declines/times out before
// uploading any data, signaling handleADBBackupStart to fall back cleanly to full Wi-Fi ADB.
// Never falls back on user cancellation or after Phase A has already uploaded data.
func (s *Server) tryHybridWirelessBackup(
	ctx context.Context,
	client *adb.Client,
	activeRepo *repo.Repo,
	dev adb.Device,
	remoteRoot string,
	altDeviceIDs []string,
	effectiveExcludes []string,
	includeApps bool,
	allApps bool,
	includeCompanion bool,
	effectiveCaptureHomescreen bool,
	hybridMode string,
	progressFn func(adb.ProgressEvent),
) hybridRunOutcome {
	// USB Wired Bypass Invariant: never detour physical USB backups over wireless.
	if !adb.IsWirelessSerial(dev.Serial) {
		return hybridRunOutcome{handled: false}
	}
	if hybridMode == "adb_only" {
		return hybridRunOutcome{handled: false}
	}
	if !includeCompanion {
		return hybridRunOutcome{handled: false}
	}
	if remoteRoot != "/sdcard" {
		return hybridRunOutcome{handled: false, fallbackReason: "custom_remote_root"}
	}
	if s.tlsAuth == nil || len(s.tlsAuth.ListDevices()) == 0 {
		return hybridRunOutcome{handled: false, fallbackReason: "mtls_unpaired"}
	}

	// Ensure wireless ADB transport is alive and resolve hardware serial + Companion installation.
	infoCtx, infoCancel := context.WithTimeout(ctx, 10*time.Second)
	devInfo, infoErr := client.GetDeviceInfo(infoCtx, dev.Serial)
	infoCancel()
	if infoErr != nil {
		if ctx.Err() != nil {
			return hybridRunOutcome{handled: true, err: ctx.Err()}
		}
		return hybridRunOutcome{handled: false, fallbackReason: "device_info_unavailable"}
	}

	hwID := adb.ResolveHardwareSerial(dev.Serial, devInfo)
	if hwID == "" || strings.Contains(hwID, ":") {
		return hybridRunOutcome{handled: false, fallbackReason: "hardware_id_unavailable"}
	}

	instCtx, instCancel := context.WithTimeout(ctx, 8*time.Second)
	installed, instErr := client.IsPackageInstalled(instCtx, dev.Serial, "com.droidshadow.companion")
	instCancel()
	if instErr != nil || !installed {
		if ctx.Err() != nil {
			return hybridRunOutcome{handled: true, err: ctx.Err()}
		}
		return hybridRunOutcome{handled: false, fallbackReason: "companion_not_installed"}
	}

	displayModel := adb.ResolveDisplayModel(devInfo, dev.Model)
	baselineID, baselineFiles, baselineStructured, baseErr := adb.ResolveBaseline(activeRepo, hwID, dev.Serial, "", altDeviceIDs)
	if baseErr != nil {
		return hybridRunOutcome{handled: true, err: baseErr}
	}
	startChunkSeq := activeRepo.ChunkSeq()

	sess, sessErr := s.sessions.CreateHybrid(
		hwID,
		displayModel,
		devInfo.AndroidVersion,
		baselineID,
		baselineFiles,
		baselineStructured,
		effectiveExcludes,
		startChunkSeq,
	)
	if sessErr != nil {
		return hybridRunOutcome{handled: false, fallbackReason: "session_init_failed"}
	}
	s.setActiveHybridSession(sess)
	defer func() {
		sess.MarkHybridCanceled()
		s.clearActiveHybridSession(sess)
		s.sessions.Delete(sess.ID)
	}()

	s.setADBTransportMode("hybrid", "", "hybrid_handshake")

	activeSerial := prepareWirelessReverseSerial(ctx, client, dev.Serial, hwID)
	identity := adb.DeviceIdentity{
		HardwareDeviceID: hwID,
		DeviceModel:      displayModel,
	}
	trigCtx, trigCancel := context.WithTimeout(ctx, 10*time.Second)
	trigErr := client.TriggerCompanionHybridSync(trigCtx, activeSerial, sess.ID, identity)
	trigCancel()
	if trigErr != nil {
		if ctx.Err() != nil {
			return hybridRunOutcome{handled: true, err: ctx.Err()}
		}
		log.Printf("hybrid wireless sync: failed to trigger Companion on %s: %v (falling back to full Wi-Fi ADB)", activeSerial, trigErr)
		return hybridRunOutcome{handled: false, fallbackReason: "trigger_failed"}
	}

	handshakeTimeout, inactivityTimeout := s.hybridTimeouts()
	handshakeTimer := time.NewTimer(handshakeTimeout)
	defer handshakeTimer.Stop()

	// Step 1: Wait for mTLS /hybrid/ack or fast /hybrid/decline within handshake window.
handshakeLoop:
	for {
		sess.mu.Lock()
		st := sess.HybridState
		declineReason := sess.HybridDeclineReason
		sess.mu.Unlock()

		switch st {
		case "active", "completed":
			break handshakeLoop
		case "declined":
			log.Printf("hybrid wireless sync: Companion declined (%s); falling back to full Wi-Fi ADB", declineReason)
			return hybridRunOutcome{handled: false, fallbackReason: declineReason}
		case "canceled":
			return hybridRunOutcome{handled: true, err: context.Canceled}
		}

		select {
		case <-ctx.Done():
			sess.MarkHybridCanceled()
			return hybridRunOutcome{handled: true, err: ctx.Err()}
		case <-sess.WaitHybridNotify():
		case <-handshakeTimer.C:
			sess.mu.Lock()
			if sess.HybridState == "pending_ack" {
				sess.HybridState = "expired"
			}
			finalSt := sess.HybridState
			finalDecline := sess.HybridDeclineReason
			sess.mu.Unlock()
			if finalSt == "active" || finalSt == "completed" {
				break handshakeLoop
			}
			if finalSt == "declined" {
				return hybridRunOutcome{handled: false, fallbackReason: finalDecline}
			}
			log.Printf("hybrid wireless sync: handshake timed out after %s; falling back to full Wi-Fi ADB", handshakeTimeout)
			return hybridRunOutcome{handled: false, fallbackReason: "handshake_timeout"}
		}
	}

	// Step 2: Wait for Phase A (LAN mTLS non-sandbox /sdcard + personal data) completion.
	tickInterval := 5 * time.Second
	if inactivityTimeout < tickInterval {
		tickInterval = inactivityTimeout / 2
		if tickInterval < 10*time.Millisecond {
			tickInterval = 10 * time.Millisecond
		}
	}
	inactivityTicker := time.NewTicker(tickInterval)
	defer inactivityTicker.Stop()

phaseALoop:
	for {
		sess.mu.Lock()
		st := sess.HybridState
		declineReason := sess.HybridDeclineReason
		lastActivity := sess.LastActivity
		sess.mu.Unlock()

		switch st {
		case "completed":
			break phaseALoop
		case "declined":
			if !sess.HasHybridUploadProgress() {
				log.Printf("hybrid wireless sync: Companion declined pre-upload (%s); falling back to full Wi-Fi ADB", declineReason)
				return hybridRunOutcome{handled: false, fallbackReason: declineReason}
			}
			return s.finishHybridInterrupted(activeRepo, sess, devInfo, fmt.Errorf("hybrid Phase A declined after partial upload: %s", declineReason))
		case "canceled":
			return s.finishHybridInterrupted(activeRepo, sess, devInfo, context.Canceled)
		}

		if time.Since(lastActivity) >= inactivityTimeout {
			sess.mu.Lock()
			if sess.HybridState == "active" {
				sess.HybridState = "expired"
			}
			sess.mu.Unlock()
			if !sess.HasHybridUploadProgress() {
				log.Printf("hybrid wireless sync: Phase A timed out before uploading data; falling back to full Wi-Fi ADB")
				return hybridRunOutcome{handled: false, fallbackReason: "phase_a_timeout"}
			}
			return s.finishHybridInterrupted(activeRepo, sess, devInfo, fmt.Errorf("hybrid Phase A timed out after %s of inactivity", inactivityTimeout))
		}

		select {
		case <-ctx.Done():
			sess.MarkHybridCanceled()
			return s.finishHybridInterrupted(activeRepo, sess, devInfo, ctx.Err())
		case <-sess.WaitHybridNotify():
		case <-inactivityTicker.C:
		}
	}

	// Step 3: Phase B — Scoped Wi-Fi ADB strictly for Android/data, Android/obb,
	// installed_apps, device_info, and (after Phase A) homescreen_pages, merged into
	// one atomic immutable snapshot.
	phaseAFiles, phaseAUnchanged, phaseAStructured, phaseAWarnings, phaseASkipped := sess.SnapshotPhaseAResult()

	res, runErr := adb.BackupDevice(ctx, client, activeRepo, adb.BackupOptions{
		Serial:                activeSerial,
		DeviceID:              hwID,
		AltDeviceIDs:          altDeviceIDs,
		RemoteRoot:            remoteRoot,
		Excludes:              effectiveExcludes,
		ScopedSubtrees:        defaultHybridScopedSubtrees,
		PreloadedFiles:        phaseAFiles,
		PreloadedUnchanged:    phaseAUnchanged,
		PreloadedStructured:   phaseAStructured,
		PreloadedWarnings:     phaseAWarnings,
		PreloadedSkippedFiles: phaseASkipped,
		BaselineID:            baselineID,
		BaselineFiles:         baselineFiles,
		BaselineStructured:    baselineStructured,
		StartChunkSeq:         startChunkSeq,
		SnapshotTags:          []string{"hybrid-wireless"},
		Concurrency:           0,
		IncludeApps:           includeApps,
		IncludeSystemApps:     allApps,
		CaptureHomescreen:     effectiveCaptureHomescreen,
		SkipErrors:            true,
		Progress:              progressFn,
	})
	return hybridRunOutcome{
		handled: true,
		result:  res,
		err:     runErr,
	}
}

func (s *Server) finishHybridInterrupted(activeRepo *repo.Repo, sess *Session, devInfo adb.DeviceInfo, cause error) hybridRunOutcome {
	if !sess.HasHybridUploadProgress() {
		return hybridRunOutcome{handled: true, err: cause}
	}
	reason := cause.Error()
	if errors.Is(cause, context.Canceled) {
		reason = "backup canceled"
	}
	partialSnap, snapErr := sess.CommitHybridIncomplete(activeRepo, reason)
	if snapErr != nil || partialSnap == nil {
		return hybridRunOutcome{handled: true, err: cause}
	}
	_, _, _, warnings, skipped := sess.SnapshotPhaseAResult()
	return hybridRunOutcome{
		handled: true,
		result: &adb.BackupResult{
			Snapshot:     partialSnap,
			Device:       devInfo,
			Warnings:     warnings,
			SkippedFiles: skipped,
		},
		err: cause,
	}
}
