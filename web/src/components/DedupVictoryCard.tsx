import React from 'react';
import { useI18n } from '../i18n';
import type { HealthResponse, Snapshot } from '../lib/api';
import { formatBytes, formatPercent } from '../lib/format';
import { EditorialCard } from './EditorialCard';

interface DedupVictoryCardProps {
  snapshot: Snapshot | null;
  health: HealthResponse | null;
}

export const DedupVictoryCard: React.FC<DedupVictoryCardProps> = ({ snapshot, health }) => {
  const { t } = useI18n();

  if (!snapshot) {
    return (
      <EditorialCard stagger={1}>
        <div className="kicker">{t('victory.kicker')}</div>
        <h3 className="font-serif-display" style={{ margin: '6px 0 10px', fontSize: 20 }}>
          {t('victory.title')}
        </h3>
        <p className="vault-subtitle">{t('victory.emptyHint')}</p>
        <div className="stat-grid" style={{ marginTop: 18 }}>
          <div className="stat-cell">
            <div className="stat-label">{t('victory.snapshotsCount')}</div>
            <div className="stat-value font-mono-num">{health?.snapshots ?? 0}</div>
          </div>
          <div className="stat-cell">
            <div className="stat-label">{t('victory.uniqueVaultChunks')}</div>
            <div className="stat-value font-mono-num">{health?.chunks ?? 0}</div>
          </div>
        </div>
      </EditorialCard>
    );
  }

  const { stats } = snapshot;
  const dedupRate = formatPercent(stats.dedup_saved_bytes, stats.total_bytes);

  return (
    <EditorialCard stagger={1}>
      <div className="kicker">{t('victory.kicker')}</div>
      <div className="victory-hero-row">
        <div>
          <div style={{ fontSize: 13, fontWeight: 600 }}>{t('victory.dedupRate')}</div>
          <div className="victory-big-num font-mono-num">{dedupRate}</div>
        </div>
        <div style={{ textAlign: 'right' }}>
          <div style={{ fontSize: 11, color: 'var(--fg-subtle)' }}>
            {t('victory.savedThisRun')}
          </div>
          <div className="font-mono-num" style={{ fontSize: 18, fontWeight: 600 }}>
            {formatBytes(stats.dedup_saved_bytes)}
          </div>
        </div>
      </div>

      <div className="stat-grid">
        <div className="stat-cell">
          <div className="stat-label">{t('victory.totalLogical')}</div>
          <div className="stat-value font-mono-num">{formatBytes(stats.total_bytes)}</div>
        </div>
        <div className="stat-cell">
          <div className="stat-label">{t('victory.uploadedBytes')}</div>
          <div className="stat-value font-mono-num">{formatBytes(stats.uploaded_bytes)}</div>
        </div>
        <div className="stat-cell">
          <div className="stat-label">{t('victory.chunksReused')}</div>
          <div className="stat-value font-mono-num">
            {stats.reused_chunks} / {stats.new_chunks} {t('victory.chunksNew')}
          </div>
        </div>
        <div className="stat-cell">
          <div className="stat-label">{t('victory.unchangedFiles')}</div>
          <div className="stat-value font-mono-num">
            {stats.unchanged_files} / {stats.total_files}
          </div>
        </div>
      </div>

      <div
        className="font-mono-num"
        style={{
          marginTop: 12,
          display: 'flex',
          justifyContent: 'space-between',
          fontSize: 11.5,
          color: 'var(--fg-subtle)',
        }}
      >
        <span>
          {t('victory.uniqueVaultChunks')}: {health?.chunks ?? 0}
        </span>
        <span>
          {t('victory.duration')}: {stats.duration_ms} ms
        </span>
      </div>
    </EditorialCard>
  );
};
