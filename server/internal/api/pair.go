package api

import (
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strings"

	"driodshadow/server/internal/tlsauth"
)

type pairExchangeReq struct {
	PairingToken      string `json:"pairing_token"`
	DeviceID          string `json:"device_id"`
	DeviceName        string `json:"device_name"`
	PublicKeySPKIBase64 string `json:"public_key_spki_b64"`
}

func isLoopbackOrMTLS(r *http.Request) bool {
	if r.TLS != nil && len(r.TLS.VerifiedChains) > 0 {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func (s *Server) handlePairStart(w http.ResponseWriter, r *http.Request) {
	if s.tlsAuth == nil {
		writeError(w, http.StatusServiceUnavailable, "mTLS listener is disabled")
		return
	}
	if !isLoopbackOrMTLS(r) {
		writeError(w, http.StatusForbidden, "pairing start is restricted to local host or authenticated devices")
		return
	}
	port := s.tlsPort
	if port <= 0 {
		port = 8766
	}
	session := s.tlsAuth.StartPairing(port)
	writeJSON(w, http.StatusOK, session)
}

func (s *Server) handlePairExchange(w http.ResponseWriter, r *http.Request) {
	if s.tlsAuth == nil {
		writeError(w, http.StatusServiceUnavailable, "mTLS listener is disabled")
		return
	}

	var req pairExchangeReq
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	spki, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.PublicKeySPKIBase64))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid base64 public_key_spki_b64")
		return
	}

	res, err := s.tlsAuth.ExchangePairing(req.PairingToken, req.DeviceID, req.DeviceName, spki)
	if err != nil {
		if errors.Is(err, tlsauth.ErrInvalidPairingToken) {
			writeCodeError(w, http.StatusUnauthorized, err.Error(), "invalid_pairing_token")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePairDevices(w http.ResponseWriter, r *http.Request) {
	if s.tlsAuth == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":        false,
			"tls_port":       0,
			"ca_fingerprint": "",
			"lan_ips":        []string{},
			"devices":        []tlsauth.PairedDevice{},
		})
		return
	}
	if !isLoopbackOrMTLS(r) {
		writeError(w, http.StatusForbidden, "device list is restricted to local host or authenticated devices")
		return
	}
	lanIPs := s.tlsAuth.LANIPs()
	if lanIPs == nil {
		lanIPs = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":        true,
		"tls_port":       s.tlsPort,
		"ca_fingerprint": s.tlsAuth.CAFingerprint(),
		"lan_ips":        lanIPs,
		"devices":        s.tlsAuth.ListDevices(),
	})
}

func (s *Server) handlePairRevoke(w http.ResponseWriter, r *http.Request) {
	if s.tlsAuth == nil {
		writeError(w, http.StatusServiceUnavailable, "mTLS listener is disabled")
		return
	}
	if !isLoopbackOrMTLS(r) {
		writeError(w, http.StatusForbidden, "device revocation is restricted to local host or authenticated devices")
		return
	}
	deviceID := r.PathValue("id")
	if err := s.tlsAuth.RevokeDevice(deviceID); err != nil {
		if errors.Is(err, tlsauth.ErrDeviceNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"revoked": deviceID,
	})
}
