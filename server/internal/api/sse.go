package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/repo"
)

const (
	wirelessSyncThrottle       = 250 * time.Millisecond
	defaultWirelessSyncTimeout = 5 * time.Minute
	defaultSessionUncommitTTL  = 30 * time.Minute
	defaultSessionCommitTTL    = 10 * time.Minute
)

// WirelessSyncState tracks live progress of an active companion / protocol-v1 backup session.
type WirelessSyncState struct {
	State          string    `json:"state"`
	SessionID      string    `json:"session_id,omitempty"`
	DeviceID       string    `json:"device_id,omitempty"`
	DeviceModel    string    `json:"device_model,omitempty"`
	Phase          string    `json:"phase,omitempty"`
	FilesTotal     int       `json:"files_total"`
	FilesDone      int       `json:"files_done"`
	ChunksUploaded int       `json:"chunks_uploaded"`
	BytesUploaded  int64     `json:"bytes_uploaded"`
	SnapshotID     string    `json:"snapshot_id,omitempty"`
	UpdatedAt      time.Time `json:"updated_at,omitempty"`
}

type sseEvent struct {
	Name string
	Data []byte
}

type sseHub struct {
	mu      sync.Mutex
	clients map[chan sseEvent]struct{}
	closed  bool
}

func newSSEHub() *sseHub {
	return &sseHub{
		clients: make(map[chan sseEvent]struct{}),
	}
}

func (h *sseHub) subscribe() (chan sseEvent, func()) {
	ch := make(chan sseEvent, 32)
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	h.clients[ch] = struct{}{}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		if _, ok := h.clients[ch]; ok {
			delete(h.clients, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

func (h *sseHub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

func (h *sseHub) broadcast(name string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	ev := sseEvent{Name: name, Data: raw}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	for ch := range h.clients {
		select {
		case ch <- ev:
		default:
			// Drop slow-consumer backlog rather than blocking backup workers.
		}
	}
}

func (h *sseHub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for ch := range h.clients {
		delete(h.clients, ch)
		close(ch)
	}
}

func (s *Server) publishEvent(name string, payload any) {
	if s.hub != nil {
		s.hub.broadcast(name, payload)
	}
}

func (s *Server) resetWirelessState() {
	s.cancelReverseTunnelWatchdog()
	s.wirelessMu.Lock()
	s.wirelessState = WirelessSyncState{State: "idle"}
	s.wirelessLastEmit = time.Time{}
	cp := s.wirelessState
	s.wirelessMu.Unlock()
	s.publishEvent("wireless_sync", cp)
}

func (s *Server) emitWirelessStart(sess *Session) {
	now := time.Now().UTC()
	s.wirelessMu.Lock()
	s.wirelessState = WirelessSyncState{
		State:       "syncing",
		SessionID:   sess.ID,
		DeviceID:    sess.DeviceID,
		DeviceModel: sess.DeviceModel,
		Phase:       "start",
		UpdatedAt:   now,
	}
	s.wirelessLastEmit = now
	cp := s.wirelessState
	s.wirelessMu.Unlock()
	s.publishEvent("wireless_sync", cp)
}

func (s *Server) emitWirelessManifest(sess *Session, needUpload int) {
	now := time.Now().UTC()
	s.wirelessMu.Lock()
	if s.wirelessState.SessionID != sess.ID {
		s.wirelessState = WirelessSyncState{
			State:       "syncing",
			SessionID:   sess.ID,
			DeviceID:    sess.DeviceID,
			DeviceModel: sess.DeviceModel,
		}
	}
	s.wirelessState.State = "syncing"
	s.wirelessState.Phase = "manifest"
	s.wirelessState.FilesTotal += needUpload
	s.wirelessState.UpdatedAt = now
	s.wirelessLastEmit = now
	cp := s.wirelessState
	s.wirelessMu.Unlock()
	s.publishEvent("wireless_sync", cp)
}

func (s *Server) touchWirelessSync() {
	now := time.Now().UTC()
	s.wirelessMu.Lock()
	if s.wirelessState.State == "syncing" {
		s.wirelessState.UpdatedAt = now
	}
	s.wirelessMu.Unlock()
}

func (s *Server) emitWirelessChunk(rawBytes int) {
	now := time.Now().UTC()
	s.wirelessMu.Lock()
	if s.wirelessState.State != "syncing" {
		s.wirelessMu.Unlock()
		return
	}
	phaseChanged := s.wirelessState.Phase != "chunks"
	s.wirelessState.Phase = "chunks"
	s.wirelessState.ChunksUploaded++
	s.wirelessState.BytesUploaded += int64(rawBytes)
	s.wirelessState.UpdatedAt = now
	shouldEmit := phaseChanged || now.Sub(s.wirelessLastEmit) >= wirelessSyncThrottle
	var cp WirelessSyncState
	if shouldEmit {
		s.wirelessLastEmit = now
		cp = s.wirelessState
	}
	s.wirelessMu.Unlock()
	if shouldEmit {
		s.publishEvent("wireless_sync", cp)
	}
}

func (s *Server) emitWirelessFiles(sess *Session, filesDone int) {
	now := time.Now().UTC()
	s.wirelessMu.Lock()
	if s.wirelessState.SessionID != sess.ID {
		s.wirelessState = WirelessSyncState{
			State:       "syncing",
			SessionID:   sess.ID,
			DeviceID:    sess.DeviceID,
			DeviceModel: sess.DeviceModel,
		}
	}
	phaseChanged := s.wirelessState.Phase != "files"
	s.wirelessState.State = "syncing"
	s.wirelessState.Phase = "files"
	s.wirelessState.FilesDone = filesDone
	if filesDone > s.wirelessState.FilesTotal {
		s.wirelessState.FilesTotal = filesDone
	}
	s.wirelessState.UpdatedAt = now
	completed := s.wirelessState.FilesTotal > 0 && filesDone >= s.wirelessState.FilesTotal
	shouldEmit := phaseChanged || completed || now.Sub(s.wirelessLastEmit) >= wirelessSyncThrottle
	var cp WirelessSyncState
	if shouldEmit {
		s.wirelessLastEmit = now
		cp = s.wirelessState
	}
	s.wirelessMu.Unlock()
	if shouldEmit {
		s.publishEvent("wireless_sync", cp)
	}
}

func (s *Server) emitWirelessStructured(sess *Session, totalBytes int64) {
	now := time.Now().UTC()
	s.wirelessMu.Lock()
	if s.wirelessState.SessionID != sess.ID {
		s.wirelessState = WirelessSyncState{
			State:       "syncing",
			SessionID:   sess.ID,
			DeviceID:    sess.DeviceID,
			DeviceModel: sess.DeviceModel,
		}
	}
	s.wirelessState.State = "syncing"
	s.wirelessState.Phase = "structured"
	s.wirelessState.BytesUploaded += totalBytes
	s.wirelessState.UpdatedAt = now
	s.wirelessLastEmit = now
	cp := s.wirelessState
	s.wirelessMu.Unlock()
	s.publishEvent("wireless_sync", cp)
}

func (s *Server) emitWirelessCommit(sess *Session, snap *repo.Snapshot) {
	now := time.Now().UTC()
	s.wirelessMu.Lock()
	if s.wirelessState.SessionID != sess.ID {
		s.wirelessState = WirelessSyncState{
			SessionID:   sess.ID,
			DeviceID:    sess.DeviceID,
			DeviceModel: sess.DeviceModel,
		}
	}
	s.wirelessState.State = "committed"
	s.wirelessState.Phase = "committed"
	if snap != nil {
		s.wirelessState.SnapshotID = snap.ID
	}
	s.wirelessState.UpdatedAt = now
	s.wirelessLastEmit = now
	cp := s.wirelessState
	s.wirelessMu.Unlock()
	s.publishEvent("wireless_sync", cp)
}

func (s *Server) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.hub.subscribe()
	defer unsub()

	// Send initial ADB backup state, restore state, and device snapshot immediately.
	s.adbMu.Lock()
	initialBackup := copyADBState(s.adbState)
	s.adbMu.Unlock()
	if raw, err := json.Marshal(initialBackup); err == nil {
		_, _ = fmt.Fprintf(w, "event: adb_backup\ndata: %s\n\n", raw)
	}
	s.restoreMu.Lock()
	initialRestore := copyRestoreState(s.restoreState)
	s.restoreMu.Unlock()
	if raw, err := json.Marshal(initialRestore); err == nil {
		_, _ = fmt.Fprintf(w, "event: restore_state\ndata: %s\n\n", raw)
	}
	s.drillMu.Lock()
	initialDrill := copyDrillState(s.drillState)
	s.drillMu.Unlock()
	if raw, err := json.Marshal(initialDrill); err == nil {
		_, _ = fmt.Fprintf(w, "event: drill_state\ndata: %s\n\n", raw)
	}
	if raw, err := json.Marshal(s.currentADBDevicesPayload(r.Context())); err == nil {
		_, _ = fmt.Fprintf(w, "event: adb_devices\ndata: %s\n\n", raw)
	}
	s.wirelessMu.Lock()
	initialWireless := s.wirelessState
	s.wirelessMu.Unlock()
	if initialWireless.State == "syncing" || initialWireless.State == "interrupted" {
		if raw, err := json.Marshal(initialWireless); err == nil {
			_, _ = fmt.Fprintf(w, "event: wireless_sync\ndata: %s\n\n", raw)
		}
	}
	if srvPrefs, exists, err := s.readServerPrefs(); err == nil && exists {
		if raw, err := json.Marshal(map[string]any{
			"exists":             true,
			"capture_homescreen": srvPrefs.CaptureHomescreen,
			"updated_at":         srvPrefs.UpdatedAt,
		}); err == nil {
			_, _ = fmt.Fprintf(w, "event: adb_prefs\ndata: %s\n\n", raw)
		}
	}
	flusher.Flush()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Name, ev.Data)
			flusher.Flush()
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) startADBDeviceWatcher() {
	s.sseWG.Add(1)
	go func() {
		defer s.sseWG.Done()
		ticker := time.NewTicker(8 * time.Second)
		defer ticker.Stop()

		var lastDigest string
		for {
			select {
			case <-s.sseStop:
				return
			case <-ticker.C:
				if s.hub.count() == 0 || s.isADBBackupRunning() {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				payload := s.buildADBDevicesPayload(ctx, !s.isRestoreRunning())
				cancel()
				raw, err := json.Marshal(payload)
				if err != nil {
					continue
				}
				digest := string(raw)
				if digest != lastDigest {
					lastDigest = digest
					s.publishEvent("adb_devices", payload)
				}
			}
		}
	}()
}

func (s *Server) expireStaleSyncAndSessions(now time.Time, wirelessTimeout, uncommittedTTL, committedTTL time.Duration) {
	var interruptedPayload *WirelessSyncState
	var interruptedSessionID string

	s.wirelessMu.Lock()
	if s.wirelessState.State == "syncing" && !s.wirelessState.UpdatedAt.IsZero() && now.Sub(s.wirelessState.UpdatedAt) >= wirelessTimeout {
		interruptedSessionID = s.wirelessState.SessionID
		s.wirelessState.State = "interrupted"
		s.wirelessState.Phase = "interrupted"
		s.wirelessState.UpdatedAt = now
		s.wirelessLastEmit = now
		cp := s.wirelessState
		interruptedPayload = &cp
	}
	s.wirelessMu.Unlock()

	if interruptedPayload != nil {
		if s.sessions != nil && interruptedSessionID != "" {
			if sess, err := s.sessions.Get(interruptedSessionID); err == nil {
				if activeRepo := s.activeRepo(); activeRepo != nil {
					if partialSnap, snapErr := sess.CommitIncomplete(activeRepo, "connection interrupted or timed out"); snapErr == nil && partialSnap != nil {
						interruptedPayload.SnapshotID = partialSnap.ID
						s.publishEvent("snapshot_committed", snapshotSummary(partialSnap))
					}
				}
			}
		}
		s.publishEvent("wireless_sync", *interruptedPayload)
	}

	if s.sessions != nil {
		s.sessions.CleanupExpired(now, uncommittedTTL, committedTTL)
	}
}

func (s *Server) startStaleSyncWatcher() {
	s.sseWG.Add(1)
	go func() {
		defer s.sseWG.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-s.sseStop:
				return
			case now := <-ticker.C:
				s.expireStaleSyncAndSessions(
					now.UTC(),
					defaultWirelessSyncTimeout,
					defaultSessionUncommitTTL,
					defaultSessionCommitTTL,
				)
			}
		}
	}()
}

const defaultZombieHideThreshold = 4

// probeStaleWirelessADB probes idle host:port Wi-Fi ADB endpoints without calling
// `adb disconnect`. After `hideThreshold` consecutive failed probes (4 * 8s = 32s),
// the endpoint is hidden from UI device listings until it responds again or disappears.
func (s *Server) probeStaleWirelessADB(ctx context.Context, hideThreshold int) {
	if hideThreshold <= 0 {
		hideThreshold = defaultZombieHideThreshold
	}
	client, err := s.resolveADBClient()
	if err != nil {
		return
	}
	devices, err := client.ListDevices(ctx)
	if err != nil {
		return
	}

	activeWifi := make(map[string]struct{})
	for _, d := range devices {
		if d.Transport != "wifi" && !adb.IsWirelessSerial(d.Serial) {
			continue
		}
		activeWifi[d.Serial] = struct{}{}

		if d.State == "offline" {
			s.incStaleWifiFail(d.Serial)
			continue
		}
		if d.State != "device" {
			continue
		}

		probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		probeErr := client.ProbeDevice(probeCtx, d.Serial)
		cancel()

		if probeErr == nil {
			s.markWifiVerified(d.Serial)
		} else {
			fails := s.incStaleWifiFail(d.Serial)
			if fails == hideThreshold {
				log.Printf("adb: hiding unresponsive zombie wireless endpoint %s from UI after %d failed probes", d.Serial, fails)
			}
		}
	}

	s.pruneStaleWifiState(activeWifi)
}

func (s *Server) pruneStaleWifiState(activeWifi map[string]struct{}) {
	s.staleWifiMu.Lock()
	for serial := range s.staleWifiFails {
		if _, ok := activeWifi[serial]; !ok {
			delete(s.staleWifiFails, serial)
		}
	}
	for serial := range s.wifiVerified {
		if _, ok := activeWifi[serial]; !ok {
			delete(s.wifiVerified, serial)
		}
	}
	for serial := range s.wifiInfo {
		if _, ok := activeWifi[serial]; !ok {
			delete(s.wifiInfo, serial)
		}
	}
	s.staleWifiMu.Unlock()
}

func (s *Server) isZombieWifiHidden(serial string) bool {
	if !adb.IsWirelessSerial(serial) {
		return false
	}
	s.staleWifiMu.Lock()
	fails := s.staleWifiFails[serial]
	s.staleWifiMu.Unlock()
	return fails >= defaultZombieHideThreshold
}

func (s *Server) markWifiVerified(serial string) {
	s.staleWifiMu.Lock()
	if s.wifiVerified == nil {
		s.wifiVerified = make(map[string]bool)
	}
	s.wifiVerified[serial] = true
	if s.staleWifiFails != nil {
		delete(s.staleWifiFails, serial)
	}
	s.staleWifiMu.Unlock()
}

func (s *Server) markWifiVerifiedWithInfo(serial string, info adb.DeviceInfo) {
	s.staleWifiMu.Lock()
	if s.wifiVerified == nil {
		s.wifiVerified = make(map[string]bool)
	}
	if s.wifiInfo == nil {
		s.wifiInfo = make(map[string]adb.DeviceInfo)
	}
	s.wifiVerified[serial] = true
	s.wifiInfo[serial] = info
	if s.staleWifiFails != nil {
		delete(s.staleWifiFails, serial)
	}
	s.staleWifiMu.Unlock()
}

func (s *Server) getWifiInfo(serial string) (adb.DeviceInfo, bool) {
	s.staleWifiMu.Lock()
	info, ok := s.wifiInfo[serial]
	s.staleWifiMu.Unlock()
	return info, ok
}

func (s *Server) isWifiVerified(serial string) bool {
	s.staleWifiMu.Lock()
	verified := s.wifiVerified[serial]
	s.staleWifiMu.Unlock()
	return verified
}

func (s *Server) incStaleWifiFail(serial string) int {
	s.staleWifiMu.Lock()
	defer s.staleWifiMu.Unlock()
	if s.staleWifiFails == nil {
		s.staleWifiFails = make(map[string]int)
	}
	s.staleWifiFails[serial]++
	return s.staleWifiFails[serial]
}

func (s *Server) clearStaleWifiFail(serial string) {
	s.staleWifiMu.Lock()
	if s.staleWifiFails != nil {
		delete(s.staleWifiFails, serial)
	}
	s.staleWifiMu.Unlock()
}
