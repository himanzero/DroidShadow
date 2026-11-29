package repo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildTestRepoWithStructured(t *testing.T) (*Repo, string, *Snapshot) {
	t.Helper()
	root := t.TempDir()
	r, err := Init(root, "correct-horse-battery", nil)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })

	srcDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(srcDir, "DCIM"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "DCIM", "photo1.jpg"), []byte("jpeg-payload-001"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "notes.txt"), []byte("hello droidshadow"), 0o644); err != nil {
		t.Fatal(err)
	}

	snap1, err := BackupDir(r, srcDir, "DEV001", "")
	if err != nil {
		t.Fatalf("BackupDir: %v", err)
	}

	// Build structured datasets for all 6 supported kinds, including >100 SMS messages.
	contactsRaw, _ := json.Marshal([]contactRecord{
		{ID: "1", DisplayName: "Alice SecretName", Phones: []string{"+15551234567"}, Emails: []string{"alice@example.com"}},
		{ID: "2", DisplayName: "Bob", Phones: []string{"+15559876543"}},
	})
	smsList := make([]smsRecord, 0, 120)
	baseTs := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC).UnixMilli()
	for i := 0; i < 120; i++ {
		smsList = append(smsList, smsRecord{
			ID:       fmt.Sprintf("%d", i+1),
			ThreadID: int64(i%5 + 1),
			Address:  fmt.Sprintf("+1555000%04d", i),
			Body:     fmt.Sprintf("SecretOTPMessage-%03d", i),
			DateMs:   baseTs + int64(i)*3600*1000,
			Type:     "inbox",
			Read:     true,
		})
	}
	smsRaw, _ := json.Marshal(smsList)
	callRaw, _ := json.Marshal([]callLogRecord{
		{ID: "1", Number: "+15551234567", CachedName: "Alice SecretName", Type: "incoming", DateMs: baseTs, DurationSec: 42},
	})
	calRaw, _ := json.Marshal([]calendarEventRecord{
		{ID: "1", CalendarName: "Work", Title: "Sync Review", StartMs: baseTs, EndMs: baseTs + 1800*1000},
	})
	appsRaw, _ := json.Marshal([]installedAppRecord{
		{PackageName: "com.droidshadow.companion", VersionCode: "3", Installer: "adb", IsSystem: false},
	})
	devRaw, _ := json.Marshal(deviceInfoRecord{
		Serial: "DEV001", Manufacturer: "OPPO", Model: "Find X6 Pro", AndroidVersion: "14", SDKInt: "34",
	})

	structuredMap := map[string][]byte{
		"contacts":       contactsRaw,
		"sms":            smsRaw,
		"call_logs":      callRaw,
		"calendar":       calRaw,
		"installed_apps": appsRaw,
		"device_info":    devRaw,
	}

	snap2 := &Snapshot{
		ParentID:    snap1.ID,
		DeviceID:    "DEV001",
		DeviceModel: "OPPO Find X6 Pro",
		Source:      "protocol-v1",
		CreatedAt:   time.Now().UTC(),
		Files:       snap1.Files,
		Structured:  make(map[string]BlobRef, len(structuredMap)),
		Stats:       snap1.Stats,
	}
	for kind, payload := range structuredMap {
		res, putErr := r.PutStream(bytes.NewReader(payload))
		if putErr != nil {
			t.Fatalf("PutStream %s: %v", kind, putErr)
		}
		snap2.Structured[kind] = BlobRef{
			Name:        kind + ".json",
			Size:        res.TotalBytes,
			Chunks:      res.Chunks,
			ContentHash: res.ContentHash,
			UpdatedAt:   time.Now().UTC(),
		}
	}
	if err := r.WriteSnapshot(snap2); err != nil {
		t.Fatalf("WriteSnapshot: %v", err)
	}

	return r, root, snap2
}

func TestVerifyHealthyAndTamperedPack(t *testing.T) {
	r, root, snap := buildTestRepoWithStructured(t)

	// Snapshot verify passes.
	repSnap, err := Verify(context.Background(), r, VerifyOptions{
		SnapshotID:      snap.ID,
		CheckFiles:      true,
		CheckStructured: true,
	})
	if err != nil {
		t.Fatalf("Verify snapshot: %v", err)
	}
	if repSnap.Status != "passed" || repSnap.FilesChecked != 2 || repSnap.StructuredChecked != 6 {
		t.Fatalf("unexpected snapshot verify report: %+v", repSnap)
	}

	// Vault-wide verify passes.
	repVault, err := Verify(context.Background(), r, VerifyOptions{
		CheckFiles:      true,
		CheckStructured: true,
	})
	if err != nil {
		t.Fatalf("Verify vault: %v", err)
	}
	if repVault.Status != "passed" || repVault.SnapshotsChecked != 2 || repVault.UniqueChunksFailed != 0 {
		t.Fatalf("unexpected vault verify report: %+v", repVault)
	}

	// Tamper with a pack file byte near the end and confirm Verify detects corruption.
	packFiles, err := filepath.Glob(filepath.Join(root, "data", "pack-*.pack"))
	if err != nil || len(packFiles) == 0 {
		t.Fatalf("expected pack files, got %v, err=%v", packFiles, err)
	}
	packBytes, err := os.ReadFile(packFiles[0])
	if err != nil || len(packBytes) < 16 {
		t.Fatalf("read pack: %v", err)
	}
	packBytes[len(packBytes)-4] ^= 0xFF
	if err := os.WriteFile(packFiles[0], packBytes, 0o600); err != nil {
		t.Fatalf("write tampered pack: %v", err)
	}

	repTampered, err := Verify(context.Background(), r, VerifyOptions{
		CheckFiles:      true,
		CheckStructured: true,
	})
	if err != nil {
		t.Fatalf("Verify tampered vault returned err: %v", err)
	}
	if repTampered.Status != "failed" || repTampered.UniqueChunksFailed == 0 || len(repTampered.Issues) == 0 {
		t.Fatalf("expected tampered vault verify to fail, got %+v", repTampered)
	}
}

func TestStructuredMetricsSampleAndSanitizedReport(t *testing.T) {
	r, _, snap := buildTestRepoWithStructured(t)

	metrics, issues, err := VerifyAndExtractStructuredMetrics(context.Background(), r, snap, nil)
	if err != nil {
		t.Fatalf("VerifyAndExtractStructuredMetrics: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if len(metrics) != 6 {
		t.Fatalf("expected 6 dataset metrics, got %d", len(metrics))
	}
	for _, m := range metrics {
		if m.Status != "passed" || !m.RenderedAll || m.MarkdownBytes <= 0 {
			t.Fatalf("unexpected metric %+v", m)
		}
		if m.Kind == "sms" && (m.RecordCount != 120 || m.EarliestTime == nil || m.LatestTime == nil) {
			t.Fatalf("unexpected sms metric: %+v", m)
		}
	}

	// Verify bounded sampling and deterministic seed resampling.
	prev1, err := RenderStructuredSampleMarkdown(r, snap, "sms", 11)
	if err != nil {
		t.Fatalf("RenderStructuredSampleMarkdown seed 11: %v", err)
	}
	prev2, err := RenderStructuredSampleMarkdown(r, snap, "sms", 99)
	if err != nil {
		t.Fatalf("RenderStructuredSampleMarkdown seed 99: %v", err)
	}
	if prev1.TotalRecords != 120 || prev1.SampledRecords != 30 {
		t.Fatalf("expected 30 sampled out of 120, got %+v", prev1)
	}
	if prev1.Markdown == prev2.Markdown {
		t.Fatalf("expected different random seeds to produce different sampled previews")
	}

	// Verify sanitized report contains zero personal data leaks.
	reportMD := BuildSanitizedDrillReportMarkdown(DrillReportInput{
		Mode:       "snapshot_dry_run",
		SnapshotID: snap.ID,
		DeviceID:   snap.DeviceID,
		Structured: metrics,
	})
	for _, forbidden := range []string{"Alice SecretName", "SecretOTPMessage", "+15551234567", "alice@example.com"} {
		if strings.Contains(reportMD, forbidden) {
			t.Fatalf("sanitized DRILL_REPORT.md leaked sensitive value %q", forbidden)
		}
	}
	if !strings.Contains(reportMD, "| `sms` | `passed` | 120 |") {
		t.Fatalf("expected sms summary row in report:\n%s", reportMD)
	}
}

func TestDryRunLocalRestoreZeroWrites(t *testing.T) {
	r, _, snap := buildTestRepoWithStructured(t)

	// 1. Non-existent destination must NOT be created.
	nonExistent := filepath.Join(t.TempDir(), "should-not-exist")
	diffNew, err := DryRunLocalRestore(context.Background(), r, RestoreOptions{
		SnapshotID: snap.ID,
		DestDir:    nonExistent,
		Conflict:   "skip",
	})
	if err != nil {
		t.Fatalf("DryRunLocalRestore non-existent: %v", err)
	}
	if _, statErr := os.Stat(nonExistent); !os.IsNotExist(statErr) {
		t.Fatalf("DryRunLocalRestore must not create destination directory")
	}
	if diffNew.ToCreateFiles != 2 || diffNew.IdenticalFiles != 0 || diffNew.ConflictFiles != 0 {
		t.Fatalf("unexpected diffNew: %+v", diffNew)
	}

	// 2. Existing destination with 1 identical file and 1 modified file.
	existing := t.TempDir()
	if err := os.MkdirAll(filepath.Join(existing, "DCIM"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existing, "DCIM", "photo1.jpg"), []byte("jpeg-payload-001"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existing, "notes.txt"), []byte("modified locally"), 0o644); err != nil {
		t.Fatal(err)
	}

	diffSkip, err := DryRunLocalRestore(context.Background(), r, RestoreOptions{
		SnapshotID: snap.ID,
		DestDir:    existing,
		Conflict:   "skip",
	})
	if err != nil {
		t.Fatalf("DryRunLocalRestore skip: %v", err)
	}
	if diffSkip.IdenticalFiles != 1 || diffSkip.ConflictFiles != 1 || diffSkip.WillSkipFiles != 1 || diffSkip.WillOverwriteFiles != 0 || diffSkip.EstimatedWriteBytes != 0 {
		t.Fatalf("unexpected diffSkip: %+v", diffSkip)
	}

	diffOverwrite, err := DryRunLocalRestore(context.Background(), r, RestoreOptions{
		SnapshotID: snap.ID,
		DestDir:    existing,
		Conflict:   "overwrite",
	})
	if err != nil {
		t.Fatalf("DryRunLocalRestore overwrite: %v", err)
	}
	if diffOverwrite.WillOverwriteFiles != 1 || diffOverwrite.WillSkipFiles != 0 || diffOverwrite.EstimatedWriteBytes != int64(len("hello droidshadow")) {
		t.Fatalf("unexpected diffOverwrite: %+v", diffOverwrite)
	}
	// Ensure local modified file was untouched.
	got, _ := os.ReadFile(filepath.Join(existing, "notes.txt"))
	if string(got) != "modified locally" {
		t.Fatalf("DryRunLocalRestore modified existing file: %q", string(got))
	}
}
