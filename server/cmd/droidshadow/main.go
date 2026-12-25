// Command droidshadow provides the CLI and HTTP server for DroidShadow backups.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"droidshadow/server/internal/adb"
	"droidshadow/server/internal/api"
	"droidshadow/server/internal/launcher"
	"droidshadow/server/internal/mcp"
	"droidshadow/server/internal/mdns"
	"droidshadow/server/internal/repo"
	"droidshadow/server/internal/tlsauth"
	"droidshadow/server/internal/webui"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return runDesktop(nil)
	}

	switch args[0] {
	case "desktop":
		return runDesktop(args[1:])
	case "init":
		return cmdInit(args[1:])
	case "devices":
		return cmdDevices(args[1:])
	case "backup-adb":
		return cmdBackupADB(args[1:])
	case "backup-dir":
		return cmdBackupDir(args[1:])
	case "snapshots":
		return cmdSnapshots(args[1:])
	case "export-structured":
		return cmdExportStructured(args[1:])
	case "restore":
		return cmdRestore(args[1:])
	case "verify":
		return cmdVerify(args[1:])
	case "gc":
		return cmdGC(args[1:])
	case "serve":
		return cmdServe(args[1:])
	case "mcp":
		return cmdMCP(args[1:])
	case "status":
		return cmdStatus(args[1:])
	case "-h", "--help", "help":
		printUsage()
		return nil
	default:
		printUsage()
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `DroidShadow Server CLI

Usage:
  droidshadow                  Launch desktop Web UI and open browser automatically
  droidshadow <command> [flags]

Commands:
  desktop            Start the local Web UI & API and open the browser automatically
  serve              Start the DroidShadow Web UI & HTTP protocol server
  mcp                Run the Model Context Protocol (MCP) stdio server for AI agents
  status             Inspect the running DroidShadow desktop server & vault status
  init               Initialize a new encrypted backup repository
  devices            List Android devices attached via USB/Wireless ADB (--json supported)
  backup-adb         Stream an incremental backup from a USB ADB device
  backup-dir         Back up a local directory into an incremental snapshot
  snapshots          List snapshots from a running server or --repo (--json supported)
  export-structured  Decrypt and export a structured dataset (e.g. installed_apps)
  restore            Restore a snapshot (ID or "latest") to a target directory
  verify             Decrypt and verify chunk/snapshot integrity in memory
  gc                 Prune older snapshots and compact unreferenced pack chunks`)
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	password := fs.String("password", "", "repository passphrase (or DROIDSHADOW_PASSWORD)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *repoPath == "" {
		return errors.New("--repo is required")
	}
	pw, err := resolvePassword(*password)
	if err != nil {
		return err
	}

	r, err := repo.Init(*repoPath, pw, nil)
	if err != nil {
		return err
	}
	repoID := r.RepoID()
	if err := r.Close(); err != nil {
		return err
	}

	fmt.Printf("Initialized repository %s at %s\n", repoID, *repoPath)
	return nil
}

func cmdBackupDir(args []string) error {
	fs := flag.NewFlagSet("backup-dir", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	srcDir := fs.String("src", "", "source directory to back up")
	deviceID := fs.String("device", "local", "device identifier")
	password := fs.String("password", "", "repository passphrase (or DROIDSHADOW_PASSWORD)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *repoPath == "" || *srcDir == "" {
		return errors.New("--repo and --src are required")
	}
	pw, err := resolvePassword(*password)
	if err != nil {
		return err
	}

	r, err := repo.Open(*repoPath, pw)
	if err != nil {
		return err
	}
	defer r.Close()

	snap, err := repo.BackupDir(r, *srcDir, *deviceID, "latest")
	if err != nil {
		return err
	}

	out, _ := json.MarshalIndent(snap, "", "  ")
	fmt.Println(string(out))
	return nil
}

func cmdSnapshots(args []string) error {
	fs := flag.NewFlagSet("snapshots", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory (optional: attaches to running desktop server when omitted)")
	password := fs.String("password", "", "repository passphrase (or DROIDSHADOW_PASSWORD)")
	serverAddr := fs.String("server", "", "running DroidShadow server URL (auto-discovered when --repo is omitted)")
	token := fs.String("token", "", "optional bearer token (or DROIDSHADOW_TOKEN)")
	jsonOut := fs.Bool("json", false, "output snapshots as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*repoPath) == "" {
		client := mcp.NewDaemonClient(mcp.ClientOptions{
			ServerAddr: *serverAddr,
			AuthToken:  resolveToken(*token),
		})
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		var resp struct {
			Snapshots []*repo.Snapshot `json:"snapshots"`
		}
		if err := client.DoJSON(ctx, http.MethodGet, "/api/v1/snapshots", nil, &resp); err != nil {
			return err
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(resp.Snapshots)
		}
		printSnapshotsTable(resp.Snapshots)
		return nil
	}

	pw, err := resolvePassword(*password)
	if err != nil {
		return err
	}

	r, err := repo.Open(*repoPath, pw)
	if err != nil {
		return err
	}
	defer r.Close()

	snaps, err := r.ListSnapshots()
	if err != nil {
		return err
	}
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(snaps)
	}
	printSnapshotsTable(snaps)
	return nil
}

func printSnapshotsTable(snaps []*repo.Snapshot) {
	for _, s := range snaps {
		fmt.Printf("%s\t%s\tdevice=%s\tfiles=%d (unchanged=%d, changed=%d)\tbytes=%d\tuploaded=%d\tsaved=%d\n",
			s.ID,
			s.CreatedAt.Format(time.RFC3339),
			s.DeviceID,
			s.Stats.TotalFiles,
			s.Stats.UnchangedFiles,
			s.Stats.ChangedFiles,
			s.Stats.TotalBytes,
			s.Stats.UploadedBytes,
			s.Stats.DedupSavedBytes,
		)
	}
}

func cmdRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	snapshotID := fs.String("snapshot", "latest", "snapshot ID or \"latest\"")
	destDir := fs.String("dest", "", "destination directory")
	password := fs.String("password", "", "repository passphrase (or DROIDSHADOW_PASSWORD)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *repoPath == "" || *destDir == "" {
		return errors.New("--repo and --dest are required")
	}
	pw, err := resolvePassword(*password)
	if err != nil {
		return err
	}

	r, err := repo.Open(*repoPath, pw)
	if err != nil {
		return err
	}
	defer r.Close()

	if err := repo.RestoreSnapshot(r, *snapshotID, *destDir); err != nil {
		return err
	}
	fmt.Printf("Restored snapshot %s to %s\n", *snapshotID, *destDir)
	return nil
}

type serveConfig struct {
	repoPath          string
	addr              string
	tlsAddr           string
	token             string
	noUI              bool
	openBrowser       bool
	allowPortFallback bool
	singleInstance    bool
	allowShutdown     bool
	password          string
}

func runDesktop(args []string) error {
	fs := flag.NewFlagSet("desktop", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "optional repository path (defaults to last used or ~/DroidShadowVault)")
	addr := fs.String("addr", "127.0.0.1:8765", "preferred HTTP listen address")
	tlsAddr := fs.String("tls-addr", "0.0.0.0:8766", "LAN mTLS listen address (or \"off\" to disable)")
	token := fs.String("token", "", "optional bearer authentication token")
	noOpen := fs.Bool("no-open", false, "do not automatically open the browser on startup")
	password := fs.String("password", "", "optional repository passphrase (or DROIDSHADOW_PASSWORD)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	return serveWithConfig(serveConfig{
		repoPath:          *repoPath,
		addr:              *addr,
		tlsAddr:           *tlsAddr,
		token:             *token,
		openBrowser:       !*noOpen,
		allowPortFallback: true,
		singleInstance:    !*noOpen,
		allowShutdown:     true,
		password:          *password,
	})
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "optional path to repository directory (managed in Web UI if omitted)")
	addr := fs.String("addr", "127.0.0.1:8765", "HTTP listen address")
	tlsAddr := fs.String("tls-addr", "0.0.0.0:8766", "LAN mTLS listen address (or \"off\" to disable)")
	token := fs.String("token", "", "optional bearer authentication token")
	noUI := fs.Bool("no-ui", false, "disable embedded Web UI and serve API only")
	openBrowser := fs.Bool("open", false, "open default browser automatically on startup")
	allowShutdown := fs.Bool("allow-shutdown", false, "allow POST /api/v1/system/shutdown from Web UI")
	password := fs.String("password", "", "optional repository passphrase (or DROIDSHADOW_PASSWORD)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	return serveWithConfig(serveConfig{
		repoPath:      *repoPath,
		addr:          *addr,
		tlsAddr:       *tlsAddr,
		token:         *token,
		noUI:          *noUI,
		openBrowser:   *openBrowser,
		allowShutdown: *allowShutdown,
		password:      *password,
	})
}

func serveWithConfig(cfg serveConfig) error {
	if cfg.singleInstance && !cfg.noUI && launcher.IsHealthyInstance(cfg.addr, 400*time.Millisecond) {
		url := launcher.BrowserURL(cfg.addr)
		fmt.Printf("DroidShadow is already running at %s\n", url)
		if cfg.openBrowser {
			if err := launcher.OpenBrowser(url); err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not open browser automatically: %v\n", err)
			}
		}
		return nil
	}

	appCfgPath, err := api.DefaultAppConfigPath()
	if err != nil {
		appCfgPath = ""
	}
	vm, err := api.NewVaultManager(appCfgPath)
	if err != nil {
		return err
	}
	defer vm.Close()

	if strings.TrimSpace(cfg.repoPath) != "" {
		pw, pwErr := resolvePassword(cfg.password)
		if pwErr == nil {
			if _, err := vm.UnlockVault(cfg.repoPath, pw); err != nil {
				return err
			}
		} else if err := vm.SetInitialPath(cfg.repoPath); err != nil {
			return err
		}
	}

	ln, boundAddr, err := launcher.ListenWithFallback(cfg.addr, cfg.allowPortFallback)
	if err != nil {
		return err
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	runCtx, cancelRun := context.WithCancel(sigCtx)
	defer cancelRun()

	srvOpts := []api.ServerOption{api.WithVaultManager(vm)}
	if cfg.allowShutdown {
		srvOpts = append(srvOpts, api.WithShutdownFunc(cancelRun))
	}

	var (
		tlsMgr      *tlsauth.Manager
		tlsLn       net.Listener
		boundTLS    string
		boundTLSPort int
	)
	tlsAddrClean := strings.TrimSpace(cfg.tlsAddr)
	if tlsAddrClean != "" && !strings.EqualFold(tlsAddrClean, "off") {
		mgr, mErr := tlsauth.NewManager("")
		if mErr != nil {
			fmt.Fprintf(os.Stderr, "warning: mTLS manager init failed (%v); LAN mTLS disabled\n", mErr)
		} else {
			rawTLSLn, bAddr, lErr := launcher.ListenWithFallback(tlsAddrClean, cfg.allowPortFallback)
			if lErr != nil {
				fmt.Fprintf(os.Stderr, "warning: could not listen on mTLS %s (%v); LAN mTLS disabled\n", tlsAddrClean, lErr)
			} else {
				if _, pStr, sErr := net.SplitHostPort(bAddr); sErr == nil {
					if p, pErr := strconv.Atoi(pStr); pErr == nil {
						boundTLSPort = p
					}
				}
				tlsMgr = mgr
				boundTLS = bAddr
				tlsLn = tls.NewListener(rawTLSLn, mgr.TLSConfig())
				srvOpts = append(srvOpts, api.WithTLSAuth(tlsMgr, boundTLSPort))
			}
		}
	}

	apiSrv := api.NewServerWithOptions(nil, cfg.token, srvOpts...)
	defer apiSrv.Close()

	mcpHTTP := mcp.NewHTTPHandler(mcp.NewServer(mcp.NewInProcessClient(apiSrv.Handler(), cfg.token)), cfg.token)

	rootMux := http.NewServeMux()
	rootMux.Handle("/api/", apiSrv.Handler())
	rootMux.Handle("/mcp", mcpHTTP)
	if !cfg.noUI {
		rootMux.Handle("/", webui.Handler())
	}
	handler := rootMux

	httpSrv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       120 * time.Second,
	}

	var tlsSrv *http.Server
	if tlsLn != nil {
		tlsSrv = &http.Server{
			Handler:           apiSrv.Handler(),
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       120 * time.Second,
		}
	}

	browserURL := launcher.BrowserURL(boundAddr)
	if apiSrv.LoadAgentPolicy().Enabled {
		_, _, _ = launcher.SyncStableBinaryLink("", "")
	} else {
		launcher.RemoveStableBinaryLink("")
	}
	if rtErr := launcher.WriteRuntimeInfo("", launcher.RuntimeInfo{
		URL: browserURL,
		PID: os.Getpid(),
	}); rtErr != nil {
		fmt.Fprintf(os.Stderr, "warning: could not write runtime discovery file: %v\n", rtErr)
	}
	defer launcher.ClearRuntimeInfo("", os.Getpid())

	st := vm.Status()

	errCh := make(chan error, 2)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		} else {
			errCh <- nil
		}
	}()
	if tlsSrv != nil {
		go func() {
			if err := tlsSrv.Serve(tlsLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				fmt.Fprintf(os.Stderr, "warning: mTLS server error: %v\n", err)
			}
		}()
	}

	// Emit machine-readable READY_URL line for native menu bar / desktop wrappers.
	fmt.Printf("READY_URL=%s\n", browserURL)
	if cfg.noUI {
		fmt.Printf("DroidShadow API server listening on http://%s (vault=%s, ui=disabled)\n", boundAddr, st.State)
	} else {
		fmt.Printf("DroidShadow Web UI & API listening on %s (vault=%s)\n", browserURL, st.State)
	}
	if boundTLS != "" && tlsMgr != nil {
		fmt.Printf("DroidShadow LAN mTLS API listening on https://%s (ca_fp=%s)\n", boundTLS, tlsMgr.CAFingerprint()[:12])
		if boundTLSPort > 0 {
			mdnsAdv, mErr := mdns.Start(runCtx, boundTLSPort, tlsMgr.CAFingerprint())
			if mErr != nil {
				fmt.Fprintf(os.Stderr, "warning: mDNS advertisement disabled (%v)\n", mErr)
			} else {
				defer mdnsAdv.Shutdown()
			}
		}
	}

	if cfg.openBrowser && !cfg.noUI {
		go func() {
			time.Sleep(80 * time.Millisecond)
			if err := launcher.OpenBrowser(browserURL); err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not open browser automatically: %v\n", err)
			}
		}()
	}

	select {
	case err := <-errCh:
		apiSrv.CloseSSE()
		if tlsSrv != nil {
			shutCtx, c := context.WithTimeout(context.Background(), 5*time.Second)
			_ = tlsSrv.Shutdown(shutCtx)
			c()
		}
		return err
	case <-runCtx.Done():
		apiSrv.CloseSSE()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if tlsSrv != nil {
			_ = tlsSrv.Shutdown(shutdownCtx)
		}
		return httpSrv.Shutdown(shutdownCtx)
	}
}

func resolvePassword(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if env := os.Getenv("DROIDSHADOW_PASSWORD"); env != "" {
		return env, nil
	}
	return "", errors.New("password required via --password or DROIDSHADOW_PASSWORD")
}

func resolveToken(flagVal string) string {
	if strings.TrimSpace(flagVal) != "" {
		return strings.TrimSpace(flagVal)
	}
	return strings.TrimSpace(os.Getenv("DROIDSHADOW_TOKEN"))
}

func cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	serverAddr := fs.String("server", "", "optional DroidShadow server URL (default: auto-discover running instance)")
	token := fs.String("token", "", "optional bearer token (or DROIDSHADOW_TOKEN)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	client := mcp.NewDaemonClient(mcp.ClientOptions{
		ServerAddr: *serverAddr,
		AuthToken:  resolveToken(*token),
	})
	srv := mcp.NewServer(client)
	return srv.Serve(ctx, os.Stdin, os.Stdout)
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	serverAddr := fs.String("server", "", "optional DroidShadow server URL (default: auto-discover running instance)")
	token := fs.String("token", "", "optional bearer token (or DROIDSHADOW_TOKEN)")
	jsonOut := fs.Bool("json", false, "output full status as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	client := mcp.NewDaemonClient(mcp.ClientOptions{
		ServerAddr: *serverAddr,
		AuthToken:  resolveToken(*token),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	baseURL, err := client.ResolveBaseURL(false)
	if err != nil {
		return err
	}

	var health, vault, backup, restore, drill map[string]any
	if err := client.DoJSON(ctx, http.MethodGet, "/api/v1/health", nil, &health); err != nil {
		return err
	}
	_ = client.DoJSON(ctx, http.MethodGet, "/api/v1/vault/status", nil, &vault)
	_ = client.DoJSON(ctx, http.MethodGet, "/api/v1/adb/backup/status", nil, &backup)
	_ = client.DoJSON(ctx, http.MethodGet, "/api/v1/restore/status", nil, &restore)
	_ = client.DoJSON(ctx, http.MethodGet, "/api/v1/drill/status", nil, &drill)
	policy, _ := client.FetchPolicy(ctx)

	payload := map[string]any{
		"server_url":   baseURL,
		"health":       health,
		"vault":        vault,
		"adb_backup":   backup,
		"restore_job":  restore,
		"drill_job":    drill,
		"agent_policy": policy,
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(payload)
	}

	fmt.Printf("Server:      %s\n", baseURL)
	fmt.Printf("Vault State: %v\n", health["vault_state"])
	fmt.Printf("Snapshots:   %v\n", health["snapshots"])
	fmt.Printf("ADB Backup:  %v\n", backup["state"])
	fmt.Printf("Restore Job: %v\n", restore["state"])
	fmt.Printf("Verify/Drill:%v\n", drill["state"])
	fmt.Printf("AI Policy:   enabled=%v operations=%v sensitive_read=%v (%v)\n",
		policy.Enabled, policy.AllowOperations, policy.AllowSensitiveRead, policy.SensitiveKinds)
	return nil
}

func cmdDevices(args []string) error {
	fs := flag.NewFlagSet("devices", flag.ContinueOnError)
	adbPath := fs.String("adb", "", "path to adb binary (default: lookup in PATH)")
	serverAddr := fs.String("server", "", "optional running DroidShadow server URL to query via daemon")
	token := fs.String("token", "", "optional bearer token (or DROIDSHADOW_TOKEN)")
	jsonOut := fs.Bool("json", false, "output devices as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*serverAddr) != "" {
		client := mcp.NewDaemonClient(mcp.ClientOptions{
			ServerAddr: *serverAddr,
			AuthToken:  resolveToken(*token),
		})
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var payload map[string]any
		if err := client.DoJSON(ctx, http.MethodGet, "/api/v1/adb/devices", nil, &payload); err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(payload)
	}

	client, err := adb.NewClient(*adbPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	devices, err := client.ListDevices(ctx)
	if err != nil {
		return err
	}

	type deviceRow struct {
		Serial         string `json:"serial"`
		State          string `json:"state"`
		Model          string `json:"model,omitempty"`
		MarketName     string `json:"market_name,omitempty"`
		AndroidVersion string `json:"android_version,omitempty"`
	}
	rows := make([]deviceRow, 0, len(devices))
	for _, d := range devices {
		row := deviceRow{
			Serial: d.Serial,
			State:  d.State,
			Model:  d.Model,
		}
		if d.State == "device" {
			if info, infoErr := client.GetDeviceInfo(ctx, d.Serial); infoErr == nil {
				row.MarketName = info.MarketName
				row.AndroidVersion = info.AndroidVersion
			}
		}
		rows = append(rows, row)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"devices": rows})
	}

	if len(rows) == 0 {
		fmt.Println("No Android devices attached.")
		return nil
	}
	for _, row := range rows {
		if row.MarketName != "" || row.AndroidVersion != "" {
			fmt.Printf("%s\tstate=%s\tmodel=%s\tandroid=%s\n", row.Serial, row.State, row.MarketName, row.AndroidVersion)
		} else {
			fmt.Printf("%s\tstate=%s\tmodel=%s\n", row.Serial, row.State, row.Model)
		}
	}
	return nil
}

func cmdBackupADB(args []string) error {
	fs := flag.NewFlagSet("backup-adb", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	serial := fs.String("serial", "", "target ADB device serial (optional if only one device is attached)")
	remoteRoot := fs.String("remote", "/sdcard", "remote directory root on device")
	deviceID := fs.String("device", "", "logical device ID (default: ADB serial)")
	concurrency := fs.Int("concurrency", 4, "parallel ADB pull workers (1-16)")
	excludeCSV := fs.String("exclude", "", "comma-separated exclude patterns")
	noDefaultExcludes := fs.Bool("no-default-excludes", false, "disable default excludes (.thumbnails, DCIM/.thumbnails, *.tmp)")
	noApps := fs.Bool("no-apps", false, "skip collecting installed apps inventory")
	allApps := fs.Bool("all-apps", false, "include system apps in installed_apps inventory")
	homescreen := fs.Bool("homescreen", false, "capture unlocked launcher homescreen layout screenshots")
	strict := fs.Bool("strict", false, "abort immediately on any unreadable/vanished file")
	adbPath := fs.String("adb", "", "path to adb binary (default: lookup in PATH)")
	password := fs.String("password", "", "repository passphrase (or DROIDSHADOW_PASSWORD)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *repoPath == "" {
		return errors.New("--repo is required")
	}
	pw, err := resolvePassword(*password)
	if err != nil {
		return err
	}

	client, err := adb.NewClient(*adbPath)
	if err != nil {
		return err
	}

	r, err := repo.Open(*repoPath, pw)
	if err != nil {
		return err
	}
	defer r.Close()

	var excludes []string
	if !*noDefaultExcludes {
		excludes = append(excludes, adb.DefaultExcludes()...)
	}
	if strings.TrimSpace(*excludeCSV) != "" {
		for _, p := range strings.Split(*excludeCSV, ",") {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				excludes = append(excludes, trimmed)
			}
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	res, err := adb.BackupDevice(ctx, client, r, adb.BackupOptions{
		Serial:            *serial,
		RemoteRoot:        *remoteRoot,
		DeviceID:          *deviceID,
		Excludes:          excludes,
		Concurrency:       *concurrency,
		IncludeApps:       !*noApps,
		IncludeSystemApps: *allApps,
		CaptureHomescreen: *homescreen,
		SkipErrors:        !*strict,
		Progress: func(ev adb.ProgressEvent) {
			switch ev.Phase {
			case "homescreen":
				if ev.Current > 0 {
					fmt.Fprintf(os.Stderr, "[adb] captured homescreen page %d\n", ev.Current)
				} else {
					fmt.Fprintln(os.Stderr, "[adb] capturing homescreen layout...")
				}
			case "scan":
				fmt.Fprintf(os.Stderr, "[adb] scanning %s...\n", ev.Path)
			case "pull":
				if ev.Total == 0 {
					fmt.Fprintln(os.Stderr, "[adb] all files unchanged; 0 transfers needed")
				} else if ev.Path != "" && (ev.Current == ev.Total || ev.Current%25 == 0) {
					fmt.Fprintf(os.Stderr, "[adb] pulled %d/%d (%s)\n", ev.Current, ev.Total, ev.Path)
				}
			case "apps":
				fmt.Fprintln(os.Stderr, "[adb] exporting installed apps inventory...")
			case "commit":
				fmt.Fprintln(os.Stderr, "[adb] committing encrypted snapshot...")
			}
		},
	})
	if err != nil {
		return err
	}

	for _, w := range res.Warnings {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}
	if res.SkippedFiles > 0 {
		fmt.Fprintf(os.Stderr, "warning: skipped %d unreadable/vanished file(s)\n", res.SkippedFiles)
	}

	out, _ := json.MarshalIndent(res.Snapshot, "", "  ")
	fmt.Println(string(out))
	return nil
}

func cmdExportStructured(args []string) error {
	fs := flag.NewFlagSet("export-structured", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	kind := fs.String("kind", "", "structured dataset name (e.g. installed_apps, device_info)")
	snapshotID := fs.String("snapshot", "latest", "snapshot ID or \"latest\"")
	outPath := fs.String("out", "", "optional output file path (default: stdout)")
	password := fs.String("password", "", "repository passphrase (or DROIDSHADOW_PASSWORD)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *repoPath == "" || *kind == "" {
		return errors.New("--repo and --kind are required")
	}
	pw, err := resolvePassword(*password)
	if err != nil {
		return err
	}

	r, err := repo.Open(*repoPath, pw)
	if err != nil {
		return err
	}
	defer r.Close()

	snap, err := r.GetSnapshot(*snapshotID)
	if err != nil {
		return err
	}
	ref, ok := snap.Structured[*kind]
	if !ok {
		return fmt.Errorf("structured dataset %q not found in snapshot %s", *kind, snap.ID)
	}

	var dst io.Writer = os.Stdout
	if *outPath != "" {
		f, err := os.OpenFile(*outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		dst = f
	}

	return r.ReadChunksTo(ref.Chunks, ref.ContentHash, dst)
}

func cmdGC(args []string) error {
	fs := flag.NewFlagSet("gc", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	password := fs.String("password", "", "repository passphrase (or DROIDSHADOW_PASSWORD)")
	keepLast := fs.Int("keep-last", 0, "keep at most N newest snapshots (0 keeps all)")
	dryRun := fs.Bool("dry-run", false, "preview reclaimable chunks/packs without modifying disk")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *repoPath == "" {
		return errors.New("--repo is required")
	}

	pw, err := resolvePassword(*password)
	if err != nil {
		return err
	}
	r, err := repo.Open(*repoPath, pw)
	if err != nil {
		return err
	}
	defer r.Close()

	report, err := r.GC(repo.GCOptions{
		KeepLast: *keepLast,
		DryRun:   *dryRun,
	})
	if err != nil {
		return err
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	snapshotID := fs.String("snapshot", "", "optional snapshot ID or \"latest\" (default: entire vault)")
	password := fs.String("password", "", "repository passphrase (or DROIDSHADOW_PASSWORD)")
	jsonOut := fs.Bool("json", false, "output verification report as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *repoPath == "" {
		return errors.New("--repo is required")
	}

	pw, err := resolvePassword(*password)
	if err != nil {
		return err
	}
	r, err := repo.Open(*repoPath, pw)
	if err != nil {
		return err
	}
	defer r.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rep, err := repo.Verify(ctx, r, repo.VerifyOptions{
		SnapshotID:      strings.TrimSpace(*snapshotID),
		CheckFiles:      true,
		CheckStructured: true,
	})
	if err != nil {
		return err
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if encErr := enc.Encode(rep); encErr != nil {
			return encErr
		}
	} else {
		fmt.Printf("Status: %s (scope=%s", strings.ToUpper(rep.Status), rep.Scope)
		if rep.SnapshotID != "" {
			fmt.Printf(", snapshot=%s", rep.SnapshotID)
		}
		fmt.Printf(")\n")
		fmt.Printf("Snapshots: %d checked, %d failed\n", rep.SnapshotsChecked, rep.SnapshotsFailed)
		fmt.Printf("Unique chunks: %d checked, %d failed (%d plaintext bytes verified)\n",
			rep.UniqueChunksChecked, rep.UniqueChunksFailed, rep.VerifiedBytes)
		fmt.Printf("Files: %d checked, %d failed\n", rep.FilesChecked, rep.FilesFailed)
		fmt.Printf("Structured blobs: %d checked, %d failed\n", rep.StructuredChecked, rep.StructuredFailed)
		fmt.Printf("Duration: %d ms\n", rep.DurationMs)
		for _, iss := range rep.Issues {
			fmt.Fprintf(os.Stderr, "[%s/%s] %s %s: %s\n", iss.Severity, iss.Scope, iss.SnapshotID, iss.Path, iss.Message)
		}
		if rep.TruncatedIssues > 0 {
			fmt.Fprintf(os.Stderr, "... and %d more issues truncated\n", rep.TruncatedIssues)
		}
	}

	if rep.Status != "passed" {
		return fmt.Errorf("verification failed (%d chunk errors, %d file errors, %d snapshot errors, %d structured errors)",
			rep.UniqueChunksFailed, rep.FilesFailed, rep.SnapshotsFailed, rep.StructuredFailed)
	}
	return nil
}
