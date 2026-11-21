package api

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"driodshadow/server/internal/tlsauth"
)

func TestPairingEndpointsAndMTLSAuth(t *testing.T) {
	r := openTestRepo(t)
	mgr, err := tlsauth.NewManager(filepath.Join(t.TempDir(), "tls"))
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	const bearerToken = "local-web-token"
	srv := NewServerWithOptions(r, bearerToken, WithTLSAuth(mgr, 8766))
	defer srv.Close()

	// Local HTTP server (Web UI side)
	httpTS := httptest.NewServer(srv.Handler())
	defer httpTS.Close()

	// LAN mTLS server (Companion side)
	tlsTS := httptest.NewUnstartedServer(srv.Handler())
	tlsTS.TLS = mgr.TLSConfig()
	tlsTS.StartTLS()
	defer tlsTS.Close()

	// 1. Start pairing from local HTTP (requires Bearer token since authToken is set).
	var pairSess tlsauth.PairingSession
	doJSONReq(t, httpTS.Client(), http.MethodPost, httpTS.URL+"/api/v1/pair/start", bearerToken, nil, http.StatusOK, &pairSess)
	if pairSess.PairingToken == "" || pairSess.CAFingerprint != mgr.CAFingerprint() {
		t.Fatalf("unexpected pairing session: %+v", pairSess)
	}

	// 2. Unauthenticated TLS client (pinning CA fingerprint) calls POST /api/v1/pair/exchange.
	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}
	spkiDER, err := x509.MarshalPKIXPublicKey(&clientKey.PublicKey)
	if err != nil {
		t.Fatalf("MarshalPKIXPublicKey failed: %v", err)
	}

	pinningClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true, // Verified via VerifyPeerCertificate pinning below.
				VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
					for _, raw := range rawCerts {
						sum := sha256.Sum256(raw)
						if hex.EncodeToString(sum[:]) == pairSess.CAFingerprint {
							return nil
						}
					}
					return x509.CertificateInvalidError{Reason: x509.NotAuthorizedToSign}
				},
			},
		},
	}

	// Health over TLS without client cert must be rejected with 401.
	respNoCert, err := pinningClient.Get(tlsTS.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET health over TLS failed: %v", err)
	}
	_ = respNoCert.Body.Close()
	if respNoCert.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 over TLS without client cert, got %d", respNoCert.StatusCode)
	}

	// Exchange pairing token for signed client cert.
	exchBody, _ := json.Marshal(map[string]string{
		"pairing_token":       pairSess.PairingToken,
		"device_id":           "x6pro-test",
		"device_name":         "OPPO Find X6 Pro",
		"public_key_spki_b64": base64.StdEncoding.EncodeToString(spkiDER),
	})
	exchResp, err := pinningClient.Post(tlsTS.URL+"/api/v1/pair/exchange", "application/json", bytes.NewReader(exchBody))
	if err != nil {
		t.Fatalf("POST pair/exchange failed: %v", err)
	}
	defer exchResp.Body.Close()
	if exchResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on pair/exchange, got %d", exchResp.StatusCode)
	}
	var exch tlsauth.ExchangeResult
	if err := json.NewDecoder(exchResp.Body).Decode(&exch); err != nil {
		t.Fatalf("decode exchange result failed: %v", err)
	}

	// 3. Build true mTLS client using received CA PEM + signed client cert.
	blk, _ := pem.Decode([]byte(exch.ClientCertPEM))
	if blk == nil {
		t.Fatalf("failed to decode client cert PEM")
	}
	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM([]byte(exch.CACertPEM)) {
		t.Fatalf("failed to parse CA cert PEM")
	}
	mtlsClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs: caPool,
				Certificates: []tls.Certificate{
					{
						Certificate: [][]byte{blk.Bytes},
						PrivateKey:  clientKey,
					},
				},
			},
		},
	}

	// mTLS client accesses /api/v1/health and /api/v1/sessions/start WITHOUT Bearer token!
	var healthOut map[string]any
	doJSONReq(t, mtlsClient, http.MethodGet, tlsTS.URL+"/api/v1/health", "", nil, http.StatusOK, &healthOut)
	if healthOut["status"] != "ok" {
		t.Fatalf("unexpected health response: %+v", healthOut)
	}

	var sessOut startSessionResp
	doJSONReq(t, mtlsClient, http.MethodPost, tlsTS.URL+"/api/v1/sessions/start", "", map[string]any{
		"device_id":       "x6pro-test",
		"device_model":    "PGEM10",
		"android_version": "15",
	}, http.StatusOK, &sessOut)
	if sessOut.SessionID == "" {
		t.Fatalf("expected valid session_id over mTLS")
	}

	// 4. List and revoke device via local HTTP API.
	var listOut struct {
		Enabled bool                   `json:"enabled"`
		Devices []tlsauth.PairedDevice `json:"devices"`
	}
	doJSONReq(t, httpTS.Client(), http.MethodGet, httpTS.URL+"/api/v1/pair/devices", bearerToken, nil, http.StatusOK, &listOut)
	if !listOut.Enabled || len(listOut.Devices) != 1 || listOut.Devices[0].DeviceID != "x6pro-test" {
		t.Fatalf("unexpected paired devices list: %+v", listOut)
	}

	doJSONReq(t, httpTS.Client(), http.MethodDelete, httpTS.URL+"/api/v1/pair/devices/x6pro-test", bearerToken, nil, http.StatusOK, nil)

	// 5. Revoked cert must immediately receive 401 over mTLS.
	mtlsClient.CloseIdleConnections()
	respRevoked, err := mtlsClient.Get(tlsTS.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET health after revoke failed: %v", err)
	}
	_ = respRevoked.Body.Close()
	if respRevoked.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after revocation, got %d", respRevoked.StatusCode)
	}
}
