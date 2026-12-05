package tlsauth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	pairingTokenTTL = 5 * time.Minute
	caValidYears    = 10
	leafValidYears  = 5
)

var (
	// ErrInvalidPairingToken indicates a missing, unknown, expired, or already-used pairing token.
	ErrInvalidPairingToken = errors.New("tlsauth: invalid or expired pairing token")
	// ErrDeviceNotFound indicates the requested paired device does not exist.
	ErrDeviceNotFound = errors.New("tlsauth: paired device not found")
)

// PairedDevice records an authorized Android companion client certificate.
type PairedDevice struct {
	DeviceID    string    `json:"device_id"`
	DeviceName  string    `json:"device_name,omitempty"`
	SerialHex   string    `json:"serial_hex"`
	Fingerprint string    `json:"fingerprint"`
	PairedAt    time.Time `json:"paired_at"`
}

// PairingSession contains the QR pairing metadata shown to the user.
type PairingSession struct {
	PairingToken  string    `json:"pairing_token"`
	ServerURL     string    `json:"server_url"`
	CAFingerprint string    `json:"ca_fingerprint"`
	QRPayload     string    `json:"qr_payload"`
	LANIPs        []string  `json:"lan_ips"`
	TLSPort       int       `json:"tls_port"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// ExchangeResult contains the signed client certificate and pinned CA returned on pairing exchange.
type ExchangeResult struct {
	ClientCertPEM string    `json:"client_cert_pem"`
	CACertPEM     string    `json:"ca_cert_pem"`
	DeviceID      string    `json:"device_id"`
	Fingerprint   string    `json:"fingerprint"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type pendingToken struct {
	expiresAt time.Time
}

// Manager handles the local CA, LAN server certificate, single-use QR pairing tokens,
// and authorized client certificate tracking.
type Manager struct {
	dir string

	mu          sync.RWMutex
	caCert      *x509.Certificate
	caCertPEM   []byte
	caKey       *ecdsa.PrivateKey
	caFP        string
	serverCert  tls.Certificate
	devices     []PairedDevice
	serialIndex map[string]struct{}
	tokens      map[string]pendingToken
}

// DefaultDir returns the default persistent directory for DroidShadow TLS state.
func DefaultDir() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("tlsauth: resolve user config dir: %w", err)
	}
	return filepath.Join(cfgDir, "DroidShadow", "tls"), nil
}

// NewManager loads or creates the local CA, server certificate, and paired devices registry in dir.
func NewManager(dir string) (*Manager, error) {
	if strings.TrimSpace(dir) == "" {
		var err error
		dir, err = DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("tlsauth: create tls dir: %w", err)
	}

	m := &Manager{
		dir:         dir,
		serialIndex: make(map[string]struct{}),
		tokens:      make(map[string]pendingToken),
	}

	if err := m.loadOrInitCA(); err != nil {
		return nil, err
	}
	if err := m.loadOrInitServerCert(); err != nil {
		return nil, err
	}
	if err := m.loadPairedDevices(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) loadOrInitCA() error {
	caCertPath := filepath.Join(m.dir, "ca.crt")
	caKeyPath := filepath.Join(m.dir, "ca.key")

	certPEM, err1 := os.ReadFile(caCertPath)
	keyPEM, err2 := os.ReadFile(caKeyPath)
	if err1 == nil && err2 == nil {
		cert, err := parseCertPEM(certPEM)
		if err == nil && cert.IsCA && time.Now().Before(cert.NotAfter) {
			key, kErr := parseECKeyPEM(keyPEM)
			if kErr == nil {
				m.caCert = cert
				m.caCertPEM = certPEM
				m.caKey = key
				m.caFP = certFingerprintHex(cert.Raw)
				return nil
			}
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("tlsauth: generate ca key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "DroidShadow Local CA",
			Organization: []string{"DroidShadow"},
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(caValidYears, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return fmt.Errorf("tlsauth: create ca cert: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return fmt.Errorf("tlsauth: parse created ca cert: %w", err)
	}

	newCertPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return fmt.Errorf("tlsauth: marshal ca key: %w", err)
	}
	newKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := writeFileAtomic(caCertPath, newCertPEM, 0o600); err != nil {
		return err
	}
	if err := writeFileAtomic(caKeyPath, newKeyPEM, 0o600); err != nil {
		return err
	}

	m.caCert = cert
	m.caCertPEM = newCertPEM
	m.caKey = priv
	m.caFP = certFingerprintHex(der)
	return nil
}

func (m *Manager) loadOrInitServerCert() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ensureServerCertLocked()
}

func (m *Manager) ensureServerCertLocked() error {
	lanIPs := discoverLANIPv4s()
	if m.serverCert.Leaf != nil &&
		time.Now().Add(24*time.Hour).Before(m.serverCert.Leaf.NotAfter) &&
		serverCertCoversIPs(m.serverCert.Leaf, lanIPs) {
		return nil
	}

	srvCertPath := filepath.Join(m.dir, "server.crt")
	srvKeyPath := filepath.Join(m.dir, "server.key")

	certPEM, err1 := os.ReadFile(srvCertPath)
	keyPEM, err2 := os.ReadFile(srvKeyPath)
	if err1 == nil && err2 == nil {
		cert, cErr := x509.ParseCertificate(mustFirstCertDER(certPEM))
		if cErr == nil && time.Now().Add(24*time.Hour).Before(cert.NotAfter) && serverCertCoversIPs(cert, lanIPs) {
			if _, vErr := cert.Verify(x509.VerifyOptions{
				Roots:     m.caPoolLocked(),
				KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			}); vErr == nil {
				tlsCert, tErr := tls.X509KeyPair(certPEM, keyPEM)
				if tErr == nil {
					tlsCert.Certificate = [][]byte{cert.Raw, m.caCert.Raw}
					tlsCert.Leaf = cert
					m.serverCert = tlsCert
					return nil
				}
			}
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("tlsauth: generate server key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return err
	}

	ipSANs := []net.IP{
		net.ParseIP("127.0.0.1"),
		net.ParseIP("::1"),
	}
	for _, s := range lanIPs {
		if ip := net.ParseIP(s); ip != nil {
			ipSANs = append(ipSANs, ip)
		}
	}

	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "DroidShadow LAN Server",
			Organization: []string{"DroidShadow"},
		},
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    now.AddDate(leafValidYears, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{"localhost"},
		IPAddresses: ipSANs,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, m.caCert, &priv.PublicKey, m.caKey)
	if err != nil {
		return fmt.Errorf("tlsauth: create server cert: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return fmt.Errorf("tlsauth: parse server cert: %w", err)
	}

	newCertPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return fmt.Errorf("tlsauth: marshal server key: %w", err)
	}
	newKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := writeFileAtomic(srvCertPath, newCertPEM, 0o600); err != nil {
		return err
	}
	if err := writeFileAtomic(srvKeyPath, newKeyPEM, 0o600); err != nil {
		return err
	}

	tlsCert, err := tls.X509KeyPair(newCertPEM, newKeyPEM)
	if err != nil {
		return fmt.Errorf("tlsauth: load server keypair: %w", err)
	}
	tlsCert.Certificate = [][]byte{leaf.Raw, m.caCert.Raw}
	tlsCert.Leaf = leaf
	m.serverCert = tlsCert
	return nil
}

func (m *Manager) loadPairedDevices() error {
	path := filepath.Join(m.dir, "paired_devices.json")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		m.devices = []PairedDevice{}
		m.serialIndex = make(map[string]struct{})
		return nil
	}
	if err != nil {
		return fmt.Errorf("tlsauth: read paired devices: %w", err)
	}
	var devs []PairedDevice
	if err := json.Unmarshal(raw, &devs); err != nil {
		return fmt.Errorf("tlsauth: decode paired devices: %w", err)
	}
	idx := make(map[string]struct{}, len(devs))
	for _, d := range devs {
		if d.SerialHex != "" {
			idx[strings.ToLower(d.SerialHex)] = struct{}{}
		}
	}
	m.devices = devs
	m.serialIndex = idx
	return nil
}

func (m *Manager) savePairedDevicesLocked() error {
	raw, err := json.MarshalIndent(m.devices, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return writeFileAtomic(filepath.Join(m.dir, "paired_devices.json"), raw, 0o600)
}

func (m *Manager) caPoolLocked() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(m.caCert)
	return pool
}

// TLSConfig returns a server tls.Config presenting the server+CA chain and verifying
// client certificates when supplied (so /api/v1/pair/exchange can proceed unauthenticated
// via pairing_token while other endpoints enforce IsCertAuthorized).
// GetConfigForClient dynamically refreshes the server certificate SANs even when clients
// connect by IP literal without SNI (where crypto/tls skips GetCertificate if Certificates is non-empty).
func (m *Manager) TLSConfig() *tls.Config {
	m.mu.RLock()
	cert := m.serverCert
	pool := m.caPoolLocked()
	m.mu.RUnlock()

	baseCfg := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return m.currentServerCertificate()
		},
		ClientAuth: tls.VerifyClientCertIfGiven,
		ClientCAs:  pool,
	}
	baseCfg.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		fresh, err := m.currentServerCertificate()
		if err != nil {
			return nil, err
		}
		if fresh.Leaf != nil && cert.Leaf != nil && fresh.Leaf == cert.Leaf {
			return nil, nil
		}
		cfg := baseCfg.Clone()
		cfg.GetConfigForClient = nil
		cfg.Certificates = []tls.Certificate{*fresh}
		return cfg, nil
	}
	return baseCfg
}

func (m *Manager) currentServerCertificate() (*tls.Certificate, error) {
	lanIPs := discoverLANIPv4s()
	m.mu.RLock()
	cert := m.serverCert
	leaf := cert.Leaf
	m.mu.RUnlock()

	if leaf != nil && time.Now().Add(24*time.Hour).Before(leaf.NotAfter) && serverCertCoversIPs(leaf, lanIPs) {
		return &cert, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureServerCertLocked(); err != nil {
		if m.serverCert.Leaf != nil {
			fallback := m.serverCert
			return &fallback, nil
		}
		return nil, err
	}
	refreshed := m.serverCert
	return &refreshed, nil
}

// CAFingerprint returns the lowercase hex SHA-256 fingerprint of the local CA certificate.
func (m *Manager) CAFingerprint() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.caFP
}

// CACertPEM returns a copy of the local CA PEM bytes.
func (m *Manager) CACertPEM() []byte {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]byte, len(m.caCertPEM))
	copy(out, m.caCertPEM)
	return out
}

// LANIPs returns sorted non-loopback IPv4 addresses currently assigned to host interfaces.
func (m *Manager) LANIPs() []string {
	return discoverLANIPv4s()
}

// StartPairing creates a single-use 5-minute pairing token and QR URI for the given TLS port.
func (m *Manager) StartPairing(tlsPort int) PairingSession {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("tlsauth: rand failed: %v", err))
	}
	token := hex.EncodeToString(buf)
	now := time.Now().UTC()
	expiresAt := now.Add(pairingTokenTTL)

	m.mu.Lock()
	for k, v := range m.tokens {
		if now.After(v.expiresAt) {
			delete(m.tokens, k)
		}
	}
	m.tokens[token] = pendingToken{expiresAt: expiresAt}
	caFP := m.caFP
	m.mu.Unlock()

	lanIPs := discoverLANIPv4s()
	host := "127.0.0.1"
	if len(lanIPs) > 0 {
		host = lanIPs[0]
	}
	serverURL := fmt.Sprintf("https://%s:%d", host, tlsPort)
	qrPayload := fmt.Sprintf(
		"droidshadow://pair?url=%s&fp=%s&token=%s",
		url.QueryEscape(serverURL),
		url.QueryEscape(caFP),
		url.QueryEscape(token),
	)

	return PairingSession{
		PairingToken:  token,
		ServerURL:     serverURL,
		CAFingerprint: caFP,
		QRPayload:     qrPayload,
		LANIPs:        lanIPs,
		TLSPort:       tlsPort,
		ExpiresAt:     expiresAt,
	}
}

// ExchangePairing consumes a valid single-use pairing token, parses the client's SPKI public key,
// signs an X.509 client certificate, and persists the device in paired_devices.json.
func (m *Manager) ExchangePairing(token, deviceID, deviceName string, pubKeySPKI []byte) (*ExchangeResult, error) {
	cleanToken := strings.TrimSpace(token)
	cleanID := strings.TrimSpace(deviceID)
	cleanName := strings.TrimSpace(deviceName)
	if cleanToken == "" {
		return nil, ErrInvalidPairingToken
	}
	if cleanID == "" {
		return nil, errors.New("tlsauth: device_id is required")
	}

	pubKey, err := x509.ParsePKIXPublicKey(pubKeySPKI)
	if err != nil {
		return nil, fmt.Errorf("tlsauth: invalid public key SPKI: %w", err)
	}
	switch pubKey.(type) {
	case *ecdsa.PublicKey, *rsa.PublicKey:
	default:
		return nil, errors.New("tlsauth: unsupported public key type (ECDSA or RSA required)")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	var matchedKey string
	var matched pendingToken
	for k, v := range m.tokens {
		if subtle.ConstantTimeCompare([]byte(k), []byte(cleanToken)) == 1 {
			matchedKey = k
			matched = v
			break
		}
	}
	if matchedKey == "" {
		return nil, ErrInvalidPairingToken
	}
	delete(m.tokens, matchedKey)
	if now.After(matched.expiresAt) {
		return nil, ErrInvalidPairingToken
	}

	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	expiresAt := now.AddDate(leafValidYears, 0, 0)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   cleanID,
			Organization: []string{"DroidShadow Companion"},
		},
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    expiresAt,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, m.caCert, pubKey, m.caKey)
	if err != nil {
		return nil, fmt.Errorf("tlsauth: sign client cert: %w", err)
	}

	serialHex := strings.ToLower(serial.Text(16))
	fp := certFingerprintHex(der)
	clientPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})

	// Replace any older pairing record for the same device_id so re-pairing cleanly rotates its cert.
	filtered := make([]PairedDevice, 0, len(m.devices)+1)
	for _, d := range m.devices {
		if d.DeviceID == cleanID {
			delete(m.serialIndex, strings.ToLower(d.SerialHex))
			continue
		}
		filtered = append(filtered, d)
	}
	filtered = append(filtered, PairedDevice{
		DeviceID:    cleanID,
		DeviceName:  cleanName,
		SerialHex:   serialHex,
		Fingerprint: fp,
		PairedAt:    now,
	})
	m.devices = filtered
	m.serialIndex[serialHex] = struct{}{}

	if err := m.savePairedDevicesLocked(); err != nil {
		return nil, fmt.Errorf("tlsauth: save paired devices: %w", err)
	}

	return &ExchangeResult{
		ClientCertPEM: string(clientPEM),
		CACertPEM:     string(m.caCertPEM),
		DeviceID:      cleanID,
		Fingerprint:   fp,
		ExpiresAt:     expiresAt,
	}, nil
}

// IsCertAuthorized checks whether cert is non-nil and its serial number is currently authorized.
func (m *Manager) IsCertAuthorized(cert *x509.Certificate) bool {
	if cert == nil || cert.SerialNumber == nil {
		return false
	}
	serialHex := strings.ToLower(cert.SerialNumber.Text(16))
	m.mu.RLock()
	_, ok := m.serialIndex[serialHex]
	m.mu.RUnlock()
	return ok
}

// ListDevices returns a snapshot copy of currently paired devices.
func (m *Manager) ListDevices() []PairedDevice {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]PairedDevice, len(m.devices))
	copy(out, m.devices)
	return out
}

// RevokeDevice removes a paired device by deviceID and invalidates its certificate serial.
func (m *Manager) RevokeDevice(deviceID string) error {
	cleanID := strings.TrimSpace(deviceID)
	if cleanID == "" {
		return ErrDeviceNotFound
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	found := false
	filtered := make([]PairedDevice, 0, len(m.devices))
	for _, d := range m.devices {
		if d.DeviceID == cleanID {
			found = true
			delete(m.serialIndex, strings.ToLower(d.SerialHex))
			continue
		}
		filtered = append(filtered, d)
	}
	if !found {
		return ErrDeviceNotFound
	}
	m.devices = filtered
	return m.savePairedDevicesLocked()
}

func discoverLANIPv4s() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var ips []string
	for _, iface := range ifaces {
		if (iface.Flags & net.FlagUp) == 0 {
			continue
		}
		if (iface.Flags & net.FlagLoopback) != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			v4 := ip.To4()
			if v4 == nil {
				continue
			}
			s := v4.String()
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				ips = append(ips, s)
			}
		}
	}
	sort.Strings(ips)
	return ips
}

func serverCertCoversIPs(cert *x509.Certificate, requiredIPs []string) bool {
	present := make(map[string]struct{}, len(cert.IPAddresses))
	for _, ip := range cert.IPAddresses {
		present[ip.String()] = struct{}{}
	}
	if _, ok := present["127.0.0.1"]; !ok {
		return false
	}
	for _, req := range requiredIPs {
		if _, ok := present[req]; !ok {
			return false
		}
	}
	return true
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	s, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, fmt.Errorf("tlsauth: generate serial: %w", err)
	}
	if s.Sign() <= 0 {
		s.SetInt64(1)
	}
	return s, nil
}

func certFingerprintHex(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

func parseCertPEM(raw []byte) (*x509.Certificate, error) {
	der := mustFirstCertDER(raw)
	if len(der) == 0 {
		return nil, errors.New("tlsauth: empty certificate PEM")
	}
	return x509.ParseCertificate(der)
}

func mustFirstCertDER(raw []byte) []byte {
	for len(raw) > 0 {
		var blk *pem.Block
		blk, raw = pem.Decode(raw)
		if blk == nil {
			break
		}
		if blk.Type == "CERTIFICATE" {
			return blk.Bytes
		}
	}
	return nil
}

func parseECKeyPEM(raw []byte) (*ecdsa.PrivateKey, error) {
	for len(raw) > 0 {
		var blk *pem.Block
		blk, raw = pem.Decode(raw)
		if blk == nil {
			break
		}
		if blk.Type == "EC PRIVATE KEY" {
			return x509.ParseECPrivateKey(blk.Bytes)
		}
	}
	return nil, errors.New("tlsauth: empty EC key PEM")
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
