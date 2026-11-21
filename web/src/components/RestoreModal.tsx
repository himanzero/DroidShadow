import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import {
  type ADBDevicesResponse,
  type RestoreJobState,
  type Snapshot,
  type StartRestoreReq,
} from '../lib/api';
import { formatBytes, shortHash } from '../lib/format';
import { CloseIcon, FolderIcon, SmartphoneIcon } from './Icons';

export interface RestoreModalProps {
  open: boolean;
  snapshot: Snapshot | null;
  paths: string[];
  adbDevices: ADBDevicesResponse | null;
  restoreState: RestoreJobState;
  onClose: () => void;
  onStartRestore: (snapshotId: string, req: StartRestoreReq) => Promise<void>;
  onCancelRestore: () => Promise<void>;
}

type RestoreTarget = 'local' | 'adb';
type ConflictPolicy = 'skip' | 'overwrite';

export const RestoreModal: React.FC<RestoreModalProps> = ({
  open,
  snapshot,
  paths,
  adbDevices,
  restoreState,
  onClose,
  onStartRestore,
  onCancelRestore,
}) => {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);

  const [target, setTarget] = useState<RestoreTarget>('local');
  const [destDir, setDestDir] = useState('');
  const [remoteRoot, setRemoteRoot] = useState('/sdcard');
  const [serial, setSerial] = useState('');
  const [conflict, setConflict] = useState<ConflictPolicy>('skip');
  const [submitting, setSubmitting] = useState(false);
  const [canceling, setCanceling] = useState(false);
  const [localError, setLocalError] = useState<string | null>(null);
  const [jobSubmittedHere, setJobSubmittedHere] = useState(false);

  const readyDevices = useMemo(
    () => (adbDevices?.devices ?? []).filter((d) => d.state === 'device'),
    [adbDevices],
  );

  // Sync default destination directory and reset transient UI state when opened.
  useEffect(() => {
    if (!open || !snapshot) {
      return;
    }
    setDestDir(`~/DriodShadowRestored/${snapshot.id.slice(0, 12)}`);
    setRemoteRoot('/sdcard');
    setLocalError(null);
    setJobSubmittedHere(restoreState.state === 'running');
  }, [open, snapshot?.id]);

  // Keep selected ADB device aligned with currently ready devices.
  useEffect(() => {
    if (readyDevices.length === 0) {
      setSerial('');
      return;
    }
    setSerial((prev) =>
      prev && readyDevices.some((d) => d.serial === prev) ? prev : readyDevices[0].serial,
    );
  }, [readyDevices]);

  // Control native top-layer <dialog>.
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    if (open && !dialog.open) {
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  if (!snapshot) {
    return null;
  }

  const isRunning = restoreState.state === 'running';
  const showJobPanel =
    isRunning || (jobSubmittedHere && restoreState.state !== 'idle');
  const total = restoreState.total ?? 0;
  const current = restoreState.current ?? 0;
  const pct = total > 0 ? Math.min(100, Math.round((current / total) * 100)) : 0;
  const adbReady = Boolean(adbDevices?.available) && readyDevices.length > 0;
  const canStart =
    !submitting &&
    !isRunning &&
    (target === 'local' ? destDir.trim().length > 0 : adbReady && remoteRoot.trim().length > 0);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canStart) {
      return;
    }
    setLocalError(null);
    setSubmitting(true);
    try {
      const req: StartRestoreReq = {
        target,
        conflict,
        ...(paths.length > 0 ? { paths } : {}),
      };
      if (target === 'local') {
        req.dest_dir = destDir.trim();
      } else {
        req.serial = serial || readyDevices[0]?.serial;
        req.remote_root = remoteRoot.trim() || '/sdcard';
      }
      await onStartRestore(snapshot.id, req);
      setJobSubmittedHere(true);
    } catch (err) {
      setLocalError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  const handleCancelClick = async () => {
    setLocalError(null);
    setCanceling(true);
    try {
      await onCancelRestore();
    } catch (err) {
      setLocalError(err instanceof Error ? err.message : String(err));
    } finally {
      setCanceling(false);
    }
  };

  const scopeLabel =
    paths.length === 0
      ? t('restore.scopeFull', { id: shortHash(snapshot.id) })
      : t('restore.scopeSelected', { count: paths.length });

  return (
    <dialog
      ref={dialogRef}
      className="ds-dialog"
      aria-modal="true"
      aria-labelledby="restore-dialog-title"
      onClose={onClose}
      style={{ width: 'min(580px, calc(100vw - 32px))' }}
    >
      <div className="dialog-head">
        <div style={{ minWidth: 0 }}>
          <div
            id="restore-dialog-title"
            style={{ fontWeight: 600, fontSize: 15, color: 'var(--fg)' }}
          >
            {t('restore.title')}
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginTop: 4, flexWrap: 'wrap' }}>
            <span className="tag-chip tag-chip-accent">{scopeLabel}</span>
            {paths.length > 0 && (
              <span
                className="font-mono-num"
                style={{
                  fontSize: 11.5,
                  color: 'var(--fg-subtle)',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                  maxWidth: 340,
                }}
              >
                {paths.slice(0, 2).join(', ')}
                {paths.length > 2 ? ` (+${paths.length - 2})` : ''}
              </span>
            )}
          </div>
        </div>

        <button
          type="button"
          className="editorial-btn editorial-btn-icon"
          onClick={onClose}
          disabled={submitting}
          aria-label={t('restore.close')}
        >
          <CloseIcon size={15} />
        </button>
      </div>

      <form className="dialog-body" onSubmit={handleSubmit}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div className="tab-bar" role="tablist" aria-label={t('restore.targetLabel')}>
            <button
              type="button"
              role="tab"
              aria-selected={target === 'local'}
              className="tab-btn"
              disabled={isRunning}
              onClick={() => setTarget('local')}
            >
              <FolderIcon size={14} />
              <span>{t('restore.tabLocal')}</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={target === 'adb'}
              className="tab-btn"
              disabled={isRunning}
              onClick={() => setTarget('adb')}
            >
              <SmartphoneIcon size={14} />
              <span>{t('restore.tabAdb')}</span>
            </button>
          </div>

          {target === 'local' ? (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <label className="wifi-field-label">
                <span>{t('restore.destDirLabel')}</span>
                <input
                  type="text"
                  className="input-field input-field-plain font-mono-num"
                  value={destDir}
                  disabled={isRunning || submitting}
                  onChange={(e) => setDestDir(e.target.value)}
                  placeholder="~/DriodShadowRestored"
                  required
                />
              </label>
              <span style={{ fontSize: 11.5, color: 'var(--fg-subtle)' }}>
                {t('restore.destDirHint')}
              </span>
            </div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {!adbDevices?.available ? (
                <div className="alert-banner alert-warn">{t('restore.adbUnavailable')}</div>
              ) : readyDevices.length === 0 ? (
                <div className="alert-banner alert-warn">{t('restore.adbNoDevice')}</div>
              ) : readyDevices.length === 1 ? (
                <div className="alert-banner alert-ok">
                  <span>
                    {readyDevices[0].market_name || readyDevices[0].model || readyDevices[0].serial}
                  </span>
                  <span className="font-mono-num" style={{ fontSize: 11.5 }}>
                    {readyDevices[0].serial}
                  </span>
                </div>
              ) : (
                <label className="wifi-field-label">
                  <span>{t('restore.deviceSelectLabel')}</span>
                  <select
                    className="input-field input-field-plain"
                    value={serial}
                    disabled={isRunning || submitting}
                    onChange={(e) => setSerial(e.target.value)}
                  >
                    {readyDevices.map((dev) => (
                      <option key={dev.serial} value={dev.serial}>
                        {(dev.market_name || dev.model || dev.serial) + ` (${dev.serial})`}
                      </option>
                    ))}
                  </select>
                </label>
              )}

              <label className="wifi-field-label">
                <span>{t('restore.remoteRootLabel')}</span>
                <input
                  type="text"
                  className="input-field input-field-plain font-mono-num"
                  value={remoteRoot}
                  disabled={isRunning || submitting}
                  onChange={(e) => setRemoteRoot(e.target.value)}
                  placeholder="/sdcard"
                  required
                />
              </label>

              <div className="wifi-mdns-chips">
                <button
                  type="button"
                  className="tag-chip tag-chip-btn"
                  disabled={isRunning || submitting}
                  onClick={() => setRemoteRoot('/sdcard')}
                >
                  <span className="font-mono-num">/sdcard</span>
                  <span>· {t('restore.presetOriginal')}</span>
                </button>
                <button
                  type="button"
                  className="tag-chip tag-chip-btn"
                  disabled={isRunning || submitting}
                  onClick={() => setRemoteRoot('/sdcard/DriodShadowRestored')}
                >
                  <span className="font-mono-num">/sdcard/DriodShadowRestored</span>
                  <span>· {t('restore.presetStaging')}</span>
                </button>
              </div>
              <span style={{ fontSize: 11.5, color: 'var(--fg-subtle)' }}>
                {t('restore.remoteRootHint')}
              </span>
            </div>
          )}

          <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            <span className="wifi-field-label">{t('restore.conflictLabel')}</span>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              {(['skip', 'overwrite'] as ConflictPolicy[]).map((mode) => {
                const active = conflict === mode;
                return (
                  <button
                    key={mode}
                    type="button"
                    className="editorial-btn"
                    disabled={isRunning || submitting}
                    style={
                      active
                        ? { borderColor: 'var(--accent)', background: 'var(--accent-soft)' }
                        : undefined
                    }
                    onClick={() => setConflict(mode)}
                  >
                    {mode === 'skip' ? t('restore.conflictSkip') : t('restore.conflictOverwrite')}
                  </button>
                );
              })}
            </div>
          </div>

          {showJobPanel && (
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 8,
                padding: '12px 14px',
                borderRadius: 12,
                border: '1px solid var(--hairline)',
                background: 'var(--surface-elevated)',
              }}
            >
              {isRunning && (
                <>
                  <div
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: 10,
                      fontSize: 12.5,
                    }}
                  >
                    <span style={{ fontWeight: 600 }}>{t('restore.progressRunning')}</span>
                    <span className="font-mono-num" style={{ color: 'var(--fg-muted)' }}>
                      {current}/{total} ({pct}%) · {formatBytes(restoreState.restored_bytes)}
                    </span>
                  </div>
                  <div className="usb-progress-track">
                    {total > 0 ? (
                      <div className="usb-progress-fill" style={{ width: `${pct}%` }} />
                    ) : (
                      <div className="usb-progress-indeterminate" />
                    )}
                  </div>
                  {restoreState.path && (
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
                      {restoreState.path}
                    </div>
                  )}
                </>
              )}

              {!isRunning && restoreState.state === 'succeeded' && (
                <div className="alert-banner alert-ok">
                  <span>
                    {t('restore.doneSummary', {
                      restored: restoreState.restored_files,
                      skipped: restoreState.skipped_files,
                      bytes: formatBytes(restoreState.restored_bytes),
                    })}
                  </span>
                </div>
              )}

              {!isRunning && restoreState.state === 'canceled' && (
                <div className="alert-banner alert-warn">
                  <span>
                    {t('restore.canceledSummary', {
                      restored: restoreState.restored_files,
                      skipped: restoreState.skipped_files,
                    })}
                  </span>
                </div>
              )}

              {!isRunning && restoreState.state === 'failed' && (
                <div className="alert-banner alert-err">
                  <span>{restoreState.error || t('restore.failedGeneric')}</span>
                </div>
              )}

              {(restoreState.warnings?.length ?? 0) > 0 && (
                <div className="warnings-list" style={{ maxHeight: 160 }}>
                  {restoreState.warnings!.map((w, idx) => (
                    <div key={`${idx}:${w}`} className="warning-row">
                      <span className="warning-idx font-mono-num">{idx + 1}.</span>
                      <span className="warning-text font-mono-num">{w}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {localError && <div className="alert-banner alert-err">{localError}</div>}

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10, paddingTop: 4 }}>
            <button
              type="button"
              className="editorial-btn"
              onClick={onClose}
              disabled={submitting}
            >
              {isRunning ? t('restore.runInBackground') : t('restore.close')}
            </button>
            {isRunning ? (
              <button
                type="button"
                className="editorial-btn"
                style={{ borderColor: 'var(--danger)', color: 'var(--danger)' }}
                disabled={canceling}
                onClick={handleCancelClick}
              >
                {t('restore.cancelJob')}
              </button>
            ) : (
              <button
                type="submit"
                className="editorial-btn editorial-btn-primary"
                disabled={!canStart}
              >
                {submitting ? t('restore.starting') : t('restore.startBtn')}
              </button>
            )}
          </div>
        </div>
      </form>
    </dialog>
  );
};
