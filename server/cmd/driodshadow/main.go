// Command driodshadow provides the CLI and HTTP server for DriodShadow backups.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"driodshadow/server/internal/adb"
	"driodshadow/server/internal/api"
	"driodshadow/server/internal/repo"
	"driodshadow/server/internal/webui"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return errors.New("subcommand required")
	}

	switch args[0] {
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
	case "serve":
		return cmdServe(args[1:])
	case "-h", "--help", "help":
		printUsage()
		return nil
	default:
		printUsage()
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `DriodShadow Server CLI

Usage:
  driodshadow <command> [flags]

Commands:
  init               Initialize a new encrypted backup repository
  devices            List Android devices attached via USB ADB
  backup-adb         Stream an incremental backup from a USB ADB device
  backup-dir         Back up a local directory into an incremental snapshot
  snapshots          List snapshots stored in the repository
  export-structured  Decrypt and export a structured dataset (e.g. installed_apps)
  restore            Restore a snapshot (ID or "latest") to a target directory
  serve              Start the DriodShadow HTTP protocol server`)
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	password := fs.String("password", "", "repository passphrase (or DRIODSHADOW_PASSWORD)")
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
	password := fs.String("password", "", "repository passphrase (or DRIODSHADOW_PASSWORD)")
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
	repoPath := fs.String("repo", "", "path to repository directory")
	password := fs.String("password", "", "repository passphrase (or DRIODSHADOW_PASSWORD)")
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

	snaps, err := r.ListSnapshots()
	if err != nil {
		return err
	}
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
	return nil
}

func cmdRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	snapshotID := fs.String("snapshot", "latest", "snapshot ID or \"latest\"")
	destDir := fs.String("dest", "", "destination directory")
	password := fs.String("password", "", "repository passphrase (or DRIODSHADOW_PASSWORD)")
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

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	repoPath := fs.String("repo", "", "path to repository directory")
	addr := fs.String("addr", "127.0.0.1:8765", "HTTP listen address")
	token := fs.String("token", "", "optional bearer authentication token")
	noUI := fs.Bool("no-ui", false, "disable embedded Web UI and serve API only")
	password := fs.String("password", "", "repository passphrase (or DRIODSHADOW_PASSWORD)")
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

	apiSrv := api.NewServer(r, *token)
	defer apiSrv.Close()

	var handler http.Handler
	if *noUI {
		handler = apiSrv.Handler()
	} else {
		rootMux := http.NewServeMux()
		rootMux.Handle("/api/", apiSrv.Handler())
		rootMux.Handle("/", webui.Handler())
		handler = rootMux
	}

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		if *noUI {
			fmt.Printf("DriodShadow API server listening on http://%s (repo=%s, ui=disabled)\n", *addr, r.RepoID())
		} else {
			fmt.Printf("DriodShadow Web UI & API listening on http://%s/ (repo=%s)\n", *addr, r.RepoID())
		}
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
}

func resolvePassword(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if env := os.Getenv("DRIODSHADOW_PASSWORD"); env != "" {
		return env, nil
	}
	return "", errors.New("password required via --password or DRIODSHADOW_PASSWORD")
}

func cmdDevices(args []string) error {
	fs := flag.NewFlagSet("devices", flag.ContinueOnError)
	adbPath := fs.String("adb", "", "path to adb binary (default: lookup in PATH)")
	if err := fs.Parse(args); err != nil {
		return err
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
	if len(devices) == 0 {
		fmt.Println("No Android devices attached.")
		return nil
	}

	for _, d := range devices {
		if d.State == "device" {
			info, infoErr := client.GetDeviceInfo(ctx, d.Serial)
			if infoErr == nil {
				fmt.Printf("%s\tstate=%s\tmodel=%s\tandroid=%s\n", d.Serial, d.State, info.MarketName, info.AndroidVersion)
				continue
			}
		}
		fmt.Printf("%s\tstate=%s\tmodel=%s\n", d.Serial, d.State, d.Model)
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
	strict := fs.Bool("strict", false, "abort immediately on any unreadable/vanished file")
	adbPath := fs.String("adb", "", "path to adb binary (default: lookup in PATH)")
	password := fs.String("password", "", "repository passphrase (or DRIODSHADOW_PASSWORD)")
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
		SkipErrors:        !*strict,
		Progress: func(ev adb.ProgressEvent) {
			switch ev.Phase {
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
	password := fs.String("password", "", "repository passphrase (or DRIODSHADOW_PASSWORD)")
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
