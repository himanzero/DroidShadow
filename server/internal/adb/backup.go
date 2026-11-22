package adb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"driodshadow/server/internal/repo"
)

// ProgressEvent reports live ADB scan/stream/commit milestones.
type ProgressEvent struct {
	Phase   string
	Current int
	Total   int
	Path    string
	Bytes   int64
}

// BackupOptions configures an incremental USB ADB device backup.
type BackupOptions struct {
	Serial            string
	RemoteRoot        string
	DeviceID          string
	AltDeviceIDs      []string
	ParentID          string
	Excludes          []string
	Concurrency       int
	IncludeApps       bool
	IncludeSystemApps bool
	SkipErrors        bool
	Progress          func(ProgressEvent)
}

// BackupResult summarizes the created snapshot, device metadata, and any non-fatal warnings.
type BackupResult struct {
	Snapshot     *repo.Snapshot `json:"snapshot"`
	Device       DeviceInfo     `json:"device"`
	Warnings     []string       `json:"warnings,omitempty"`
	SkippedFiles int            `json:"skipped_files"`
}

// BackupDevice scans remote files on a USB-connected Android device, skips unchanged files
// against the previous ADB snapshot, and streams changed/new files directly into r.
func BackupDevice(ctx context.Context, client *Client, r *repo.Repo, opts BackupOptions) (*BackupResult, error) {
	start := time.Now()

	if strings.TrimSpace(opts.RemoteRoot) == "" {
		opts.RemoteRoot = "/sdcard"
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = 4
	} else if concurrency > 16 {
		concurrency = 16
	}

	emit := func(ev ProgressEvent) {
		if opts.Progress != nil {
			opts.Progress(ev)
		}
	}

	dev, err := client.ResolveDevice(ctx, opts.Serial)
	if err != nil {
		return nil, err
	}

	var warnings []string
	devInfo, infoErr := client.GetDeviceInfo(ctx, dev.Serial)
	if infoErr != nil {
		warnings = append(warnings, fmt.Sprintf("failed to read full device properties: %v", infoErr))
		devInfo = DeviceInfo{
			Serial:     dev.Serial,
			Model:      dev.Model,
			MarketName: dev.Model,
		}
	}

	deviceID := strings.TrimSpace(opts.DeviceID)
	if deviceID == "" {
		deviceID = stableDeviceID(dev.Serial, devInfo)
	}
	displayModel := devInfo.MarketName
	if displayModel == "" {
		displayModel = devInfo.Model
	}
	if displayModel == "" {
		displayModel = dev.Model
	}

	baselineID, baselineFiles, baselineStructured, err := resolveBaseline(r, deviceID, dev.Serial, opts.ParentID, displayModel, opts.AltDeviceIDs)
	if err != nil {
		return nil, err
	}

	emit(ProgressEvent{Phase: "scan", Path: opts.RemoteRoot})
	remoteFiles, scanWarnings, err := client.ScanRemoteFiles(ctx, dev.Serial, opts.RemoteRoot, opts.Excludes)
	if err != nil {
		return nil, err
	}
	warnings = append(warnings, scanWarnings...)

	var (
		filesMu      sync.Mutex
		files        = make([]repo.FileEntry, 0, len(remoteFiles))
		toTransfer   []RemoteFile
		stats        repo.SnapshotStats
		skippedFiles int
	)

	for _, rf := range remoteFiles {
		if prev, ok := baselineFiles[rf.RelPath]; ok && prev.Size == rf.Size && sameFileMtime(prev.MtimeNs, rf.MtimeNs) {
			prev.Mode = rf.Mode
			files = append(files, prev)
			stats.TotalFiles++
			stats.UnchangedFiles++
			stats.TotalBytes += rf.Size
			stats.ReusedChunks += len(prev.Chunks)
			continue
		}
		toTransfer = append(toTransfer, rf)
	}

	emit(ProgressEvent{Phase: "pull", Current: 0, Total: len(toTransfer)})

	if len(toTransfer) > 0 {
		poolCtx, cancelPool := context.WithCancel(ctx)
		defer cancelPool()

		jobs := make(chan RemoteFile)
		var (
			wg       sync.WaitGroup
			firstErr error
			errOnce  sync.Once
			doneCnt  int
		)

		for w := 0; w < concurrency; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for rf := range jobs {
					if poolCtx.Err() != nil {
						return
					}

					entry, res, streamErr := streamSingleRemoteFile(poolCtx, client, dev.Serial, rf, r)
					filesMu.Lock()
					doneCnt++
					cur := doneCnt
					if streamErr != nil {
						if opts.SkipErrors && poolCtx.Err() == nil && !isFatalADBDisconnectErr(streamErr) {
							skippedFiles++
							warnings = append(warnings, fmt.Sprintf("skipped %s: %v", rf.RelPath, streamErr))
						} else {
							errOnce.Do(func() {
								firstErr = fmt.Errorf("pull %s: %w", rf.RelPath, streamErr)
								cancelPool()
							})
						}
						filesMu.Unlock()
						emit(ProgressEvent{Phase: "pull", Current: cur, Total: len(toTransfer), Path: rf.RelPath})
						continue
					}

					files = append(files, entry)
					stats.TotalFiles++
					stats.ChangedFiles++
					stats.TotalBytes += rf.Size
					stats.NewChunks += res.NewChunks
					stats.ReusedChunks += res.ReusedChunks
					stats.UploadedBytes += res.UploadedBytes
					stats.StoredBytes += res.StoredBytes
					filesMu.Unlock()

					emit(ProgressEvent{
						Phase:   "pull",
						Current: cur,
						Total:   len(toTransfer),
						Path:    rf.RelPath,
						Bytes:   rf.Size,
					})
				}
			}()
		}

		for _, rf := range toTransfer {
			select {
			case <-poolCtx.Done():
			case jobs <- rf:
			}
			if poolCtx.Err() != nil {
				break
			}
		}
		close(jobs)
		wg.Wait()

		if firstErr != nil {
			var partialRes *BackupResult
			if len(files) > 0 {
				sort.Slice(files, func(i, j int) bool {
					return files[i].Path < files[j].Path
				})
				if stats.TotalBytes >= stats.UploadedBytes {
					stats.DedupSavedBytes = stats.TotalBytes - stats.UploadedBytes
				}
				stats.DurationMs = time.Since(start).Milliseconds()
				partialSnap := &repo.Snapshot{
					ParentID:        baselineID,
					DeviceID:        deviceID,
					DeviceModel:     displayModel,
					Source:          "adb",
					CreatedAt:       time.Now().UTC(),
					Files:           files,
					Stats:           stats,
					Tags:            []string{"usb-adb", "interrupted"},
					Incomplete:      true,
					SkippedFiles:    skippedFiles,
					InterruptReason: firstErr.Error(),
				}
				if writeErr := r.WriteSnapshot(partialSnap); writeErr == nil {
					partialRes = &BackupResult{
						Snapshot:     partialSnap,
						Device:       devInfo,
						Warnings:     warnings,
						SkippedFiles: skippedFiles,
					}
				}
			}
			return partialRes, firstErr
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}

	structured := make(map[string]repo.BlobRef)
	for k, ref := range baselineStructured {
		structured[k] = ref
		stats.TotalBytes += ref.Size
		stats.ReusedChunks += len(ref.Chunks)
	}
	if err := storeStructuredJSON(r, structured, "device_info", devInfo, &stats); err != nil {
		return nil, fmt.Errorf("store device_info: %w", err)
	}

	if opts.IncludeApps {
		emit(ProgressEvent{Phase: "apps"})
		apps, appsErr := client.ListInstalledApps(ctx, dev.Serial, opts.IncludeSystemApps)
		if appsErr != nil {
			if opts.SkipErrors {
				warnings = append(warnings, fmt.Sprintf("skipped installed_apps: %v", appsErr))
			} else {
				return nil, appsErr
			}
		} else {
			if err := storeStructuredJSON(r, structured, "installed_apps", apps, &stats); err != nil {
				return nil, fmt.Errorf("store installed_apps: %w", err)
			}
		}
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})

	if stats.TotalBytes >= stats.UploadedBytes {
		stats.DedupSavedBytes = stats.TotalBytes - stats.UploadedBytes
	}
	stats.DurationMs = time.Since(start).Milliseconds()

	emit(ProgressEvent{Phase: "commit"})
	snap := &repo.Snapshot{
		ParentID:     baselineID,
		DeviceID:     deviceID,
		DeviceModel:  displayModel,
		Source:       "adb",
		CreatedAt:    time.Now().UTC(),
		Files:        files,
		Structured:   structured,
		Stats:        stats,
		Tags:         []string{"usb-adb"},
		Incomplete:   false,
		SkippedFiles: skippedFiles,
	}
	if err := r.WriteSnapshot(snap); err != nil {
		return nil, err
	}

	return &BackupResult{
		Snapshot:     snap,
		Device:       devInfo,
		Warnings:     warnings,
		SkippedFiles: skippedFiles,
	}, nil
}

func stableDeviceID(transportSerial string, info DeviceInfo) string {
	if hw := strings.TrimSpace(info.HardwareSerial); hw != "" {
		return hw
	}
	if mdnsSerial := extractMDNSSerial(transportSerial); mdnsSerial != "" {
		return mdnsSerial
	}
	return transportSerial
}

// extractMDNSSerial parses the hardware serial from an ADB mDNS transport ID such as
// "adb-ABC12345-xyz._adb-tls-connect._tcp".
func extractMDNSSerial(serial string) string {
	if !strings.HasPrefix(serial, "adb-") || !strings.Contains(serial, "._adb") {
		return ""
	}
	rest := strings.TrimPrefix(serial, "adb-")
	if idx := strings.Index(rest, "._"); idx > 0 {
		rest = rest[:idx]
	}
	if dash := strings.LastIndex(rest, "-"); dash > 0 {
		return rest[:dash]
	}
	return ""
}

func sameFileMtime(prevNs, remoteNs int64) bool {
	if prevNs == remoteNs {
		return true
	}
	// ADB stat -c '%Y' reports whole-second precision while protocol-v1 sync records
	// millisecond precision; treat matching whole seconds as unchanged.
	return remoteNs%1_000_000_000 == 0 && prevNs/1_000_000_000 == remoteNs/1_000_000_000
}

func sameDeviceModel(snapModel, adbModel string) bool {
	a := strings.ToLower(strings.TrimSpace(snapModel))
	b := strings.ToLower(strings.TrimSpace(adbModel))
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasSuffix(a, " "+b) || strings.HasSuffix(b, " "+a)
}

func resolveBaseline(r *repo.Repo, deviceID, transportSerial, parentID, displayModel string, altDeviceIDs []string) (string, map[string]repo.FileEntry, map[string]repo.BlobRef, error) {
	baseline := make(map[string]repo.FileEntry)
	inheritedStructured := make(map[string]repo.BlobRef)
	copyPersonalStructured := func(src map[string]repo.BlobRef) {
		for k, ref := range src {
			if k == "device_info" || k == "installed_apps" {
				continue
			}
			inheritedStructured[k] = ref
		}
	}

	if parentID != "" && parentID != "latest" {
		snap, err := r.GetSnapshot(parentID)
		if err != nil {
			return "", nil, nil, err
		}
		for _, f := range snap.Files {
			baseline[f.Path] = f
		}
		copyPersonalStructured(snap.Structured)
		return snap.ID, baseline, inheritedStructured, nil
	}

	snaps, err := r.ListSnapshots()
	if err != nil {
		return "", nil, nil, err
	}
	altSet := make(map[string]struct{}, len(altDeviceIDs))
	for _, id := range altDeviceIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			altSet[trimmed] = struct{}{}
		}
	}
	var (
		matching []*repo.Snapshot
		fallback []*repo.Snapshot
	)
	for _, s := range snaps {
		if s.Source != "adb" && s.Source != "protocol-v1" {
			continue
		}
		if _, isAlt := altSet[s.DeviceID]; s.DeviceID == deviceID || isAlt {
			matching = append(matching, s)
		} else if (transportSerial != "" && s.DeviceID == transportSerial) ||
			(deviceID != "" && extractMDNSSerial(s.DeviceID) == deviceID) ||
			(s.Source == "protocol-v1" && sameDeviceModel(s.DeviceModel, displayModel)) {
			fallback = append(fallback, s)
		}
	}
	candidates := matching
	if len(candidates) == 0 {
		candidates = fallback
	}
	if len(candidates) == 0 {
		return "", baseline, inheritedStructured, nil
	}

	// Merge files from the newest complete snapshot plus any newer incomplete snapshots
	// (newest wins per path) so interrupted backups still avoid re-pulling already-transferred files.
	var parentSnapID string
	var newerIncomplete []*repo.Snapshot
	var baseComplete *repo.Snapshot
	for _, s := range candidates {
		if !s.Incomplete {
			baseComplete = s
			parentSnapID = s.ID
			break
		}
		newerIncomplete = append(newerIncomplete, s)
	}
	if baseComplete != nil {
		for _, f := range baseComplete.Files {
			baseline[f.Path] = f
		}
		copyPersonalStructured(baseComplete.Structured)
	}
	// Apply newer incomplete snapshots from oldest to newest so the newest entry wins.
	for i := len(newerIncomplete) - 1; i >= 0; i-- {
		for _, f := range newerIncomplete[i].Files {
			baseline[f.Path] = f
		}
	}
	return parentSnapID, baseline, inheritedStructured, nil
}

func streamSingleRemoteFile(ctx context.Context, client *Client, serial string, rf RemoteFile, r *repo.Repo) (repo.FileEntry, repo.StreamResult, error) {
	rc, waitFn, err := client.OpenRemoteFile(ctx, serial, rf.RemotePath)
	if err != nil {
		return repo.FileEntry{}, repo.StreamResult{}, err
	}

	res, putErr := r.PutStream(rc)
	closeErr := rc.Close()
	stderrBytes, waitErr := waitFn()

	if putErr != nil {
		return repo.FileEntry{}, repo.StreamResult{}, putErr
	}
	if waitErr != nil {
		msg := strings.TrimSpace(string(stderrBytes))
		if msg != "" {
			return repo.FileEntry{}, repo.StreamResult{}, fmt.Errorf("%w (%s)", waitErr, msg)
		}
		return repo.FileEntry{}, repo.StreamResult{}, waitErr
	}
	if closeErr != nil {
		return repo.FileEntry{}, repo.StreamResult{}, closeErr
	}
	if rf.Size >= 0 && res.TotalBytes != rf.Size {
		return repo.FileEntry{}, repo.StreamResult{}, fmt.Errorf("incomplete stream for %s: expected %d bytes, got %d", rf.RelPath, rf.Size, res.TotalBytes)
	}

	return repo.FileEntry{
		Path:        rf.RelPath,
		Size:        res.TotalBytes,
		MtimeNs:     rf.MtimeNs,
		Mode:        rf.Mode,
		Chunks:      res.Chunks,
		ContentHash: res.ContentHash,
	}, res, nil
}

// isFatalADBDisconnectErr reports whether an error indicates an ADB transport
// disconnection or cancellation rather than a per-file permission/missing-file error.
func isFatalADBDisconnectErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "device ") && strings.Contains(msg, "not found") {
		return true
	}
	for _, token := range []string{
		"device offline",
		"no devices",
		"broken pipe",
		"connection reset",
		"protocol fault",
		"transport error",
		"device closed",
		"adb server",
	} {
		if strings.Contains(msg, token) {
			return true
		}
	}
	return false
}

func storeStructuredJSON(r *repo.Repo, dst map[string]repo.BlobRef, name string, payload any, stats *repo.SnapshotStats) error {
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	res, err := r.PutStream(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	dst[name] = repo.BlobRef{
		Name:        name,
		Size:        res.TotalBytes,
		Chunks:      res.Chunks,
		ContentHash: res.ContentHash,
		UpdatedAt:   time.Now().UTC(),
	}
	stats.TotalBytes += res.TotalBytes
	stats.NewChunks += res.NewChunks
	stats.ReusedChunks += res.ReusedChunks
	stats.UploadedBytes += res.UploadedBytes
	stats.StoredBytes += res.StoredBytes
	return nil
}
