import React from 'react';
import { useI18n } from '../i18n';
import type { ADBDevicesResponse, HealthResponse, Snapshot } from '../lib/api';
import { formatBytes, shortHash } from '../lib/format';
import { EditorialCard } from './EditorialCard';
import { LiquidDot } from './LiquidDot';

interface DiagnosticsPanelProps {
  health: HealthResponse | null;
  adbDevices: ADBDevicesResponse | null;
  snapshot: Snapshot | null;
}

export const DiagnosticsPanel: React.FC<DiagnosticsPanelProps> = ({
  health,
  adbDevices,
  snapshot,
}) => {
  const { t } = useI18n();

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
        <div className="kicker">{t('diag.adbTitle')}</div>
        <div className="kv-list">
          <div className="kv-row">
            <span style={{ color: 'var(--fg-muted)' }}>{t('diag.adbAvailable')}</span>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <LiquidDot tone={adbDevices?.available ? 'protected' : 'idle'} />
              <span>{adbDevices?.available ? t('diag.yes') : t('diag.no')}</span>
            </span>
          </div>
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
    </div>
  );
};
