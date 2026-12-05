package tlsauth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManagerLifecyclePairingRevocationAndMTLS(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tls")
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	// Verify CA & server files created with restricted permissions.
	for _, fname := range []string{"ca.crt", "ca.key", "server.crt", "server.key"} {
		info, err := os.Stat(filepath.Join(dir, fname))
		if err != nil {
			t.Fatalf("expected %s to exist: %v", fname, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600 perm for %s, got %v", fname, info.Mode().Perm())
		}
	}

	// Verify SANs include localhost and 127.0.0.1, plus chain includes CA cert.
	tlsCfg := mgr.TLSConfig()
	if len(tlsCfg.Certificates) != 1 || len(tlsCfg.Certificates[0].Certificate) != 2 {
		t.Fatalf("expected server+CA 2-cert chain, got %d", len(tlsCfg.Certificates[0].Certificate))
	}
	leaf, err := x509.ParseCertificate(tlsCfg.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatalf("ParseCertificate leaf failed: %v", err)
	}
	if err := leaf.VerifyHostname("127.0.0.1"); err != nil {
		t.Fatalf("expected server cert to cover 127.0.0.1: %v", err)
	}
	if err := leaf.VerifyHostname("localhost"); err != nil {
		t.Fatalf("expected server cert to cover localhost: %v", err)
	}

	// Start pairing session and verify QR URI contents.
	session := mgr.StartPairing(8766)
	if len(session.PairingToken) != 64 || session.TLSPort != 8766 {
		t.Fatalf("unexpected pairing session: %+v", session)
	}
	parsedQR, err := url.Parse(session.QRPayload)
	if err != nil || parsedQR.Scheme != "droidshadow" || parsedQR.Host != "pair" {
		t.Fatalf("unexpected QR payload %q: err=%v", session.QRPayload, err)
	}
	if parsedQR.Query().Get("fp") != mgr.CAFingerprint() || parsedQR.Query().Get("token") != session.PairingToken {
		t.Fatalf("QR query mismatch: %s", parsedQR.RawQuery)
	}

	// Generate ECDSA P-256 client keypair & SPKI.
	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}
	spkiBytes, err := x509.MarshalPKIXPublicKey(&clientKey.PublicKey)
	if err != nil {
		t.Fatalf("MarshalPKIXPublicKey failed: %v", err)
	}

	exch, err := mgr.ExchangePairing(session.PairingToken, "oppo-pgem10", "OPPO Find X6 Pro", spkiBytes)
	if err != nil {
		t.Fatalf("ExchangePairing failed: %v", err)
	}
	if exch.DeviceID != "oppo-pgem10" || exch.ClientCertPEM == "" || exch.CACertPEM == "" {
		t.Fatalf("unexpected exchange result: %+v", exch)
	}

	// Replaying the same single-use pairing token must fail.
	if _, err := mgr.ExchangePairing(session.PairingToken, "oppo-pgem10", "OPPO", spkiBytes); err == nil {
		t.Fatalf("expected replay of single-use pairing token to fail")
	}

	// Verify client cert authorization and persistence across manager reload.
	blk, _ := pem.Decode([]byte(exch.ClientCertPEM))
	if blk == nil {
		t.Fatalf("failed to decode client cert PEM")
	}
	clientCertX509, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatalf("ParseCertificate client cert failed: %v", err)
	}
	if !mgr.IsCertAuthorized(clientCertX509) {
		t.Fatalf("expected newly exchanged cert to be authorized")
	}

	mgrReloaded, err := NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager reload failed: %v", err)
	}
	if !mgrReloaded.IsCertAuthorized(clientCertX509) {
		t.Fatalf("expected reloaded manager to recognize paired device")
	}
	if devs := mgrReloaded.ListDevices(); len(devs) != 1 || devs[0].DeviceID != "oppo-pgem10" {
		t.Fatalf("unexpected persisted devices: %+v", devs)
	}

	// Spin up an httptest server using mgrReloaded.TLSConfig() and test real mTLS handshake.
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || !mgrReloaded.IsCertAuthorized(r.TLS.PeerCertificates[0]) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, "mtls-ok")
	}))
	srv.TLS = mgrReloaded.TLSConfig()
	srv.StartTLS()
	defer srv.Close()

	caPool := x509.NewCertPool()
	caPool.AppendCertsFromPEM([]byte(exch.CACertPEM))
	clientTLSCert := tls.Certificate{
		Certificate: [][]byte{blk.Bytes},
		PrivateKey:  clientKey,
	}
	mtlsClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:      caPool,
				Certificates: []tls.Certificate{clientTLSCert},
			},
		},
	}

	resp, err := mtlsClient.Get(srv.URL)
	if err != nil {
		t.Fatalf("mTLS GET failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "mtls-ok" {
		t.Fatalf("expected 200 mtls-ok, got %d (%q)", resp.StatusCode, string(body))
	}

	// Revoke device and confirm mTLS requests now fail authorization.
	if err := mgrReloaded.RevokeDevice("oppo-pgem10"); err != nil {
		t.Fatalf("RevokeDevice failed: %v", err)
	}
	if mgrReloaded.IsCertAuthorized(clientCertX509) {
		t.Fatalf("expected revoked cert to be unauthorized")
	}

	resp2, err := mtlsClient.Get(srv.URL)
	if err != nil {
		t.Fatalf("mTLS GET after revoke failed: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after revocation, got %d", resp2.StatusCode)
	}
}

func TestTLSConfigRefreshesStaleCertWithoutSNI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tls")
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	// Replace the cached and on-disk server cert with a stale cert that only covers 192.0.2.99
	// (missing 127.0.0.1 and current LAN IPs) to simulate a host IP change after startup.
	staleKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey failed: %v", err)
	}
	now := time.Now().UTC()
	staleTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(9999),
		Subject:      pkix.Name{CommonName: "Stale Server"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("192.0.2.99")},
	}
	staleDER, err := x509.CreateCertificate(rand.Reader, staleTmpl, mgr.caCert, &staleKey.PublicKey, mgr.caKey)
	if err != nil {
		t.Fatalf("CreateCertificate failed: %v", err)
	}
	staleLeaf, err := x509.ParseCertificate(staleDER)
	if err != nil {
		t.Fatalf("ParseCertificate failed: %v", err)
	}
	staleCertPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: staleDER})
	staleKeyDER, err := x509.MarshalECPrivateKey(staleKey)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey failed: %v", err)
	}
	staleKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: staleKeyDER})
	if err := os.WriteFile(filepath.Join(dir, "server.crt"), staleCertPEM, 0o600); err != nil {
		t.Fatalf("WriteFile server.crt failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.key"), staleKeyPEM, 0o600); err != nil {
		t.Fatalf("WriteFile server.key failed: %v", err)
	}

	mgr.mu.Lock()
	mgr.serverCert = tls.Certificate{
		Certificate: [][]byte{staleDER, mgr.caCert.Raw},
		PrivateKey:  staleKey,
		Leaf:        staleLeaf,
	}
	mgr.mu.Unlock()

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "refreshed-ok")
	}))
	srv.TLS = mgr.TLSConfig()
	srv.StartTLS()
	defer srv.Close()

	caPool := x509.NewCertPool()
	caPool.AddCert(mgr.caCert)
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: caPool},
		},
	}

	// httptest.Server.URL uses 127.0.0.1 (IP literal -> empty SNI ServerName).
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("GET without SNI failed after stale cert: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "refreshed-ok" {
		t.Fatalf("expected 200 refreshed-ok, got %d (%q)", resp.StatusCode, string(body))
	}
}
