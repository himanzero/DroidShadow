package api

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/repo"
)

const drillProgressThrottle = 150 * time.Millisecond

// DrillJobState tracks the live lifecycle, progress, and sanitized results of a verify or dry-run drill job.
type DrillJobState struct {
	State       string                         `json:"state"` // idle | running | succeeded | failed | canceled
	Mode        string                         `json:"mode,omitempty"` // vault_verify | snapshot_dry_run
	SnapshotID  string                         `json:"snapshot_id,omitempty"`
	Target      string                         `json:"target,omitempty"`
	Destination string                         `json:"destination,omitempty"`
	Serial      string                         `json:"serial,omitempty"`
	Conflict    string                         `json:"conflict,omitempty"`
	Phase       string                         `json:"phase,omitempty"`
	Current     int                            `json:"current"`
	Total       int                            `json:"total"`
	Path        string                         `json:"path,omitempty"`
	StartedAt   *time.Time                     `json:"started_at,omitempty"`
	FinishedAt  *time.Time                     `json:"finished_at,omitempty"`
	Error       string                         `json:"error,omitempty"`
	Verify      *repo.VerifyReport             `json:"verify,omitempty"`
	Structured  []repo.StructuredDatasetMetric `json:"structured,omitempty"`
	TargetDiff  *repo.TargetDiffResult         `json:"target_diff,omitempty"`
	HasReport   bool                           `json:"has_report"`
}

type vaultVerifyReq struct {
	SnapshotID string `json:"snapshot_id"`
}

type snapshotDryRunReq struct {
	VerifyChunks     *bool    `json:"verify_chunks"`
	VerifyStructured *bool    `json:"verify_structured"`
	Target           string   `json:"target"`      // "none" (default) | "local" | "adb"
	DestDir          string   `json:"dest_dir"`    // used when target == "local"
	Serial           string   `json:"serial"`      // used when target == "adb"
	RemoteRoot       string   `json:"remote_root"` // used when target == "adb"
	Paths            []string `json:"paths"`       // empty => full snapshot
	Conflict         string   `json:"conflict"`    // "skip" (default) | "overwrite"
}

type cleanupSandboxReq struct {
	Serial     string `json:"serial"`
	SandboxDir string `json:"sandbox_dir"`
}

func copyDrillState(st DrillJobState) DrillJobState {
	cp := st
	if st.Verify != nil {
		vCopy := *st.Verify
		if st.Verify.Issues != nil {
			vCopy.Issues = append([]repo.VerifyIssue(nil), st.Verify.Issues...)
		}
		cp.Verify = &vCopy
	}
	if st.Structured != nil {
		cp.Structured = append([]repo.StructuredDatasetMetric(nil), st.Structured...)
	}
	if st.TargetDiff != nil {
		dCopy := *st.TargetDiff
		if st.TargetDiff.SampleConflicts != nil {
			dCopy.SampleConflicts = append([]string(nil), st.TargetDiff.SampleConflicts...)
		}
		if st.TargetDiff.Warnings != nil {
			dCopy.Warnings = append([]string(nil), st.TargetDiff.Warnings...)
		}
		cp.TargetDiff = &dCopy
	}
	return cp
}

func (s *Server) isDrillRunning() bool {
	s.drillMu.Lock()
	running := s.drillState.State == "running"
	s.drillMu.Unlock()
	return running
}

func (s *Server) resetDrillState() {
	s.drillMu.Lock()
	cancel := s.drillCancel
	s.drillCancel = nil
	s.drillReportMD = ""
	s.drillState = DrillJobState{State: "idle"}
	cp := copyDrillState(s.drillState)
	s.drillMu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.publishEvent("drill_state", cp)
}

func (s *Server) handleVaultVerify(w http.ResponseWriter, r *http.Request) {
	activeRepo := s.requireRepo(w)
	if activeRepo == nil {
		return
	}
	if s.isADBBackupRunning() {
		writeCodeError(w, http.StatusConflict, "cannot run verification while an ADB backup is running", "backup_running")
		return
	}

	var req vaultVerifyReq
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}

	snapID := strings.TrimSpace(req.SnapshotID)
	var devID, devModel string
	if snapID != "" {
		snap, err := activeRepo.GetSnapshot(snapID)
		if err != nil {
			if errors.Is(err, repo.ErrSnapshotNotFound) {
				writeError(w, http.StatusNotFound, err.Error())
				return
			}
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		snapID = snap.ID
		devID = snap.DeviceID
		devModel = snap.DeviceModel
	}

	s.drillMu.Lock()
	if s.drillState.State == "running" {
		s.drillMu.Unlock()
		writeCodeError(w, http.StatusConflict, "a verification or dry-run job is already running", "drill_running")
		return
	}

	now := time.Now().UTC()
	ctx, cancel := context.WithCancel(context.Background())
	s.drillCancel = cancel
	s.drillReportMD = ""
	s.drillState = DrillJobState{
		State:      "running",
		Mode:       "vault_verify",
		SnapshotID: snapID,
		Phase:      "verifying_chunks",
		StartedAt:  &now,
	}
	initialCopy := copyDrillState(s.drillState)
	s.drillWG.Add(1)
	s.drillMu.Unlock()
	s.publishEvent("drill_state", initialCopy)

	go func() {
		defer s.drillWG.Done()
		defer cancel()

		var lastEmit time.Time
		rep, runErr := repo.Verify(ctx, activeRepo, repo.VerifyOptions{
			SnapshotID:      snapID,
			CheckFiles:      true,
			CheckStructured: true,
			Progress: func(ev repo.VerifyProgress) {
				nowEmit := time.Now()
				s.drillMu.Lock()
				var cp *DrillJobState
				if s.drillState.State == "running" {
					phaseChanged := s.drillState.Phase != ev.Phase
					s.drillState.Phase = ev.Phase
					s.drillState.Current = ev.Current
					s.drillState.Total = ev.Total
					s.drillState.Path = ev.Path
					if phaseChanged || ev.Current == ev.Total || nowEmit.Sub(lastEmit) >= drillProgressThrottle {
						lastEmit = nowEmit
						copied := copyDrillState(s.drillState)
						cp = &copied
					}
				}
				s.drillMu.Unlock()
				if cp != nil {
					s.publishEvent("drill_state", *cp)
				}
			},
		})

		var reportMD string
		if rep != nil {
			reportMD = repo.BuildSanitizedDrillReportMarkdown(repo.DrillReportInput{
				Mode:        "vault_verify",
				SnapshotID:  snapID,
				DeviceID:    devID,
				DeviceModel: devModel,
				GeneratedAt: time.Now().UTC(),
				Verify:      rep,
			})
		}

		doneAt := time.Now().UTC()
		s.drillMu.Lock()
		s.drillState.FinishedAt = &doneAt
		s.drillState.Verify = rep
		s.drillReportMD = reportMD
		s.drillState.HasReport = reportMD != ""
		if runErr != nil {
			if errors.Is(runErr, context.Canceled) {
				s.drillState.State = "canceled"
				s.drillState.Error = "verification canceled"
			} else {
				s.drillState.State = "failed"
				s.drillState.Error = runErr.Error()
			}
		} else {
			s.drillState.State = "succeeded"
			s.drillState.Phase = "done"
		}
		finalCopy := copyDrillState(s.drillState)
		s.drillCancel = nil
		s.drillMu.Unlock()

		s.publishEvent("drill_state", finalCopy)
	}()

	writeJSON(w, http.StatusAccepted, initialCopy)
}

func (s *Server) handleSnapshotDryRun(w http.ResponseWriter, r *http.Request) {
	activeRepo := s.requireRepo(w)
	if activeRepo == nil {
		return
	}

	var req snapshotDryRunReq
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}

	verifyChunks := true
	if req.VerifyChunks != nil {
		verifyChunks = *req.VerifyChunks
	}
	verifyStructured := true
	if req.VerifyStructured != nil {
		verifyStructured = *req.VerifyStructured
	}

	target := strings.ToLower(strings.TrimSpace(req.Target))
	if target == "" {
		target = "none"
	}
	if target != "none" && target != "local" && target != "adb" {
		writeError(w, http.StatusBadRequest, "target must be \"none\", \"local\", or \"adb\"")
		return
	}

	conflict := strings.ToLower(strings.TrimSpace(req.Conflict))
	if conflict == "" {
		conflict = "skip"
	}
	if conflict != "skip" && conflict != "overwrite" {
		writeError(w, http.StatusBadRequest, "conflict must be \"skip\" or \"overwrite\"")
		return
	}

	if target == "local" && !isLoopbackRemote(r.RemoteAddr) {
		writeError(w, http.StatusForbidden, "local filesystem dry-run is restricted to localhost")
		return
	}

	snapID := r.PathValue("id")
	snap, err := activeRepo.GetSnapshot(snapID)
	if err != nil {
		if errors.Is(err, repo.ErrSnapshotNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := repo.SelectSnapshotEntries(snap, req.Paths); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var (
		destDir     string
		remoteRoot  string
		destination string
		adbClient   *adb.Client
	)
	if target == "local" {
		rawDest := strings.TrimSpace(req.DestDir)
		if rawDest == "" {
			rawDest = filepath.Join("~", "DroidShadowRestored", snap.ID)
		}
		expanded, expErr := ExpandHomePath(rawDest)
		if expErr != nil {
			writeError(w, http.StatusBadRequest, expErr.Error())
			return
		}
		destDir = expanded
		destination = expanded
	} else if target == "adb" {
		adbClient, err = s.resolveADBClient()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		remoteRoot = strings.TrimSpace(req.RemoteRoot)
		if remoteRoot == "" {
			remoteRoot = "/sdcard"
		}
		destination = remoteRoot
	}

	s.drillMu.Lock()
	if s.drillState.State == "running" {
		s.drillMu.Unlock()
		writeCodeError(w, http.StatusConflict, "a verification or dry-run job is already running", "drill_running")
		return
	}

	now := time.Now().UTC()
	ctx, cancel := context.WithCancel(context.Background())
	s.drillCancel = cancel
	s.drillReportMD = ""
	s.drillState = DrillJobState{
		State:       "running",
		Mode:        "snapshot_dry_run",
		SnapshotID:  snap.ID,
		Target:      target,
		Destination: destination,
		Serial:      strings.TrimSpace(req.Serial),
		Conflict:    conflict,
		Phase:       "starting",
		StartedAt:   &now,
	}
	initialCopy := copyDrillState(s.drillState)
	s.drillWG.Add(1)
	s.drillMu.Unlock()
	s.publishEvent("drill_state", initialCopy)

	pathsCopy := append([]string(nil), req.Paths...)
	serialCopy := strings.TrimSpace(req.Serial)

	go func() {
		defer s.drillWG.Done()
		defer cancel()

		var (
			verifyRep  *repo.VerifyReport
			structured []repo.StructuredDatasetMetric
			targetDiff *repo.TargetDiffResult
			runErr     error
		)

		emitProgress := func(phase string, cur, tot int, p string, force bool, lastEmit *time.Time) {
			nowEmit := time.Now()
			s.drillMu.Lock()
			var cp *DrillJobState
			if s.drillState.State == "running" {
				phaseChanged := s.drillState.Phase != phase
				s.drillState.Phase = phase
				s.drillState.Current = cur
				s.drillState.Total = tot
				s.drillState.Path = p
				if force || phaseChanged || (tot > 0 && cur == tot) || nowEmit.Sub(*lastEmit) >= drillProgressThrottle {
					*lastEmit = nowEmit
					copied := copyDrillState(s.drillState)
					cp = &copied
				}
			}
			s.drillMu.Unlock()
			if cp != nil {
				s.publishEvent("drill_state", *cp)
			}
		}

		var lastEmit time.Time

		if verifyChunks {
			verifyRep, runErr = repo.Verify(ctx, activeRepo, repo.VerifyOptions{
				SnapshotID:      snap.ID,
				Paths:           pathsCopy,
				CheckFiles:      true,
				CheckStructured: false,
				Progress: func(ev repo.VerifyProgress) {
					emitProgress("verifying_chunks", ev.Current, ev.Total, ev.Path, false, &lastEmit)
				},
			})
		}

		if runErr == nil && verifyStructured && len(snap.Structured) > 0 {
			var sIssues []repo.VerifyIssue
			structured, sIssues, runErr = repo.VerifyAndExtractStructuredMetrics(ctx, activeRepo, snap, func(kind string, idx, total int) {
				emitProgress("verifying_structured", idx, total, kind, true, &lastEmit)
			})
			if verifyRep != nil && len(structured) > 0 {
				verifyRep.StructuredChecked = len(structured)
				for _, m := range structured {
					if m.Status == "failed" {
						verifyRep.StructuredFailed++
					}
				}
				for _, iss := range sIssues {
					if len(verifyRep.Issues) < 200 {
						verifyRep.Issues = append(verifyRep.Issues, iss)
					} else {
						verifyRep.TruncatedIssues++
					}
				}
				if verifyRep.StructuredFailed > 0 {
					verifyRep.Status = "failed"
				}
			}
		}

		if runErr == nil && target != "none" {
			emitProgress("diffing_target", 0, 0, destination, true, &lastEmit)
			onDiffProgress := func(ev repo.RestoreProgress) {
				emitProgress("diffing_target", ev.Current, ev.Total, ev.Path, false, &lastEmit)
			}
			if target == "local" {
				targetDiff, runErr = repo.DryRunLocalRestore(ctx, activeRepo, repo.RestoreOptions{
					SnapshotID: snap.ID,
					DestDir:    destDir,
					Paths:      pathsCopy,
					Conflict:   conflict,
					Progress:   onDiffProgress,
				})
			} else {
				targetDiff, runErr = adb.DryRunRestoreToDevice(ctx, adbClient, activeRepo, adb.RestoreOptions{
					Serial:     serialCopy,
					SnapshotID: snap.ID,
					RemoteRoot: remoteRoot,
					Paths:      pathsCopy,
					Conflict:   conflict,
					Progress:   onDiffProgress,
				})
			}
		}

		reportMD := repo.BuildSanitizedDrillReportMarkdown(repo.DrillReportInput{
			Mode:        "snapshot_dry_run",
			SnapshotID:  snap.ID,
			DeviceID:    snap.DeviceID,
			DeviceModel: snap.DeviceModel,
			GeneratedAt: time.Now().UTC(),
			Verify:      verifyRep,
			Structured:  structured,
			TargetDiff:  targetDiff,
		})

		doneAt := time.Now().UTC()
		s.drillMu.Lock()
		s.drillState.FinishedAt = &doneAt
		s.drillState.Verify = verifyRep
		s.drillState.Structured = structured
		s.drillState.TargetDiff = targetDiff
		s.drillReportMD = reportMD
		s.drillState.HasReport = reportMD != ""
		if runErr != nil {
			if errors.Is(runErr, context.Canceled) {
				s.drillState.State = "canceled"
				s.drillState.Error = "dry-run canceled"
			} else {
				s.drillState.State = "failed"
				s.drillState.Error = runErr.Error()
			}
		} else {
			s.drillState.State = "succeeded"
			s.drillState.Phase = "done"
		}
		finalCopy := copyDrillState(s.drillState)
		s.drillCancel = nil
		s.drillMu.Unlock()

		s.publishEvent("drill_state", finalCopy)
	}()

	writeJSON(w, http.StatusAccepted, initialCopy)
}

func (s *Server) handleDrillStatus(w http.ResponseWriter, r *http.Request) {
	s.drillMu.Lock()
	cp := copyDrillState(s.drillState)
	s.drillMu.Unlock()
	writeJSON(w, http.StatusOK, cp)
}

func (s *Server) handleDrillCancel(w http.ResponseWriter, r *http.Request) {
	s.drillMu.Lock()
	cancel := s.drillCancel
	running := s.drillState.State == "running"
	cp := copyDrillState(s.drillState)
	s.drillMu.Unlock()

	if running && cancel != nil {
		cancel()
	}
	writeJSON(w, http.StatusOK, cp)
}

func (s *Server) handleDrillClear(w http.ResponseWriter, r *http.Request) {
	if s.isDrillRunning() {
		writeCodeError(w, http.StatusConflict, "cannot clear drill state while a drill job is running", "drill_running")
		return
	}
	s.resetDrillState()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDrillPreviewGet(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRemote(r.RemoteAddr) {
		writeError(w, http.StatusForbidden, "drill preview is restricted to localhost")
		return
	}
	activeRepo := s.requireRepo(w)
	if activeRepo == nil {
		return
	}

	kind := strings.TrimSpace(r.PathValue("kind"))
	if kind == "" {
		writeError(w, http.StatusBadRequest, "preview kind is required")
		return
	}

	if kind == "report" {
		s.drillMu.Lock()
		md := s.drillReportMD
		snapID := s.drillState.SnapshotID
		s.drillMu.Unlock()
		if md == "" {
			writeError(w, http.StatusNotFound, "no drill report available in current session")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"kind":        "report",
			"snapshot_id": snapID,
			"markdown":    md,
		})
		return
	}

	snapID := strings.TrimSpace(r.URL.Query().Get("snapshot_id"))
	if snapID == "" {
		s.drillMu.Lock()
		snapID = s.drillState.SnapshotID
		s.drillMu.Unlock()
	}
	if snapID == "" {
		writeError(w, http.StatusBadRequest, "snapshot_id is required")
		return
	}

	snap, err := activeRepo.GetSnapshot(snapID)
	if err != nil {
		if errors.Is(err, repo.ErrSnapshotNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	seed := time.Now().UnixNano()
	if rawSeed := strings.TrimSpace(r.URL.Query().Get("seed")); rawSeed != "" {
		parsed, parseErr := strconv.ParseInt(rawSeed, 10, 64)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid seed")
			return
		}
		seed = parsed
	}

	preview, err := repo.RenderStructuredSampleMarkdown(activeRepo, snap, kind, seed)
	if err != nil {
		if errors.Is(err, repo.ErrSnapshotNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleADBCleanupSandbox(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRemote(r.RemoteAddr) {
		writeError(w, http.StatusForbidden, "ADB sandbox cleanup is restricted to localhost")
		return
	}
	var req cleanupSandboxReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	cleanSandbox, err := adb.ValidateSandboxPath(req.SandboxDir)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.isADBBackupRunning() {
		writeCodeError(w, http.StatusConflict, "cannot clean up sandbox while an ADB backup is running", "backup_running")
		return
	}
	adbClient, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	dev, err := adbClient.ResolveDevice(r.Context(), req.Serial)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := adbClient.CleanupSandboxDir(r.Context(), dev.Serial, cleanSandbox); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"serial":      dev.Serial,
		"sandbox_dir": cleanSandbox,
	})
}
