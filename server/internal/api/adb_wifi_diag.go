package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"droidshadow/server/internal/adb"
)

const (
	adbErrCodePairingRequired    = "pairing_required"
	adbErrCodePortRefused        = "port_refused"
	adbErrCodeNetworkUnreachable = "network_unreachable"
)

type tcpProbeOutcome string

const (
	tcpProbeUnknown     tcpProbeOutcome = ""
	tcpProbeReachable   tcpProbeOutcome = "reachable"
	tcpProbeRefused     tcpProbeOutcome = "refused"
	tcpProbeUnreachable tcpProbeOutcome = "unreachable"
)

type adbConnectDiagnosis struct {
	Code    string
	Details map[string]any
}

type adbWifiPersistedState struct {
	LastKeyFingerprint string `json:"last_key_fingerprint,omitempty"`
	UpdatedAt          int64  `json:"updated_at,omitempty"`
}

func probeTCPConnect(addr string) tcpProbeOutcome {
	conn, err := net.DialTimeout("tcp", addr, 1500*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return tcpProbeReachable
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return tcpProbeRefused
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "connection refused") || strings.Contains(lower, "actively refused") {
		return tcpProbeRefused
	}
	return tcpProbeUnreachable
}

// checkRecentADBLogTLSCertRejected inspects the tail of the local ADB daemon log
// on Unix-like systems for a recent TLS certificate rejection matching addr.
func checkRecentADBLogTLSCertRejected(addr string, now time.Time) bool {
	uid := os.Getuid()
	if uid < 0 {
		return false
	}
	fileName := fmt.Sprintf("adb.%d.log", uid)
	candidates := []string{filepath.Join(os.TempDir(), fileName)}
	tmpFallback := filepath.Join("/tmp", fileName)
	if tmpFallback != candidates[0] {
		candidates = append(candidates, tmpFallback)
	}
	for _, path := range candidates {
		if adbLogTailHasRecentCertRejection(path, addr, now) {
			return true
		}
	}
	return false
}

func adbLogTailHasRecentCertRejection(path, addr string, now time.Time) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	const maxTailBytes = 32 * 1024
	if info, statErr := f.Stat(); statErr == nil && info.Size() > maxTailBytes {
		_, _ = f.Seek(-maxTailBytes, io.SeekEnd)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxTailBytes+1024))
	if err != nil || len(data) == 0 {
		return false
	}
	return parseADBLogTLSCertRejection(string(data), addr, now)
}

func parseADBLogTLSCertRejection(logText, addr string, now time.Time) bool {
	lines := strings.Split(logText, "\n")
	for i, line := range lines {
		if !strings.Contains(line, "SSLV3_ALERT_CERTIFICATE_UNKNOWN") {
			continue
		}
		if !adbLogLineIsRecent(line, now, 30*time.Second) {
			continue
		}
		// ADB logs the SSL_peek error first and the target addr on the next 1-3 lines
		// ("kicking transport ... <addr>" / "<addr>: connection terminated").
		end := i + 4
		if end > len(lines) {
			end = len(lines)
		}
		for j := i; j < end; j++ {
			if strings.Contains(lines[j], addr) {
				return true
			}
		}
	}
	return false
}

func adbLogLineIsRecent(line string, now time.Time, maxAge time.Duration) bool {
	// Expected prefix: "MM-DD HH:MM:SS.mmm ..."
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return false
	}
	tsStr := fmt.Sprintf("%04d-%s %s", now.Year(), fields[0], fields[1])
	parsed, err := time.ParseInLocation("2006-01-02 15:04:05.000", tsStr, now.Location())
	if err != nil {
		parsed, err = time.ParseInLocation("2006-01-02 15:04:05", tsStr, now.Location())
		if err != nil {
			return false
		}
	}
	diff := now.Sub(parsed)
	// Handle Dec 31 -> Jan 1 year rollover cleanly.
	if diff < -24*time.Hour {
		parsed = parsed.AddDate(-1, 0, 0)
		diff = now.Sub(parsed)
	} else if diff > 300*24*time.Hour {
		parsed = parsed.AddDate(1, 0, 0)
		diff = now.Sub(parsed)
	}
	return diff >= -5*time.Second && diff <= maxAge
}

func (s *Server) diagnoseADBConnectFailure(
	ctx context.Context,
	client *adb.Client,
	rawAddr string,
	connectErr error,
) adbConnectDiagnosis {
	cleanAddr := strings.TrimSpace(rawAddr)
	host, _, splitErr := net.SplitHostPort(cleanAddr)
	lowerErr := strings.ToLower(connectErr.Error())

	explicitRefused := strings.Contains(lowerErr, "connection refused") || strings.Contains(lowerErr, "actively refused")
	explicitUnreachable := strings.Contains(lowerErr, "timed out") ||
		strings.Contains(lowerErr, "no route") ||
		strings.Contains(lowerErr, "unreachable")

	var tcpOutcome tcpProbeOutcome
	if splitErr == nil {
		if s.connectTCPProbe != nil {
			tcpOutcome = s.connectTCPProbe(cleanAddr)
		} else if s.adbClient == nil {
			tcpOutcome = probeTCPConnect(cleanAddr)
		}
	}

	var tlsRejected bool
	if splitErr == nil {
		if s.adbLogTLSCheck != nil {
			tlsRejected = s.adbLogTLSCheck(cleanAddr)
		} else if s.adbClient == nil {
			tlsRejected = checkRecentADBLogTLSCertRejected(cleanAddr, time.Now())
		}
	}

	var code string
	switch {
	case tlsRejected || (tcpOutcome == tcpProbeReachable && !explicitRefused && !explicitUnreachable):
		code = adbErrCodePairingRequired
	case tcpOutcome == tcpProbeRefused || explicitRefused:
		code = adbErrCodePortRefused
	case tcpOutcome == tcpProbeUnreachable || explicitUnreachable:
		code = adbErrCodeNetworkUnreachable
	default:
		return adbConnectDiagnosis{}
	}

	details := map[string]any{
		"address": cleanAddr,
	}
	if tcpOutcome == tcpProbeReachable {
		details["tcp_reachable"] = true
	}
	if tlsRejected {
		details["tls_cert_rejected"] = true
	}

	if splitErr == nil && client != nil {
		mdnsCtx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
		defer cancel()
		if services, err := client.DiscoverMDNS(mdnsCtx); err == nil && len(services) > 0 {
			if s.mdnsReachable != nil {
				services = filterReachableMDNS(services, s.mdnsReachable)
			} else if s.adbClient == nil {
				services = filterReachableMDNS(services, checkTCPReachable)
			}
			for _, svc := range services {
				svcHost, _, err := net.SplitHostPort(svc.Address)
				if err != nil || svcHost != host {
					continue
				}
				if code == adbErrCodePairingRequired && svc.Role == "pair" {
					if _, exists := details["pairing_address"]; !exists {
						details["pairing_address"] = svc.Address
					}
				}
				if code == adbErrCodePortRefused && svc.Role == "connect" && svc.Address != cleanAddr {
					if _, exists := details["suggested_address"]; !exists {
						details["suggested_address"] = svc.Address
					}
				}
			}
		}
	}

	return adbConnectDiagnosis{
		Code:    code,
		Details: details,
	}
}

func (s *Server) resolveADBKeyPubPath() string {
	if strings.TrimSpace(s.adbKeyPubPath) != "" {
		return strings.TrimSpace(s.adbKeyPubPath)
	}
	// Keep unit tests with injected stub ADB clients isolated from the developer's ~/.android.
	if s.adbClient != nil {
		return ""
	}
	if custom := strings.TrimSpace(os.Getenv("ANDROID_USER_HOME")); custom != "" {
		return filepath.Join(custom, "adbkey.pub")
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".android", "adbkey.pub")
}

func readADBKeyPubFingerprint(path string) (string, bool) {
	if path == "" {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, 64*1024))
	if err != nil {
		return "", false
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return "", false
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:]), true
}

func (s *Server) adbWifiStatePath() string {
	dir := strings.TrimSpace(s.dataDir)
	if dir == "" {
		dir = defaultDataDir()
	}
	return filepath.Join(dir, "adb_wifi_state.json")
}

func (s *Server) loadADBWifiStateLocked() adbWifiPersistedState {
	var st adbWifiPersistedState
	raw, err := os.ReadFile(s.adbWifiStatePath())
	if err != nil {
		return st
	}
	_ = json.Unmarshal(raw, &st)
	return st
}

func (s *Server) saveADBWifiStateLocked(st adbWifiPersistedState) error {
	path := s.adbWifiStatePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// checkADBKeyStatus compares the current host adbkey.pub fingerprint against the
// last acknowledged fingerprint persisted in data/adb_wifi_state.json.
// On first observation, it records the baseline quietly and reports changed=false.
func (s *Server) checkADBKeyStatus() (fingerprint string, changed bool) {
	fp, ok := readADBKeyPubFingerprint(s.resolveADBKeyPubPath())
	if !ok {
		return "", false
	}

	s.adbKeyMu.Lock()
	defer s.adbKeyMu.Unlock()

	st := s.loadADBWifiStateLocked()
	if st.LastKeyFingerprint == "" {
		st.LastKeyFingerprint = fp
		st.UpdatedAt = time.Now().Unix()
		_ = s.saveADBWifiStateLocked(st)
		return fp, false
	}
	if st.LastKeyFingerprint != fp {
		return fp, true
	}
	return fp, false
}

// acknowledgeCurrentADBKey records the current host adbkey.pub fingerprint as
// acknowledged after a successful wireless ADB pair or connect.
func (s *Server) acknowledgeCurrentADBKey() {
	fp, ok := readADBKeyPubFingerprint(s.resolveADBKeyPubPath())
	if !ok {
		return
	}

	s.adbKeyMu.Lock()
	defer s.adbKeyMu.Unlock()

	st := s.loadADBWifiStateLocked()
	if st.LastKeyFingerprint == fp {
		return
	}
	st.LastKeyFingerprint = fp
	st.UpdatedAt = time.Now().Unix()
	_ = s.saveADBWifiStateLocked(st)
}
