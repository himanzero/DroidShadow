import React from 'react';
import { useI18n } from '../i18n';
import type { Snapshot } from '../lib/api';
import { formatBytes, formatDateTime } from '../lib/format';
import { EditorialCard } from './EditorialCard';

interface SnapshotTimelineProps {
  snapshots: Snapshot[];
  selectedId: string | null;
  onSelect: (id: string) => void;
}

export const SnapshotTimeline: React.FC<SnapshotTimelineProps> = ({
  snapshots,
  selectedId,
  onSelect,
}) => {
  const { t, locale } = useI18n();

  const sourceLabel = (src: string) => {
    if (src === 'adb') {
      return t('timeline.sourceAdb');
    }
    if (src === 'local-dir') {
      return t('timeline.sourceDir');
    }
    return t('timeline.sourceProtocol');
  };

  return (
    <EditorialCard stagger={2} tilt={false}>
      <div
        style={{
          display: 'flex',
          alignItems: 'baseline',
          justifyContent: 'space-between',
          gap: 12,
          marginBottom: 12,
          flexWrap: 'wrap',
        }}
      >
        <div>
          <span className="kicker">{t('timeline.kicker')}</span>
          <h3 className="font-serif-display" style={{ margin: '4px 0 0', fontSize: 19 }}>
            {t('timeline.title')}
          </h3>
        </div>
        <span className="font-mono-num" style={{ fontSize: 12, color: 'var(--fg-subtle)' }}>
          {snapshots.length}
        </span>
      </div>

      {snapshots.length === 0 ? (
        <p className="vault-subtitle">{t('timeline.empty')}</p>
      ) : (
        <div className="timeline-strip" role="listbox" aria-label={t('timeline.title')}>
          {snapshots.map((snap, idx) => {
            const isSelected = snap.id === selectedId;
            return (
              <button
                key={snap.id}
                type="button"
                role="option"
                aria-selected={isSelected}
                data-selected={isSelected ? 'true' : 'false'}
                className="timeline-card"
                onClick={() => onSelect(snap.id)}
              >
                <div
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 8,
                    marginBottom: 6,
                  }}
                >
                  <span className="tag-chip">{sourceLabel(snap.source)}</span>
                  {idx === 0 && (
                    <span className="tag-chip tag-chip-accent">{t('timeline.latestBadge')}</span>
                  )}
                </div>
                <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 4 }}>
                  {formatDateTime(snap.created_at, locale)}
                </div>
                <div
                  className="font-mono-num"
                  style={{ fontSize: 11.5, color: 'var(--fg-muted)' }}
                >
                  {t('timeline.filesCount', { count: snap.stats.total_files })} ·{' '}
                  {formatBytes(snap.stats.total_bytes)}
                </div>
              </button>
            );
          })}
        </div>
      )}
    </EditorialCard>
  );
};
