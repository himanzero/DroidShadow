import React, { useEffect, useMemo, useState } from 'react';
import { useI18n } from '../i18n';
import {
  fetchDrillPreview,
  UnauthorizedError,
  type DrillJobState,
  type DrillPreviewResponse,
} from '../lib/api';
import { downloadTextFile } from '../lib/contactsExport';
import { formatBytes, formatDateTime, shortHash } from '../lib/format';
import { DownloadIcon, RefreshIcon, ShieldVaultIcon } from './Icons';
import { LiquidDot } from './LiquidDot';

export interface DrillReportViewProps {
  drillState: DrillJobState;
  compact?: boolean;
  onCancel?: () => Promise<void>;
  onProceedToRestore?: () => void;
  onUnauthorized?: () => void;
}

export const DrillReportView: React.FC<DrillReportViewProps> = ({
  drillState,
  compact = false,
  onCancel,
  onProceedToRestore,
  onUnauthorized,
}) => {
  const { t, locale } = useI18n();
  const [canceling, setCanceling] = useState(false);
  const [activePreviewTab, setActivePreviewTab] = useState<string>('report');
  const [previewData, setPreviewData] = useState<DrillPreviewResponse | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [showIssues, setShowIssues] = useState(false);
  const [showConflicts, setShowConflicts] = useState(false);

  const previewTabs = useMemo(() => {
    const tabs: string[] = [];
    if (drillState.has_report) {
      tabs.push('report');
    }
    for (const m of drillState.structured ?? []) {
      tabs.push(m.kind);
    }
    return tabs;
  }, [drillState.has_report, drillState.structured]);

  useEffect(() => {
    if (previewTabs.length === 0) {
      setPreviewData(null);
      return;
    }
    if (!previewTabs.includes(activePreviewTab)) {
      setActivePreviewTab(previewTabs[0]);
    }
  }, [previewTabs, activePreviewTab]);

  const loadPreview = async (kind: string, seed?: number) => {
    setPreviewLoading(true);
    setPreviewError(null);
    try {
      const res = await fetchDrillPreview(kind, {
        snapshotId: drillState.snapshot_id,
        seed,
      });
      setPreviewData(res);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized?.();
      } else {
        setPreviewError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setPreviewLoading(false);
    }
  };

  useEffect(() => {
    if (drillState.state === 'running' || drillState.state === 'idle') {
      return;
    }
    if (!previewTabs.includes(activePreviewTab)) {
      return;
    }
    void loadPreview(activePreviewTab);
  }, [drillState.state, drillState.finished_at, activePreviewTab]);

  if (drillState.state === 'idle') {
    return null;
  }

  const isRunning = drillState.state === 'running';
  const total = drillState.total ?? 0;
  const current = drillState.current ?? 0;
  const pct = total > 0 ? Math.min(100, Math.round((current / total) * 100)) : 0;

  const verify = drillState.verify;
  const structured = drillState.structured ?? [];
  const targetDiff = drillState.target_diff;

  const phaseLabel = (() => {
    switch (drillState.phase) {
      case 'verifying_chunks':
        return t('drill.phaseChunks');
      case 'verifying_structured':
        return t('drill.phaseStructured');
      case 'diffing_target':
        return t('drill.phaseDiff');
      default:
        return t('drill.phaseRunning');
    }
  })();

  const handleDownloadSanitizedReport = async () => {
    try {
      const rep =
        previewData?.kind === 'report'
          ? previewData
          : await fetchDrillPreview('report', { snapshotId: drillState.snapshot_id });
      const shortId = drillState.snapshot_id ? shortHash(drillState.snapshot_id) : 'vault';
      downloadTextFile(`DRILL_REPORT-${shortId}.md`, rep.markdown, 'text/markdown;charset=utf-8');
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized?.();
      } else {
        setPreviewError(err instanceof Error ? err.message : String(err));
      }
    }
  };

  const handleCancel = async () => {
    if (!onCancel) return;
    setCanceling(true);
    try {
      await onCancel();
    } finally {
      setCanceling(false);
    }
  };

  const verifyPassed = verify ? verify.status === 'passed' : true;
  const allStructuredOk = structured.every((m) => m.status !== 'failed');
  const overallPassed = drillState.state === 'succeeded' && verifyPassed && allStructuredOk;

  const completionMeta = useMemo(() => {
    if (!drillState.finished_at) return '';
    const fin = formatDateTime(drillState.finished_at, locale);
    if (!drillState.started_at) {
      return t('drill.completedAt', { time: fin, duration: '—' });
    }
    const ms = Math.max(
      0,
      new Date(drillState.finished_at).getTime() - new Date(drillState.started_at).getTime(),
    );
    const dur = ms >= 1000 ? `${(ms / 1000).toFixed(2)}s` : `${ms}ms`;
    return t('drill.completedAt', { time: fin, duration: dur });
  }, [drillState.finished_at, drillState.started_at, locale, t]);

  return (
    <div className="drill-container">
      <div className="drill-zero-badge">
        <ShieldVaultIcon size={14} />
        <span>{t('drill.zeroDiskBadge')}</span>
      </div>

      {isRunning && (
        <div className="drill-card">
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 10,
              fontSize: 12.5,
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontWeight: 600 }}>
              <LiquidDot tone="active" pulse />
              <span>{phaseLabel}</span>
            </span>
            <span className="font-mono-num" style={{ color: 'var(--fg-muted)' }}>
              {total > 0 ? `${current}/${total} (${pct}%)` : '…'}
            </span>
          </div>
          <div className="usb-progress-track">
            {total > 0 ? (
              <div className="usb-progress-fill" style={{ width: `${pct}%` }} />
            ) : (
              <div className="usb-progress-indeterminate" />
            )}
          </div>
          {drillState.path && (
            <div
              className="font-mono-num"
              style={{
                fontSize: 11.5,
                color: 'var(--fg-subtle)',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {drillState.path}
            </div>
          )}
          {onCancel && (
            <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
              <button
                type="button"
                className="editorial-btn"
                style={{ borderColor: 'var(--danger)', color: 'var(--danger)', padding: '5px 10px', fontSize: 12 }}
                disabled={canceling}
                onClick={() => void handleCancel()}
              >
                {t('drill.cancelBtn')}
              </button>
            </div>
          )}
        </div>
      )}

      {!isRunning && drillState.state === 'failed' && (
        <div className="alert-banner alert-err">{drillState.error || t('drill.failedGeneric')}</div>
      )}

      {!isRunning && drillState.state === 'canceled' && (
        <div className="alert-banner alert-warn">{t('drill.canceledSummary')}</div>
      )}

      {!isRunning && drillState.state === 'succeeded' && (
        <div className={`alert-banner ${overallPassed ? 'alert-ok' : 'alert-err'}`} style={{ justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
          <span>{overallPassed ? t('drill.passedBanner') : t('drill.issuesDetectedBanner')}</span>
          {completionMeta && (
            <span className="font-mono-num" style={{ fontSize: 11.5, opacity: 0.85 }}>
              {completionMeta}
            </span>
          )}
        </div>
      )}

      {!isRunning && (verify || structured.length > 0 || targetDiff) && (
        <div className={compact ? 'drill-metrics-grid drill-metrics-compact' : 'drill-metrics-grid'}>
          {verify && (
            <div className="drill-card">
              <div className="kicker" style={{ marginBottom: 4 }}>{t('drill.verifyCardTitle')}</div>
              <div className="kv-list">
                <div className="kv-row">
                  <span style={{ color: 'var(--fg-muted)' }}>{t('drill.snapshotsLabel')}</span>
                  <span className="font-mono-num">
                    {verify.snapshots_checked} ({t('drill.failedCount', { count: verify.snapshots_failed })})
                  </span>
                </div>
                <div className="kv-row">
                  <span style={{ color: 'var(--fg-muted)' }}>{t('drill.chunksLabel')}</span>
                  <span className="font-mono-num">
                    {verify.unique_chunks_checked} ({t('drill.failedCount', { count: verify.unique_chunks_failed })})
                  </span>
                </div>
                <div className="kv-row">
                  <span style={{ color: 'var(--fg-muted)' }}>{t('drill.filesLabel')}</span>
                  <span className="font-mono-num">
                    {verify.files_checked} ({t('drill.failedCount', { count: verify.files_failed })})
                  </span>
                </div>
                <div className="kv-row">
                  <span style={{ color: 'var(--fg-muted)' }}>{t('drill.verifiedBytesLabel')}</span>
                  <span className="font-mono-num">
                    {formatBytes(verify.verified_bytes)} · {verify.duration_ms} ms
                  </span>
                </div>
              </div>
              {(verify.issues?.length ?? 0) > 0 && (
                <div>
                  <button
                    type="button"
                    className="tag-chip tag-chip-btn"
                    onClick={() => setShowIssues((v) => !v)}
                  >
                    {showIssues ? t('drill.hideIssues') : t('drill.showIssues', { count: verify.issues!.length })}
                  </button>
                  {showIssues && (
                    <div className="warnings-list" style={{ maxHeight: 140, marginTop: 8 }}>
                      {verify.issues!.map((iss, idx) => (
                        <div key={`${idx}:${iss.message}`} className="warning-row">
                          <span className="warning-idx font-mono-num">[{iss.scope}]</span>
                          <span className="warning-text font-mono-num">
                            {iss.path ? `${iss.path}: ` : ''}
                            {iss.message}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}

          {structured.length > 0 && (
            <div className="drill-card">
              <div className="kicker" style={{ marginBottom: 4 }}>{t('drill.structuredCardTitle')}</div>
              <div className="drill-structured-list">
                {structured.map((m) => (
                  <div key={m.kind} className="drill-structured-row">
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                      <LiquidDot
                        tone={
                          m.status === 'passed'
                            ? 'protected'
                            : m.status === 'warning'
                              ? 'active'
                              : 'warning'
                        }
                      />
                      <span className="font-mono-num" style={{ fontWeight: 600, fontSize: 12 }}>
                        {m.kind}.md
                      </span>
                    </div>
                    <div className="font-mono-num" style={{ fontSize: 11.5, color: 'var(--fg-muted)', textAlign: 'right' }}>
                      <span>{t('drill.recordsCount', { count: m.record_count })}</span>
                      {' · '}
                      <span>{formatBytes(m.markdown_bytes)}</span>
                      {m.earliest_time && m.latest_time && (
                        <div style={{ fontSize: 10.5, color: 'var(--fg-subtle)' }}>
                          {formatDateTime(m.earliest_time, locale).split(',')[0]} ~{' '}
                          {formatDateTime(m.latest_time, locale).split(',')[0]}
                        </div>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          {targetDiff && (
            <div className="drill-card">
              <div className="kicker" style={{ marginBottom: 4 }}>{t('drill.targetDiffCardTitle')}</div>
              <div className="kv-list">
                <div className="kv-row">
                  <span style={{ color: 'var(--fg-muted)' }}>{t('drill.diffDestination')}</span>
                  <span className="font-mono-num" style={{ fontSize: 11.5 }}>{targetDiff.destination}</span>
                </div>
                <div className="kv-row">
                  <span style={{ color: 'var(--fg-muted)' }}>{t('drill.diffToCreate')}</span>
                  <span className="font-mono-num">
                    {targetDiff.to_create_files} ({formatBytes(targetDiff.to_create_bytes)})
                  </span>
                </div>
                <div className="kv-row">
                  <span style={{ color: 'var(--fg-muted)' }}>{t('drill.diffIdentical')}</span>
                  <span className="font-mono-num">{targetDiff.identical_files}</span>
                </div>
                <div className="kv-row">
                  <span style={{ color: 'var(--fg-muted)' }}>{t('drill.diffConflicts')}</span>
                  <span className="font-mono-num">
                    {targetDiff.conflict_files} (
                    {targetDiff.conflict === 'skip'
                      ? t('drill.diffWillSkip', { count: targetDiff.will_skip_files })
                      : t('drill.diffWillOverwrite', { count: targetDiff.will_overwrite_files })}
                    )
                  </span>
                </div>
                {targetDiff.available_bytes >= 0 && (
                  <div className="kv-row">
                    <span style={{ color: 'var(--fg-muted)' }}>{t('drill.diffSpace')}</span>
                    <span
                      className="font-mono-num"
                      style={{
                        color: targetDiff.space_sufficient === false ? 'var(--danger)' : 'var(--emerald)',
                      }}
                    >
                      {formatBytes(targetDiff.estimated_write_bytes)} / {formatBytes(targetDiff.available_bytes)}
                    </span>
                  </div>
                )}
              </div>
              {targetDiff.space_sufficient === false && (
                <div className="alert-banner alert-err" style={{ fontSize: 11.5 }}>
                  {t('drill.diffLowSpace')}
                </div>
              )}
              {(targetDiff.sample_conflicts?.length ?? 0) > 0 && (
                <div>
                  <button
                    type="button"
                    className="tag-chip tag-chip-btn"
                    onClick={() => setShowConflicts((v) => !v)}
                  >
                    {showConflicts
                      ? t('drill.hideConflicts')
                      : t('drill.showConflicts', { count: targetDiff.sample_conflicts!.length })}
                  </button>
                  {showConflicts && (
                    <div className="warnings-list" style={{ maxHeight: 130, marginTop: 8 }}>
                      {targetDiff.sample_conflicts!.map((p) => (
                        <div key={p} className="warning-row">
                          <span className="warning-text font-mono-num">{p}</span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </div>
      )}

      {!isRunning && previewTabs.length > 0 && (
        <div className="drill-card">
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 8,
              flexWrap: 'wrap',
            }}
          >
            <div className="kicker" style={{ marginBottom: 0 }}>{t('drill.previewTitle')}</div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              {activePreviewTab !== 'report' && (
                <button
                  type="button"
                  className="editorial-btn"
                  style={{ padding: '4px 10px', fontSize: 12 }}
                  disabled={previewLoading}
                  onClick={() =>
                    void loadPreview(activePreviewTab, Math.floor(Math.random() * 1_000_000_000) + 1)
                  }
                >
                  <RefreshIcon size={13} />
                  <span>{t('drill.resampleBtn')}</span>
                </button>
              )}
              {drillState.has_report && (
                <button
                  type="button"
                  className="editorial-btn"
                  style={{ padding: '4px 10px', fontSize: 12 }}
                  onClick={() => void handleDownloadSanitizedReport()}
                >
                  <DownloadIcon size={13} />
                  <span>{t('drill.downloadReportBtn')}</span>
                </button>
              )}
            </div>
          </div>

          <div className="tab-bar" role="tablist" style={{ flexWrap: 'wrap' }}>
            {previewTabs.map((tab) => (
              <button
                key={tab}
                type="button"
                role="tab"
                aria-selected={activePreviewTab === tab}
                className="tab-btn"
                style={{ padding: '5px 10px', fontSize: 12 }}
                onClick={() => setActivePreviewTab(tab)}
              >
                <span className="font-mono-num">
                  {tab === 'report' ? 'DRILL_REPORT.md' : `${tab}.md`}
                </span>
              </button>
            ))}
          </div>

          <span style={{ fontSize: 11.5, color: 'var(--fg-subtle)' }}>
            {activePreviewTab === 'report'
              ? t('drill.reportSanitizedHint')
              : t('drill.sampleMemoryHint')}
          </span>

          {previewLoading && (
            <div style={{ fontSize: 12, color: 'var(--fg-muted)', padding: '8px 0' }}>
              {t('drill.loadingPreview')}
            </div>
          )}
          {previewError && <div className="alert-banner alert-err">{previewError}</div>}
          {!previewLoading && !previewError && previewData && (
            <pre className="drill-md-preview font-mono-num">{previewData.markdown}</pre>
          )}
        </div>
      )}

      {!isRunning && overallPassed && onProceedToRestore && (
        <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
          <button
            type="button"
            className="editorial-btn editorial-btn-primary"
            onClick={onProceedToRestore}
          >
            {t('drill.proceedRestoreBtn')}
          </button>
        </div>
      )}
    </div>
  );
};
