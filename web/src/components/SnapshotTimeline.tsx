import React, { useState } from 'react';
import { useI18n } from '../i18n';
import type { Snapshot } from '../lib/api';
import { formatBytes, formatDateTime } from '../lib/format';
import { EditorialCard } from './EditorialCard';

interface SnapshotTimelineProps {
  snapshots: Snapshot[];
  selectedId: string | null;
  onSelect: (id: string) => void;
  onDelete?: (id: string) => void;
  disabled?: boolean;
}

export const SnapshotTimeline: React.FC<SnapshotTimelineProps> = ({
  snapshots,
  selectedId,
  onSelect,
  onDelete,
  disabled = false,
}) => {
  const { t, locale } = useI18n();
  const [confirmId, setConfirmId] = useState<string | null>(null);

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
            const isConfirming = confirmId === snap.id;
            return (
              <div
                key={snap.id}
                role="option"
                tabIndex={0}
                aria-selected={isSelected}
                data-selected={isSelected ? 'true' : 'false'}
                className="timeline-card"
                onClick={() => onSelect(snap.id)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    onSelect(snap.id);
                  }
                }}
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
                  <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                    {idx === 0 && (
                      <span className="tag-chip tag-chip-accent">{t('timeline.latestBadge')}</span>
                    )}
                    {onDelete && (
                      <button
                        type="button"
                        className="file-action-btn"
                        disabled={disabled}
                        title={t('timeline.deleteBtn')}
                        aria-label={t('timeline.deleteBtn')}
                        style={{
                          padding: '2px 6px',
                          fontSize: 11,
                          color: isConfirming ? 'var(--danger, #e11d48)' : 'var(--fg-subtle)',
                          borderColor: isConfirming ? 'var(--danger, #e11d48)' : undefined,
                        }}
                        onClick={(e) => {
                          e.stopPropagation();
                          if (isConfirming) {
                            setConfirmId(null);
                            onDelete(snap.id);
                          } else {
                            setConfirmId(snap.id);
                            window.setTimeout(
                              () => setConfirmId((prev) => (prev === snap.id ? null : prev)),
                              3000,
                            );
                          }
                        }}
                      >
                        {isConfirming ? t('timeline.deleteConfirm') : '×'}
                      </button>
                    )}
                  </div>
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
              </div>
            );
          })}
        </div>
      )}
    </EditorialCard>
  );
};
