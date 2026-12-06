import React, { useState } from 'react';
import { useI18n } from '../i18n';
import {
  restartADBServer,
  runVaultGC,
  UnauthorizedError,
  type ADBDevicesResponse,
  type DrillJobState,
  type GCReport,
  type HealthResponse,
  type Snapshot,
  type StartVaultVerifyReq,
} from '../lib/api';
import { formatBytes, shortHash } from '../lib/format';
import { ADBEnvGuide, formatHostEnvLabel } from './ADBEnvGuide';
import { DrillReportView } from './DrillReportView';
import { EditorialCard } from './EditorialCard';
import { RefreshIcon } from './Icons';
import { LiquidDot } from './LiquidDot';

interface DiagnosticsPanelProps {
  health: HealthResponse | null;
  adbDevices: ADBDevicesResponse | null;
  snapshot: Snapshot | null;
  drillState: DrillJobState;
  backupRunning?: boolean;
  section?: 'all' | 'maintenance' | 'advanced';
  embedded?: boolean;
  onGCComplete?: () => void;
  onRefreshADB?: () => void;
  onStartVaultVerify: (req?: StartVaultVerifyReq) => Promise<void>;
  onCancelDrill: () => Promise<void>;
  onUnauthorized?: () => void;
}

export const DiagnosticsPanel: React.FC<DiagnosticsPanelProps> = ({
  health,
  adbDevices,
  snapshot,
  drillState,
  backupRunning = false,
  section = 'all',
  embedded = false,
  onGCComplete,
  onRefreshADB,
  onStartVaultVerify,
  onCancelDrill,
  onUnauthorized,
}) => {
  const { t } = useI18n();
  const [keepLast, setKeepLast] = useState<number>(0);
  const [runningGC, setRunningGC] = useState(false);
  const [gcReport, setGcReport] = useState<GCReport | null>(null);
  const [gcError, setGcError] = useState<string | null>(null);
  const [verifyScope, setVerifyScope] = useState<'vault' | 'snapshot'>('vault');
  const [startingVerify, setStartingVerify] = useState(false);
  const [verifyError, setVerifyError] = useState<string | null>(null);
  const [restartingADB, setRestartingADB] = useState(false);
  const [adbRestartNotice, setAdbRestartNotice] = useState<string | null>(null);
  const [adbRestartError, setAdbRestartError] = useState<string | null>(null);

  const handleRestartADB = async () => {
    setRestartingADB(true);
    setAdbRestartNotice(null);
    setAdbRestartError(null);
    try {
      await restartADBServer();
      setAdbRestartNotice(t('adbEnv.restartSucceeded'));
      onRefreshADB?.();
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized?.();
      } else {
        setAdbRestartError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setRestartingADB(false);
    }
  };

  const isDrillRunning = drillState.state === 'running';

  const handleRunVerify = async () => {
    setStartingVerify(true);
    setVerifyError(null);
    try {
      await onStartVaultVerify(
        verifyScope === 'snapshot' && snapshot ? { snapshot_id: snapshot.id } : {},
      );
    } catch (err) {
      setVerifyError(err instanceof Error ? err.message : String(err));
    } finally {
      setStartingVerify(false);
    }
  };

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

  const showAdvanced = section === 'all' || section === 'advanced';
  const showMaintenance = section === 'all' || section === 'maintenance';
  const cardClass = embedded ? 'settings-subcard' : '';

  return (
    <div className={embedded ? 'diag-grid diag-grid-embedded' : 'diag-grid'}>
      {showAdvanced && (
        <>
          <EditorialCard stagger={0} tilt={false} className={cardClass}>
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

          <EditorialCard stagger={1} tilt={false} className={cardClass}>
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

          <EditorialCard stagger={2} tilt={false} className={cardClass}>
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
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
            {adbDevices?.available && (
              <button
                type="button"
                className="editorial-btn"
                style={{ padding: '4px 10px', fontSize: 12 }}
                disabled={restartingADB || backupRunning}
                onClick={() => void handleRestartADB()}
              >
                <RefreshIcon size={13} />
                <span>
                  {restartingADB ? t('adbEnv.restartingBtn') : t('adbEnv.restartBtn')}
                </span>
              </button>
            )}
            {onRefreshADB && (
              <button
                type="button"
                className="editorial-btn"
                style={{ padding: '4px 10px', fontSize: 12 }}
                disabled={restartingADB}
                onClick={onRefreshADB}
              >
                <RefreshIcon size={13} />
                <span>{t('adbEnv.redetectBtn')}</span>
              </button>
            )}
          </div>
        </div>
        {adbRestartNotice && (
          <div className="alert-banner alert-ok" style={{ marginBottom: 8 }}>
            <span>{adbRestartNotice}</span>
          </div>
        )}
        {adbRestartError && (
          <div className="alert-banner alert-warn" style={{ marginBottom: 8 }}>
            <span>{adbRestartError}</span>
          </div>
        )}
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
        <EditorialCard stagger={3} tilt={false} className={cardClass}>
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
        </>
      )}

      {showMaintenance && (
        <>
          <EditorialCard stagger={4} tilt={false} className={`${cardClass} diag-maint-card`.trim()}>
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
          <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 'auto', paddingTop: 10 }}>
            <button
              type="button"
              className="editorial-btn editorial-btn-primary"
              style={{ height: 34, padding: '0 16px', fontSize: 12.5 }}
              disabled={runningGC || backupRunning || isDrillRunning}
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

      <EditorialCard stagger={5} tilt={false} className={`${cardClass} diag-maint-card ${embedded ? '' : 'diag-verify-card'}`.trim()}>
        <div className="kicker">{t('diag.verifyTitle')}</div>
        <div className="kv-list">
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.verifyScopeLabel')}</span>
            <select
              className="editorial-btn"
              value={verifyScope === 'snapshot' && snapshot ? 'snapshot' : 'vault'}
              disabled={startingVerify || isDrillRunning || backupRunning || runningGC}
              onChange={(e) => setVerifyScope(e.target.value as 'vault' | 'snapshot')}
              style={{ fontSize: 12, paddingInline: 8 }}
            >
              <option value="vault">{t('diag.verifyScopeVault')}</option>
              {snapshot && (
                <option value="snapshot">
                  {t('diag.verifyScopeSnapshot', { id: shortHash(snapshot.id) })}
                </option>
              )}
            </select>
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, marginTop: 'auto', paddingTop: 10, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 11.5, color: 'var(--fg-subtle)', flex: '1 1 160px' }}>
              {t('diag.verifyHint')}
            </span>
            <button
              type="button"
              className="editorial-btn editorial-btn-primary"
              style={{ height: 34, padding: '0 16px', fontSize: 12.5 }}
              disabled={startingVerify || isDrillRunning || backupRunning || runningGC}
              onClick={() => void handleRunVerify()}
            >
              {isDrillRunning && drillState.mode === 'vault_verify'
                ? t('diag.verifyRunningBtn')
                : t('diag.verifyRunBtn')}
            </button>
          </div>
          {verifyError && (
            <div className="alert-banner alert-err" style={{ marginTop: 6, fontSize: 12 }}>
              <span>{verifyError}</span>
            </div>
          )}
          {drillState.state !== 'idle' && (
            <div style={{ marginTop: 10 }}>
              <DrillReportView
                drillState={drillState}
                compact
                onCancel={onCancelDrill}
                onUnauthorized={onUnauthorized}
              />
            </div>
          )}
          </div>
        </EditorialCard>
        </>
      )}
    </div>
  );
};
