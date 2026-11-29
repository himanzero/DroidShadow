package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/repo"
)

// RestoreJobState tracks the live lifecycle and progress of an async local or ADB restore job.
type RestoreJobState struct {
	State         string     `json:"state"` // idle | running | succeeded | failed | canceled
	Target        string     `json:"target,omitempty"`
	SnapshotID    string     `json:"snapshot_id,omitempty"`
	DestDir       string     `json:"dest_dir,omitempty"`
	Serial        string     `json:"serial,omitempty"`
	RemoteRoot    string     `json:"remote_root,omitempty"`
	Conflict      string     `json:"conflict,omitempty"`
	Current       int        `json:"current"`
	Total         int        `json:"total"`
	Path          string     `json:"path,omitempty"`
	RestoredFiles int        `json:"restored_files"`
	SkippedFiles  int        `json:"skipped_files"`
	RestoredBytes int64      `json:"restored_bytes"`
	Warnings      []string   `json:"warnings,omitempty"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	Error         string     `json:"error,omitempty"`
}

type restoreStartReq struct {
	Target       string   `json:"target"`      // "local" or "adb"
	DestDir      string   `json:"dest_dir"`    // used when target == "local"
	Serial       string   `json:"serial"`      // used when target == "adb"
	RemoteRoot   string   `json:"remote_root"` // used when target == "adb"
	Paths        []string `json:"paths"`       // empty => full snapshot
	Conflict     string   `json:"conflict"`    // "skip" (default) or "overwrite"
	WriteNoMedia bool     `json:"write_nomedia"`
}

type snapshotZipReq struct {
	Paths []string `json:"paths"`
}

func isLoopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func copyRestoreState(st RestoreJobState) RestoreJobState {
	cp := st
	if st.Warnings != nil {
		cp.Warnings = append([]string(nil), st.Warnings...)
	}
	return cp
}

func (s *Server) isRestoreRunning() bool {
	s.restoreMu.Lock()
	running := s.restoreState.State == "running"
	s.restoreMu.Unlock()
	return running
}

func (s *Server) resetRestoreState() {
	s.restoreMu.Lock()
	s.restoreState = RestoreJobState{State: "idle"}
	cp := copyRestoreState(s.restoreState)
	s.restoreMu.Unlock()
	s.publishEvent("restore_state", cp)
}

func (s *Server) handleSnapshotRestore(w http.ResponseWriter, r *http.Request) {
	activeRepo := s.requireRepo(w)
	if activeRepo == nil {
		return
	}

	var req restoreStartReq
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}

	target := strings.ToLower(strings.TrimSpace(req.Target))
	if target == "" {
		target = "local"
	}
	if target != "local" && target != "adb" {
		writeError(w, http.StatusBadRequest, "target must be \"local\" or \"adb\"")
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
		writeError(w, http.StatusForbidden, "local filesystem restore is restricted to localhost")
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

	selected, err := repo.SelectSnapshotEntries(snap, req.Paths)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var (
		destDir    string
		remoteRoot string
		adbClient  *adb.Client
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
	} else {
		if s.isADBBackupRunning() {
			writeCodeError(w, http.StatusConflict, "cannot restore via ADB while an ADB backup is running", "backup_running")
			return
		}
		adbClient, err = s.resolveADBClient()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		remoteRoot = strings.TrimSpace(req.RemoteRoot)
		if remoteRoot == "" {
			remoteRoot = "/sdcard"
		}
	}

	s.restoreMu.Lock()
	if s.restoreState.State == "running" {
		s.restoreMu.Unlock()
		writeCodeError(w, http.StatusConflict, "a restore job is already running", "restore_running")
		return
	}

	now := time.Now().UTC()
	ctx, cancel := context.WithCancel(context.Background())
	s.restoreCancel = cancel
	s.restoreState = RestoreJobState{
		State:      "running",
		Target:     target,
		SnapshotID: snap.ID,
		DestDir:    destDir,
		Serial:     strings.TrimSpace(req.Serial),
		RemoteRoot: remoteRoot,
		Conflict:   conflict,
		Total:      len(selected),
		StartedAt:  &now,
	}
	initialCopy := copyRestoreState(s.restoreState)
	s.restoreWG.Add(1)
	s.restoreMu.Unlock()
	s.publishEvent("restore_state", initialCopy)

	pathsCopy := append([]string(nil), req.Paths...)
	serialCopy := strings.TrimSpace(req.Serial)
	writeNoMedia := req.WriteNoMedia

	go func() {
		defer s.restoreWG.Done()
		defer cancel()

		onProgress := func(ev repo.RestoreProgress) {
			s.restoreMu.Lock()
			var cp *RestoreJobState
			if s.restoreState.State == "running" {
				s.restoreState.Current = ev.Current
				s.restoreState.Total = ev.Total
				if ev.Path != "" {
					s.restoreState.Path = ev.Path
				}
				if ev.Skipped {
					s.restoreState.SkippedFiles++
				} else {
					s.restoreState.RestoredFiles++
					s.restoreState.RestoredBytes += ev.Bytes
				}
				copied := copyRestoreState(s.restoreState)
				cp = &copied
			}
			s.restoreMu.Unlock()
			if cp != nil {
				s.publishEvent("restore_state", *cp)
			}
		}

		var (
			restoredFiles int
			skippedFiles  int
			restoredBytes int64
			warnings      []string
			actualSerial  string
			actualRoot    string
			runErr        error
		)

		if target == "local" {
			var res *repo.RestoreResult
			res, runErr = repo.RestoreWithOptions(ctx, activeRepo, repo.RestoreOptions{
				SnapshotID: snap.ID,
				DestDir:    destDir,
				Paths:      pathsCopy,
				Conflict:   conflict,
				Progress:   onProgress,
			})
			if res != nil {
				restoredFiles = res.RestoredFiles
				skippedFiles = res.SkippedFiles
				restoredBytes = res.RestoredBytes
				warnings = res.Warnings
			}
		} else {
			var res *adb.RestoreResult
			res, runErr = adb.RestoreToDevice(ctx, adbClient, activeRepo, adb.RestoreOptions{
				Serial:       serialCopy,
				SnapshotID:   snap.ID,
				RemoteRoot:   remoteRoot,
				Paths:        pathsCopy,
				Conflict:     conflict,
				WriteNoMedia: writeNoMedia,
				SkipErrors:   true,
				Progress:     onProgress,
			})
			if res != nil {
				restoredFiles = res.RestoredFiles
				skippedFiles = res.SkippedFiles
				restoredBytes = res.RestoredBytes
				warnings = res.Warnings
				actualSerial = res.Serial
				actualRoot = res.RemoteRoot
			}
		}

		doneAt := time.Now().UTC()
		s.restoreMu.Lock()
		s.restoreState.FinishedAt = &doneAt
		s.restoreState.RestoredFiles = restoredFiles
		s.restoreState.SkippedFiles = skippedFiles
		s.restoreState.RestoredBytes = restoredBytes
		s.restoreState.Warnings = append([]string(nil), warnings...)
		if actualSerial != "" {
			s.restoreState.Serial = actualSerial
		}
		if actualRoot != "" {
			s.restoreState.RemoteRoot = actualRoot
		}
		if runErr != nil {
			if errors.Is(runErr, context.Canceled) {
				s.restoreState.State = "canceled"
				s.restoreState.Error = "restore canceled"
			} else {
				s.restoreState.State = "failed"
				s.restoreState.Error = runErr.Error()
			}
		} else {
			s.restoreState.State = "succeeded"
		}
		finalCopy := copyRestoreState(s.restoreState)
		s.restoreCancel = nil
		s.restoreMu.Unlock()

		s.publishEvent("restore_state", finalCopy)
	}()

	writeJSON(w, http.StatusAccepted, initialCopy)
}

func (s *Server) handleRestoreStatus(w http.ResponseWriter, r *http.Request) {
	s.restoreMu.Lock()
	cp := copyRestoreState(s.restoreState)
	s.restoreMu.Unlock()
	writeJSON(w, http.StatusOK, cp)
}

func (s *Server) handleRestoreCancel(w http.ResponseWriter, r *http.Request) {
	s.restoreMu.Lock()
	cancel := s.restoreCancel
	running := s.restoreState.State == "running"
	cp := copyRestoreState(s.restoreState)
	s.restoreMu.Unlock()

	if running && cancel != nil {
		cancel()
	}
	writeJSON(w, http.StatusOK, cp)
}

func (s *Server) handleSnapshotZip(w http.ResponseWriter, r *http.Request) {
	activeRepo := s.requireRepo(w)
	if activeRepo == nil {
		return
	}

	var req snapshotZipReq
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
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

	filename := fmt.Sprintf("droidshadow-%s.zip", snap.ID)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_ = repo.WriteZipArchive(r.Context(), activeRepo, snap.ID, req.Paths, w)
}
