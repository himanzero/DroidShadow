export interface ChunkerConfig {
  min_size: number;
  avg_size: number;
  max_size: number;
}

export interface HealthResponse {
  status: string;
  version?: string;
  repo_id: string;
  snapshots: number;
  chunks: number;
  chunker?: ChunkerConfig;
  cipher?: string;
  kdf?: string;
  hash_algorithm?: string;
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

export interface Snapshot {
  id: string;
  parent_id?: string;
  device_id: string;
  device_model?: string;
  source: string;
  created_at: string;
  files: FileEntry[];
  structured?: Record<string, BlobRef>;
  stats: SnapshotStats;
  tags?: string[];
}

export interface ADBDeviceView {
  serial: string;
  state: string;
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
  devices: ADBDeviceView[];
}

export interface ADBBackupState {
  state: 'idle' | 'running' | 'succeeded' | 'failed';
  serial?: string;
  remote_root?: string;
  phase?: string;
  current: number;
  total: number;
  path?: string;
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

export class UnauthorizedError extends Error {
  constructor(message = 'Unauthorized') {
    super(message);
    this.name = 'UnauthorizedError';
  }
}

const TOKEN_STORAGE_KEY = 'driodshadow.token';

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
    try {
      const body = (await resp.json()) as { error?: string };
      if (body.error) {
        errMsg = body.error;
      }
    } catch {
      // Keep default message.
    }
    throw new Error(errMsg);
  }
  return (await resp.json()) as T;
}

export async function fetchHealth(): Promise<HealthResponse> {
  return requestJSON<HealthResponse>('/api/v1/health');
}

export async function fetchSnapshots(): Promise<Snapshot[]> {
  const data = await requestJSON<{ snapshots: Snapshot[] | null }>('/api/v1/snapshots');
  return data.snapshots ?? [];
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

export async function startADBBackup(serial?: string): Promise<ADBBackupState> {
  return requestJSON<ADBBackupState>('/api/v1/adb/backup', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(serial ? { serial } : {}),
  });
}

export async function fetchADBBackupStatus(): Promise<ADBBackupState> {
  return requestJSON<ADBBackupState>('/api/v1/adb/backup/status');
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
