import React from 'react';
import { useI18n } from '../i18n';
import type { HealthResponse, Snapshot } from '../lib/api';
import { formatBytes, formatPercent } from '../lib/format';
import { EditorialCard } from './EditorialCard';
import { ChevronRightIcon, SparklesIcon } from './Icons';

interface DedupVictoryCardProps {
  snapshot: Snapshot | null;
  health: HealthResponse | null;
}

export const DedupVictoryCard: React.FC<DedupVictoryCardProps> = ({ snapshot, health }) => {
  const { t } = useI18n();

  if (!snapshot) {
    return (
      <EditorialCard stagger={1} className="victory-card">
        <div>
          <div className="kicker">{t('victory.kicker')}</div>
          <h3 className="font-serif-display" style={{ margin: '6px 0 8px', fontSize: 21 }}>
            {t('victory.title')}
          </h3>
          <p className="vault-subtitle">{t('victory.emptyHint')}</p>
          <div className="victory-empty-tags">
            <span className="tag-chip tag-chip-accent">
              <SparklesIcon size={11} />
              <span>{t('victory.emptyTagDedup')}</span>
            </span>
            <span className="tag-chip">{t('victory.emptyTagFiles')}</span>
            <span className="tag-chip">{t('victory.emptyTagPersonal')}</span>
          </div>
        </div>
        <div className="stat-grid">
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
  const ratio =
    stats.total_bytes > 0
      ? Math.max(0, Math.min(1, stats.dedup_saved_bytes / stats.total_bytes))
      : 0;
  const radius = 32;
  const circumference = 2 * Math.PI * radius;
  const dashOffset = circumference * (1 - ratio);

  return (
    <EditorialCard stagger={1} className="victory-card">
      <div>
        <div className="kicker">{t('victory.kicker')}</div>

        <div className="victory-hero-row" style={{ alignItems: 'center', marginBottom: 0 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 16, minWidth: 0 }}>
            <div className="victory-ring-wrap" aria-hidden="true">
              <svg width="80" height="80" viewBox="0 0 80 80" style={{ display: 'block' }}>
                <defs>
                  <linearGradient id="victoryRingGrad" x1="0" y1="0" x2="1" y2="1">
                    <stop offset="0%" stopColor="var(--accent-cobalt)" />
                    <stop offset="52%" stopColor="var(--accent-violet)" />
                    <stop offset="100%" stopColor="var(--accent)" />
                  </linearGradient>
                </defs>
                <circle
                  cx="40"
                  cy="40"
                  r={radius}
                  fill="none"
                  stroke="var(--hairline)"
                  strokeWidth="6"
                />
                <circle
                  cx="40"
                  cy="40"
                  r={radius}
                  fill="none"
                  stroke="url(#victoryRingGrad)"
                  strokeWidth="6"
                  strokeLinecap="round"
                  strokeDasharray={circumference}
                  strokeDashoffset={dashOffset}
                  transform="rotate(-90 40 40)"
                  style={{ transition: 'stroke-dashoffset 640ms cubic-bezier(0.22, 1, 0.36, 1)' }}
                />
              </svg>
              <span className="victory-ring-pct font-mono-num">{dedupRate}</span>
            </div>

            <div style={{ minWidth: 0 }}>
              <div style={{ fontSize: 12, color: 'var(--fg-muted)', fontWeight: 500 }}>
                {t('victory.savedThisRun')}
              </div>
              <div className="victory-big-num font-mono-num" style={{ fontSize: 30, marginTop: 3 }}>
                {formatBytes(stats.dedup_saved_bytes)}
              </div>
              <div style={{ fontSize: 12, color: 'var(--fg-muted)', marginTop: 5 }}>
                {t('victory.guardedFilesSummary', { files: stats.total_files })}
              </div>
            </div>
          </div>
        </div>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div className="stat-grid">
          <div className="stat-cell">
            <div className="stat-label">{t('victory.totalLogical')}</div>
            <div className="stat-value font-mono-num">{formatBytes(stats.total_bytes)}</div>
          </div>
          <div className="stat-cell">
            <div className="stat-label">{t('victory.uploadedBytes')}</div>
            <div className="stat-value font-mono-num">{formatBytes(stats.uploaded_bytes)}</div>
          </div>
        </div>

        <details className="victory-tech-details">
          <summary className="victory-tech-summary">
            <ChevronRightIcon size={12} className="victory-tech-chevron" />
            <span>{t('victory.techDetailsToggle')}</span>
          </summary>
          <div className="stat-grid" style={{ marginTop: 8 }}>
            <div className="stat-cell">
              <div className="stat-label">{t('victory.chunksReused')}</div>
              <div className="stat-value font-mono-num" style={{ fontSize: 13.5 }}>
                {stats.reused_chunks} / {stats.new_chunks} {t('victory.chunksNew')}
              </div>
            </div>
            <div className="stat-cell">
              <div className="stat-label">{t('victory.unchangedFiles')}</div>
              <div className="stat-value font-mono-num" style={{ fontSize: 13.5 }}>
                {stats.unchanged_files} / {stats.total_files}
              </div>
            </div>
          </div>
          <div
            className="font-mono-num"
            style={{
              marginTop: 8,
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
        </details>
      </div>
    </EditorialCard>
  );
};
