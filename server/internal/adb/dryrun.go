package adb

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"

	"droidshadow/server/internal/repo"
)

// SandboxRestorePrefix confines safe test-restore writes and cleanup on an Android device.
const SandboxRestorePrefix = "/sdcard/DroidShadow_TestRestore"

const maxADBConflictSamples = 50

// ValidateSandboxPath enforces that raw is strictly a child path beneath SandboxRestorePrefix.
func ValidateSandboxPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsRune(trimmed, '\x00') || strings.HasPrefix(trimmed, "-") {
		return "", fmt.Errorf("adb sandbox: invalid path %q", raw)
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("adb sandbox: path traversal not allowed %q", raw)
		}
	}
	clean, err := validateRemoteAbsPath(trimmed)
	if err != nil {
		return "", fmt.Errorf("adb sandbox: %w", err)
	}
	if !strings.HasPrefix(clean, SandboxRestorePrefix+"/") {
		return "", fmt.Errorf("adb sandbox: path %q must be strictly inside %s/", clean, SandboxRestorePrefix)
	}
	child := strings.TrimPrefix(clean, SandboxRestorePrefix+"/")
	if strings.TrimSpace(child) == "" {
		return "", fmt.Errorf("adb sandbox: child directory name is required under %s/", SandboxRestorePrefix)
	}
	return clean, nil
}

// GetRemoteAvailableBytes queries available space in bytes at remotePath using `df -k`.
func (c *Client) GetRemoteAvailableBytes(ctx context.Context, serial, remotePath string) (int64, error) {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return -1, errors.New("invalid device serial")
	}
	cleanPath, err := validateRemoteAbsPath(remotePath)
	if err != nil {
		return -1, err
	}
	stdout, stderr, runErr := c.runner.Run(ctx, "-s", cleanSerial, "shell", "df -k "+ShellQuote(cleanPath))
	if runErr != nil {
		combined := combineADBOutput(stdout, stderr)
		if combined != "" {
			return -1, fmt.Errorf("adb df -k %s: %s (%w)", cleanPath, combined, runErr)
		}
		return -1, fmt.Errorf("adb df -k %s: %w", cleanPath, runErr)
	}
	return parseDfAvailableBytes(string(stdout))
}

func parseDfAvailableBytes(output string) (int64, error) {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(strings.ToLower(line), "filesystem") {
			continue
		}
		fields := strings.Fields(line)
		// POSIX df -k columns: Filesystem 1K-blocks Used Available Use% Mounted-on
		if len(fields) >= 4 {
			availKiB, err := strconv.ParseInt(fields[3], 10, 64)
			if err == nil && availKiB >= 0 {
				return availKiB * 1024, nil
			}
		}
	}
	return -1, fmt.Errorf("adb df -k: unable to parse available blocks from %q", strings.TrimSpace(output))
}

// WriteEmptyRemoteFile ensures the parent directory exists and creates an empty file (e.g. .nomedia).
func (c *Client) WriteEmptyRemoteFile(ctx context.Context, serial, remotePath string) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	cleanPath, err := validateRemoteAbsPath(remotePath)
	if err != nil {
		return err
	}
	if err := c.EnsureRemoteDir(ctx, cleanSerial, path.Dir(cleanPath)); err != nil {
		return err
	}
	stdout, stderr, runErr := c.runner.Run(ctx, "-s", cleanSerial, "shell", "touch "+ShellQuote(cleanPath))
	if runErr != nil {
		combined := combineADBOutput(stdout, stderr)
		if combined != "" {
			return fmt.Errorf("adb touch %s: %s (%w)", cleanPath, combined, runErr)
		}
		return fmt.Errorf("adb touch %s: %w", cleanPath, runErr)
	}
	return nil
}

// CleanupSandboxDir removes sandboxDir on the device after validating it stays strictly beneath SandboxRestorePrefix.
func (c *Client) CleanupSandboxDir(ctx context.Context, serial, sandboxDir string) error {
	cleanSerial := strings.TrimSpace(serial)
	if cleanSerial == "" || strings.HasPrefix(cleanSerial, "-") {
		return errors.New("invalid device serial")
	}
	cleanSandbox, err := ValidateSandboxPath(sandboxDir)
	if err != nil {
		return err
	}
	stdout, stderr, runErr := c.runner.Run(ctx, "-s", cleanSerial, "shell", "rm -rf "+ShellQuote(cleanSandbox))
	if runErr != nil {
		combined := combineADBOutput(stdout, stderr)
		if combined != "" {
			return fmt.Errorf("adb rm -rf %s: %s (%w)", cleanSandbox, combined, runErr)
		}
		return fmt.Errorf("adb rm -rf %s: %w", cleanSandbox, runErr)
	}
	return nil
}

// DryRunRestoreToDevice simulates restoring snapshot entries onto an attached Android device
// in read-only mode without creating directories or pushing files.
func DryRunRestoreToDevice(ctx context.Context, client *Client, r *repo.Repo, opts RestoreOptions) (*repo.TargetDiffResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		return nil, errors.New("adb: nil client")
	}
	if r == nil {
		return nil, errors.New("adb: nil repository")
	}

	conflict := strings.ToLower(strings.TrimSpace(opts.Conflict))
	if conflict == "" {
		conflict = "skip"
	}
	if conflict != "skip" && conflict != "overwrite" {
		return nil, fmt.Errorf("adb dry-run: invalid conflict policy %q", opts.Conflict)
	}

	cleanRoot, err := validateRestoreRemoteRoot(opts.RemoteRoot)
	if err != nil {
		return nil, err
	}

	dev, err := client.ResolveDevice(ctx, opts.Serial)
	if err != nil {
		return nil, err
	}

	snap, err := r.GetSnapshot(opts.SnapshotID)
	if err != nil {
		return nil, err
	}
	entries, err := repo.SelectSnapshotEntries(snap, opts.Paths)
	if err != nil {
		return nil, err
	}

	res := &repo.TargetDiffResult{
		Target:         "adb",
		Destination:    cleanRoot,
		Conflict:       conflict,
		TotalFiles:     len(entries),
		AvailableBytes: -1,
	}

	existing := make(map[string]RemoteFile)
	if remoteFiles, _, scanErr := client.ScanRemoteFiles(ctx, dev.Serial, cleanRoot, nil); scanErr == nil {
		for _, rf := range remoteFiles {
			existing[rf.RelPath] = rf
		}
	}

	total := len(entries)
	for i, entry := range entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}

		remotePath := path.Join(cleanRoot, entry.Path)
		skipped := false

		if rf, exists := existing[entry.Path]; exists {
			identical := false
			expectedHash := strings.TrimSpace(entry.ContentHash)
			if rf.Size == entry.Size && expectedHash != "" {
				if remoteHash, hashErr := client.HashRemoteFile(ctx, dev.Serial, remotePath); hashErr == nil {
					identical = strings.EqualFold(remoteHash, expectedHash)
				}
			}
			if identical {
				res.IdenticalFiles++
				skipped = true
			} else {
				res.ConflictFiles++
				res.ConflictBytes += entry.Size
				if len(res.SampleConflicts) < maxADBConflictSamples {
					res.SampleConflicts = append(res.SampleConflicts, entry.Path)
				}
				if conflict == "skip" {
					res.WillSkipFiles++
					skipped = true
				} else {
					res.WillOverwriteFiles++
					res.EstimatedWriteBytes += entry.Size
				}
			}
		} else {
			res.ToCreateFiles++
			res.ToCreateBytes += entry.Size
			res.EstimatedWriteBytes += entry.Size
		}

		if opts.Progress != nil {
			opts.Progress(repo.RestoreProgress{
				Current: i + 1,
				Total:   total,
				Path:    entry.Path,
				Bytes:   entry.Size,
				Skipped: skipped,
			})
		}
	}

	if avail, dfErr := client.GetRemoteAvailableBytes(ctx, dev.Serial, "/sdcard"); dfErr == nil && avail >= 0 {
		res.AvailableBytes = avail
		sufficient := avail >= res.EstimatedWriteBytes
		res.SpaceSufficient = &sufficient
		if !sufficient {
			res.Warnings = append(res.Warnings, fmt.Sprintf("insufficient device storage: need %d bytes, available %d bytes", res.EstimatedWriteBytes, avail))
		}
	}

	return res, nil
}
