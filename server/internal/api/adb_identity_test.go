package api

import (
	"bytes"
	"context"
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
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/repo"
	"droidshadow/server/internal/tlsauth"
)

type stubIdentityADBRunner struct {
	mu           sync.Mutex
	devicesOut   string
	propsBySer   map[string]string
	propsErrSer  map[string]error
	installOut   string
	hasCompanion bool
	amStartCmds  []string
}

func (r *stubIdentityADBRunner) Run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(args) >= 2 && args[0] == "devices" {
		return []byte(r.devicesOut), nil, nil
	}
	serial := ""
	rest := args
	if len(rest) >= 2 && rest[0] == "-s" {
		serial = rest[1]
		rest = rest[2:]
	}
	if len(rest) >= 1 && rest[0] == "install" {
		return []byte(r.installOut), nil, nil
	}
	if len(rest) >= 1 && rest[0] == "reverse" {
		return []byte("8765"), nil, nil
	}
	if len(rest) >= 2 && rest[0] == "shell" {
		cmd := strings.Join(rest[1:], " ")
		if strings.Contains(cmd, "getprop ") {
			if err := r.propsErrSer[serial]; err != nil {
				return nil, []byte(err.Error()), err
			}
			if out, ok := r.propsBySer[serial]; ok {
				return []byte(out), nil, nil
			}
			return nil, nil, nil
		}
		if strings.HasPrefix(cmd, "pm path ") {
			if r.hasCompanion {
				return []byte("package:/data/app/com.droidshadow.companion/base.apk\n"), nil, nil
			}
			return nil, nil, errors.New("exit status 1")
		}
		if strings.HasPrefix(cmd, "am start ") {
			r.amStartCmds = append(r.amStartCmds, cmd)
			return []byte("Starting: Intent { cmp=com.droidshadow.companion/.MainActivity }"), nil, nil
		}
	}
	return nil, nil, nil
}

func (r *stubIdentityADBRunner) Stream(ctx context.Context, args ...string) (io.ReadCloser, func() ([]byte, error), error) {
	return io.NopCloser(strings.NewReader("")), func() ([]byte, error) { return nil, nil }, nil
}

func buildGetpropPayload(manufacturer, model, marketName, oplusMarket, release, sdk, fp, serialno, bootSerialno string) string {
	return strings.Join([]string{
		manufacturer,
		model,
		marketName,
		oplusMarket,
		release,
		sdk,
		fp,
		serialno,
		bootSerialno,
	}, "\n__DS_SEP__\n")
}

func TestADBDeviceIdentityEndpoint(t *testing.T) {
	runner := &stubIdentityADBRunner{
		devicesOut:  "List of devices attached\n",
		propsBySer:  make(map[string]string),
		propsErrSer: make(map[string]error),
	}
	// Vault intentionally nil/locked to verify the endpoint works even when vault is locked.
	srv := NewServerWithOptions(nil, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	doLoopbackGet := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/adb/device-identity", nil)
		req.RemoteAddr = "127.0.0.1:45678"
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	// 1. 0 online devices -> 404 with code "no_adb_device".
	rec := doLoopbackGet()
	if rec.Code != http.StatusNotFound {
		t.Fatalf("0 devices: expected 404, got %d (%s)", rec.Code, rec.Body.String())
	}
	var errResp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil || errResp["code"] != "no_adb_device" {
		t.Fatalf("0 devices: expected code=no_adb_device, got %s (err=%v)", rec.Body.String(), err)
	}

	// 2. Only unauthorized / offline devices -> still 404 "no_adb_device".
	runner.mu.Lock()
	runner.devicesOut = "List of devices attached\nUNAUTH1\tunauthorized\nOFF1\toffline\n"
	runner.mu.Unlock()
	rec = doLoopbackGet()
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"no_adb_device"`) {
		t.Fatalf("unauthorized/offline: expected 404 no_adb_device, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Same phone connected over USB + Wi-Fi host:port + Wi-Fi mDNS -> deduplicated to 1 device -> 200 OK.
	x6Props := buildGetpropPayload("OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "X6SERIAL", "X6SERIAL")
	runner.mu.Lock()
	runner.devicesOut = strings.Join([]string{
		"List of devices attached",
		"X6SERIAL\tdevice product:PGEM10 model:PGEM10 transport_id:1",
		"192.168.1.50:40222\tdevice product:PGEM10 model:PGEM10 transport_id:2",
		"adb-X6SERIAL-xyz._adb-tls-connect._tcp\tdevice product:PGEM10 model:PGEM10 transport_id:3",
	}, "\n")
	runner.propsBySer["X6SERIAL"] = x6Props
	runner.propsBySer["192.168.1.50:40222"] = x6Props
	runner.propsBySer["adb-X6SERIAL-xyz._adb-tls-connect._tcp"] = x6Props
	runner.mu.Unlock()

	rec = doLoopbackGet()
	if rec.Code != http.StatusOK {
		t.Fatalf("USB+WiFi duplicate: expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var idResp adb.DeviceIdentity
	if err := json.Unmarshal(rec.Body.Bytes(), &idResp); err != nil {
		t.Fatalf("decode device-identity failed: %v", err)
	}
	if idResp.HardwareDeviceID != "X6SERIAL" || idResp.DeviceModel != "OPPO Find X6 Pro" {
		t.Fatalf("unexpected device-identity payload: %+v", idResp)
	}

	// 4. 1 live USB device + 1 unreachable zombie Wi-Fi endpoint -> dead Wi-Fi ignored -> 200 OK.
	runner.mu.Lock()
	runner.devicesOut = strings.Join([]string{
		"List of devices attached",
		"X6SERIAL\tdevice product:PGEM10 model:PGEM10 transport_id:1",
		"192.168.1.99:55555\tdevice product:PGEM10 model:PGEM10 transport_id:9",
	}, "\n")
	runner.propsErrSer["192.168.1.99:55555"] = errors.New("device offline")
	runner.mu.Unlock()
	rec = doLoopbackGet()
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"X6SERIAL"`) {
		t.Fatalf("live USB + dead WiFi: expected 200 X6SERIAL, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 5. 2 distinct hardware devices (even with identical model!) -> 409 Conflict "multiple_adb_devices".
	x6PhoneBProps := buildGetpropPayload("OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "X6SERIAL_B", "X6SERIAL_B")
	runner.mu.Lock()
	runner.devicesOut = strings.Join([]string{
		"List of devices attached",
		"X6SERIAL\tdevice product:PGEM10 model:PGEM10 transport_id:1",
		"192.168.1.60:40222\tdevice product:PGEM10 model:PGEM10 transport_id:4",
	}, "\n")
	runner.propsBySer["192.168.1.60:40222"] = x6PhoneBProps
	runner.mu.Unlock()

	rec = doLoopbackGet()
	if rec.Code != http.StatusConflict {
		t.Fatalf("2 distinct devices: expected 409, got %d (%s)", rec.Code, rec.Body.String())
	}
	errResp = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil || errResp["code"] != "multiple_adb_devices" {
		t.Fatalf("2 distinct devices: expected code=multiple_adb_devices, got %s (err=%v)", rec.Body.String(), err)
	}

	// 6. Non-loopback plaintext HTTP request -> 403 Forbidden.
	nonLocalRec := httptest.NewRecorder()
	nonLocalReq := httptest.NewRequest(http.MethodGet, "/api/v1/adb/device-identity", nil)
	nonLocalReq.RemoteAddr = "192.168.1.99:50000"
	srv.Handler().ServeHTTP(nonLocalRec, nonLocalReq)
	if nonLocalRec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback: expected 403, got %d (%s)", nonLocalRec.Code, nonLocalRec.Body.String())
	}
}

func TestADBDeviceIdentityEndpointMTLSAndLockedVault(t *testing.T) {
	mgr, err := tlsauth.NewManager(filepath.Join(t.TempDir(), "tls"))
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	x6Props := buildGetpropPayload("OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "MTLS_HW_01", "MTLS_HW_01")
	runner := &stubIdentityADBRunner{
		devicesOut:  "List of devices attached\nMTLS_HW_01\tdevice product:PGEM10 model:PGEM10\n",
		propsBySer:  map[string]string{"MTLS_HW_01": x6Props},
		propsErrSer: make(map[string]error),
	}

	const bearerToken = "local-secret-token"
	// Vault is nil (locked) while authToken and mTLS are enabled.
	srv := NewServerWithOptions(nil, bearerToken, WithTLSAuth(mgr, 8766), WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	httpTS := httptest.NewServer(srv.Handler())
	defer httpTS.Close()

	tlsTS := httptest.NewUnstartedServer(srv.Handler())
	tlsTS.TLS = mgr.TLSConfig()
	tlsTS.StartTLS()
	defer tlsTS.Close()

	// Start pairing via loopback HTTP with Bearer token.
	var pairSess tlsauth.PairingSession
	doJSONReq(t, httpTS.Client(), http.MethodPost, httpTS.URL+"/api/v1/pair/start", bearerToken, nil, http.StatusOK, &pairSess)

	// Exchange pairing token for an authorized client cert.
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
				InsecureSkipVerify: true,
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

	// Unauthenticated TLS client must receive 401.
	unauthResp, err := pinningClient.Get(tlsTS.URL + "/api/v1/adb/device-identity")
	if err != nil {
		t.Fatalf("unauthenticated TLS GET failed: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated TLS client, got %d", unauthResp.StatusCode)
	}

	exchBody, _ := json.Marshal(map[string]string{
		"pairing_token":       pairSess.PairingToken,
		"device_id":           "temp-fallback-a1b2c3",
		"device_name":         "OPPO Find X6 Pro",
		"public_key_spki_b64": base64.StdEncoding.EncodeToString(spkiDER),
	})
	exchResp, err := pinningClient.Post(tlsTS.URL+"/api/v1/pair/exchange", "application/json", bytes.NewReader(exchBody))
	if err != nil {
		t.Fatalf("pair/exchange failed: %v", err)
	}
	defer exchResp.Body.Close()
	var exch tlsauth.ExchangeResult
	if err := json.NewDecoder(exchResp.Body).Decode(&exch); err != nil {
		t.Fatalf("decode exchange result failed: %v", err)
	}

	blk, _ := pem.Decode([]byte(exch.ClientCertPEM))
	caPool := x509.NewCertPool()
	caPool.AppendCertsFromPEM([]byte(exch.CACertPEM))
	mtlsClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs: caPool,
				Certificates: []tls.Certificate{
					{Certificate: [][]byte{blk.Bytes}, PrivateKey: clientKey},
				},
			},
		},
	}

	// Authenticated mTLS client succeeds even with vault locked and without Bearer token.
	var idResp adb.DeviceIdentity
	doJSONReq(t, mtlsClient, http.MethodGet, tlsTS.URL+"/api/v1/adb/device-identity", "", nil, http.StatusOK, &idResp)
	if idResp.HardwareDeviceID != "MTLS_HW_01" || idResp.DeviceModel != "OPPO Find X6 Pro" {
		t.Fatalf("unexpected mTLS device-identity response: %+v", idResp)
	}

	// Loopback HTTP with Bearer token also succeeds with vault locked.
	var localResp adb.DeviceIdentity
	doJSONReq(t, httpTS.Client(), http.MethodGet, httpTS.URL+"/api/v1/adb/device-identity", bearerToken, nil, http.StatusOK, &localResp)
	if localResp.HardwareDeviceID != "MTLS_HW_01" || localResp.DeviceModel != "OPPO Find X6 Pro" {
		t.Fatalf("unexpected loopback device-identity response: %+v", localResp)
	}
}

func TestADBCompanionHandlersPropagateHardwareIdentity(t *testing.T) {
	r := openTestRepo(t)
	x6Props := buildGetpropPayload("OPPO", "PGEM10", "Find X6 Pro", "OPPO Find X6 Pro", "15", "35", "fp", "HW_PROP_99", "HW_PROP_99")
	runner := &stubIdentityADBRunner{
		devicesOut:   "List of devices attached\n192.168.1.50:40222\tdevice product:PGEM10 model:PGEM10\n",
		propsBySer:   map[string]string{"192.168.1.50:40222": x6Props},
		propsErrSer:  make(map[string]error),
		installOut:   "Performing Streamed Install\nSuccess",
		hasCompanion: true,
	}
	srv := NewServerWithOptions(r, "", WithADBClient(adb.NewClientWithRunner(runner)))
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// 1. POST /api/v1/adb/install-companion returns hardware_device_id and device_model.
	tmpAPK := filepath.Join(t.TempDir(), "DroidShadow-v0.1.0-debug.apk")
	if err := os.WriteFile(tmpAPK, []byte("PK\x03\x04"), 0o600); err != nil {
		t.Fatalf("write tmp apk: %v", err)
	}
	var installResp map[string]any
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/adb/install-companion", "", map[string]any{
		"apk_path": tmpAPK,
	}, http.StatusOK, &installResp)
	if installResp["hardware_device_id"] != "HW_PROP_99" || installResp["device_model"] != "OPPO Find X6 Pro" {
		t.Fatalf("expected hardware_device_id and device_model in install-companion response, got: %+v", installResp)
	}

	// 2. POST /api/v1/adb/sync-companion passes --es hardware_device_id and --es hardware_device_model.
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/adb/sync-companion", "", map[string]any{
		"reverse_port": 8765,
	}, http.StatusAccepted, nil)

	// 3. POST /api/v1/adb/restore-companion passes --es hardware_device_id and --es hardware_device_model.
	contactsRes, err := r.PutStream(bytes.NewReader([]byte(`[{"id":"1","display_name":"Alice"}]`)))
	if err != nil {
		t.Fatalf("PutStream contacts failed: %v", err)
	}
	snap := &repo.Snapshot{
		ID:        "snap-id-prop-001",
		DeviceID:  "HW_PROP_99",
		CreatedAt: time.Now().UTC(),
		Structured: map[string]repo.BlobRef{
			"contacts": {
				Name:        "contacts",
				Size:        contactsRes.TotalBytes,
				Chunks:      contactsRes.Chunks,
				ContentHash: contactsRes.ContentHash,
			},
		},
	}
	if err := r.WriteSnapshot(snap); err != nil {
		t.Fatalf("WriteSnapshot failed: %v", err)
	}
	doJSONReq(t, client, http.MethodPost, ts.URL+"/api/v1/adb/restore-companion", "", map[string]any{
		"snapshot_id": snap.ID,
	}, http.StatusAccepted, nil)

	runner.mu.Lock()
	cmds := append([]string(nil), runner.amStartCmds...)
	runner.mu.Unlock()
	if len(cmds) != 2 {
		t.Fatalf("expected 2 am start commands (sync + restore), got %d: %v", len(cmds), cmds)
	}
	for i, cmd := range cmds {
		if !strings.Contains(cmd, "--es hardware_device_id 'HW_PROP_99'") || !strings.Contains(cmd, "--es hardware_device_model 'OPPO Find X6 Pro'") {
			t.Fatalf("am start cmd[%d] missing hardware identity extras: %s", i, cmd)
		}
	}
}
