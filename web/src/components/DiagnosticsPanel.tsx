import React, { useState } from 'react';
import { useI18n } from '../i18n';
import {
  runVaultGC,
  type ADBDevicesResponse,
  type GCReport,
  type HealthResponse,
  type Snapshot,
} from '../lib/api';
import { formatBytes, shortHash } from '../lib/format';
import { ADBEnvGuide, formatHostEnvLabel } from './ADBEnvGuide';
import { EditorialCard } from './EditorialCard';
import { RefreshIcon } from './Icons';
import { LiquidDot } from './LiquidDot';

interface DiagnosticsPanelProps {
  health: HealthResponse | null;
  adbDevices: ADBDevicesResponse | null;
  snapshot: Snapshot | null;
  backupRunning?: boolean;
  onGCComplete?: () => void;
  onRefreshADB?: () => void;
}

export const DiagnosticsPanel: React.FC<DiagnosticsPanelProps> = ({
  health,
  adbDevices,
  snapshot,
  backupRunning = false,
  onGCComplete,
  onRefreshADB,
}) => {
  const { t } = useI18n();
  const [keepLast, setKeepLast] = useState<number>(0);
  const [runningGC, setRunningGC] = useState(false);
  const [gcReport, setGcReport] = useState<GCReport | null>(null);
  const [gcError, setGcError] = useState<string | null>(null);

  const handleRunGC = async () => {
    setRunningGC(true);
    setGcError(null);
    try {
      const rep = await runVaultGC({ keep_last: keepLast });
      setGcReport(rep);
      onGCComplete?.();
    } catch (err) {
      setGcError(err instanceof Error ? err.message : String(err));
    } finally {
      setRunningGC(false);
    }
  };

  return (
    <div className="diag-grid">
      <EditorialCard stagger={0} tilt={false}>
        <div className="kicker">{t('diag.vaultTitle')}</div>
        <div className="kv-list">
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.repoId')}</span>
            <span className="font-mono-num">{shortHash(health?.repo_id ?? '—')}</span>
          </div>
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.cipher')}</span>
            <span className="font-mono-num">{health?.cipher ?? 'aes-256-gcm'}</span>
          </div>
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.kdf')}</span>
            <span className="font-mono-num">{health?.kdf ?? 'argon2id'}</span>
          </div>
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.hash')}</span>
            <span className="font-mono-num">{health?.hash_algorithm ?? 'blake3'}</span>
          </div>
        </div>
      </EditorialCard>

      <EditorialCard stagger={1} tilt={false}>
        <div className="kicker">{t('diag.chunkerTitle')}</div>
        <div className="kv-list">
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.minChunk')}</span>
            <span className="font-mono-num">
              {health?.chunker ? formatBytes(health.chunker.min_size) : '—'}
            </span>
          </div>
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.avgChunk')}</span>
            <span className="font-mono-num">
              {health?.chunker ? formatBytes(health.chunker.avg_size) : '—'}
            </span>
          </div>
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.maxChunk')}</span>
            <span className="font-mono-num">
              {health?.chunker ? formatBytes(health.chunker.max_size) : '—'}
            </span>
          </div>
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('victory.uniqueVaultChunks')}</span>
            <span className="font-mono-num">{health?.chunks ?? 0}</span>
          </div>
        </div>
      </EditorialCard>

      <EditorialCard stagger={2} tilt={false}>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 8,
            marginBottom: 8,
          }}
        >
          <div className="kicker" style={{ marginBottom: 0 }}>{t('diag.adbTitle')}</div>
          {onRefreshADB && (
            <button
              type="button"
              className="editorial-btn"
              style={{ padding: '4px 10px', fontSize: 12 }}
              onClick={onRefreshADB}
            >
              <RefreshIcon size={13} />
              <span>{t('adbEnv.redetectBtn')}</span>
            </button>
          )}
        </div>
        <div className="kv-list">
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.hostEnv')}</span>
            <span className="font-mono-num">{formatHostEnvLabel(adbDevices)}</span>
          </div>
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.adbAvailable')}</span>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <LiquidDot tone={adbDevices?.available ? 'protected' : 'idle'} />
              <span>{adbDevices?.available ? t('diag.yes') : t('diag.no')}</span>
            </span>
          </div>
          {adbDevices?.adb_path && (
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('diag.adbPath')}</span>
              <span
                className="font-mono-num"
                style={{ fontSize: 12, maxWidth: '65%', overflow: 'hidden', textOverflow: 'ellipsis' }}
                title={adbDevices.adb_path}
              >
                {adbDevices.adb_path}
              </span>
            </div>
          )}
          {(adbDevices?.devices ?? []).map((d) => (
            <div className="kv-row" key={d.serial}>
              <span className="font-mono-num">{d.serial}</span>
              <span className="tag-chip">
                {d.market_name || d.model || d.state} ({d.state})
              </span>
            </div>
          ))}
          {(!adbDevices || adbDevices.devices.length === 0) && (
            <div className="kv-row">
              <span style={{ color: 'var(--fg-subtle)' }}>
                {adbDevices?.available ? t('stage.noUsbDevice') : t('diag.adbMissing')}
              </span>
            </div>
          )}
        </div>
        {adbDevices !== null && !adbDevices.available && (
          <ADBEnvGuide adbDevices={adbDevices} onRedetect={onRefreshADB} compact />
        )}
      </EditorialCard>

      {snapshot && (
        <EditorialCard stagger={3} tilt={false}>
          <div className="kicker">{t('diag.snapshotTitle')}</div>
          <div className="kv-list">
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('diag.snapshotId')}</span>
              <span className="font-mono-num">{snapshot.id}</span>
            </div>
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('diag.parentId')}</span>
              <span className="font-mono-num">{snapshot.parent_id || t('diag.none')}</span>
            </div>
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('victory.changedFiles')}</span>
              <span className="font-mono-num">{snapshot.stats.changed_files}</span>
            </div>
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('diag.storedBytes')}</span>
              <span className="font-mono-num">{formatBytes(snapshot.stats.stored_bytes)}</span>
            </div>
          </div>
        </EditorialCard>
      )}

      <EditorialCard stagger={4} tilt={false}>
        <div className="kicker">{t('diag.gcTitle')}</div>
        <div className="kv-list">
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.gcKeepLabel')}</span>
            <select
              className="editorial-btn"
              value={keepLast}
              disabled={runningGC || backupRunning}
              onChange={(e) => setKeepLast(Number(e.target.value))}
              style={{ fontSize: 12, paddingInline: 8 }}
            >
              <option value={0}>{t('diag.gcKeepAll')}</option>
              <option value={3}>{t('diag.gcKeepN', { n: 3 })}</option>
              <option value={5}>{t('diag.gcKeepN', { n: 5 })}</option>
              <option value={10}>{t('diag.gcKeepN', { n: 10 })}</option>
            </select>
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 6 }}>
            <button
              type="button"
              className="editorial-btn editorial-btn-primary"
              disabled={runningGC || backupRunning}
              onClick={() => void handleRunGC()}
            >
              {runningGC ? t('diag.gcRunningBtn') : t('diag.gcRunBtn')}
            </button>
          </div>
          {gcReport && (
            <div className="alert-banner alert-ok" style={{ marginTop: 6, fontSize: 12 }}>
              <span>
                {t('diag.gcResult', {
                  bytes: formatBytes(gcReport.reclaimed_bytes),
                  chunks: gcReport.removed_chunks,
                  packs: gcReport.removed_packs,
                  compacted: gcReport.compacted_packs,
                })}
              </span>
            </div>
          )}
          {gcError && (
            <div className="alert-banner alert-err" style={{ marginTop: 6, fontSize: 12 }}>
              <span>{gcError}</span>
            </div>
          )}
        </div>
      </EditorialCard>
    </div>
  );
};
