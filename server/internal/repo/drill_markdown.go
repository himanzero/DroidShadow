package repo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"sort"
	"strings"
	"time"
)

// StructuredDatasetMetric summarizes decryption, schema health, and in-memory Markdown extraction for one dataset.
type StructuredDatasetMetric struct {
	Kind           string     `json:"kind"`
	Status         string     `json:"status"` // "passed" | "warning" | "failed"
	BlobBytes      int64      `json:"blob_bytes"`
	ContentHash    string     `json:"content_hash,omitempty"`
	RecordCount    int        `json:"record_count"`
	ValidRecords   int        `json:"valid_records"`
	InvalidRecords int        `json:"invalid_records"`
	EarliestTime   *time.Time `json:"earliest_time,omitempty"`
	LatestTime     *time.Time `json:"latest_time,omitempty"`
	MarkdownBytes  int64      `json:"markdown_bytes"`
	RenderedAll    bool       `json:"rendered_all"`
	Error          string     `json:"error,omitempty"`
}

// StructuredPreview holds an on-demand bounded in-memory Markdown sample for a structured dataset.
type StructuredPreview struct {
	Kind           string `json:"kind"`
	SnapshotID     string `json:"snapshot_id"`
	TotalRecords   int    `json:"total_records"`
	SampledRecords int    `json:"sampled_records"`
	Seed           int64  `json:"seed"`
	Markdown       string `json:"markdown"`
}

// DrillReportInput provides the sanitized telemetry used to render DRILL_REPORT.md.
type DrillReportInput struct {
	Mode        string
	SnapshotID  string
	DeviceID    string
	DeviceModel string
	GeneratedAt time.Time
	Verify      *VerifyReport
	Structured  []StructuredDatasetMetric
	TargetDiff  *TargetDiffResult
}

type contactRecord struct {
	ID           string   `json:"id"`
	DisplayName  string   `json:"display_name"`
	Phones       []string `json:"phones"`
	Emails       []string `json:"emails"`
	Organization string   `json:"organization"`
	Title        string   `json:"title"`
	Nickname     string   `json:"nickname"`
	Addresses    []string `json:"addresses"`
	Websites     []string `json:"websites"`
	Events       []string `json:"events"`
	Note         string   `json:"note"`
}

type smsRecord struct {
	ID       string `json:"id"`
	ThreadID int64  `json:"thread_id"`
	Address  string `json:"address"`
	Body     string `json:"body"`
	DateMs   int64  `json:"date_ms"`
	Type     string `json:"type"`
	Read     bool   `json:"read"`
}

type callLogRecord struct {
	ID          string `json:"id"`
	Number      string `json:"number"`
	CachedName  string `json:"cached_name"`
	Type        string `json:"type"`
	DateMs      int64  `json:"date_ms"`
	DurationSec int64  `json:"duration_sec"`
}

type calendarEventRecord struct {
	ID           string `json:"id"`
	CalendarName string `json:"calendar_name"`
	Title        string `json:"title"`
	Location     string `json:"location"`
	StartMs      int64  `json:"start_ms"`
	EndMs        int64  `json:"end_ms"`
	AllDay       bool   `json:"all_day"`
	RRule        string `json:"rrule"`
}

type installedAppRecord struct {
	PackageName string `json:"package_name"`
	VersionCode string `json:"version_code"`
	Installer   string `json:"installer"`
	IsSystem    bool   `json:"is_system"`
}

type deviceInfoRecord struct {
	Serial         string `json:"serial"`
	Manufacturer   string `json:"manufacturer"`
	Model          string `json:"model"`
	MarketName     string `json:"market_name"`
	AndroidVersion string `json:"android_version"`
	SDKInt         string `json:"sdk_int"`
	Fingerprint    string `json:"fingerprint"`
}

type countWriter struct {
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

// VerifyAndExtractStructuredMetrics decrypts all structured datasets in snap, verifies BLAKE3 hashes,
// validates JSON records, and stream-renders 100% of records into an in-memory byte counter (zero disk writes).
func VerifyAndExtractStructuredMetrics(
	ctx context.Context,
	r *Repo,
	snap *Snapshot,
	onProgress func(kind string, idx, total int),
) ([]StructuredDatasetMetric, []VerifyIssue, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, nil, fmt.Errorf("repo: nil repository")
	}
	if snap == nil {
		return nil, nil, fmt.Errorf("repo: nil snapshot")
	}
	if len(snap.Structured) == 0 {
		return nil, nil, nil
	}

	kinds := make([]string, 0, len(snap.Structured))
	for k := range snap.Structured {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)

	metrics := make([]StructuredDatasetMetric, 0, len(kinds))
	var issues []VerifyIssue

	for idx, kind := range kinds {
		if err := ctx.Err(); err != nil {
			return metrics, issues, err
		}
		if onProgress != nil {
			onProgress(kind, idx+1, len(kinds))
		}

		ref := snap.Structured[kind]
		metric := StructuredDatasetMetric{
			Kind:        kind,
			BlobBytes:   ref.Size,
			ContentHash: ref.ContentHash,
		}

		var buf bytes.Buffer
		if err := r.ReadChunksTo(ref.Chunks, ref.ContentHash, &buf); err != nil {
			metric.Status = "failed"
			metric.Error = err.Error()
			metrics = append(metrics, metric)
			issues = append(issues, VerifyIssue{
				Severity:   "error",
				Scope:      "structured",
				SnapshotID: snap.ID,
				Path:       kind,
				Message:    err.Error(),
			})
			continue
		}

		if metric.BlobBytes <= 0 {
			metric.BlobBytes = int64(buf.Len())
		}

		if err := analyzeAndCountStructuredMarkdown(kind, buf.Bytes(), &metric); err != nil {
			metric.Status = "failed"
			metric.Error = err.Error()
			metrics = append(metrics, metric)
			issues = append(issues, VerifyIssue{
				Severity:   "error",
				Scope:      "structured",
				SnapshotID: snap.ID,
				Path:       kind,
				Message:    err.Error(),
			})
			continue
		}

		if metric.InvalidRecords > 0 {
			metric.Status = "warning"
			issues = append(issues, VerifyIssue{
				Severity:   "warning",
				Scope:      "structured",
				SnapshotID: snap.ID,
				Path:       kind,
				Message:    fmt.Sprintf("%d of %d records had missing key fields", metric.InvalidRecords, metric.RecordCount),
			})
		} else {
			metric.Status = "passed"
		}
		metrics = append(metrics, metric)
	}

	return metrics, issues, nil
}

// RenderStructuredSampleMarkdown decrypts only the requested structured dataset in memory
// and renders a bounded sample (~30 records) as Markdown without touching disk.
func RenderStructuredSampleMarkdown(r *Repo, snap *Snapshot, kind string, seed int64) (*StructuredPreview, error) {
	if r == nil || snap == nil {
		return nil, fmt.Errorf("repo: nil repository or snapshot")
	}
	ref, ok := snap.Structured[kind]
	if !ok {
		return nil, fmt.Errorf("%w: structured dataset %q not found in snapshot %s", ErrSnapshotNotFound, kind, snap.ID)
	}

	var buf bytes.Buffer
	if err := r.ReadChunksTo(ref.Chunks, ref.ContentHash, &buf); err != nil {
		return nil, err
	}

	total, sampled, body, err := renderSampleMarkdownBody(kind, buf.Bytes(), seed)
	if err != nil {
		return nil, err
	}

	var out strings.Builder
	out.WriteString(fmt.Sprintf("# %s (In-Memory Zero-Disk Preview)\n\n", kind))
	out.WriteString("> Zero-disk guarantee: extracted strictly in memory for verification and never written to disk.\n\n")
	out.WriteString(fmt.Sprintf("- **Snapshot**: `%s`\n", snap.ID))
	out.WriteString(fmt.Sprintf("- **Total Records**: %d\n", total))
	out.WriteString(fmt.Sprintf("- **Sampled Preview**: %d\n", sampled))
	if total > sampled {
		out.WriteString(fmt.Sprintf("- **Sample Seed**: `%d` (latest 15 + earliest 5 + random 10)\n", seed))
	}
	out.WriteString("\n---\n\n")
	out.WriteString(body)

	return &StructuredPreview{
		Kind:           kind,
		SnapshotID:     snap.ID,
		TotalRecords:   total,
		SampledRecords: sampled,
		Seed:           seed,
		Markdown:       out.String(),
	}, nil
}

func analyzeAndCountStructuredMarkdown(kind string, raw []byte, metric *StructuredDatasetMetric) error {
	cw := &countWriter{}
	switch kind {
	case "contacts":
		var items []contactRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return fmt.Errorf("decode contacts JSON: %w", err)
		}
		metric.RecordCount = len(items)
		for i, c := range items {
			if strings.TrimSpace(c.DisplayName) == "" && len(c.Phones) == 0 && len(c.Emails) == 0 {
				metric.InvalidRecords++
			} else {
				metric.ValidRecords++
			}
			writeContactMarkdown(cw, i, c)
		}
		metric.MarkdownBytes = cw.n
		metric.RenderedAll = true
		return nil

	case "sms":
		var items []smsRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return fmt.Errorf("decode sms JSON: %w", err)
		}
		metric.RecordCount = len(items)
		for i, m := range items {
			if strings.TrimSpace(m.Address) == "" && strings.TrimSpace(m.Body) == "" {
				metric.InvalidRecords++
			} else {
				metric.ValidRecords++
			}
			updateTimeBounds(metric, m.DateMs)
			writeSMSMarkdown(cw, i, m)
		}
		metric.MarkdownBytes = cw.n
		metric.RenderedAll = true
		return nil

	case "call_logs":
		var items []callLogRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return fmt.Errorf("decode call_logs JSON: %w", err)
		}
		metric.RecordCount = len(items)
		for i, c := range items {
			if strings.TrimSpace(c.Number) == "" && strings.TrimSpace(c.CachedName) == "" {
				metric.InvalidRecords++
			} else {
				metric.ValidRecords++
			}
			updateTimeBounds(metric, c.DateMs)
			writeCallLogMarkdown(cw, i, c)
		}
		metric.MarkdownBytes = cw.n
		metric.RenderedAll = true
		return nil

	case "calendar":
		var items []calendarEventRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return fmt.Errorf("decode calendar JSON: %w", err)
		}
		metric.RecordCount = len(items)
		for i, ev := range items {
			if strings.TrimSpace(ev.Title) == "" && ev.StartMs <= 0 {
				metric.InvalidRecords++
			} else {
				metric.ValidRecords++
			}
			updateTimeBounds(metric, ev.StartMs)
			writeCalendarMarkdown(cw, i, ev)
		}
		metric.MarkdownBytes = cw.n
		metric.RenderedAll = true
		return nil

	case "installed_apps":
		var items []installedAppRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return fmt.Errorf("decode installed_apps JSON: %w", err)
		}
		metric.RecordCount = len(items)
		for i, app := range items {
			if strings.TrimSpace(app.PackageName) == "" {
				metric.InvalidRecords++
			} else {
				metric.ValidRecords++
			}
			writeInstalledAppMarkdown(cw, i, app)
		}
		metric.MarkdownBytes = cw.n
		metric.RenderedAll = true
		return nil

	case "device_info":
		var info deviceInfoRecord
		if err := json.Unmarshal(raw, &info); err != nil {
			return fmt.Errorf("decode device_info JSON: %w", err)
		}
		metric.RecordCount = 1
		if strings.TrimSpace(info.Model) == "" && strings.TrimSpace(info.Serial) == "" && strings.TrimSpace(info.Manufacturer) == "" {
			metric.InvalidRecords = 1
		} else {
			metric.ValidRecords = 1
		}
		writeDeviceInfoMarkdown(cw, info)
		metric.MarkdownBytes = cw.n
		metric.RenderedAll = true
		return nil

	default:
		var generic any
		if err := json.Unmarshal(raw, &generic); err != nil {
			return fmt.Errorf("decode structured %s JSON: %w", kind, err)
		}
		if arr, ok := generic.([]any); ok {
			metric.RecordCount = len(arr)
			metric.ValidRecords = len(arr)
		} else {
			metric.RecordCount = 1
			metric.ValidRecords = 1
		}
		pretty, _ := json.MarshalIndent(generic, "", "  ")
		_, _ = fmt.Fprintf(cw, "```json\n%s\n```\n", pretty)
		metric.MarkdownBytes = cw.n
		metric.RenderedAll = true
		return nil
	}
}

func renderSampleMarkdownBody(kind string, raw []byte, seed int64) (total int, sampled int, body string, err error) {
	var out strings.Builder
	switch kind {
	case "contacts":
		var items []contactRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return 0, 0, "", err
		}
		indices := pickSampleIndices(len(items), seed, func(i int) int64 { return int64(i) })
		for _, idx := range indices {
			writeContactMarkdown(&out, idx, items[idx])
		}
		return len(items), len(indices), out.String(), nil

	case "sms":
		var items []smsRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return 0, 0, "", err
		}
		indices := pickSampleIndices(len(items), seed, func(i int) int64 { return items[i].DateMs })
		for _, idx := range indices {
			writeSMSMarkdown(&out, idx, items[idx])
		}
		return len(items), len(indices), out.String(), nil

	case "call_logs":
		var items []callLogRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return 0, 0, "", err
		}
		indices := pickSampleIndices(len(items), seed, func(i int) int64 { return items[i].DateMs })
		for _, idx := range indices {
			writeCallLogMarkdown(&out, idx, items[idx])
		}
		return len(items), len(indices), out.String(), nil

	case "calendar":
		var items []calendarEventRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return 0, 0, "", err
		}
		indices := pickSampleIndices(len(items), seed, func(i int) int64 { return items[i].StartMs })
		for _, idx := range indices {
			writeCalendarMarkdown(&out, idx, items[idx])
		}
		return len(items), len(indices), out.String(), nil

	case "installed_apps":
		var items []installedAppRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return 0, 0, "", err
		}
		indices := pickSampleIndices(len(items), seed, func(i int) int64 { return int64(i) })
		for _, idx := range indices {
			writeInstalledAppMarkdown(&out, idx, items[idx])
		}
		return len(items), len(indices), out.String(), nil

	case "device_info":
		var info deviceInfoRecord
		if err := json.Unmarshal(raw, &info); err != nil {
			return 0, 0, "", err
		}
		writeDeviceInfoMarkdown(&out, info)
		return 1, 1, out.String(), nil

	default:
		var generic any
		if err := json.Unmarshal(raw, &generic); err != nil {
			return 0, 0, "", err
		}
		pretty, _ := json.MarshalIndent(generic, "", "  ")
		const maxBytes = 16 * 1024
		if len(pretty) > maxBytes {
			pretty = append(pretty[:maxBytes], []byte("\n... (truncated preview)")...)
		}
		out.WriteString("```json\n")
		out.Write(pretty)
		out.WriteString("\n```\n")
		return 1, 1, out.String(), nil
	}
}

// pickSampleIndices returns up to 30 deterministic sample indices: latest 15, earliest 5, and 10 random middle items.
func pickSampleIndices(n int, seed int64, timeKey func(int) int64) []int {
	if n <= 0 {
		return nil
	}
	if n <= 30 {
		all := make([]int, n)
		for i := 0; i < n; i++ {
			all[i] = i
		}
		return all
	}

	order := make([]int, n)
	for i := 0; i < n; i++ {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ka, kb := timeKey(order[a]), timeKey(order[b])
		if ka == kb {
			return order[a] < order[b]
		}
		return ka < kb
	})

	selected := make(map[int]struct{}, 30)
	var picked []int
	add := func(idx int) {
		if _, ok := selected[idx]; ok {
			return
		}
		selected[idx] = struct{}{}
		picked = append(picked, idx)
	}

	// Latest 15 (newest first).
	for i := n - 1; i >= 0 && len(picked) < 15; i-- {
		add(order[i])
	}
	// Earliest 5.
	for i := 0; i < n && i < 5; i++ {
		add(order[i])
	}
	// Random 10 from the middle pool.
	var pool []int
	for i := 0; i < n; i++ {
		if _, ok := selected[order[i]]; !ok {
			pool = append(pool, order[i])
		}
	}
	if len(pool) > 0 {
		rng := rand.New(rand.NewSource(seed))
		rng.Shuffle(len(pool), func(i, j int) {
			pool[i], pool[j] = pool[j], pool[i]
		})
		for i := 0; i < len(pool) && i < 10; i++ {
			add(pool[i])
		}
	}
	return picked
}

func updateTimeBounds(metric *StructuredDatasetMetric, epochMs int64) {
	if epochMs <= 0 {
		return
	}
	t := time.UnixMilli(epochMs).Local()
	if metric.EarliestTime == nil || t.Before(*metric.EarliestTime) {
		metric.EarliestTime = &t
	}
	if metric.LatestTime == nil || t.After(*metric.LatestTime) {
		metric.LatestTime = &t
	}
}

func formatEpochMsLocal(epochMs int64) string {
	if epochMs <= 0 {
		return "unknown"
	}
	return time.UnixMilli(epochMs).Local().Format("2006-01-02 15:04:05 MST")
}

func mdSafeLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func writeContactMarkdown(w io.Writer, idx int, c contactRecord) {
	name := mdSafeLine(c.DisplayName)
	if name == "" {
		name = "(Unnamed Contact)"
	}
	_, _ = fmt.Fprintf(w, "### %d. %s\n", idx+1, name)
	if len(c.Phones) > 0 {
		_, _ = fmt.Fprintf(w, "- **Phones**: %s\n", mdSafeLine(strings.Join(c.Phones, ", ")))
	}
	if len(c.Emails) > 0 {
		_, _ = fmt.Fprintf(w, "- **Emails**: %s\n", mdSafeLine(strings.Join(c.Emails, ", ")))
	}
	if strings.TrimSpace(c.Organization) != "" || strings.TrimSpace(c.Title) != "" {
		_, _ = fmt.Fprintf(w, "- **Org / Title**: %s %s\n", mdSafeLine(c.Organization), mdSafeLine(c.Title))
	}
	if strings.TrimSpace(c.Nickname) != "" {
		_, _ = fmt.Fprintf(w, "- **Nickname**: %s\n", mdSafeLine(c.Nickname))
	}
	if len(c.Addresses) > 0 {
		_, _ = fmt.Fprintf(w, "- **Addresses**: %s\n", mdSafeLine(strings.Join(c.Addresses, "; ")))
	}
	if strings.TrimSpace(c.Note) != "" {
		_, _ = fmt.Fprintf(w, "- **Note**: %s\n", mdSafeLine(c.Note))
	}
	_, _ = io.WriteString(w, "\n")
}

func writeSMSMarkdown(w io.Writer, idx int, m smsRecord) {
	dir := mdSafeLine(m.Type)
	if dir == "" {
		dir = "sms"
	}
	_, _ = fmt.Fprintf(w, "### %d. [%s] %s (%s)\n", idx+1, dir, mdSafeLine(m.Address), formatEpochMsLocal(m.DateMs))
	_, _ = fmt.Fprintf(w, "> %s\n\n", mdSafeLine(m.Body))
}

func writeCallLogMarkdown(w io.Writer, idx int, c callLogRecord) {
	label := mdSafeLine(c.CachedName)
	num := mdSafeLine(c.Number)
	if label != "" && num != "" {
		label = fmt.Sprintf("%s (%s)", label, num)
	} else if label == "" {
		label = num
	}
	if label == "" {
		label = "(Unknown)"
	}
	_, _ = fmt.Fprintf(w, "- **#%d** [%s] %s · `%ds` · %s\n", idx+1, mdSafeLine(c.Type), label, c.DurationSec, formatEpochMsLocal(c.DateMs))
}

func writeCalendarMarkdown(w io.Writer, idx int, ev calendarEventRecord) {
	title := mdSafeLine(ev.Title)
	if title == "" {
		title = "(Untitled Event)"
	}
	_, _ = fmt.Fprintf(w, "### %d. %s\n", idx+1, title)
	_, _ = fmt.Fprintf(w, "- **Start**: %s", formatEpochMsLocal(ev.StartMs))
	if ev.EndMs > 0 {
		_, _ = fmt.Fprintf(w, " → **End**: %s", formatEpochMsLocal(ev.EndMs))
	}
	_, _ = io.WriteString(w, "\n")
	if strings.TrimSpace(ev.CalendarName) != "" {
		_, _ = fmt.Fprintf(w, "- **Calendar**: %s\n", mdSafeLine(ev.CalendarName))
	}
	if strings.TrimSpace(ev.Location) != "" {
		_, _ = fmt.Fprintf(w, "- **Location**: %s\n", mdSafeLine(ev.Location))
	}
	_, _ = io.WriteString(w, "\n")
}

func writeInstalledAppMarkdown(w io.Writer, idx int, app installedAppRecord) {
	kind := "user"
	if app.IsSystem {
		kind = "system"
	}
	_, _ = fmt.Fprintf(w, "- **#%d** `%s` (v%s · %s)\n", idx+1, mdSafeLine(app.PackageName), mdSafeLine(app.VersionCode), kind)
}

func writeDeviceInfoMarkdown(w io.Writer, info deviceInfoRecord) {
	_, _ = fmt.Fprintf(w, "- **Manufacturer / Model**: %s %s\n", mdSafeLine(info.Manufacturer), mdSafeLine(info.Model))
	if strings.TrimSpace(info.MarketName) != "" {
		_, _ = fmt.Fprintf(w, "- **Market Name**: %s\n", mdSafeLine(info.MarketName))
	}
	_, _ = fmt.Fprintf(w, "- **Android / SDK**: %s (SDK %s)\n", mdSafeLine(info.AndroidVersion), mdSafeLine(info.SDKInt))
	if strings.TrimSpace(info.Serial) != "" {
		_, _ = fmt.Fprintf(w, "- **Serial**: `%s`\n", mdSafeLine(info.Serial))
	}
	if strings.TrimSpace(info.Fingerprint) != "" {
		_, _ = fmt.Fprintf(w, "- **Fingerprint**: `%s`\n", mdSafeLine(info.Fingerprint))
	}
}

// BuildSanitizedDrillReportMarkdown renders a sanitized DRILL_REPORT.md containing only aggregate metrics,
// integrity pass rates, dataset date spans, and target diff counts — zero personal message bodies, names, or numbers.
func BuildSanitizedDrillReportMarkdown(in DrillReportInput) string {
	ts := in.GeneratedAt
	if ts.IsZero() {
		ts = time.Now().Local()
	} else {
		ts = ts.Local()
	}

	var b strings.Builder
	b.WriteString("# DroidShadow Zero-Footprint Drill Report\n\n")
	b.WriteString("> Generated strictly in memory. Zero plaintext personal data was written to disk.\n\n")
	b.WriteString("## Summary\n\n")
	b.WriteString(fmt.Sprintf("- **Mode**: `%s`\n", in.Mode))
	if in.SnapshotID != "" {
		b.WriteString(fmt.Sprintf("- **Snapshot**: `%s`\n", in.SnapshotID))
	}
	if in.DeviceID != "" {
		b.WriteString(fmt.Sprintf("- **Device ID**: `%s`\n", in.DeviceID))
	}
	if in.DeviceModel != "" {
		b.WriteString(fmt.Sprintf("- **Device Model**: %s\n", mdSafeLine(in.DeviceModel)))
	}
	b.WriteString(fmt.Sprintf("- **Generated At**: %s\n\n", ts.Format(time.RFC3339)))

	if in.Verify != nil {
		v := in.Verify
		b.WriteString("## Cryptographic Integrity Verify\n\n")
		b.WriteString(fmt.Sprintf("- **Status**: `%s`\n", strings.ToUpper(v.Status)))
		b.WriteString(fmt.Sprintf("- **Scope**: `%s`\n", v.Scope))
		b.WriteString(fmt.Sprintf("- **Snapshots Checked / Failed**: %d / %d\n", v.SnapshotsChecked, v.SnapshotsFailed))
		b.WriteString(fmt.Sprintf("- **Unique Chunks Checked / Failed**: %d / %d\n", v.UniqueChunksChecked, v.UniqueChunksFailed))
		b.WriteString(fmt.Sprintf("- **Files Checked / Failed**: %d / %d\n", v.FilesChecked, v.FilesFailed))
		b.WriteString(fmt.Sprintf("- **Verified Plaintext Bytes**: %d\n", v.VerifiedBytes))
		b.WriteString(fmt.Sprintf("- **Duration**: %d ms\n\n", v.DurationMs))
		if len(v.Issues) > 0 {
			b.WriteString("### Integrity Issues\n\n")
			for _, iss := range v.Issues {
				b.WriteString(fmt.Sprintf("- [%s/%s] `%s` %s: %s\n", iss.Severity, iss.Scope, iss.SnapshotID, iss.Path, iss.Message))
			}
			if v.TruncatedIssues > 0 {
				b.WriteString(fmt.Sprintf("- ... and %d more issues truncated\n", v.TruncatedIssues))
			}
			b.WriteString("\n")
		}
	}

	if len(in.Structured) > 0 {
		b.WriteString("## Personal Data Readiness (In-Memory Markdown Extraction)\n\n")
		b.WriteString("| Dataset | Status | Records | Valid / Invalid | Date Span (Local) | Rendered MD Bytes |\n")
		b.WriteString("| :--- | :--- | ---: | ---: | :--- | ---: |\n")
		for _, m := range in.Structured {
			span := "—"
			if m.EarliestTime != nil && m.LatestTime != nil {
				span = fmt.Sprintf("%s ~ %s", m.EarliestTime.Local().Format("2006-01-02"), m.LatestTime.Local().Format("2006-01-02"))
			}
			b.WriteString(fmt.Sprintf("| `%s` | `%s` | %d | %d / %d | %s | %d |\n",
				m.Kind, m.Status, m.RecordCount, m.ValidRecords, m.InvalidRecords, span, m.MarkdownBytes))
		}
		b.WriteString("\n")
	}

	if in.TargetDiff != nil {
		d := in.TargetDiff
		b.WriteString("## Target Read-Only Diff Preview\n\n")
		b.WriteString(fmt.Sprintf("- **Target**: `%s` (`%s`)\n", d.Target, d.Destination))
		b.WriteString(fmt.Sprintf("- **Conflict Policy**: `%s`\n", d.Conflict))
		b.WriteString(fmt.Sprintf("- **Total Selected Files**: %d\n", d.TotalFiles))
		b.WriteString(fmt.Sprintf("- **To Create**: %d files (%d bytes)\n", d.ToCreateFiles, d.ToCreateBytes))
		b.WriteString(fmt.Sprintf("- **Identical (Skip)**: %d files\n", d.IdenticalFiles))
		b.WriteString(fmt.Sprintf("- **Conflicts**: %d files (will skip: %d, will overwrite: %d)\n", d.ConflictFiles, d.WillSkipFiles, d.WillOverwriteFiles))
		b.WriteString(fmt.Sprintf("- **Estimated Write Bytes**: %d\n", d.EstimatedWriteBytes))
		if d.AvailableBytes >= 0 {
			b.WriteString(fmt.Sprintf("- **Available Target Space**: %d bytes\n", d.AvailableBytes))
		}
		if d.SpaceSufficient != nil {
			b.WriteString(fmt.Sprintf("- **Space Sufficient**: `%v`\n", *d.SpaceSufficient))
		}
		if len(d.SampleConflicts) > 0 {
			b.WriteString("\n### Sample Conflicting Paths\n\n")
			for _, p := range d.SampleConflicts {
				b.WriteString(fmt.Sprintf("- `%s`\n", p))
			}
		}
		b.WriteString("\n")
	}

	return b.String()
}
