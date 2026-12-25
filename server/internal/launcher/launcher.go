// Package launcher provides desktop browser opening, single-instance checks,
// and port-fallback TCP listeners for zero-friction desktop execution.
package launcher

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

const maxPortFallbackAttempts = 20

// OpenBrowser opens url in the host operating system's default web browser.
func OpenBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

// BrowserURL converts a bound listen address (such as 0.0.0.0:8765 or 127.0.0.1:8765)
// into a loopback HTTP URL safe to open locally.
func BrowserURL(listenAddr string) string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "http://" + listenAddr + "/"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/"
}

// IsHealthyInstance probes addr for a running DroidShadow HTTP server.
func IsHealthyInstance(addr string, timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	url := BrowserURL(addr) + "api/v1/health"
	client := &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	return payload.Status == "ok"
}

// ListenWithFallback binds preferredAddr. When allowFallback is true and preferredAddr
// is already occupied, it tries consecutive ports (+1..+20) before falling back to an ephemeral port.
func ListenWithFallback(preferredAddr string, allowFallback bool) (net.Listener, string, error) {
	ln, err := net.Listen("tcp", preferredAddr)
	if err == nil {
		return ln, ln.Addr().String(), nil
	}
	if !allowFallback {
		return nil, "", err
	}

	host, portStr, splitErr := net.SplitHostPort(preferredAddr)
	if splitErr == nil {
		if basePort, parseErr := strconv.Atoi(portStr); parseErr == nil && basePort > 0 {
			for offset := 1; offset <= maxPortFallbackAttempts; offset++ {
				cand := net.JoinHostPort(host, strconv.Itoa(basePort+offset))
				if l, lErr := net.Listen("tcp", cand); lErr == nil {
					return l, l.Addr().String(), nil
				}
			}
		}
		if l, lErr := net.Listen("tcp", net.JoinHostPort(host, "0")); lErr == nil {
			return l, l.Addr().String(), nil
		}
	}

	return nil, "", fmt.Errorf("failed to bind %s or fallback ports: %w", preferredAddr, err)
}
