package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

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
	if raw, err := json.Marshal(s.currentADBDevicesPayload(r.Context())); err == nil {
		_, _ = fmt.Fprintf(w, "event: adb_devices\ndata: %s\n\n", raw)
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
		ticker := time.NewTicker(3 * time.Second)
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
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				payload := s.currentADBDevicesPayload(ctx)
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
