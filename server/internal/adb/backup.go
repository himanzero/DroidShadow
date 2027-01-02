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

	"droidshadow/server/internal/repo"
)

// RetryState describes an active ADB transport backoff/reconnect attempt.
type RetryState struct {
	Attempt     int        `json:"attempt"`
	MaxAttempts int        `json:"max_attempts"`
	NextRetryAt *time.Time `json:"next_retry_at,omitempty"`
	Probing     bool       `json:"probing,omitempty"`
	Stage       string     `json:"stage,omitempty"`
}

// ProgressEvent reports live ADB scan/stream/commit milestones.
type ProgressEvent struct {
	Phase   string
	Current int
	Total   int
	Path    string
	Bytes   int64
	Retry   *RetryState
}

// BackupOptions configures an incremental USB or Wi-Fi ADB device backup.
type BackupOptions struct {
	Serial                string
	RemoteRoot            string
	DeviceID              string
	AltDeviceIDs          []string
	ParentID              string
	Excludes              []string
	ScopedSubtrees        []string
	PreloadedFiles        []repo.FileEntry
	PreloadedUnchanged    map[string]bool
	PreloadedStructured   map[string]repo.BlobRef
	PreloadedWarnings     []string
	PreloadedSkippedFiles int
	BaselineID            string
	BaselineFiles         map[string]repo.FileEntry
	BaselineStructured    map[string]repo.BlobRef
	StartChunkSeq         uint64
	SnapshotTags          []string
	Concurrency           int
	IdleTimeout           time.Duration
	MaxRetries            int
	RetryBaseDelay        time.Duration
	IncludeApps           bool
	IncludeSystemApps     bool
	CaptureHomescreen     bool
	SkipErrors            bool
	Progress              func(ProgressEvent)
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

	emit := func(ev ProgressEvent) {
		if opts.Progress != nil {
			opts.Progress(ev)
		}
	}

	dev, err := client.ResolveDevice(ctx, opts.Serial)
	if err != nil {
		return nil, err
	}

	isWireless := IsWirelessSerial(dev.Serial)
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		if isWireless {
			concurrency = 1
		} else {
			concurrency = 4
		}
	} else if concurrency > 16 {
		concurrency = 16
	}

	maxRetries := opts.MaxRetries
	if maxRetries <= 0 {
		if isWireless {
			maxRetries = 3
		} else {
			maxRetries = 1
		}
	}

	retryBaseDelay := opts.RetryBaseDelay
	if retryBaseDelay <= 0 {
		retryBaseDelay = 2 * time.Second
	}

	idleTimeout := opts.IdleTimeout
	if idleTimeout <= 0 {
		if isWireless {
			idleTimeout = defaultWirelessIdleTimeout
		} else {
			idleTimeout = defaultUSBIdleTimeout
		}
	}

	var warnings []string
	if len(opts.PreloadedWarnings) > 0 {
		warnings = append(warnings, opts.PreloadedWarnings...)
	}
	devInfo, infoErr := client.GetDeviceInfo(ctx, dev.Serial)
	if infoErr != nil && isWireless && extractMDNSSerial(dev.Serial) == "" {
		infoRetryBase := 250 * time.Millisecond
		if opts.RetryBaseDelay > 0 && opts.RetryBaseDelay < infoRetryBase {
			infoRetryBase = opts.RetryBaseDelay
		}
		for attempt := 0; attempt < 2; attempt++ {
			timer := time.NewTimer(time.Duration(attempt+1) * infoRetryBase)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
			devInfo, infoErr = client.GetDeviceInfo(ctx, dev.Serial)
			if infoErr == nil {
				break
			}
		}
		if infoErr != nil && strings.TrimSpace(opts.DeviceID) == "" {
			return nil, fmt.Errorf("failed to read hardware serial from wireless device %s: %w", dev.Serial, infoErr)
		}
	}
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

	var (
		baselineID         string
		baselineFiles      map[string]repo.FileEntry
		baselineStructured map[string]repo.BlobRef
	)
	if opts.BaselineFiles != nil {
		baselineID = opts.BaselineID
		baselineFiles = opts.BaselineFiles
		baselineStructured = opts.BaselineStructured
	} else {
		baselineID, baselineFiles, baselineStructured, err = ResolveBaseline(r, deviceID, dev.Serial, opts.ParentID, opts.AltDeviceIDs)
		if err != nil {
			return nil, err
		}
	}

	activeSerial := dev.Serial

	var (
		homescreenPages []repo.HomescreenPage
		homescreenStats repo.SnapshotStats
	)
	if opts.CaptureHomescreen {
		emit(ProgressEvent{Phase: "homescreen"})
		capturedPages := 0
		captured, hsErr := CaptureHomescreenWithRetry(ctx, client, activeSerial, func(pageNum int) {
			capturedPages = pageNum
			emit(ProgressEvent{Phase: "homescreen", Current: pageNum})
		}, func(rs RetryState) {
			rsCopy := rs
			emit(ProgressEvent{Phase: "homescreen", Current: capturedPages, Retry: &rsCopy})
		})
		if hsErr != nil {
			if ctx.Err() != nil {
				if len(opts.PreloadedFiles) > 0 || len(opts.PreloadedStructured) > 0 {
					partialRes := writeHybridInterruptedSnapshot(r, start, baselineID, deviceID, displayModel, devInfo, opts, nil, homescreenPages, homescreenStats, warnings, opts.PreloadedSkippedFiles, ctx.Err().Error())
					return partialRes, ctx.Err()
				}
				return nil, ctx.Err()
			}
			if len(captured) > 0 {
				warnings = append(warnings, fmt.Sprintf("partial homescreen capture (%d pages saved): %v", len(captured), hsErr))
			} else {
				warnings = append(warnings, fmt.Sprintf("skipped homescreen capture: %v", hsErr))
			}
		}
		for idx, cap := range captured {
			putRes, putErr := r.PutStream(bytes.NewReader(cap.PNG))
			if putErr != nil {
				warnings = append(warnings, fmt.Sprintf("skipped homescreen page %d (%s): %v", idx, cap.Label, putErr))
				continue
			}
			homescreenPages = append(homescreenPages, repo.HomescreenPage{
				Index:       idx,
				Label:       cap.Label,
				Width:       cap.Width,
				Height:      cap.Height,
				Size:        putRes.TotalBytes,
				Chunks:      putRes.Chunks,
				ContentHash: putRes.ContentHash,
				CapturedAt:  cap.CapturedAt,
			})
			homescreenStats.TotalBytes += putRes.TotalBytes
			homescreenStats.NewChunks += putRes.NewChunks
			homescreenStats.ReusedChunks += putRes.ReusedChunks
			homescreenStats.UploadedBytes += putRes.UploadedBytes
			homescreenStats.StoredBytes += putRes.StoredBytes
		}
	}

	var (
		remoteFiles  []RemoteFile
		scanWarnings []string
	)
	if len(opts.ScopedSubtrees) > 0 {
		scopeLabel := strings.Join(opts.ScopedSubtrees, ", ")
		emit(ProgressEvent{Phase: "hybrid_adb_scoped", Path: scopeLabel})
		remoteFiles, scanWarnings, err = scanRemoteSubtreesWithRetry(
			ctx,
			client,
			&activeSerial,
			devInfo.HardwareSerial,
			isWireless,
			opts.RemoteRoot,
			opts.ScopedSubtrees,
			opts.Excludes,
			maxRetries,
			retryBaseDelay,
			func(rs RetryState) {
				rsCopy := rs
				emit(ProgressEvent{Phase: "hybrid_adb_scoped", Path: scopeLabel, Retry: &rsCopy})
			},
		)
	} else {
		emit(ProgressEvent{Phase: "scan", Path: opts.RemoteRoot})
		remoteFiles, scanWarnings, err = scanRemoteFilesWithRetry(
			ctx,
			client,
			&activeSerial,
			devInfo.HardwareSerial,
			isWireless,
			opts.RemoteRoot,
			opts.Excludes,
			maxRetries,
			retryBaseDelay,
			func(rs RetryState) {
				rsCopy := rs
				emit(ProgressEvent{Phase: "scan", Path: opts.RemoteRoot, Retry: &rsCopy})
			},
		)
	}
	if err != nil {
		if len(opts.PreloadedFiles) > 0 || len(opts.PreloadedStructured) > 0 {
			partialRes := writeHybridInterruptedSnapshot(r, start, baselineID, deviceID, displayModel, devInfo, opts, nil, homescreenPages, homescreenStats, warnings, opts.PreloadedSkippedFiles, err.Error())
			return partialRes, err
		}
		return nil, err
	}
	warnings = append(warnings, scanWarnings...)

	var (
		filesMu      sync.Mutex
		files        = make([]repo.FileEntry, 0, len(remoteFiles)+len(opts.PreloadedFiles))
		toTransfer   []RemoteFile
		stats        = homescreenStats
		skippedFiles = opts.PreloadedSkippedFiles
	)

	seenPreloadedNew := make(map[string]struct{})
	countPreloadedChunk := func(id string) {
		if _, counted := seenPreloadedNew[id]; counted {
			stats.ReusedChunks++
			return
		}
		loc, seq, ok := r.ChunkMeta(id)
		if ok && seq > opts.StartChunkSeq {
			seenPreloadedNew[id] = struct{}{}
			stats.NewChunks++
			stats.UploadedBytes += int64(loc.RawSize)
			stats.StoredBytes += int64(loc.SealedLen)
		} else {
			stats.ReusedChunks++
		}
	}

	if len(opts.PreloadedFiles) > 0 {
		for _, pf := range opts.PreloadedFiles {
			if len(opts.ScopedSubtrees) > 0 && isSandboxSubtreePath(pf.Path) {
				continue
			}
			files = append(files, pf)
			stats.TotalFiles++
			stats.TotalBytes += pf.Size
			if opts.PreloadedUnchanged[pf.Path] {
				stats.UnchangedFiles++
				stats.ReusedChunks += len(pf.Chunks)
			} else {
				stats.ChangedFiles++
				for _, ch := range pf.Chunks {
					countPreloadedChunk(ch)
				}
			}
		}
	}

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

	var reconnectMu sync.Mutex
	getActiveSerial := func() string {
		reconnectMu.Lock()
		defer reconnectMu.Unlock()
		return activeSerial
	}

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

					entry, res, streamErr := streamRemoteFileWithRetry(
						ctx,
						poolCtx,
						client,
						&reconnectMu,
						&activeSerial,
						devInfo.HardwareSerial,
						isWireless,
						rf,
						r,
						idleTimeout,
						maxRetries,
						retryBaseDelay,
						func(rs RetryState) {
							filesMu.Lock()
							cur := doneCnt
							filesMu.Unlock()
							rsCopy := rs
							emit(ProgressEvent{
								Phase:   "pull",
								Current: cur,
								Total:   len(toTransfer),
								Path:    rf.RelPath,
								Retry:   &rsCopy,
							})
						},
					)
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
			if len(files) > 0 || len(opts.PreloadedStructured) > 0 {
				sort.Slice(files, func(i, j int) bool {
					return files[i].Path < files[j].Path
				})
				var partialStructured map[string]repo.BlobRef
				if len(baselineStructured) > 0 || len(opts.PreloadedStructured) > 0 {
					partialStructured = make(map[string]repo.BlobRef, len(baselineStructured)+len(opts.PreloadedStructured))
					for k, ref := range baselineStructured {
						partialStructured[k] = ref
					}
					for k, ref := range opts.PreloadedStructured {
						if k == "device_info" || k == "installed_apps" {
							continue
						}
						partialStructured[k] = ref
					}
				}
				if stats.TotalBytes >= stats.UploadedBytes {
					stats.DedupSavedBytes = stats.TotalBytes - stats.UploadedBytes
				}
				stats.DurationMs = time.Since(start).Milliseconds()
				partialTags := []string{"usb-adb", "interrupted"}
				if len(opts.SnapshotTags) > 0 {
					partialTags = append(append([]string(nil), opts.SnapshotTags...), "interrupted")
				}
				partialSnap := &repo.Snapshot{
					ParentID:        baselineID,
					DeviceID:        deviceID,
					DeviceModel:     displayModel,
					Source:          "adb",
					CreatedAt:       time.Now().UTC(),
					Files:           files,
					Structured:      partialStructured,
					HomescreenPages: homescreenPages,
					Stats:           stats,
					Tags:            partialTags,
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
			if len(files) > 0 || len(opts.PreloadedStructured) > 0 {
				partialRes := writeHybridInterruptedSnapshot(r, start, baselineID, deviceID, displayModel, devInfo, opts, files, homescreenPages, stats, warnings, skippedFiles, ctx.Err().Error())
				return partialRes, ctx.Err()
			}
			return nil, ctx.Err()
		}
	}

	structured := make(map[string]repo.BlobRef)
	for k, ref := range baselineStructured {
		structured[k] = ref
	}
	for k, ref := range opts.PreloadedStructured {
		if k == "device_info" || k == "installed_apps" {
			continue
		}
		structured[k] = ref
	}
	structuredKeys := make([]string, 0, len(structured))
	for k := range structured {
		structuredKeys = append(structuredKeys, k)
	}
	sort.Strings(structuredKeys)
	for _, k := range structuredKeys {
		ref := structured[k]
		stats.TotalBytes += ref.Size
		if _, fromPhaseA := opts.PreloadedStructured[k]; fromPhaseA {
			for _, ch := range ref.Chunks {
				countPreloadedChunk(ch)
			}
		} else {
			stats.ReusedChunks += len(ref.Chunks)
		}
	}
	if err := storeStructuredJSON(r, structured, "device_info", devInfo, &stats); err != nil {
		return nil, fmt.Errorf("store device_info: %w", err)
	}

	if opts.IncludeApps {
		emit(ProgressEvent{Phase: "apps"})
		apps, appsErr := client.ListInstalledApps(ctx, getActiveSerial(), opts.IncludeSystemApps)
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

	commitTags := []string{"usb-adb"}
	if len(opts.SnapshotTags) > 0 {
		commitTags = append([]string(nil), opts.SnapshotTags...)
	}

	emit(ProgressEvent{Phase: "commit"})
	snap := &repo.Snapshot{
		ParentID:        baselineID,
		DeviceID:        deviceID,
		DeviceModel:     displayModel,
		Source:          "adb",
		CreatedAt:       time.Now().UTC(),
		Files:           files,
		Structured:      structured,
		HomescreenPages: homescreenPages,
		Stats:           stats,
		Tags:            commitTags,
		Incomplete:      false,
		SkippedFiles:    skippedFiles,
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

func resolveBaseline(r *repo.Repo, deviceID, transportSerial, parentID string, altDeviceIDs []string) (string, map[string]repo.FileEntry, map[string]repo.BlobRef, error) {
	return ResolveBaseline(r, deviceID, transportSerial, parentID, altDeviceIDs)
}

// ResolveBaseline resolves the strict hardware-serial layered baseline snapshot
// (adb base -> newer protocol-v1 -> newer incomplete snapshots oldest-to-newest).
func ResolveBaseline(r *repo.Repo, deviceID, transportSerial, parentID string, altDeviceIDs []string) (string, map[string]repo.FileEntry, map[string]repo.BlobRef, error) {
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
	var candidates []*repo.Snapshot
	for _, s := range snaps {
		if s.Source != "adb" && s.Source != "protocol-v1" {
			continue
		}
		_, isAlt := altSet[s.DeviceID]
		if s.DeviceID == deviceID ||
			isAlt ||
			(transportSerial != "" && s.DeviceID == transportSerial) ||
			(deviceID != "" && extractMDNSSerial(s.DeviceID) == deviceID) {
			candidates = append(candidates, s)
		}
	}
	if len(candidates) == 0 {
		return "", baseline, inheritedStructured, nil
	}

	// Merge files from the newest complete ADB snapshot (when the newest complete snapshot is protocol-v1),
	// overlay the newest complete snapshot, and then overlay any newer incomplete snapshots oldest-to-newest.
	var parentSnapID string
	var newerIncomplete []*repo.Snapshot
	var baseComplete *repo.Snapshot
	var baseADB *repo.Snapshot
	for _, s := range candidates {
		if baseComplete == nil {
			if !s.Incomplete {
				baseComplete = s
				parentSnapID = s.ID
				if s.Source != "protocol-v1" {
					break
				}
				continue
			}
			newerIncomplete = append(newerIncomplete, s)
			continue
		}
		if !s.Incomplete && s.Source == "adb" {
			baseADB = s
			break
		}
	}
	if baseADB != nil {
		for _, f := range baseADB.Files {
			baseline[f.Path] = f
		}
		copyPersonalStructured(baseADB.Structured)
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

func scanRemoteSubtreesWithRetry(
	ctx context.Context,
	client *Client,
	activeSerial *string,
	hwSerial string,
	isWireless bool,
	remoteRoot string,
	subtrees []string,
	excludes []string,
	maxRetries int,
	retryBaseDelay time.Duration,
	onRetry func(RetryState),
) ([]RemoteFile, []string, error) {
	attempts := maxRetries
	if !isWireless || attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			delay := retryBaseDelay * time.Duration(1<<uint(attempt-1))
			if delay > 10*time.Second {
				delay = 10 * time.Second
			}
			nextAt := time.Now().UTC().Add(delay)
			if onRetry != nil {
				onRetry(RetryState{
					Attempt:     attempt,
					MaxAttempts: attempts,
					NextRetryAt: &nextAt,
					Stage:       "scan",
				})
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, nil, ctx.Err()
			case <-timer.C:
			}
			if onRetry != nil {
				onRetry(RetryState{
					Attempt:     attempt,
					MaxAttempts: attempts,
					Probing:     true,
					Stage:       "scan",
				})
			}
			*activeSerial = ensureWirelessTransportReady(ctx, client, *activeSerial, hwSerial)
		}

		files, warnings, err := client.ScanRemoteSubtrees(ctx, *activeSerial, remoteRoot, subtrees, excludes)
		if err == nil {
			return files, warnings, nil
		}
		lastErr = err
		if ctx.Err() != nil || !isWireless || !isFatalADBDisconnectErr(err) {
			return nil, nil, err
		}
	}
	return nil, nil, lastErr
}

func isSandboxSubtreePath(relPath string) bool {
	lower := strings.ToLower(strings.Trim(strings.TrimSpace(relPath), "/"))
	return lower == "android/data" ||
		strings.HasPrefix(lower, "android/data/") ||
		lower == "android/obb" ||
		strings.HasPrefix(lower, "android/obb/")
}

func writeHybridInterruptedSnapshot(
	r *repo.Repo,
	start time.Time,
	baselineID, deviceID, displayModel string,
	devInfo DeviceInfo,
	opts BackupOptions,
	mergedFiles []repo.FileEntry,
	homescreenPages []repo.HomescreenPage,
	stats repo.SnapshotStats,
	warnings []string,
	skippedFiles int,
	reason string,
) *BackupResult {
	files := mergedFiles
	if files == nil && len(opts.PreloadedFiles) > 0 {
		files = make([]repo.FileEntry, 0, len(opts.PreloadedFiles))
		for _, pf := range opts.PreloadedFiles {
			if len(opts.ScopedSubtrees) > 0 && isSandboxSubtreePath(pf.Path) {
				continue
			}
			files = append(files, pf)
			stats.TotalFiles++
			stats.TotalBytes += pf.Size
			if opts.PreloadedUnchanged[pf.Path] {
				stats.UnchangedFiles++
				stats.ReusedChunks += len(pf.Chunks)
			} else {
				stats.ChangedFiles++
				stats.ReusedChunks += len(pf.Chunks)
			}
		}
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})
	var structured map[string]repo.BlobRef
	if len(opts.BaselineStructured) > 0 || len(opts.PreloadedStructured) > 0 {
		structured = make(map[string]repo.BlobRef, len(opts.BaselineStructured)+len(opts.PreloadedStructured))
		for k, ref := range opts.BaselineStructured {
			structured[k] = ref
		}
		for k, ref := range opts.PreloadedStructured {
			if k == "device_info" || k == "installed_apps" {
				continue
			}
			structured[k] = ref
		}
	}
	if stats.TotalBytes >= stats.UploadedBytes {
		stats.DedupSavedBytes = stats.TotalBytes - stats.UploadedBytes
	}
	stats.DurationMs = time.Since(start).Milliseconds()
	partialTags := []string{"usb-adb", "interrupted"}
	if len(opts.SnapshotTags) > 0 {
		partialTags = append(append([]string(nil), opts.SnapshotTags...), "interrupted")
	}
	partialSnap := &repo.Snapshot{
		ParentID:        baselineID,
		DeviceID:        deviceID,
		DeviceModel:     displayModel,
		Source:          "adb",
		CreatedAt:       time.Now().UTC(),
		Files:           files,
		Structured:      structured,
		HomescreenPages: homescreenPages,
		Stats:           stats,
		Tags:            partialTags,
		Incomplete:      true,
		SkippedFiles:    skippedFiles,
		InterruptReason: reason,
	}
	if err := r.WriteSnapshot(partialSnap); err != nil {
		return nil
	}
	return &BackupResult{
		Snapshot:     partialSnap,
		Device:       devInfo,
		Warnings:     warnings,
		SkippedFiles: skippedFiles,
	}
}

func scanRemoteFilesWithRetry(
	ctx context.Context,
	client *Client,
	activeSerial *string,
	hwSerial string,
	isWireless bool,
	remoteRoot string,
	excludes []string,
	maxRetries int,
	retryBaseDelay time.Duration,
	onRetry func(RetryState),
) ([]RemoteFile, []string, error) {
	files, warnings, err := client.ScanRemoteFiles(ctx, *activeSerial, remoteRoot, excludes)
	if err == nil || !isWireless || !isFatalADBDisconnectErr(err) || ctx.Err() != nil {
		return files, warnings, err
	}

	for attempt := 1; attempt <= maxRetries; attempt++ {
		shift := attempt - 1
		if shift > 10 {
			shift = 10
		}
		backoff := retryBaseDelay << uint(shift)
		if onRetry != nil {
			nextAt := time.Now().UTC().Add(backoff)
			onRetry(RetryState{
				Attempt:     attempt,
				MaxAttempts: maxRetries,
				NextRetryAt: &nextAt,
				Stage:       "scan",
			})
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, nil, err
		case <-timer.C:
		}
		if ctx.Err() != nil {
			return nil, nil, err
		}

		if onRetry != nil {
			onRetry(RetryState{
				Attempt:     attempt,
				MaxAttempts: maxRetries,
				Probing:     true,
				Stage:       "scan",
			})
		}
		*activeSerial = ensureWirelessTransportReady(ctx, client, *activeSerial, hwSerial)
		files, warnings, err = client.ScanRemoteFiles(ctx, *activeSerial, remoteRoot, excludes)
		if err == nil || !isFatalADBDisconnectErr(err) || ctx.Err() != nil {
			return files, warnings, err
		}
	}
	return nil, nil, err
}

func streamRemoteFileWithRetry(
	parentCtx context.Context,
	poolCtx context.Context,
	client *Client,
	reconnectMu *sync.Mutex,
	activeSerial *string,
	hwSerial string,
	isWireless bool,
	rf RemoteFile,
	r *repo.Repo,
	idleTimeout time.Duration,
	maxRetries int,
	retryBaseDelay time.Duration,
	onRetry func(RetryState),
) (repo.FileEntry, repo.StreamResult, error) {
	reconnectMu.Lock()
	serial := *activeSerial
	reconnectMu.Unlock()

	entry, res, err := streamSingleRemoteFile(poolCtx, client, serial, rf, r, idleTimeout)
	if err == nil || !isFatalADBDisconnectErr(err) || parentCtx.Err() != nil || poolCtx.Err() != nil {
		return entry, res, err
	}

	for attempt := 1; attempt <= maxRetries; attempt++ {
		shift := attempt - 1
		if shift > 10 {
			shift = 10
		}
		backoff := retryBaseDelay << uint(shift)
		if onRetry != nil {
			nextAt := time.Now().UTC().Add(backoff)
			onRetry(RetryState{
				Attempt:     attempt,
				MaxAttempts: maxRetries,
				NextRetryAt: &nextAt,
				Stage:       "pull",
			})
		}
		timer := time.NewTimer(backoff)
		select {
		case <-poolCtx.Done():
			timer.Stop()
			return repo.FileEntry{}, repo.StreamResult{}, err
		case <-parentCtx.Done():
			timer.Stop()
			return repo.FileEntry{}, repo.StreamResult{}, err
		case <-timer.C:
		}

		if poolCtx.Err() != nil || parentCtx.Err() != nil {
			return repo.FileEntry{}, repo.StreamResult{}, err
		}

		if onRetry != nil {
			onRetry(RetryState{
				Attempt:     attempt,
				MaxAttempts: maxRetries,
				Probing:     true,
				Stage:       "pull",
			})
		}
		if isWireless {
			reconnectMu.Lock()
			updatedSerial := ensureWirelessTransportReady(poolCtx, client, *activeSerial, hwSerial)
			*activeSerial = updatedSerial
			serial = updatedSerial
			reconnectMu.Unlock()
		} else {
			reconnectMu.Lock()
			serial = *activeSerial
			reconnectMu.Unlock()
		}

		entry, res, err = streamSingleRemoteFile(poolCtx, client, serial, rf, r, idleTimeout)
		if err == nil || !isFatalADBDisconnectErr(err) || parentCtx.Err() != nil || poolCtx.Err() != nil {
			return entry, res, err
		}
	}
	return repo.FileEntry{}, repo.StreamResult{}, err
}

var wirelessReconnectOpTimeout = 5 * time.Second

// EnsureWirelessTransportReady verifies or repairs a wireless ADB transport serial,
// force-disconnecting half-open host:port sockets and falling back to mDNS discovery
// when needed. Callers should probe first if the link may already be healthy.
func EnsureWirelessTransportReady(ctx context.Context, client *Client, serial, hwSerial string) string {
	return ensureWirelessTransportReady(ctx, client, serial, hwSerial)
}

func ensureWirelessTransportReady(ctx context.Context, client *Client, serial, hwSerial string) string {
	opCtx := func() (context.Context, context.CancelFunc) {
		if wirelessReconnectOpTimeout <= 0 {
			return ctx, func() {}
		}
		return context.WithTimeout(ctx, wirelessReconnectOpTimeout)
	}
	probeShort := func(target string) error {
		c, cancel := opCtx()
		defer cancel()
		return client.ProbeDevice(c, target)
	}
	connectShort := func(addr string) error {
		c, cancel := opCtx()
		defer cancel()
		_, err := client.Connect(c, addr)
		return err
	}
	disconnectShort := func(addr string) {
		c, cancel := opCtx()
		defer cancel()
		_, _ = client.Disconnect(c, addr)
	}

	if IsHostPortSerial(serial) {
		// Force-close any half-open/black-hole TCP transport before reconnecting so
		// `adb connect` does not no-op with "already connected".
		disconnectShort(serial)
		if connectShort(serial) == nil && probeShort(serial) == nil {
			return serial
		}
		// Fall through to mDNS discovery in case Android rotated the wireless debugging port.
	} else if probeShort(serial) == nil {
		return serial
	}

	targetPrefix := strings.SplitN(serial, "._", 2)[0]
	targetHW := extractMDNSSerial(serial)
	if targetHW == "" {
		targetHW = strings.TrimSpace(hwSerial)
	}

	mdnsCtx, mdnsCancel := opCtx()
	services, err := client.DiscoverMDNS(mdnsCtx)
	mdnsCancel()
	if err == nil {
		var matchedAddr string
		for _, svc := range services {
			if svc.Role != "connect" || strings.TrimSpace(svc.Address) == "" {
				continue
			}
			if targetPrefix != "" && svc.Name == targetPrefix {
				matchedAddr = svc.Address
				break
			}
			if targetHW != "" && strings.HasPrefix(svc.Name, "adb-"+targetHW+"-") {
				matchedAddr = svc.Address
			}
		}
		if matchedAddr != "" {
			if matchedAddr != serial {
				disconnectShort(matchedAddr)
			}
			if connectShort(matchedAddr) == nil {
				// Prefer the direct host:port transport over mDNS _adb-tls-connect._tcp.
				if probeShort(matchedAddr) == nil {
					return matchedAddr
				}
				if probeShort(serial) == nil {
					return serial
				}
			}
		}
	}

	// Final fallback: if an online mDNS transport for the same hardware serial is already
	// attached in `adb devices`, switch to it so the backup can continue.
	if targetHW != "" {
		listCtx, listCancel := opCtx()
		devs, listErr := client.ListDevices(listCtx)
		listCancel()
		if listErr == nil {
			prefix := "adb-" + targetHW + "-"
			for _, d := range devs {
				if d.State != "device" || d.Serial == serial {
					continue
				}
				if strings.HasPrefix(d.Serial, prefix) && strings.Contains(d.Serial, "._adb-tls-connect._tcp") {
					if probeShort(d.Serial) == nil {
						return d.Serial
					}
				}
			}
		}
	}

	return serial
}

func streamSingleRemoteFile(ctx context.Context, client *Client, serial string, rf RemoteFile, r *repo.Repo, idleTimeout time.Duration) (repo.FileEntry, repo.StreamResult, error) {
	var (
		rc     io.ReadCloser
		waitFn func() ([]byte, error)
		err    error
	)
	if IsWirelessSerial(serial) {
		rc, waitFn, err = client.PullRemoteFileWithTimeout(ctx, serial, rf.RemotePath, idleTimeout)
	} else {
		rc, waitFn, err = client.OpenRemoteFileWithTimeout(ctx, serial, rf.RemotePath, idleTimeout)
	}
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
		"exit status 255",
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
