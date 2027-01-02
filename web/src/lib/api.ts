export interface ChunkerConfig {
  min_size: number;
  avg_size: number;
  max_size: number;
}

export interface HealthResponse {
  status: string;
  version?: string;
  vault_state?: 'uninitialized' | 'locked' | 'unlocked';
  can_shutdown?: boolean;
  repo_id?: string;
  snapshots: number;
  chunks: number;
  chunker?: ChunkerConfig;
  cipher?: string;
  kdf?: string;
  hash_algorithm?: string;
}

export interface VaultStatus {
  state: 'uninitialized' | 'locked' | 'unlocked';
  default_repo_path: string;
  current_repo_path: string;
  recent_repos: string[];
  repo_exists: boolean;
  repo_id?: string;
}

export interface VaultInspectResponse {
  path: string;
  exists: boolean;
  is_repo: boolean;
}

export interface FileEntry {
  path: string;
  size: number;
  mtime_ns: number;
  mode: string;
  chunks: string[];
  content_hash: string;
}

export interface BlobRef {
  name: string;
  size: number;
  chunks: string[];
  content_hash: string;
  updated_at: string;
}

export interface SnapshotStats {
  total_files: number;
  unchanged_files: number;
  changed_files: number;
  total_bytes: number;
  new_chunks: number;
  reused_chunks: number;
  uploaded_bytes: number;
  stored_bytes: number;
  dedup_saved_bytes: number;
  duration_ms: number;
}

export interface HomescreenPage {
  index: number;
  label: string;
  width: number;
  height: number;
  size: number;
  chunks: string[];
  content_hash: string;
  captured_at: string;
}

export interface Snapshot {
  id: string;
  parent_id?: string;
  device_id: string;
  device_model?: string;
  source: string;
  created_at: string;
  files: FileEntry[];
  structured?: Record<string, BlobRef>;
  homescreen_pages?: HomescreenPage[];
  stats: SnapshotStats;
  tags?: string[];
  incomplete?: boolean;
  skipped_files?: number;
  interrupt_reason?: string;
}

export interface ADBDeviceView {
  serial: string;
  state: string;
  transport?: 'usb' | 'wifi';
  product?: string;
  model?: string;
  market_name?: string;
  android_version?: string;
  device?: string;
  transport_id?: string;
}

export interface ADBDevicesResponse {
  available: boolean;
  error?: string;
  host_os?: string;
  host_arch?: string;
  adb_path?: string;
  devices: ADBDeviceView[];
  default_excludes?: string[];
  companion_apk_available?: boolean;
  companion_apk_name?: string;
}

export interface ADBRetryState {
  attempt: number;
  max_attempts: number;
  next_retry_at?: string;
  probing?: boolean;
  stage?: string;
}

export interface ADBBackupState {
  state: 'idle' | 'running' | 'succeeded' | 'failed';
  serial?: string;
  remote_root?: string;
  transport_mode?: 'usb' | 'wifi_adb' | 'hybrid' | 'wifi_adb_fallback' | string;
  fallback_reason?: string;
  phase?: string;
  current: number;
  total: number;
  path?: string;
  retry?: ADBRetryState;
  started_at?: string;
  finished_at?: string;
  snapshot?: Snapshot;
  warnings?: string[];
  skipped_files: number;
  error?: string;
}

export interface InstalledApp {
  package_name: string;
  version_code?: string;
  installer?: string;
  is_system: boolean;
}

export interface DeviceInfo {
  serial: string;
  manufacturer?: string;
  model?: string;
  market_name?: string;
  android_version?: string;
  sdk_int?: string;
  fingerprint?: string;
}

export interface ContactRecord {
  id: string;
  display_name: string;
  phones: string[];
  emails: string[];
  organization?: string;
  title?: string;
  nickname?: string;
  addresses?: string[];
  websites?: string[];
  events?: string[];
  note?: string;
}

export interface SmsRecord {
  id: string;
  thread_id: number;
  address: string;
  body: string;
  date_ms: number;
  type: string;
  read: boolean;
}

export interface CallLogRecord {
  id: string;
  number: string;
  cached_name?: string;
  type: string;
  date_ms: number;
  duration_sec: number;
}

export interface CalendarEventRecord {
  id: string;
  calendar_name?: string;
  title: string;
  location?: string;
  start_ms: number;
  end_ms: number;
  all_day: boolean;
  rrule?: string;
}

export class UnauthorizedError extends Error {
  constructor(message = 'Unauthorized') {
    super(message);
    this.name = 'UnauthorizedError';
  }
}

export class APIError extends Error {
  status: number;
  code?: string;
  details?: Record<string, unknown>;

  constructor(message: string, status: number, code?: string, details?: Record<string, unknown>) {
    super(message);
    this.name = 'APIError';
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

const TOKEN_STORAGE_KEY = 'droidshadow.token';

export function getStoredToken(): string {
  try {
    return sessionStorage.getItem(TOKEN_STORAGE_KEY) ?? '';
  } catch {
    return '';
  }
}

export function setStoredToken(token: string): void {
  try {
    if (token) {
      sessionStorage.setItem(TOKEN_STORAGE_KEY, token);
    } else {
      sessionStorage.removeItem(TOKEN_STORAGE_KEY);
    }
  } catch {
    // Ignore storage errors.
  }
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const token = getStoredToken();
  const headers = new Headers(init?.headers);
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  const resp = await fetch(url, { ...init, headers });
  if (resp.status === 401) {
    throw new UnauthorizedError();
  }
  if (!resp.ok) {
    let errMsg = `HTTP ${resp.status}`;
    let errCode: string | undefined;
    let errDetails: Record<string, unknown> | undefined;
    try {
      const body = (await resp.json()) as {
        error?: string;
        code?: string;
        details?: Record<string, unknown>;
      };
      if (body.error) {
        errMsg = body.error;
      }
      if (body.code) {
        errCode = body.code;
      }
      if (body.details && typeof body.details === 'object') {
        errDetails = body.details;
      }
    } catch {
      // Keep default message.
    }
    throw new APIError(errMsg, resp.status, errCode, errDetails);
  }
  return (await resp.json()) as T;
}

export async function fetchHealth(): Promise<HealthResponse> {
  return requestJSON<HealthResponse>('/api/v1/health');
}

export async function fetchVaultStatus(): Promise<VaultStatus> {
  return requestJSON<VaultStatus>('/api/v1/vault/status');
}

export async function inspectVaultPath(path: string): Promise<VaultInspectResponse> {
  const qs = path.trim() ? `?path=${encodeURIComponent(path.trim())}` : '';
  return requestJSON<VaultInspectResponse>(`/api/v1/vault/inspect${qs}`);
}

export async function initVault(repoPath: string, password: string): Promise<VaultStatus> {
  return requestJSON<VaultStatus>('/api/v1/vault/init', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ repo_path: repoPath, password }),
  });
}

export async function unlockVault(repoPath: string, password: string): Promise<VaultStatus> {
  return requestJSON<VaultStatus>('/api/v1/vault/unlock', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ repo_path: repoPath, password }),
  });
}

export async function lockVault(): Promise<VaultStatus> {
  return requestJSON<VaultStatus>('/api/v1/vault/lock', {
    method: 'POST',
  });
}

export async function removeRecentVault(repoPath: string): Promise<VaultStatus> {
  return requestJSON<VaultStatus>('/api/v1/vault/recent', {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ repo_path: repoPath }),
  });
}

export async function shutdownServer(): Promise<{ status: string }> {
  return requestJSON<{ status: string }>('/api/v1/system/shutdown', {
    method: 'POST',
  });
}

export async function fetchSnapshots(): Promise<Snapshot[]> {
  const data = await requestJSON<{ snapshots: Snapshot[] | null }>('/api/v1/snapshots');
  return data.snapshots ?? [];
}

export async function deleteSnapshot(id: string): Promise<{ ok: boolean; deleted: string }> {
  return requestJSON<{ ok: boolean; deleted: string }>(
    `/api/v1/snapshots/${encodeURIComponent(id)}`,
    { method: 'DELETE' },
  );
}

export interface GCReport {
  pruned_snapshots?: string[];
  total_snapshots: number;
  live_chunks: number;
  removed_chunks: number;
  removed_packs: number;
  compacted_packs: number;
  reclaimed_bytes: number;
  dry_run: boolean;
}

export async function runVaultGC(opts?: {
  keep_last?: number;
  dry_run?: boolean;
}): Promise<GCReport> {
  return requestJSON<GCReport>('/api/v1/vault/gc', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(opts ?? {}),
  });
}

export async function fetchSnapshot(id: string): Promise<Snapshot> {
  return requestJSON<Snapshot>(`/api/v1/snapshots/${encodeURIComponent(id)}`);
}

export async function fetchStructured<T = unknown>(snapshotId: string, kind: string): Promise<T> {
  return requestJSON<T>(
    `/api/v1/snapshots/${encodeURIComponent(snapshotId)}/structured/${encodeURIComponent(kind)}`,
  );
}

export async function fetchADBDevices(): Promise<ADBDevicesResponse> {
  return requestJSON<ADBDevicesResponse>('/api/v1/adb/devices');
}

export interface ADBMDNSService {
  name: string;
  service_type: string;
  address: string;
  role: 'pair' | 'connect' | 'other';
}

export interface ADBMDNSResponse {
  available: boolean;
  error?: string;
  services: ADBMDNSService[];
  restarted_adb?: boolean;
  adb_key_changed?: boolean;
  adb_key_fingerprint?: string;
}

export interface ADBConnectErrorDetails {
  address?: string;
  suggested_address?: string;
  pairing_address?: string;
  tls_cert_rejected?: boolean;
  tcp_reachable?: boolean;
}

export interface ADBActionResponse {
  ok: boolean;
  output?: string;
}

export async function fetchADBMDNS(): Promise<ADBMDNSResponse> {
  return requestJSON<ADBMDNSResponse>('/api/v1/adb/mdns');
}

export async function pairADBWiFi(address: string, code: string): Promise<ADBActionResponse> {
  return requestJSON<ADBActionResponse>('/api/v1/adb/pair', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ address, code }),
  });
}

export async function connectADBWiFi(address: string): Promise<ADBActionResponse> {
  return requestJSON<ADBActionResponse>('/api/v1/adb/connect', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ address }),
  });
}

export async function disconnectADBWiFi(address: string): Promise<ADBActionResponse> {
  return requestJSON<ADBActionResponse>('/api/v1/adb/disconnect', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ address }),
  });
}

export async function restartADBServer(): Promise<ADBDevicesResponse & { ok: boolean }> {
  return requestJSON<ADBDevicesResponse & { ok: boolean }>('/api/v1/adb/restart-server', {
    method: 'POST',
  });
}

export interface ADBInstallCompanionResponse {
  ok: boolean;
  serial: string;
  apk_path: string;
  reversed_port: number;
  reverse_ok: boolean;
  output?: string;
}

export async function installCompanionAPK(
  serial?: string,
  file?: File,
): Promise<ADBInstallCompanionResponse> {
  if (file) {
    const form = new FormData();
    form.append('apk', file);
    if (serial) {
      form.append('serial', serial);
    }
    return requestJSON<ADBInstallCompanionResponse>('/api/v1/adb/install-companion', {
      method: 'POST',
      body: form,
    });
  }
  return requestJSON<ADBInstallCompanionResponse>('/api/v1/adb/install-companion', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(serial ? { serial } : {}),
  });
}

export async function fetchADBScreenState(
  serial?: string,
): Promise<{ serial: string; unlocked: boolean }> {
  const qs = serial ? `?serial=${encodeURIComponent(serial)}` : '';
  return requestJSON<{ serial: string; unlocked: boolean }>(`/api/v1/adb/screen-state${qs}`);
}

export async function startADBBackup(
  serial?: string,
  excludes?: string[],
  captureHomescreen?: boolean,
  hybridMode?: 'auto' | 'adb_only',
): Promise<ADBBackupState> {
  const payload: {
    serial?: string;
    excludes?: string[];
    capture_homescreen?: boolean;
    hybrid_mode?: 'auto' | 'adb_only';
  } = {};
  if (serial) {
    payload.serial = serial;
  }
  if (excludes !== undefined) {
    payload.excludes = excludes;
  }
  if (captureHomescreen !== undefined) {
    payload.capture_homescreen = captureHomescreen;
  }
  if (hybridMode) {
    payload.hybrid_mode = hybridMode;
  }
  return requestJSON<ADBBackupState>('/api/v1/adb/backup', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
}

export async function fetchHomescreenBlobUrl(
  snapshotId: string,
  pageIndex: number,
  signal?: AbortSignal,
): Promise<string> {
  const token = getStoredToken();
  const headers = new Headers();
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  const resp = await fetch(
    `/api/v1/snapshots/${encodeURIComponent(snapshotId)}/homescreen/${pageIndex}`,
    { headers, signal },
  );
  if (resp.status === 401) {
    throw new UnauthorizedError();
  }
  if (!resp.ok) {
    throw new APIError(`HTTP ${resp.status}`, resp.status);
  }
  const blob = await resp.blob();
  return URL.createObjectURL(blob);
}

export async function fetchADBBackupStatus(): Promise<ADBBackupState> {
  return requestJSON<ADBBackupState>('/api/v1/adb/backup/status');
}

export async function cancelADBBackup(): Promise<ADBBackupState> {
  return requestJSON<ADBBackupState>('/api/v1/adb/backup/cancel', { method: 'POST' });
}

export interface ADBExcludesResp {
  serial: string;
  exists: boolean;
  excludes: string[];
  updated_at: number;
}

export async function fetchADBExcludes(serial?: string): Promise<ADBExcludesResp> {
  const query = serial ? `?serial=${encodeURIComponent(serial)}` : '';
  return requestJSON<ADBExcludesResp>(`/api/v1/adb/excludes${query}`);
}

export async function pushADBExcludes(
  serial: string | undefined,
  excludes: string[],
  updatedAt: number,
): Promise<{
  ok: boolean;
  serial: string;
  pushed_to_device?: boolean;
  excludes: string[];
  updated_at: number;
}> {
  return requestJSON('/api/v1/adb/excludes', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      serial: serial ?? '',
      excludes,
      updated_at: updatedAt,
    }),
  });
}

export interface ADBPrefsResp {
  serial: string;
  exists: boolean;
  capture_homescreen: boolean;
  updated_at: number;
}

export interface ADBPrefsEvent {
  exists: boolean;
  capture_homescreen: boolean;
  updated_at: number;
}

export async function fetchADBPrefs(serial?: string): Promise<ADBPrefsResp> {
  const query = serial ? `?serial=${encodeURIComponent(serial)}` : '';
  return requestJSON<ADBPrefsResp>(`/api/v1/adb/prefs${query}`);
}

export async function pushADBPrefs(
  serial: string | undefined,
  captureHomescreen: boolean,
  updatedAt: number,
): Promise<{
  ok: boolean;
  serial: string;
  pushed_to_device?: boolean;
  capture_homescreen: boolean;
  updated_at: number;
}> {
  return requestJSON('/api/v1/adb/prefs', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      serial: serial ?? '',
      capture_homescreen: captureHomescreen,
      updated_at: updatedAt,
    }),
  });
}

export async function syncCompanion(
  serial?: string,
): Promise<{ ok: boolean; serial: string; reversed_port: number; reverse_ok: boolean }> {
  return requestJSON('/api/v1/adb/sync-companion', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(serial ? { serial } : {}),
  });
}

export interface PairingSession {
  pairing_token: string;
  server_url: string;
  ca_fingerprint: string;
  qr_payload: string;
  lan_ips: string[];
  tls_port: number;
  expires_at: string;
}

export interface PairedDevice {
  device_id: string;
  device_name?: string;
  serial_hex: string;
  fingerprint: string;
  paired_at: string;
}

export interface PairedDevicesResponse {
  enabled: boolean;
  tls_port: number;
  ca_fingerprint: string;
  lan_ips: string[];
  devices: PairedDevice[];
}

export async function startPairing(): Promise<PairingSession> {
  return requestJSON<PairingSession>('/api/v1/pair/start', {
    method: 'POST',
  });
}

export async function fetchPairedDevices(): Promise<PairedDevicesResponse> {
  return requestJSON<PairedDevicesResponse>('/api/v1/pair/devices');
}

export async function revokePairedDevice(deviceId: string): Promise<{ ok: boolean; revoked: string }> {
  return requestJSON<{ ok: boolean; revoked: string }>(
    `/api/v1/pair/devices/${encodeURIComponent(deviceId)}`,
    { method: 'DELETE' },
  );
}

export interface RestoreJobState {
  state: 'idle' | 'running' | 'succeeded' | 'failed' | 'canceled';
  target?: 'local' | 'adb';
  snapshot_id?: string;
  dest_dir?: string;
  serial?: string;
  remote_root?: string;
  conflict?: 'skip' | 'overwrite';
  current: number;
  total: number;
  path?: string;
  restored_files: number;
  skipped_files: number;
  restored_bytes: number;
  warnings?: string[];
  started_at?: string;
  finished_at?: string;
  error?: string;
}

export interface StartRestoreReq {
  target: 'local' | 'adb';
  dest_dir?: string;
  serial?: string;
  remote_root?: string;
  paths?: string[];
  conflict?: 'skip' | 'overwrite';
  write_nomedia?: boolean;
}

export interface VerifyIssue {
  severity: 'error' | 'warning';
  scope: string;
  snapshot_id?: string;
  path?: string;
  chunk_id?: string;
  message: string;
}

export interface VerifyReport {
  scope: 'vault' | 'snapshot';
  snapshot_id?: string;
  snapshots_checked: number;
  snapshots_failed: number;
  unique_chunks_checked: number;
  unique_chunks_failed: number;
  files_checked: number;
  files_failed: number;
  verified_bytes: number;
  structured_checked: number;
  structured_failed: number;
  duration_ms: number;
  status: 'passed' | 'failed';
  issues?: VerifyIssue[];
  truncated_issues?: number;
}

export interface StructuredDatasetMetric {
  kind: string;
  status: 'passed' | 'warning' | 'failed';
  blob_bytes: number;
  content_hash?: string;
  record_count: number;
  valid_records: number;
  invalid_records: number;
  earliest_time?: string;
  latest_time?: string;
  markdown_bytes: number;
  rendered_all: boolean;
  error?: string;
}

export interface TargetDiffResult {
  target: 'local' | 'adb';
  destination: string;
  conflict: 'skip' | 'overwrite';
  total_files: number;
  to_create_files: number;
  to_create_bytes: number;
  identical_files: number;
  conflict_files: number;
  conflict_bytes: number;
  will_skip_files: number;
  will_overwrite_files: number;
  estimated_write_bytes: number;
  available_bytes: number;
  space_sufficient?: boolean;
  sample_conflicts?: string[];
  warnings?: string[];
}

export interface DrillJobState {
  state: 'idle' | 'running' | 'succeeded' | 'failed' | 'canceled';
  mode?: 'vault_verify' | 'snapshot_dry_run';
  snapshot_id?: string;
  target?: 'none' | 'local' | 'adb';
  destination?: string;
  serial?: string;
  conflict?: 'skip' | 'overwrite';
  phase?: string;
  current: number;
  total: number;
  path?: string;
  started_at?: string;
  finished_at?: string;
  error?: string;
  verify?: VerifyReport;
  structured?: StructuredDatasetMetric[];
  target_diff?: TargetDiffResult;
  has_report?: boolean;
}

export interface StartDryRunReq {
  verify_chunks?: boolean;
  verify_structured?: boolean;
  target?: 'none' | 'local' | 'adb';
  dest_dir?: string;
  serial?: string;
  remote_root?: string;
  paths?: string[];
  conflict?: 'skip' | 'overwrite';
}

export interface StartVaultVerifyReq {
  snapshot_id?: string;
}

export interface DrillPreviewResponse {
  kind: string;
  snapshot_id?: string;
  total_records?: number;
  sampled_records?: number;
  seed?: number;
  markdown: string;
}

export async function startSnapshotDryRun(
  snapshotId: string,
  req: StartDryRunReq,
): Promise<DrillJobState> {
  return requestJSON<DrillJobState>(
    `/api/v1/snapshots/${encodeURIComponent(snapshotId)}/dry-run`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(req),
    },
  );
}

export async function startVaultVerify(req?: StartVaultVerifyReq): Promise<DrillJobState> {
  return requestJSON<DrillJobState>('/api/v1/vault/verify', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req ?? {}),
  });
}

export async function fetchDrillStatus(): Promise<DrillJobState> {
  return requestJSON<DrillJobState>('/api/v1/drill/status');
}

export async function cancelDrill(): Promise<DrillJobState> {
  return requestJSON<DrillJobState>('/api/v1/drill/cancel', {
    method: 'POST',
  });
}

export async function clearDrill(): Promise<{ ok: boolean }> {
  return requestJSON<{ ok: boolean }>('/api/v1/drill/clear', {
    method: 'POST',
  });
}

export async function fetchDrillPreview(
  kind: string,
  opts?: { snapshotId?: string; seed?: number },
): Promise<DrillPreviewResponse> {
  const params = new URLSearchParams();
  if (opts?.snapshotId) {
    params.set('snapshot_id', opts.snapshotId);
  }
  if (opts?.seed !== undefined) {
    params.set('seed', String(opts.seed));
  }
  const qs = params.toString() ? `?${params.toString()}` : '';
  return requestJSON<DrillPreviewResponse>(
    `/api/v1/drill/preview/${encodeURIComponent(kind)}${qs}`,
  );
}

export async function cleanupADBSandbox(
  serial: string | undefined,
  sandboxDir: string,
): Promise<{ ok: boolean; serial: string; sandbox_dir: string }> {
  return requestJSON<{ ok: boolean; serial: string; sandbox_dir: string }>(
    '/api/v1/adb/cleanup-sandbox',
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ serial: serial || undefined, sandbox_dir: sandboxDir }),
    },
  );
}

export async function startSnapshotRestore(
  snapshotId: string,
  req: StartRestoreReq,
): Promise<RestoreJobState> {
  return requestJSON<RestoreJobState>(
    `/api/v1/snapshots/${encodeURIComponent(snapshotId)}/restore`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(req),
    },
  );
}

export async function fetchRestoreStatus(): Promise<RestoreJobState> {
  return requestJSON<RestoreJobState>('/api/v1/restore/status');
}

export async function cancelRestore(): Promise<RestoreJobState> {
  return requestJSON<RestoreJobState>('/api/v1/restore/cancel', {
    method: 'POST',
  });
}

export async function downloadSnapshotZip(
  snapshotId: string,
  paths?: string[],
): Promise<void> {
  const token = getStoredToken();
  const headers = new Headers({ 'Content-Type': 'application/json' });
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  const resp = await fetch(
    `/api/v1/snapshots/${encodeURIComponent(snapshotId)}/zip`,
    {
      method: 'POST',
      headers,
      body: JSON.stringify(paths && paths.length > 0 ? { paths } : {}),
    },
  );
  if (resp.status === 401) {
    throw new UnauthorizedError();
  }
  if (!resp.ok) {
    let errMsg = `HTTP ${resp.status}`;
    let errCode: string | undefined;
    let errDetails: Record<string, unknown> | undefined;
    try {
      const body = (await resp.json()) as {
        error?: string;
        code?: string;
        details?: Record<string, unknown>;
      };
      if (body.error) {
        errMsg = body.error;
      }
      if (body.code) {
        errCode = body.code;
      }
      if (body.details && typeof body.details === 'object') {
        errDetails = body.details;
      }
    } catch {
      // Keep default message.
    }
    throw new APIError(errMsg, resp.status, errCode, errDetails);
  }
  const blob = await resp.blob();
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `droidshadow-${snapshotId.slice(0, 12)}.zip`;
  document.body.appendChild(anchor);
  anchor.click();
  document.body.removeChild(anchor);
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export interface RestoreCompanionResp {
  ok: boolean;
  serial: string;
  snapshot_id: string;
  kinds: string[];
  filter_id?: string;
  selected_count?: number;
  reversed_port: number;
  reverse_ok: boolean;
}

export async function triggerCompanionRestore(
  snapshotId: string,
  kinds?: string[],
  serial?: string,
  recordIds?: Record<string, string[]>,
): Promise<RestoreCompanionResp> {
  return requestJSON<RestoreCompanionResp>('/api/v1/adb/restore-companion', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      snapshot_id: snapshotId,
      kinds: kinds && kinds.length > 0 ? kinds : undefined,
      record_ids: recordIds && Object.keys(recordIds).length > 0 ? recordIds : undefined,
      serial: serial || undefined,
    }),
  });
}

export interface WirelessSyncState {
  state: 'idle' | 'syncing' | 'committed' | 'interrupted';
  session_id?: string;
  device_id?: string;
  device_model?: string;
  phase?: string;
  files_total: number;
  files_done: number;
  chunks_uploaded: number;
  bytes_uploaded: number;
  snapshot_id?: string;
  updated_at?: string;
}

export interface SSEHandlers {
  onADBBackup?: (state: ADBBackupState) => void;
  onRestoreState?: (state: RestoreJobState) => void;
  onDrillState?: (state: DrillJobState) => void;
  onADBDevices?: (devices: ADBDevicesResponse) => void;
  onADBPrefs?: (prefs: ADBPrefsEvent) => void;
  onSnapshotCommitted?: (snapshot: Snapshot) => void;
  onWirelessSync?: (state: WirelessSyncState) => void;
  onUnauthorized?: () => void;
}

export function subscribeEvents(handlers: SSEHandlers): () => void {
  let stopped = false;
  let controller: AbortController | null = null;
  let retryDelay = 1000;

  const dispatchFrame = (eventName: string, dataLines: string[]) => {
    if (!dataLines.length) {
      return;
    }
    const raw = dataLines.join('\n');
    try {
      const parsed = JSON.parse(raw) as unknown;
      if (eventName === 'adb_backup') {
        handlers.onADBBackup?.(parsed as ADBBackupState);
      } else if (eventName === 'restore_state') {
        handlers.onRestoreState?.(parsed as RestoreJobState);
      } else if (eventName === 'drill_state') {
        handlers.onDrillState?.(parsed as DrillJobState);
      } else if (eventName === 'adb_devices') {
        handlers.onADBDevices?.(parsed as ADBDevicesResponse);
      } else if (eventName === 'adb_prefs') {
        handlers.onADBPrefs?.(parsed as ADBPrefsEvent);
      } else if (eventName === 'snapshot_committed') {
        handlers.onSnapshotCommitted?.(parsed as Snapshot);
      } else if (eventName === 'wireless_sync') {
        handlers.onWirelessSync?.(parsed as WirelessSyncState);
      }
    } catch {
      // Ignore malformed SSE JSON frames.
    }
  };

  const connect = async () => {
    while (!stopped) {
      controller = new AbortController();
      try {
        const headers = new Headers({ Accept: 'text/event-stream' });
        const token = getStoredToken();
        if (token) {
          headers.set('Authorization', `Bearer ${token}`);
        }
        const resp = await fetch('/api/v1/events', {
          headers,
          signal: controller.signal,
        });
        if (resp.status === 401) {
          handlers.onUnauthorized?.();
          return;
        }
        if (!resp.ok || !resp.body) {
          throw new Error(`SSE HTTP ${resp.status}`);
        }

        retryDelay = 1000;
        const reader = resp.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';
        let eventName = 'message';
        let dataLines: string[] = [];

        while (!stopped) {
          const { value, done } = await reader.read();
          if (done) {
            break;
          }
          buffer += decoder.decode(value, { stream: true });
          let nlIdx = buffer.indexOf('\n');
          while (nlIdx !== -1) {
            const line = buffer.slice(0, nlIdx).replace(/\r$/, '');
            buffer = buffer.slice(nlIdx + 1);
            if (line === '') {
              dispatchFrame(eventName, dataLines);
              eventName = 'message';
              dataLines = [];
            } else if (!line.startsWith(':')) {
              if (line.startsWith('event:')) {
                eventName = line.slice(6).trim() || 'message';
              } else if (line.startsWith('data:')) {
                dataLines.push(line.slice(5).trimStart());
              }
            }
            nlIdx = buffer.indexOf('\n');
          }
        }
      } catch {
        if (stopped) {
          return;
        }
      }
      if (stopped) {
        return;
      }
      await new Promise<void>((resolve) => {
        window.setTimeout(resolve, retryDelay);
      });
      retryDelay = Math.min(retryDelay * 2, 10000);
    }
  };

  void connect();

  return () => {
    stopped = true;
    controller?.abort();
  };
}

export function buildFileURL(
  snapshotId: string,
  filePath: string,
  mode: 'inline' | 'download',
): string {
  const params = new URLSearchParams({ path: filePath });
  params.set(mode === 'inline' ? 'inline' : 'download', '1');
  return `/api/v1/snapshots/${encodeURIComponent(snapshotId)}/file?${params.toString()}`;
}

export async function fetchAuthenticatedBlobURL(url: string): Promise<string> {
  const token = getStoredToken();
  const headers = new Headers();
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  const resp = await fetch(url, { headers });
  if (resp.status === 401) {
    throw new UnauthorizedError();
  }
  if (!resp.ok) {
    throw new Error(`HTTP ${resp.status}`);
  }
  const blob = await resp.blob();
  return URL.createObjectURL(blob);
}

export async function fetchAuthenticatedText(url: string): Promise<string> {
  const token = getStoredToken();
  const headers = new Headers();
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  const resp = await fetch(url, { headers });
  if (resp.status === 401) {
    throw new UnauthorizedError();
  }
  if (!resp.ok) {
    throw new Error(`HTTP ${resp.status}`);
  }
  return resp.text();
}

export type SensitiveDatasetKind = 'contacts' | 'sms' | 'call_logs' | 'calendar';

export interface AgentPolicy {
  enabled: boolean;
  allow_operations: boolean;
  allow_sensitive_read: boolean;
  sensitive_kinds: SensitiveDatasetKind[];
  updated_at?: string;
}

export interface AgentConfigResponse {
  binary_path: string;
  executable_path?: string;
  is_ephemeral_binary?: boolean;
  policy: AgentPolicy;
  allowed_sensitive_kinds: SensitiveDatasetKind[];
  mcp_http_url: string;
  mcp_http_json: string;
  mcp_json: string;
  claude_cli_command: string;
  claude_http_cli_command: string;
}

export function getAgentConfig(): Promise<AgentConfigResponse> {
  return requestJSON<AgentConfigResponse>('/api/v1/agent/config');
}

export function updateAgentPolicy(policy: AgentPolicy): Promise<{
  ok: boolean;
  policy: AgentPolicy;
  allowed_sensitive_kinds: SensitiveDatasetKind[];
}> {
  return requestJSON('/api/v1/agent/policy', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(policy),
  });
}
