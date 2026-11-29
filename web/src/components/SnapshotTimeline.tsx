import React, { useState } from 'react';
import { useI18n } from '../i18n';
import type { Snapshot } from '../lib/api';
import { formatBytes, formatDateTime } from '../lib/format';
import { EditorialCard } from './EditorialCard';
import { ShieldVaultIcon, SmartphoneIcon } from './Icons';

function formatCompactDeviceId(id: string): string {
  if (id.length <= 12) {
    return id;
  }
  return `${id.slice(0, 4)}…${id.slice(-6)}`;
}

interface SnapshotTimelineProps {
  snapshots: Snapshot[];
  selectedId: string | null;
  onSelect: (id: string) => void;
  onDelete?: (id: string) => void;
  onDrillSnapshot?: (snapshot: Snapshot) => void;
  drillRunning?: boolean;
  disabled?: boolean;
}

export const SnapshotTimeline: React.FC<SnapshotTimelineProps> = ({
  snapshots,
  selectedId,
  onSelect,
  onDelete,
  onDrillSnapshot,
  drillRunning = false,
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
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          {onDrillSnapshot && snapshots.length > 0 && (() => {
            const activeSnap = snapshots.find((s) => s.id === selectedId) ?? snapshots[0];
            return (
              <button
                type="button"
                className="editorial-btn"
                style={{ padding: '5px 11px', fontSize: 12 }}
                disabled={disabled || drillRunning || !activeSnap}
                onClick={() => activeSnap && onDrillSnapshot(activeSnap)}
              >
                <ShieldVaultIcon size={14} />
                <span>{t('timeline.dryRunBtn')}</span>
              </button>
            );
          })()}
          <span className="font-mono-num" style={{ fontSize: 12, color: 'var(--fg-subtle)' }}>
            {snapshots.length}
          </span>
        </div>
      </div>

      {snapshots.length === 0 ? (
        <p className="vault-subtitle">{t('timeline.empty')}</p>
      ) : (
        <div className="timeline-strip" role="listbox" aria-label={t('timeline.title')}>
          {(() => {
            const latestCompleteId =
              snapshots.find((s) => !s.incomplete)?.id ?? null;
            return snapshots.map((snap) => {
              const isSelected = snap.id === selectedId;
              const isConfirming = confirmId === snap.id;
              const isIncomplete = Boolean(snap.incomplete);
              const deviceModel = snap.device_model?.trim() || '';
              const deviceId = snap.device_id?.trim() || '';
              const primaryDeviceLabel = deviceModel || deviceId || t('timeline.unknownDevice');
              const showCompactId = Boolean(deviceModel && deviceId && deviceModel !== deviceId);
              const isIdOnly = !deviceModel && Boolean(deviceId);
              const deviceFullLabel = showCompactId
                ? `${deviceModel} · ${deviceId}`
                : primaryDeviceLabel;
              const deviceTooltip = t('timeline.deviceTooltip', { device: deviceFullLabel });
              const cardTooltip = snap.interrupt_reason
                ? `${deviceTooltip} — ${snap.interrupt_reason}`
                : deviceTooltip;
              return (
                <div
                  key={snap.id}
                  role="option"
                  tabIndex={0}
                  aria-selected={isSelected}
                  data-selected={isSelected ? 'true' : 'false'}
                  className={`timeline-card${isIncomplete ? ' timeline-card-incomplete' : ''}`}
                  title={cardTooltip}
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
                      {isIncomplete && (
                        <span className="tag-chip tag-chip-warn">
                          {t('timeline.interruptedBadge')}
                        </span>
                      )}
                      {snap.id === latestCompleteId && (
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
                <div className="timeline-device-row" title={deviceTooltip}>
                  <SmartphoneIcon size={12} className="timeline-device-icon" />
                  <span className={`timeline-device-name${isIdOnly ? ' font-mono-num' : ''}`}>
                    {primaryDeviceLabel}
                  </span>
                  {showCompactId && (
                    <span className="timeline-device-id font-mono-num">
                      {formatCompactDeviceId(deviceId)}
                    </span>
                  )}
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
          });
          })()}
        </div>
      )}
    </EditorialCard>
  );
};
