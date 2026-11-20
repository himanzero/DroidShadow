// Command driodshadow provides the CLI and HTTP server for DriodShadow backups.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"driodshadow/server/internal/api"
	"driodshadow/server/internal/repo"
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
	case "backup-dir":
		return cmdBackupDir(args[1:])
	case "snapshots":
		return cmdSnapshots(args[1:])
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
  init        Initialize a new encrypted backup repository
  backup-dir  Back up a local directory into an incremental snapshot
  snapshots   List snapshots stored in the repository
  restore     Restore a snapshot (ID or "latest") to a target directory
  serve       Start the DriodShadow HTTP protocol server`)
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
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		fmt.Printf("DriodShadow server listening on http://%s (repo=%s)\n", *addr, r.RepoID())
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
