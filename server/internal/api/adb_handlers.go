package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/repo"
)

// ADBDeviceView combines adb devices -l metadata with friendly model/OS properties.
type ADBDeviceView struct {
	Serial         string `json:"serial"`
	State          string `json:"state"`
	Transport      string `json:"transport,omitempty"`
	Product        string `json:"product,omitempty"`
	Model          string `json:"model,omitempty"`
	MarketName     string `json:"market_name,omitempty"`
	AndroidVersion string `json:"android_version,omitempty"`
	DeviceName     string `json:"device,omitempty"`
	TransportID    string `json:"transport_id,omitempty"`
}

// ADBBackupState tracks the lifecycle and live progress of an async USB/Wi-Fi/Hybrid ADB backup job.
type ADBBackupState struct {
	State          string          `json:"state"`
	Serial         string          `json:"serial,omitempty"`
	RemoteRoot     string          `json:"remote_root,omitempty"`
	TransportMode  string          `json:"transport_mode,omitempty"`
	FallbackReason string          `json:"fallback_reason,omitempty"`
	Phase          string          `json:"phase,omitempty"`
	Current        int             `json:"current"`
	Total          int             `json:"total"`
	Path           string          `json:"path,omitempty"`
	Retry          *adb.RetryState `json:"retry,omitempty"`
	StartedAt      *time.Time      `json:"started_at,omitempty"`
	FinishedAt     *time.Time      `json:"finished_at,omitempty"`
	Snapshot       *repo.Snapshot  `json:"snapshot,omitempty"`
	Warnings       []string        `json:"warnings,omitempty"`
	SkippedFiles   int             `json:"skipped_files"`
	Error          string          `json:"error,omitempty"`
}

type adbBackupStartReq struct {
	Serial            string    `json:"serial"`
	DeviceID          string    `json:"device_id"`
	RemoteRoot        string    `json:"remote_root"`
	HybridMode        string    `json:"hybrid_mode"`
	IncludeApps       *bool     `json:"include_apps"`
	AllApps           bool      `json:"all_apps"`
	IncludeCompanion  *bool     `json:"include_companion"`
	CaptureHomescreen *bool     `json:"capture_homescreen"`
	ReversePort       int       `json:"reverse_port"`
	Excludes          *[]string `json:"excludes,omitempty"`
}

func (s *Server) resolveADBClient() (*adb.Client, error) {
	if s.adbClient != nil {
		return s.adbClient, nil
	}
	s.resolvedADBMu.Lock()
	defer s.resolvedADBMu.Unlock()
	if s.resolvedADBClient != nil {
		return s.resolvedADBClient, nil
	}
	client, err := adb.NewClient("")
	if err != nil {
		return nil, err
	}
	s.resolvedADBClient = client
	return client, nil
}

func (s *Server) currentADBClient() *adb.Client {
	if s.adbClient != nil {
		return s.adbClient
	}
	s.resolvedADBMu.Lock()
	defer s.resolvedADBMu.Unlock()
	return s.resolvedADBClient
}

func applyDeviceInfo(view *ADBDeviceView, info adb.DeviceInfo) {
	if info.MarketName != "" {
		view.MarketName = info.MarketName
	}
	if info.Model != "" {
		view.Model = info.Model
	}
	view.AndroidVersion = info.AndroidVersion
}

func (s *Server) currentADBDevicesPayload(ctx context.Context) map[string]any {
	return s.buildADBDevicesPayload(ctx, false)
}

func (s *Server) buildADBDevicesPayload(ctx context.Context, probeWifi bool) map[string]any {
	apkPath, apkErr := findCompanionAPK("")
	apkAvailable := apkErr == nil && apkPath != ""
	apkName := ""
	if apkAvailable {
		apkName = filepath.Base(apkPath)
	}

	client, err := s.resolveADBClient()
	if err != nil {
		return map[string]any{
			"available":               false,
			"error":                   err.Error(),
			"host_os":                 runtime.GOOS,
			"host_arch":               runtime.GOARCH,
			"devices":                 []ADBDeviceView{},
			"default_excludes":        adb.DefaultExcludes(),
			"companion_apk_available": apkAvailable,
			"companion_apk_name":      apkName,
		}
	}

	rawDevices, err := client.ListDevices(ctx)
	if err != nil {
		return map[string]any{
			"available":               true,
			"host_os":                 runtime.GOOS,
			"host_arch":               runtime.GOARCH,
			"adb_path":                client.BinaryPath(),
			"error":                   err.Error(),
			"devices":                 []ADBDeviceView{},
			"default_excludes":        adb.DefaultExcludes(),
			"companion_apk_available": apkAvailable,
			"companion_apk_name":      apkName,
		}
	}

	activeWifi := make(map[string]struct{})
	views := make([]ADBDeviceView, 0, len(rawDevices))
	for _, d := range rawDevices {
		isWifi := d.Transport == "wifi" || adb.IsWirelessSerial(d.Serial)
		view := ADBDeviceView{
			Serial:      d.Serial,
			State:       d.State,
			Transport:   d.Transport,
			Product:     d.Product,
			Model:       d.Model,
			MarketName:  d.Model,
			DeviceName:  d.DeviceName,
			TransportID: d.TransportID,
		}

		if isWifi {
			activeWifi[d.Serial] = struct{}{}
			if !probeWifi && s.isZombieWifiHidden(d.Serial) {
				continue
			}
			if probeWifi && d.State == "offline" {
				fails := s.incStaleWifiFail(d.Serial)
				if fails == defaultZombieHideThreshold {
					log.Printf("adb: hiding unresponsive zombie wireless endpoint %s from UI after %d failed probes", d.Serial, fails)
				}
			}
			if d.State != "device" && !s.isWifiVerified(d.Serial) {
				continue
			}
			if d.State == "device" {
				if cached, ok := s.getWifiInfo(d.Serial); ok && s.isWifiVerified(d.Serial) {
					if probeWifi {
						probeCtx, probeCancel := context.WithTimeout(ctx, 2*time.Second)
						probeErr := client.ProbeDevice(probeCtx, d.Serial)
						probeCancel()
						if probeErr == nil {
							s.markWifiVerified(d.Serial)
						} else {
							fails := s.incStaleWifiFail(d.Serial)
							if fails == defaultZombieHideThreshold {
								log.Printf("adb: hiding unresponsive zombie wireless endpoint %s from UI after %d failed probes", d.Serial, fails)
							}
						}
					}
					applyDeviceInfo(&view, cached)
				} else {
					infoCtx, infoCancel := context.WithTimeout(ctx, 3*time.Second)
					info, infoErr := client.GetDeviceInfo(infoCtx, d.Serial)
					infoCancel()
					if infoErr == nil {
						s.markWifiVerifiedWithInfo(d.Serial, info)
						applyDeviceInfo(&view, info)
					} else if probeWifi {
						fails := s.incStaleWifiFail(d.Serial)
						if fails == defaultZombieHideThreshold {
							log.Printf("adb: hiding unresponsive zombie wireless endpoint %s from UI after %d failed probes", d.Serial, fails)
						}
					}
				}
			}
			if s.isZombieWifiHidden(d.Serial) {
				continue
			}
			if d.State == "device" && !s.isWifiVerified(d.Serial) {
				// Never expose an unverified wireless endpoint that fails its initial info probe.
				continue
			}
		} else if d.State == "device" {
			infoCtx, infoCancel := context.WithTimeout(ctx, 3*time.Second)
			info, infoErr := client.GetDeviceInfo(infoCtx, d.Serial)
			infoCancel()
			if infoErr == nil {
				applyDeviceInfo(&view, info)
			}
		}

		views = append(views, view)
	}

	if probeWifi {
		s.pruneStaleWifiState(activeWifi)
	}

	return map[string]any{
		"available":               true,
		"host_os":                 runtime.GOOS,
		"host_arch":               runtime.GOARCH,
		"adb_path":                client.BinaryPath(),
		"devices":                 views,
		"default_excludes":        adb.DefaultExcludes(),
		"companion_apk_available": apkAvailable,
		"companion_apk_name":      apkName,
	}
}

func (s *Server) handleADBDevices(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.currentADBDevicesPayload(ctx))
}

func (s *Server) handleADBDeviceIdentity(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackOrMTLS(r) {
		writeError(w, http.StatusForbidden, "device identity lookup is restricted to local host or authenticated devices")
		return
	}

	client, err := s.resolveADBClient()
	if err != nil {
		writeCodeError(w, http.StatusServiceUnavailable, err.Error(), "adb_unavailable")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	rawDevices, err := client.ListDevices(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	online := make([]adb.Device, 0, len(rawDevices))
	for _, d := range rawDevices {
		if d.State == "device" {
			online = append(online, d)
		}
	}

	type probedIdentity struct {
		identity  adb.DeviceIdentity
		fromProps bool
	}

	results := make([]*probedIdentity, len(online))
	var wg sync.WaitGroup
	for i, d := range online {
		wg.Add(1)
		go func(idx int, dev adb.Device) {
			defer wg.Done()
			isWifi := dev.Transport == "wifi" || adb.IsWirelessSerial(dev.Serial)
			infoCtx, infoCancel := context.WithTimeout(ctx, 3*time.Second)
			info, infoErr := client.GetDeviceInfo(infoCtx, dev.Serial)
			infoCancel()

			if infoErr != nil {
				if isWifi {
					return
				}
				hwID := adb.ResolveHardwareSerial(dev.Serial, adb.DeviceInfo{Serial: dev.Serial})
				if hwID == "" {
					return
				}
				results[idx] = &probedIdentity{
					identity: adb.DeviceIdentity{
						HardwareDeviceID: hwID,
						DeviceModel:      adb.ResolveDisplayModel(adb.DeviceInfo{}, dev.Model),
					},
					fromProps: false,
				}
				return
			}

			if isWifi {
				s.markWifiVerifiedWithInfo(dev.Serial, info)
			}
			hwID := adb.ResolveHardwareSerial(dev.Serial, info)
			if hwID == "" {
				return
			}
			results[idx] = &probedIdentity{
				identity: adb.DeviceIdentity{
					HardwareDeviceID: hwID,
					DeviceModel:      adb.ResolveDisplayModel(info, dev.Model),
				},
				fromProps: true,
			}
		}(i, d)
	}
	wg.Wait()

	uniqueOrder := make([]string, 0, len(results))
	uniqueMap := make(map[string]probedIdentity, len(results))
	for _, res := range results {
		if res == nil || res.identity.HardwareDeviceID == "" {
			continue
		}
		hwID := res.identity.HardwareDeviceID
		existing, exists := uniqueMap[hwID]
		if !exists {
			uniqueOrder = append(uniqueOrder, hwID)
			uniqueMap[hwID] = *res
			continue
		}
		if (!existing.fromProps && res.fromProps) || (existing.identity.DeviceModel == "" && res.identity.DeviceModel != "") {
			uniqueMap[hwID] = *res
		}
	}

	switch len(uniqueOrder) {
	case 0:
		writeCodeError(w, http.StatusNotFound, "no online ADB device connected", "no_adb_device")
	case 1:
		writeJSON(w, http.StatusOK, uniqueMap[uniqueOrder[0]].identity)
	default:
		writeCodeError(w, http.StatusConflict, "multiple ADB devices connected; keep only one device connected via ADB", "multiple_adb_devices")
	}
}

func (s *Server) handleADBScreenState(w http.ResponseWriter, r *http.Request) {
	client, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	serial := strings.TrimSpace(r.URL.Query().Get("serial"))
	dev, err := client.ResolveDevice(ctx, serial)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	unlocked, err := client.IsScreenUnlocked(ctx, dev.Serial)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"serial":   dev.Serial,
		"unlocked": unlocked,
	})
}

func (s *Server) handleADBBackupStart(w http.ResponseWriter, r *http.Request) {
	activeRepo := s.requireRepo(w)
	if activeRepo == nil {
		return
	}

	client, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	var req adbBackupStartReq
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}

	includeApps := true
	if req.IncludeApps != nil {
		includeApps = *req.IncludeApps
	}
	includeCompanion := true
	if req.IncludeCompanion != nil {
		includeCompanion = *req.IncludeCompanion
	}
	reversePort := resolveListenPortFromRequest(r, req.ReversePort)
	remoteRoot := strings.TrimSpace(req.RemoteRoot)
	if remoteRoot == "" {
		remoteRoot = "/sdcard"
	}
	hybridMode := strings.ToLower(strings.TrimSpace(req.HybridMode))
	if hybridMode == "" {
		hybridMode = "auto"
	}
	if hybridMode != "auto" && hybridMode != "adb_only" {
		writeError(w, http.StatusBadRequest, `hybrid_mode must be "auto" or "adb_only"`)
		return
	}

	excludes := adb.DefaultExcludes()
	if req.Excludes != nil {
		cleanedExcludes, exErr := sanitizeExcludePatterns(*req.Excludes)
		if exErr != nil {
			writeError(w, http.StatusBadRequest, exErr.Error())
			return
		}
		excludes = cleanedExcludes
	}

	s.adbMu.Lock()
	if s.adbState.State == "running" {
		s.adbMu.Unlock()
		writeError(w, http.StatusConflict, "an ADB backup job is already running")
		return
	}
	if s.isRestoreRunning() {
		s.adbMu.Unlock()
		writeCodeError(w, http.StatusConflict, "cannot start ADB backup while a restore job is running", "restore_running")
		return
	}

	now := time.Now().UTC()
	ctx, cancel := context.WithCancel(context.Background())
	s.adbCancel = cancel
	s.adbState = ADBBackupState{
		State:      "running",
		Serial:     strings.TrimSpace(req.Serial),
		RemoteRoot: remoteRoot,
		Phase:      "scan",
		StartedAt:  &now,
	}
	initialCopy := copyADBState(s.adbState)
	s.adbWG.Add(1)
	s.adbMu.Unlock()
	s.publishEvent("adb_backup", initialCopy)

	go func() {
		defer s.adbWG.Done()
		defer cancel()

		var altDeviceIDs []string
		if id := strings.TrimSpace(req.DeviceID); id != "" {
			altDeviceIDs = append(altDeviceIDs, id)
		}

		targetSerial := strings.TrimSpace(req.Serial)
		if targetSerial == "" {
			resCtx, resCancel := context.WithTimeout(ctx, 8*time.Second)
			if resolved := s.resolveAutoBackupSerial(resCtx, client); resolved != "" {
				targetSerial = resolved
				s.adbMu.Lock()
				if s.adbState.State == "running" {
					s.adbState.Serial = resolved
				}
				s.adbMu.Unlock()
			}
			resCancel()
		}

		var (
			resolvedDev     adb.Device
			hasResolvedDev  bool
			resolvedDevSerial string
		)
		resolveDeviceOnce := func() string {
			if resolvedDevSerial != "" {
				return resolvedDevSerial
			}
			resCtx, resCancel := context.WithTimeout(ctx, 8*time.Second)
			defer resCancel()
			dev, devErr := client.ResolveDevice(resCtx, targetSerial)
			if devErr != nil {
				log.Printf("adb backup: device resolve for config sync failed: %v", devErr)
				return ""
			}
			resolvedDev = dev
			hasResolvedDev = true
			resolvedDevSerial = dev.Serial
			return resolvedDevSerial
		}

		effectiveExcludes := excludes
		if req.Excludes == nil {
			if srvCfg, exists, srvErr := s.readServerExcludes(); srvErr != nil {
				log.Printf("adb backup: failed to read server excludes: %v", srvErr)
			} else if exists {
				effectiveExcludes = srvCfg.Excludes
			}

			if devSerial := resolveDeviceOnce(); devSerial != "" {
				exCtx, exCancel := context.WithTimeout(ctx, 8*time.Second)
				if synced, ok := s.syncExcludesBetweenServerAndDevice(exCtx, client, devSerial); ok {
					effectiveExcludes = synced.Excludes
				}
				exCancel()
			}
		}

		effectiveCaptureHomescreen := false
		if req.CaptureHomescreen != nil {
			effectiveCaptureHomescreen = *req.CaptureHomescreen
		} else {
			if srvPrefs, exists, srvErr := s.readServerPrefs(); srvErr != nil {
				log.Printf("adb backup: failed to read server prefs: %v", srvErr)
			} else if exists {
				effectiveCaptureHomescreen = srvPrefs.CaptureHomescreen
			}

			if devSerial := resolveDeviceOnce(); devSerial != "" {
				prefsCtx, prefsCancel := context.WithTimeout(ctx, 8*time.Second)
				if synced, ok := s.syncPrefsBetweenServerAndDevice(prefsCtx, client, devSerial); ok {
					effectiveCaptureHomescreen = synced.CaptureHomescreen
				}
				prefsCancel()
			}
		}

		progressFn := func(ev adb.ProgressEvent) {
			s.adbMu.Lock()
			var snapshot *ADBBackupState
			if s.adbState.State == "running" {
				s.adbState.Phase = ev.Phase
				s.adbState.Current = ev.Current
				s.adbState.Total = ev.Total
				if ev.Path != "" {
					s.adbState.Path = ev.Path
				}
				if ev.Retry != nil {
					rs := *ev.Retry
					if ev.Retry.NextRetryAt != nil {
						t := *ev.Retry.NextRetryAt
						rs.NextRetryAt = &t
					}
					s.adbState.Retry = &rs
				} else {
					s.adbState.Retry = nil
				}
				cp := copyADBState(s.adbState)
				snapshot = &cp
			}
			s.adbMu.Unlock()
			if snapshot != nil {
				s.publishEvent("adb_backup", *snapshot)
			}
		}

		// Ensure device transport type is known so USB stays 100% wired and wireless
		// can evaluate Smart Hybrid Wireless Sync (Stage 1.6).
		if !hasResolvedDev {
			resolveDeviceOnce()
		}

		var (
			res              *adb.BackupResult
			runErr           error
			usedHybridSync   bool
			fallbackReason   string
		)
		if hasResolvedDev && adb.IsWirelessSerial(resolvedDev.Serial) {
			outcome := s.tryHybridWirelessBackup(
				ctx,
				client,
				activeRepo,
				resolvedDev,
				remoteRoot,
				altDeviceIDs,
				effectiveExcludes,
				includeApps,
				req.AllApps,
				includeCompanion,
				effectiveCaptureHomescreen,
				hybridMode,
				progressFn,
			)
			if outcome.handled {
				usedHybridSync = true
				res = outcome.result
				runErr = outcome.err
			} else {
				fallbackReason = outcome.fallbackReason
				if fallbackReason != "" {
					s.setADBTransportMode("wifi_adb_fallback", fallbackReason, "scan")
				} else {
					s.setADBTransportMode("wifi_adb", "", "scan")
				}
			}
		} else if hasResolvedDev {
			s.setADBTransportMode("usb", "", "")
		}

		if !usedHybridSync {
			res, runErr = adb.BackupDevice(ctx, client, activeRepo, adb.BackupOptions{
				Serial:            targetSerial,
				AltDeviceIDs:      altDeviceIDs,
				RemoteRoot:        remoteRoot,
				Excludes:          effectiveExcludes,
				Concurrency:       0,
				IncludeApps:       includeApps,
				IncludeSystemApps: req.AllApps,
				CaptureHomescreen: effectiveCaptureHomescreen,
				SkipErrors:        true,
				Progress:          progressFn,
			})
		}

		var (
			launchReverseWatchdog bool
			watchdogSerial        string
			watchdogHWSerial      string
			watchdogReverseFailed bool
		)
		if !usedHybridSync && runErr == nil && includeCompanion && res != nil && res.Device.Serial != "" {
			if installed, instErr := client.IsPackageInstalled(ctx, res.Device.Serial, "com.droidshadow.companion"); instErr == nil && installed {
				hwID := adb.ResolveHardwareSerial(res.Device.Serial, res.Device)
				compSerial := prepareWirelessReverseSerial(ctx, client, res.Device.Serial, hwID)
				effectivePort := 0
				if reversePort > 0 {
					if revErr := client.ReversePort(ctx, compSerial, reversePort, reversePort); revErr == nil {
						effectivePort = reversePort
					} else {
						log.Printf("adb backup: adb reverse tcp:%d failed for %s: %v", reversePort, compSerial, revErr)
						res.Warnings = append(res.Warnings, fmt.Sprintf("companion adb reverse tcp:%d failed: %v", reversePort, revErr))
						watchdogReverseFailed = true
					}
				}
				identity := adb.DeviceIdentity{
					HardwareDeviceID: hwID,
					DeviceModel:      adb.ResolveDisplayModel(res.Device, res.Device.Model),
				}
				if trigErr := client.TriggerCompanionSync(ctx, compSerial, effectivePort, s.authToken, identity); trigErr != nil {
					res.Warnings = append(res.Warnings, "companion sync trigger: "+trigErr.Error())
				} else if adb.IsWirelessSerial(compSerial) && reversePort > 0 {
					launchReverseWatchdog = true
					watchdogSerial = compSerial
					watchdogHWSerial = hwID
				}
			}
		}

		doneAt := time.Now().UTC()
		s.adbMu.Lock()
		s.adbState.FinishedAt = &doneAt
		s.adbState.Retry = nil
		if runErr != nil {
			s.adbState.State = "failed"
			if res != nil && res.Snapshot != nil {
				s.adbState.Snapshot = snapshotSummary(res.Snapshot)
			}
			if errors.Is(runErr, context.Canceled) {
				s.adbState.Error = "backup canceled"
			} else {
				s.adbState.Error = runErr.Error()
			}
		} else {
			s.adbState.State = "succeeded"
			s.adbState.Phase = "done"
			s.adbState.Snapshot = snapshotSummary(res.Snapshot)
			s.adbState.Warnings = append([]string(nil), res.Warnings...)
			s.adbState.SkippedFiles = res.SkippedFiles
			if len(res.Warnings) > 0 {
				snapID := ""
				if res.Snapshot != nil {
					snapID = res.Snapshot.ID
				}
				log.Printf("adb backup %s completed with %d warning(s) (skipped_files=%d)", snapID, len(res.Warnings), res.SkippedFiles)
				for i, w := range res.Warnings {
					log.Printf("adb backup %s warning[%d]: %s", snapID, i+1, w)
				}
			}
		}
		finalCopy := copyADBState(s.adbState)
		s.adbCancel = nil
		s.adbMu.Unlock()

		if launchReverseWatchdog {
			s.startReverseTunnelWatchdog(client, watchdogSerial, watchdogHWSerial, reversePort, true, watchdogReverseFailed)
		}

		s.publishEvent("adb_backup", finalCopy)
		if res != nil && res.Snapshot != nil {
			s.publishEvent("snapshot_committed", snapshotSummary(res.Snapshot))
		}
	}()

	writeJSON(w, http.StatusAccepted, initialCopy)
}

// resolveAutoBackupSerial picks a single live transport serial when an automated caller
// (such as the Android companion app) omits `serial` and multiple transports for the same
// physical device (e.g. host:port + _adb-tls-connect._tcp) or a zombie Wi-Fi entry exist.
func (s *Server) resolveAutoBackupSerial(ctx context.Context, client *adb.Client) string {
	devices, err := client.ListDevices(ctx)
	if err != nil {
		return ""
	}
	var ready []adb.Device
	for _, d := range devices {
		if d.State != "device" {
			continue
		}
		isWifi := d.Transport == "wifi" || adb.IsWirelessSerial(d.Serial)
		if isWifi && s.isZombieWifiHidden(d.Serial) {
			continue
		}
		ready = append(ready, d)
	}
	if len(ready) == 0 {
		return ""
	}
	if len(ready) == 1 {
		d := ready[0]
		if d.Transport == "wifi" || adb.IsWirelessSerial(d.Serial) {
			probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			probeErr := client.ProbeDevice(probeCtx, d.Serial)
			cancel()
			if probeErr != nil {
				return ""
			}
			s.markWifiVerified(d.Serial)
		}
		return d.Serial
	}

	var usbReady []adb.Device
	for _, d := range ready {
		if d.Transport != "wifi" && !adb.IsWirelessSerial(d.Serial) {
			usbReady = append(usbReady, d)
		}
	}
	if len(usbReady) == 1 {
		return usbReady[0].Serial
	}

	type probedDev struct {
		dev  adb.Device
		hwID string
	}
	results := make([]*probedDev, len(ready))
	var wg sync.WaitGroup
	for i, d := range ready {
		wg.Add(1)
		go func(idx int, dev adb.Device) {
			defer wg.Done()
			infoCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			info, infoErr := client.GetDeviceInfo(infoCtx, dev.Serial)
			cancel()
			if infoErr != nil {
				return
			}
			if dev.Transport == "wifi" || adb.IsWirelessSerial(dev.Serial) {
				s.markWifiVerifiedWithInfo(dev.Serial, info)
			}
			results[idx] = &probedDev{dev: dev, hwID: strings.TrimSpace(info.HardwareSerial)}
		}(i, d)
	}
	wg.Wait()

	alive := make([]probedDev, 0, len(ready))
	for _, res := range results {
		if res != nil {
			alive = append(alive, *res)
		}
	}
	if len(alive) == 0 {
		return ""
	}
	if len(alive) == 1 {
		return alive[0].dev.Serial
	}

	// If all alive transports share the same hardware serial (e.g. same phone over both
	// host:port and _adb-tls-connect._tcp), prefer a responsive host:port transport over
	// mDNS _adb-tls-connect._tcp to avoid mDNS auto-connector churn and dual-TLS contention.
	commonHW := alive[0].hwID
	if commonHW == "" {
		return ""
	}
	for _, a := range alive[1:] {
		if a.hwID != commonHW {
			return ""
		}
	}
	for _, a := range alive {
		if adb.IsHostPortSerial(a.dev.Serial) {
			return a.dev.Serial
		}
	}
	for _, a := range alive {
		if strings.Contains(a.dev.Serial, "._adb-tls-connect._tcp") {
			return a.dev.Serial
		}
	}
	return alive[0].dev.Serial
}

func (s *Server) handleADBBackupStatus(w http.ResponseWriter, r *http.Request) {
	s.adbMu.Lock()
	snapshot := copyADBState(s.adbState)
	s.adbMu.Unlock()
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) handleADBBackupCancel(w http.ResponseWriter, r *http.Request) {
	s.adbMu.Lock()
	cancel := s.adbCancel
	if cancel != nil && s.adbState.State == "running" {
		s.adbState.Phase = "canceling"
	}
	snapshot := copyADBState(s.adbState)
	s.adbMu.Unlock()

	s.cancelActiveHybridSession()
	if cancel != nil {
		cancel()
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func copyADBState(st ADBBackupState) ADBBackupState {
	cp := st
	if len(st.Warnings) > 0 {
		cp.Warnings = append([]string(nil), st.Warnings...)
	}
	if st.Retry != nil {
		rs := *st.Retry
		if st.Retry.NextRetryAt != nil {
			t := *st.Retry.NextRetryAt
			rs.NextRetryAt = &t
		}
		cp.Retry = &rs
	}
	return cp
}

type adbPairReq struct {
	Address string `json:"address"`
	Code    string `json:"code"`
}

type adbConnectReq struct {
	Address string `json:"address"`
}

func (s *Server) handleADBMDNS(w http.ResponseWriter, r *http.Request) {
	client, err := s.resolveADBClient()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"error":     err.Error(),
			"services":  []adb.MDNSService{},
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	services, err := client.DiscoverMDNS(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": true,
			"error":     err.Error(),
			"services":  []adb.MDNSService{},
		})
		return
	}
	if s.mdnsReachable != nil {
		services = filterReachableMDNS(services, s.mdnsReachable)
	} else if s.adbClient == nil {
		services = filterReachableMDNS(services, checkTCPReachable)
	}

	restartedADB := false
	if len(services) == 0 && s.maybeRecoverStaleADBMDNS(ctx, client) {
		restartedADB = true
		if refreshed, rErr := client.DiscoverMDNS(ctx); rErr == nil {
			if s.mdnsReachable != nil {
				refreshed = filterReachableMDNS(refreshed, s.mdnsReachable)
			} else if s.adbClient == nil {
				refreshed = filterReachableMDNS(refreshed, checkTCPReachable)
			}
			services = refreshed
		}
		log.Printf("adb: detected stale mDNS daemon; restarted adb server and discovered %d service(s)", len(services))
	}

	keyFP, keyChanged := s.checkADBKeyStatus()
	resp := map[string]any{
		"available":       true,
		"services":        services,
		"restarted_adb":   restartedADB,
		"adb_key_changed": keyChanged,
	}
	if keyFP != "" {
		resp["adb_key_fingerprint"] = keyFP
	}
	writeJSON(w, http.StatusOK, resp)
}

const adbMDNSRestartCooldown = 30 * time.Second

func (s *Server) maybeRecoverStaleADBMDNS(ctx context.Context, client *adb.Client) bool {
	s.adbMu.Lock()
	backupRunning := s.adbState.State == "running"
	s.adbMu.Unlock()
	if backupRunning {
		return false
	}

	s.adbRestartMu.Lock()
	if !s.lastADBMdnsRestart.IsZero() && time.Since(s.lastADBMdnsRestart) < adbMDNSRestartCooldown {
		s.adbRestartMu.Unlock()
		return false
	}
	s.adbRestartMu.Unlock()

	if devices, err := client.ListDevices(ctx); err == nil && len(devices) > 0 {
		return false
	}

	probe := s.mdnsSystemProbe
	if probe == nil && s.adbClient == nil {
		probe = hasDarwinSystemADBMdns
	}
	if probe == nil || !probe(ctx) {
		return false
	}

	s.adbRestartMu.Lock()
	if !s.lastADBMdnsRestart.IsZero() && time.Since(s.lastADBMdnsRestart) < adbMDNSRestartCooldown {
		s.adbRestartMu.Unlock()
		return false
	}
	s.lastADBMdnsRestart = time.Now()
	s.adbRestartMu.Unlock()

	if err := client.RestartServer(ctx); err != nil {
		log.Printf("adb: auto-restart failed during stale mDNS recovery: %v", err)
		return false
	}

	// Give the freshly started adb daemon a brief moment to populate its mDNS cache.
	if s.adbClient == nil {
		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return true
}

func hasDarwinSystemADBMdns(ctx context.Context) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	dnsSDPath, err := exec.LookPath("dns-sd")
	if err != nil {
		return false
	}

	subCtx, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	defer cancel()

	serviceTypes := []string{"_adb-tls-connect._tcp", "_adb-tls-pairing._tcp"}
	foundCh := make(chan bool, len(serviceTypes))
	for _, svc := range serviceTypes {
		go func(serviceType string) {
			cmd := exec.CommandContext(subCtx, dnsSDPath, "-B", serviceType, "local.")
			out, _ := cmd.Output()
			text := string(out)
			foundCh <- strings.Contains(text, "Add") && strings.Contains(text, "_adb-tls-")
		}(svc)
	}

	for range serviceTypes {
		if <-foundCh {
			cancel()
			return true
		}
	}
	return false
}

func checkTCPReachable(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, 800*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func filterReachableMDNS(services []adb.MDNSService, probe func(string) bool) []adb.MDNSService {
	if len(services) == 0 || probe == nil {
		return services
	}
	keep := make([]bool, len(services))
	var wg sync.WaitGroup
	for i, svc := range services {
		wg.Add(1)
		go func(idx int, addr string) {
			defer wg.Done()
			keep[idx] = probe(addr)
		}(i, svc.Address)
	}
	wg.Wait()

	out := make([]adb.MDNSService, 0, len(services))
	for i, svc := range services {
		if keep[i] {
			out = append(out, svc)
		}
	}
	return out
}

func (s *Server) handleADBPair(w http.ResponseWriter, r *http.Request) {
	client, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	var req adbPairReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	out, err := client.Pair(ctx, req.Address, req.Code)
	if err != nil {
		if strings.Contains(err.Error(), "is required") || strings.Contains(err.Error(), "invalid ") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	s.acknowledgeCurrentADBKey()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"output": out,
	})
}

func (s *Server) handleADBConnect(w http.ResponseWriter, r *http.Request) {
	client, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	var req adbConnectReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()

	out, err := client.Connect(ctx, req.Address)
	if err != nil {
		if strings.Contains(err.Error(), "is required") || strings.Contains(err.Error(), "invalid ") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		diag := s.diagnoseADBConnectFailure(ctx, client, req.Address, err)
		if diag.Code != "" {
			payload := map[string]any{
				"error": err.Error(),
				"code":  diag.Code,
			}
			if len(diag.Details) > 0 {
				payload["details"] = diag.Details
			}
			writeJSON(w, http.StatusBadGateway, payload)
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	s.acknowledgeCurrentADBKey()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"output": out,
	})
}

func (s *Server) handleADBDisconnect(w http.ResponseWriter, r *http.Request) {
	client, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	var req adbConnectReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	out, err := client.Disconnect(ctx, req.Address)
	if err != nil {
		if strings.Contains(err.Error(), "is required") || strings.Contains(err.Error(), "invalid ") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"output": out,
	})
}

func (s *Server) handleADBRestartServer(w http.ResponseWriter, r *http.Request) {
	if s.isADBBackupRunning() {
		writeCodeError(w, http.StatusConflict, "cannot restart ADB server while an ADB backup is running", "backup_running")
		return
	}
	if s.isRestoreRunning() {
		writeCodeError(w, http.StatusConflict, "cannot restart ADB server while a restore job is running", "restore_running")
		return
	}

	client, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	s.stopReverseTunnelWatchdog()

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := client.RestartServer(ctx); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	s.pruneStaleWifiState(nil)
	devicesPayload := s.currentADBDevicesPayload(ctx)
	s.publishEvent("adb_devices", devicesPayload)
	devicesPayload["ok"] = true
	writeJSON(w, http.StatusOK, devicesPayload)
}

type adbInstallCompanionReq struct {
	Serial      string `json:"serial"`
	APKPath     string `json:"apk_path"`
	ReversePort int    `json:"reverse_port"`
}

func (s *Server) handleADBInstallCompanion(w http.ResponseWriter, r *http.Request) {
	client, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	var req adbInstallCompanionReq
	var uploadedTempPath string
	defer func() {
		if uploadedTempPath != "" {
			_ = os.Remove(uploadedTempPath)
		}
	}()

	contentType := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		const maxUploadBytes = 128 << 20
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeCodeError(w, http.StatusBadRequest, fmt.Sprintf("invalid APK upload payload: %v", err), "invalid_upload")
			return
		}
		if r.MultipartForm != nil {
			defer func() { _ = r.MultipartForm.RemoveAll() }()
		}
		req.Serial = r.FormValue("serial")
		if rawPort := strings.TrimSpace(r.FormValue("reverse_port")); rawPort != "" {
			if p, pErr := strconv.Atoi(rawPort); pErr == nil {
				req.ReversePort = p
			}
		}

		file, header, fErr := r.FormFile("apk")
		if fErr != nil {
			file, header, fErr = r.FormFile("file")
		}
		if fErr != nil {
			writeCodeError(w, http.StatusBadRequest, "missing uploaded APK file (field 'apk')", "missing_apk_file")
			return
		}
		defer file.Close()

		if header != nil && !strings.HasSuffix(strings.ToLower(strings.TrimSpace(header.Filename)), ".apk") {
			writeCodeError(w, http.StatusBadRequest, "uploaded file must have a .apk extension", "invalid_apk_extension")
			return
		}

		tmpFile, tErr := os.CreateTemp("", "droidshadow-companion-*.apk")
		if tErr != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("allocate temp APK file: %v", tErr))
			return
		}
		uploadedTempPath = tmpFile.Name()
		if _, copyErr := io.Copy(tmpFile, file); copyErr != nil {
			_ = tmpFile.Close()
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("save uploaded APK: %v", copyErr))
			return
		}
		if closeErr := tmpFile.Close(); closeErr != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("flush uploaded APK: %v", closeErr))
			return
		}
	} else if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
	defer cancel()

	dev, err := client.ResolveDevice(ctx, strings.TrimSpace(req.Serial))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	apkPath := uploadedTempPath
	if apkPath == "" {
		var findErr error
		apkPath, findErr = findCompanionAPK(req.APKPath)
		if findErr != nil {
			writeCodeError(w, http.StatusNotFound, findErr.Error(), "companion_apk_missing")
			return
		}
	}

	out, err := client.InstallAPK(ctx, dev.Serial, apkPath)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	reversePort := resolveListenPortFromRequest(r, req.ReversePort)
	reverseOK := false
	if reversePort > 0 {
		if revErr := client.ReversePort(ctx, dev.Serial, reversePort, reversePort); revErr == nil {
			reverseOK = true
		} else {
			log.Printf("adb reverse tcp:%d failed for %s: %v", reversePort, dev.Serial, revErr)
		}
	}

	identity := client.ResolveDeviceIdentity(ctx, dev.Serial, dev.Model)
	resp := map[string]any{
		"ok":            true,
		"serial":        dev.Serial,
		"apk_path":      apkPath,
		"reversed_port": reversePort,
		"reverse_ok":    reverseOK,
		"output":        out,
	}
	if identity.HardwareDeviceID != "" {
		resp["hardware_device_id"] = identity.HardwareDeviceID
	}
	if identity.DeviceModel != "" {
		resp["device_model"] = identity.DeviceModel
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleADBSyncCompanion(w http.ResponseWriter, r *http.Request) {
	if s.requireRepo(w) == nil {
		return
	}

	client, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	var req struct {
		Serial      string `json:"serial"`
		ReversePort int    `json:"reverse_port"`
	}
	if r.Body != nil {
		if err := decodeOptionalJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	dev, err := client.ResolveDevice(ctx, strings.TrimSpace(req.Serial))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	installed, err := client.IsPackageInstalled(ctx, dev.Serial, "com.droidshadow.companion")
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if !installed {
		writeCodeError(w, http.StatusNotFound, "DroidShadow Companion app is not installed on this device", "companion_not_installed")
		return
	}

	identity := client.ResolveDeviceIdentity(ctx, dev.Serial, dev.Model)
	activeSerial := prepareWirelessReverseSerial(ctx, client, dev.Serial, identity.HardwareDeviceID)

	reversePort := resolveListenPortFromRequest(r, req.ReversePort)
	reverseOK := false
	effectivePort := 0
	if reversePort > 0 {
		if revErr := client.ReversePort(ctx, activeSerial, reversePort, reversePort); revErr == nil {
			reverseOK = true
			effectivePort = reversePort
		}
	}

	if err := client.TriggerCompanionSync(ctx, activeSerial, effectivePort, s.authToken, identity); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if adb.IsWirelessSerial(activeSerial) && reversePort > 0 {
		s.startReverseTunnelWatchdog(client, activeSerial, identity.HardwareDeviceID, reversePort, true, !reverseOK)
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":            true,
		"serial":        activeSerial,
		"reversed_port": reversePort,
		"reverse_ok":    reverseOK,
	})
}

func (s *Server) handleADBRestoreCompanion(w http.ResponseWriter, r *http.Request) {
	activeRepo := s.requireRepo(w)
	if activeRepo == nil {
		return
	}

	var req struct {
		SnapshotID  string              `json:"snapshot_id"`
		Kinds       []string            `json:"kinds"`
		RecordIDs   map[string][]string `json:"record_ids"`
		Serial      string              `json:"serial"`
		ReversePort int                 `json:"reverse_port"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	snapID := strings.TrimSpace(req.SnapshotID)
	if snapID == "" {
		writeError(w, http.StatusBadRequest, "snapshot_id is required")
		return
	}
	snap, err := activeRepo.GetSnapshot(snapID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	personalOrder := []string{"contacts", "sms", "call_logs", "calendar"}
	allowed := map[string]bool{
		"contacts":  true,
		"sms":       true,
		"call_logs": true,
		"calendar":  true,
	}

	targetKinds := make([]string, 0, len(personalOrder))
	seen := make(map[string]bool, len(personalOrder))
	if len(req.Kinds) > 0 {
		for _, raw := range req.Kinds {
			k := strings.TrimSpace(raw)
			if !allowed[k] {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported personal dataset kind %q", raw))
				return
			}
			if _, present := snap.Structured[k]; !present {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("snapshot %s does not contain dataset %q", snap.ID, k))
				return
			}
			if !seen[k] {
				seen[k] = true
				targetKinds = append(targetKinds, k)
			}
		}
	} else {
		for _, k := range personalOrder {
			if _, present := snap.Structured[k]; present {
				targetKinds = append(targetKinds, k)
			}
		}
	}
	if len(targetKinds) == 0 {
		writeError(w, http.StatusBadRequest, "snapshot contains no personal datasets to restore")
		return
	}

	client, err := s.resolveADBClient()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	dev, err := client.ResolveDevice(ctx, strings.TrimSpace(req.Serial))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	installed, err := client.IsPackageInstalled(ctx, dev.Serial, "com.droidshadow.companion")
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if !installed {
		writeCodeError(w, http.StatusNotFound, "DroidShadow Companion app is not installed on this device", "companion_not_installed")
		return
	}

	identity := client.ResolveDeviceIdentity(ctx, dev.Serial, dev.Model)
	activeSerial := prepareWirelessReverseSerial(ctx, client, dev.Serial, identity.HardwareDeviceID)

	reversePort := resolveListenPortFromRequest(r, req.ReversePort)
	reverseOK := false
	effectivePort := 0
	if reversePort > 0 {
		if revErr := client.ReversePort(ctx, activeSerial, reversePort, reversePort); revErr == nil {
			reverseOK = true
			effectivePort = reversePort
		}
	}

	filterID := ""
	selectedCount := 0
	if len(req.RecordIDs) > 0 {
		filteredMap := make(map[string]map[string]struct{})
		for _, k := range targetKinds {
			rawIDs := req.RecordIDs[k]
			if len(rawIDs) == 0 {
				continue
			}
			idSet := make(map[string]struct{}, len(rawIDs))
			for _, id := range rawIDs {
				trimmed := strings.TrimSpace(id)
				if trimmed != "" {
					idSet[trimmed] = struct{}{}
				}
			}
			if len(idSet) > 0 {
				filteredMap[k] = idSet
				selectedCount += len(idSet)
			}
		}
		if len(filteredMap) > 0 {
			filterID = s.registerRestoreFilter(snap.ID, filteredMap)
		}
	}

	if err := client.TriggerCompanionRestore(ctx, activeSerial, effectivePort, s.authToken, snap.ID, targetKinds, filterID, selectedCount, identity); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if adb.IsWirelessSerial(activeSerial) && reversePort > 0 {
		s.startReverseTunnelWatchdog(client, activeSerial, identity.HardwareDeviceID, reversePort, false, !reverseOK)
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":             true,
		"serial":         activeSerial,
		"snapshot_id":    snap.ID,
		"kinds":          targetKinds,
		"filter_id":      filterID,
		"selected_count": selectedCount,
		"reversed_port":  reversePort,
		"reverse_ok":     reverseOK,
	})
}

func resolveListenPortFromRequest(r *http.Request, override int) int {
	if override > 0 && override <= 65535 {
		return override
	}
	if r != nil && r.Host != "" {
		if _, portStr, err := net.SplitHostPort(r.Host); err == nil {
			if p, pErr := strconv.Atoi(portStr); pErr == nil && p > 0 && p <= 65535 {
				return p
			}
		}
	}
	return 8765
}

func findCompanionAPK(override string) (string, error) {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		if info, err := os.Stat(trimmed); err == nil && !info.IsDir() {
			return trimmed, nil
		}
		return "", errors.New("specified companion APK file was not found")
	}

	searchDirs := []string{
		filepath.Join("android", "app", "build", "outputs", "apk", "release"),
		filepath.Join("..", "android", "app", "build", "outputs", "apk", "release"),
		filepath.Join("android", "app", "build", "outputs", "apk", "debug"),
		filepath.Join("..", "android", "app", "build", "outputs", "apk", "debug"),
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		searchDirs = append(searchDirs,
			exeDir,
			filepath.Join(exeDir, "..", "Resources"),
			filepath.Join(exeDir, "..", "..", "android", "app", "build", "outputs", "apk", "release"),
			filepath.Join(exeDir, "..", "..", "android", "app", "build", "outputs", "apk", "debug"),
		)
	}

	for _, dir := range searchDirs {
		if found := findBestAPKInDir(dir); found != "" {
			return found, nil
		}
	}
	return "", errors.New("companion APK not found locally; download the APK from GitHub Releases or select a local .apk file to install")
}

func findBestAPKInDir(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var releaseCandidates []string
	var otherCandidates []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		if !strings.HasPrefix(lower, "droidshadow") || !strings.HasSuffix(lower, ".apk") {
			continue
		}
		if strings.HasSuffix(lower, "-unsigned.apk") {
			continue
		}
		fullPath := filepath.Join(dir, name)
		if strings.Contains(lower, "release") {
			releaseCandidates = append(releaseCandidates, fullPath)
		} else {
			otherCandidates = append(otherCandidates, fullPath)
		}
	}
	if len(releaseCandidates) > 0 {
		sort.Strings(releaseCandidates)
		return releaseCandidates[0]
	}
	if len(otherCandidates) > 0 {
		sort.Strings(otherCandidates)
		return otherCandidates[0]
	}
	return ""
}

func sanitizeExcludePatterns(raw []string) ([]string, error) {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		p := strings.TrimSpace(item)
		if p == "" {
			continue
		}
		if strings.ContainsRune(p, '\x00') {
			return nil, fmt.Errorf("invalid exclude pattern %q", item)
		}
		p = strings.ReplaceAll(p, `\`, "/")
		p = strings.TrimPrefix(p, "/sdcard/")
		p = strings.Trim(p, "/")
		if p == "" {
			continue
		}
		for _, seg := range strings.Split(p, "/") {
			if seg == ".." {
				return nil, fmt.Errorf("invalid exclude pattern %q: path traversal not allowed", item)
			}
		}
		if _, dup := seen[p]; !dup {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *Server) serverExcludesPath() string {
	dir := strings.TrimSpace(s.dataDir)
	if dir == "" {
		dir = defaultDataDir()
	}
	return filepath.Join(dir, "excludes.json")
}

func (s *Server) readServerExcludes() (adb.CompanionExcludesConfig, bool, error) {
	s.excludesMu.Lock()
	defer s.excludesMu.Unlock()

	raw, err := os.ReadFile(s.serverExcludesPath())
	if err != nil {
		if os.IsNotExist(err) {
			return adb.CompanionExcludesConfig{}, false, nil
		}
		return adb.CompanionExcludesConfig{}, false, err
	}
	var cfg adb.CompanionExcludesConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return adb.CompanionExcludesConfig{}, false, err
	}
	cleaned, err := sanitizeExcludePatterns(cfg.Excludes)
	if err != nil {
		return adb.CompanionExcludesConfig{}, false, err
	}
	cfg.Excludes = cleaned
	return cfg, true, nil
}

func (s *Server) writeServerExcludes(cfg adb.CompanionExcludesConfig) error {
	cleaned, err := sanitizeExcludePatterns(cfg.Excludes)
	if err != nil {
		return err
	}
	cfg.Excludes = cleaned
	if cfg.UpdatedAt <= 0 {
		cfg.UpdatedAt = time.Now().UnixMilli()
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	s.excludesMu.Lock()
	defer s.excludesMu.Unlock()

	target := s.serverExcludesPath()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// syncExcludesBetweenServerAndDevice compares timestamps between data/excludes.json and the
// phone's excludes.json, syncing the newer rules to the older side before returning them.
func (s *Server) syncExcludesBetweenServerAndDevice(ctx context.Context, client *adb.Client, serial string) (adb.CompanionExcludesConfig, bool) {
	srvCfg, srvExists, _ := s.readServerExcludes()
	devCfg, devExists, devErr := client.ReadCompanionExcludes(ctx, serial)
	if devErr != nil {
		log.Printf("adb: failed to read companion excludes from %s: %v", serial, devErr)
	}

	if devErr == nil && devExists && (!srvExists || devCfg.UpdatedAt > srvCfg.UpdatedAt) {
		if cleaned, err := sanitizeExcludePatterns(devCfg.Excludes); err == nil {
			devCfg.Excludes = cleaned
			_ = s.writeServerExcludes(devCfg)
			return devCfg, true
		}
	}
	if srvExists {
		if devErr == nil && (!devExists || srvCfg.UpdatedAt > devCfg.UpdatedAt) {
			_ = client.PushCompanionExcludes(ctx, serial, srvCfg)
		}
		return srvCfg, true
	}
	return adb.CompanionExcludesConfig{}, false
}

func (s *Server) handleADBExcludesGet(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	serial := strings.TrimSpace(r.URL.Query().Get("serial"))
	if client, err := s.resolveADBClient(); err == nil {
		targetSerial := serial
		if targetSerial == "" {
			targetSerial = s.resolveAutoBackupSerial(ctx, client)
		}
		if targetSerial != "" {
			if dev, devErr := client.ResolveDevice(ctx, targetSerial); devErr == nil {
				if synced, ok := s.syncExcludesBetweenServerAndDevice(ctx, client, dev.Serial); ok {
					writeJSON(w, http.StatusOK, map[string]any{
						"serial":     dev.Serial,
						"exists":     true,
						"excludes":   synced.Excludes,
						"updated_at": synced.UpdatedAt,
					})
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"serial":     dev.Serial,
					"exists":     false,
					"excludes":   adb.DefaultExcludes(),
					"updated_at": 0,
				})
				return
			}
		}
	}

	srvCfg, srvExists, err := s.readServerExcludes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	excludes := srvCfg.Excludes
	if !srvExists {
		excludes = adb.DefaultExcludes()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"serial":     "",
		"exists":     srvExists,
		"excludes":   excludes,
		"updated_at": srvCfg.UpdatedAt,
	})
}

type adbExcludesPutReq struct {
	Serial    string   `json:"serial"`
	Excludes  []string `json:"excludes"`
	UpdatedAt int64    `json:"updated_at"`
}

func (s *Server) handleADBExcludesPut(w http.ResponseWriter, r *http.Request) {
	var req adbExcludesPutReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	cleaned, err := sanitizeExcludePatterns(req.Excludes)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updatedAt := req.UpdatedAt
	if updatedAt <= 0 {
		updatedAt = time.Now().UnixMilli()
	}

	cfg := adb.CompanionExcludesConfig{
		Excludes:  cleaned,
		UpdatedAt: updatedAt,
	}
	if err := s.writeServerExcludes(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	pushedSerial := ""
	pushedToDevice := false
	if client, err := s.resolveADBClient(); err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		targetSerial := strings.TrimSpace(req.Serial)
		if targetSerial == "" {
			targetSerial = s.resolveAutoBackupSerial(ctx, client)
		}
		if targetSerial != "" {
			if dev, devErr := client.ResolveDevice(ctx, targetSerial); devErr == nil {
				if pushErr := client.PushCompanionExcludes(ctx, dev.Serial, cfg); pushErr == nil {
					pushedSerial = dev.Serial
					pushedToDevice = true
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"serial":           pushedSerial,
		"pushed_to_device": pushedToDevice,
		"excludes":         cleaned,
		"updated_at":       updatedAt,
	})
}

func (s *Server) serverPrefsPath() string {
	dir := strings.TrimSpace(s.dataDir)
	if dir == "" {
		dir = defaultDataDir()
	}
	return filepath.Join(dir, "adb_prefs.json")
}

func (s *Server) readServerPrefs() (adb.CompanionPrefsConfig, bool, error) {
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()

	raw, err := os.ReadFile(s.serverPrefsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return adb.CompanionPrefsConfig{}, false, nil
		}
		return adb.CompanionPrefsConfig{}, false, err
	}
	var cfg adb.CompanionPrefsConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return adb.CompanionPrefsConfig{}, false, err
	}
	return cfg, true, nil
}

func (s *Server) writeServerPrefs(cfg adb.CompanionPrefsConfig) error {
	if cfg.UpdatedAt <= 0 {
		cfg.UpdatedAt = time.Now().UnixMilli()
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	s.prefsMu.Lock()
	target := s.serverPrefsPath()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		s.prefsMu.Unlock()
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		s.prefsMu.Unlock()
		return err
	}
	err = os.Rename(tmp, target)
	s.prefsMu.Unlock()
	if err != nil {
		return err
	}
	s.publishEvent("adb_prefs", map[string]any{
		"exists":             true,
		"capture_homescreen": cfg.CaptureHomescreen,
		"updated_at":         cfg.UpdatedAt,
	})
	return nil
}

// syncPrefsBetweenServerAndDevice compares timestamps between data/adb_prefs.json and the
// phone's adb_prefs.json, syncing the newer preferences to the older side before returning them.
func (s *Server) syncPrefsBetweenServerAndDevice(ctx context.Context, client *adb.Client, serial string) (adb.CompanionPrefsConfig, bool) {
	srvCfg, srvExists, _ := s.readServerPrefs()
	devCfg, devExists, devErr := client.ReadCompanionPrefs(ctx, serial)
	if devErr != nil {
		log.Printf("adb: failed to read companion prefs from %s: %v", serial, devErr)
	}

	if devErr == nil && devExists && (!srvExists || devCfg.UpdatedAt > srvCfg.UpdatedAt) {
		_ = s.writeServerPrefs(devCfg)
		return devCfg, true
	}
	if srvExists {
		if devErr == nil && (!devExists || srvCfg.UpdatedAt > devCfg.UpdatedAt) {
			_ = client.PushCompanionPrefs(ctx, serial, srvCfg)
		}
		return srvCfg, true
	}
	return adb.CompanionPrefsConfig{}, false
}

func (s *Server) handleADBPrefsGet(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	serial := strings.TrimSpace(r.URL.Query().Get("serial"))
	if client, err := s.resolveADBClient(); err == nil {
		targetSerial := serial
		if targetSerial == "" {
			targetSerial = s.resolveAutoBackupSerial(ctx, client)
		}
		if targetSerial != "" {
			if dev, devErr := client.ResolveDevice(ctx, targetSerial); devErr == nil {
				if synced, ok := s.syncPrefsBetweenServerAndDevice(ctx, client, dev.Serial); ok {
					writeJSON(w, http.StatusOK, map[string]any{
						"serial":             dev.Serial,
						"exists":             true,
						"capture_homescreen": synced.CaptureHomescreen,
						"updated_at":         synced.UpdatedAt,
					})
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"serial":             dev.Serial,
					"exists":             false,
					"capture_homescreen": false,
					"updated_at":         0,
				})
				return
			}
		}
	}

	srvCfg, srvExists, err := s.readServerPrefs()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"serial":             "",
		"exists":             srvExists,
		"capture_homescreen": srvCfg.CaptureHomescreen,
		"updated_at":         srvCfg.UpdatedAt,
	})
}

type adbPrefsPutReq struct {
	Serial            string `json:"serial"`
	CaptureHomescreen bool   `json:"capture_homescreen"`
	UpdatedAt         int64  `json:"updated_at"`
}

func (s *Server) handleADBPrefsPut(w http.ResponseWriter, r *http.Request) {
	var req adbPrefsPutReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	updatedAt := req.UpdatedAt
	if updatedAt <= 0 {
		updatedAt = time.Now().UnixMilli()
	}

	cfg := adb.CompanionPrefsConfig{
		CaptureHomescreen: req.CaptureHomescreen,
		UpdatedAt:         updatedAt,
	}
	if err := s.writeServerPrefs(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	pushedSerial := ""
	pushedToDevice := false
	if client, err := s.resolveADBClient(); err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		targetSerial := strings.TrimSpace(req.Serial)
		if targetSerial == "" {
			targetSerial = s.resolveAutoBackupSerial(ctx, client)
		}
		if targetSerial != "" {
			if dev, devErr := client.ResolveDevice(ctx, targetSerial); devErr == nil {
				if pushErr := client.PushCompanionPrefs(ctx, dev.Serial, cfg); pushErr == nil {
					pushedSerial = dev.Serial
					pushedToDevice = true
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"serial":             pushedSerial,
		"pushed_to_device":   pushedToDevice,
		"capture_homescreen": cfg.CaptureHomescreen,
		"updated_at":         cfg.UpdatedAt,
	})
}

var (
	reverseWatchdogTickInterval  = 5 * time.Second
	reverseWatchdogIdleThreshold = 10 * time.Second
	reverseWatchdogMaxDuration   = 3 * time.Minute
	reverseWatchdogProbeTimeout  = 2500 * time.Millisecond
)

// prepareWirelessReverseSerial probes a wireless ADB transport first to avoid
// unnecessary disconnect churn on healthy links, repairing it only if the probe fails.
func prepareWirelessReverseSerial(ctx context.Context, client *adb.Client, serial, hwSerial string) string {
	if client == nil || !adb.IsWirelessSerial(serial) {
		return serial
	}
	probeCtx, cancel := context.WithTimeout(ctx, reverseWatchdogProbeTimeout)
	probeErr := client.ProbeDevice(probeCtx, serial)
	cancel()
	if probeErr == nil {
		return serial
	}
	return adb.EnsureWirelessTransportReady(ctx, client, serial, hwSerial)
}

func (s *Server) cancelReverseTunnelWatchdog() {
	s.reverseWatchdogMu.Lock()
	cancel := s.reverseWatchdogCancel
	s.reverseWatchdogCancel = nil
	s.reverseWatchdogMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Server) stopReverseTunnelWatchdog() {
	s.cancelReverseTunnelWatchdog()
	s.reverseWatchdogWG.Wait()
}

// startReverseTunnelWatchdog keeps a wireless `adb reverse` tunnel alive during an
// active Companion sync or restore (especially when mTLS is unpaired). It probes only
// when progress stalls, heals dropped wireless transports, re-applies `adb reverse`,
// and exits cleanly on new session commit, competing ADB/restore/drill jobs, timeout,
// vault lock, ADB restart, or Server.Close.
func (s *Server) startReverseTunnelWatchdog(
	client *adb.Client,
	serial string,
	hwSerial string,
	reversePort int,
	watchSync bool,
	initialReverseFailed bool,
) {
	if client == nil || !adb.IsWirelessSerial(serial) || reversePort <= 0 || reversePort > 65535 {
		return
	}

	s.wirelessMu.Lock()
	initialSessionID := s.wirelessState.SessionID
	s.wirelessMu.Unlock()
	startedAt := time.Now().UTC()

	ctx, cancel := context.WithTimeout(context.Background(), reverseWatchdogMaxDuration)
	s.reverseWatchdogMu.Lock()
	if prev := s.reverseWatchdogCancel; prev != nil {
		prev()
	}
	s.reverseWatchdogCancel = cancel
	s.reverseWatchdogWG.Add(1)
	s.reverseWatchdogMu.Unlock()

	go func() {
		defer s.reverseWatchdogWG.Done()
		defer cancel()

		tickInterval := reverseWatchdogTickInterval
		if tickInterval <= 0 {
			tickInterval = 5 * time.Second
		}
		ticker := time.NewTicker(tickInterval)
		defer ticker.Stop()

		activeSerial := serial
		needReverse := initialReverseFailed

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}

			if s.isADBBackupRunning() || s.isRestoreRunning() || s.isDrillRunning() {
				return
			}

			if watchSync {
				s.wirelessMu.Lock()
				st := s.wirelessState
				s.wirelessMu.Unlock()
				isNewer := st.SessionID != initialSessionID || st.UpdatedAt.After(startedAt)
				if isNewer && st.State == "committed" {
					return
				}
				if !needReverse && isNewer && st.State == "syncing" && time.Since(st.UpdatedAt) < reverseWatchdogIdleThreshold {
					continue
				}
			}

			if ctx.Err() != nil || s.isADBBackupRunning() || s.isRestoreRunning() || s.isDrillRunning() {
				return
			}

			probeCtx, probeCancel := context.WithTimeout(ctx, reverseWatchdogProbeTimeout)
			probeErr := client.ProbeDevice(probeCtx, activeSerial)
			probeCancel()

			if probeErr != nil {
				if ctx.Err() != nil || s.isADBBackupRunning() || s.isRestoreRunning() || s.isDrillRunning() {
					return
				}
				log.Printf("adb reverse watchdog: wireless transport %s unresponsive (%v), attempting reconnect", activeSerial, probeErr)
				activeSerial = adb.EnsureWirelessTransportReady(ctx, client, activeSerial, hwSerial)
				if ctx.Err() != nil || s.isADBBackupRunning() || s.isRestoreRunning() || s.isDrillRunning() {
					return
				}
				revCtx, revCancel := context.WithTimeout(ctx, 5*time.Second)
				revErr := client.ReversePort(revCtx, activeSerial, reversePort, reversePort)
				revCancel()
				if revErr == nil {
					needReverse = false
					log.Printf("adb reverse watchdog: restored tcp:%d on %s", reversePort, activeSerial)
				} else {
					needReverse = true
				}
				continue
			}

			if needReverse {
				revCtx, revCancel := context.WithTimeout(ctx, 5*time.Second)
				revErr := client.ReversePort(revCtx, activeSerial, reversePort, reversePort)
				revCancel()
				if revErr == nil {
					needReverse = false
					log.Printf("adb reverse watchdog: established tcp:%d on %s", reversePort, activeSerial)
				}
			}
		}
	}()
}
