package mdns

import (
	"context"
	"fmt"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
)

const (
	// ServiceType is the DNS-SD service type advertised by DroidShadow desktop servers.
	ServiceType = "_droidshadow._tcp"
	// Domain is the mDNS domain.
	Domain = "local."

	ipWatchInterval = 30 * time.Second
)

// Advertiser publishes a DroidShadow LAN mTLS endpoint over mDNS/DNS-SD and refreshes
// registration when host LAN IPv4 addresses change.
type Advertiser struct {
	instance string
	port     int
	txt      []string

	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	server *zeroconf.Server
	lastIP string
}

// Start begins advertising the DroidShadow mTLS port and CA fingerprint over mDNS.
// The advertisement stops automatically when ctx is cancelled or Shutdown is called.
func Start(ctx context.Context, port int, caFingerprint string) (*Advertiser, error) {
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("mdns: invalid port %d", port)
	}
	fp := strings.ToLower(strings.TrimSpace(caFingerprint))
	if fp == "" {
		return nil, fmt.Errorf("mdns: caFingerprint is required")
	}

	host, _ := os.Hostname()
	instance := buildInstanceName(host, fp)
	txt := []string{
		"ca_fp=" + fp,
		"v=1",
	}

	srv, err := zeroconf.Register(instance, ServiceType, Domain, port, txt, nil)
	if err != nil {
		return nil, fmt.Errorf("mdns: register service: %w", err)
	}

	watchCtx, cancel := context.WithCancel(ctx)
	adv := &Advertiser{
		instance: instance,
		port:     port,
		txt:      txt,
		cancel:   cancel,
		done:     make(chan struct{}),
		server:   srv,
		lastIP:   strings.Join(activeLANIPv4s(), ","),
	}

	go adv.watchLoop(watchCtx)
	return adv, nil
}

// Instance returns the advertised mDNS instance name.
func (a *Advertiser) Instance() string {
	return a.instance
}

// Shutdown stops mDNS advertisement and sends goodbye packets.
func (a *Advertiser) Shutdown() {
	if a == nil {
		return
	}
	a.cancel()
	<-a.done
}

func (a *Advertiser) watchLoop(ctx context.Context) {
	defer close(a.done)

	ticker := time.NewTicker(ipWatchInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			a.mu.Lock()
			if a.server != nil {
				a.server.Shutdown()
				a.server = nil
			}
			a.mu.Unlock()
			return
		case <-ticker.C:
			currentIPs := strings.Join(activeLANIPv4s(), ",")
			a.mu.Lock()
			changed := currentIPs != a.lastIP
			if changed {
				if a.server != nil {
					a.server.Shutdown()
					a.server = nil
				}
				if srv, err := zeroconf.Register(a.instance, ServiceType, Domain, a.port, a.txt, nil); err == nil {
					a.server = srv
					a.lastIP = currentIPs
				}
			}
			a.mu.Unlock()
		}
	}
}

func buildInstanceName(hostname, caFingerprint string) string {
	cleanHost := sanitizeInstancePart(hostname)
	if cleanHost == "" {
		cleanHost = "desktop"
	}
	suffix := caFingerprint
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	name := "DroidShadow-" + cleanHost + "-" + suffix
	if len(name) > 63 {
		name = name[:63]
	}
	return strings.TrimRight(name, "-")
}

func sanitizeInstancePart(raw string) string {
	raw = strings.TrimSuffix(strings.TrimSpace(raw), ".local")
	var b strings.Builder
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func activeLANIPv4s() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	var ips []string
	for _, iface := range ifaces {
		if (iface.Flags&net.FlagUp) == 0 || (iface.Flags&net.FlagLoopback) != 0 {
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
			if v4 := ip.To4(); v4 != nil {
				s := v4.String()
				if _, ok := seen[s]; !ok {
					seen[s] = struct{}{}
					ips = append(ips, s)
				}
			}
		}
	}
	sort.Strings(ips)
	return ips
}
