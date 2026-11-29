import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import {
  cleanupADBSandbox,
  type ADBDevicesResponse,
  type DrillJobState,
  type RestoreJobState,
  type Snapshot,
  type StartDryRunReq,
  type StartRestoreReq,
} from '../lib/api';
import { formatBytes, shortHash } from '../lib/format';
import { DrillReportView } from './DrillReportView';
import { CloseIcon, FolderIcon, ShieldVaultIcon, SmartphoneIcon } from './Icons';

export interface RestoreModalProps {
  open: boolean;
  snapshot: Snapshot | null;
  paths: string[];
  adbDevices: ADBDevicesResponse | null;
  restoreState: RestoreJobState;
  drillState: DrillJobState;
  initialMode?: 'restore' | 'dryrun';
  drillScope?: 'full' | 'files';
  onClose: () => void;
  onStartRestore: (snapshotId: string, req: StartRestoreReq) => Promise<void>;
  onCancelRestore: () => Promise<void>;
  onStartDryRun: (snapshotId: string, req: StartDryRunReq) => Promise<void>;
  onCancelDrill: () => Promise<void>;
  onUnauthorized?: () => void;
}

type ModalMode = 'restore' | 'dryrun';
type RestoreTarget = 'local' | 'adb';
type DryRunTarget = 'none' | 'local' | 'adb';
type ConflictPolicy = 'skip' | 'overwrite';

const SANDBOX_PREFIX = '/sdcard/DroidShadow_TestRestore/';

export const RestoreModal: React.FC<RestoreModalProps> = ({
  open,
  snapshot,
  paths,
  adbDevices,
  restoreState,
  drillState,
  initialMode = 'restore',
  drillScope = 'full',
  onClose,
  onStartRestore,
  onCancelRestore,
  onStartDryRun,
  onCancelDrill,
  onUnauthorized,
}) => {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);

  const [modalMode, setModalMode] = useState<ModalMode>('restore');
  const [target, setTarget] = useState<RestoreTarget>('local');
  const [dryRunTarget, setDryRunTarget] = useState<DryRunTarget>('none');
  const [verifyChunks, setVerifyChunks] = useState(true);
  const [verifyStructured, setVerifyStructured] = useState(true);

  const [destDir, setDestDir] = useState('');
  const [remoteRoot, setRemoteRoot] = useState('/sdcard');
  const [serial, setSerial] = useState('');
  const [conflict, setConflict] = useState<ConflictPolicy>('skip');
  const [writeNoMedia, setWriteNoMedia] = useState(true);

  const [submitting, setSubmitting] = useState(false);
  const [canceling, setCanceling] = useState(false);
  const [cleaningSandbox, setCleaningSandbox] = useState(false);
  const [sandboxCleanedMsg, setSandboxCleanedMsg] = useState<string | null>(null);
  const [localError, setLocalError] = useState<string | null>(null);
  const [jobSubmittedHere, setJobSubmittedHere] = useState(false);
  const [drillSubmittedHere, setDrillSubmittedHere] = useState(false);

  const readyDevices = useMemo(
    () => (adbDevices?.devices ?? []).filter((d) => d.state === 'device'),
    [adbDevices],
  );

  // Sync default destination directory and reset transient UI state when opened.
  useEffect(() => {
    if (!open || !snapshot) {
      return;
    }
    setModalMode(initialMode);
    setVerifyChunks(true);
    setVerifyStructured(drillScope === 'full');
    setDestDir(`~/DroidShadowRestored/${snapshot.id.slice(0, 12)}`);
    setRemoteRoot('/sdcard');
    setWriteNoMedia(true);
    setLocalError(null);
    setSandboxCleanedMsg(null);
    setJobSubmittedHere(restoreState.state === 'running');
    setDrillSubmittedHere(
      drillState.state === 'running' ||
        (drillState.mode === 'snapshot_dry_run' && drillState.snapshot_id === snapshot.id),
    );
  }, [open, snapshot?.id, initialMode, drillScope]);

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
  const isDrillRunning = drillState.state === 'running';
  const isAnyRunning = isRunning || isDrillRunning;

  const showJobPanel =
    isRunning || (jobSubmittedHere && restoreState.state !== 'idle');
  const showDrillPanel =
    isDrillRunning ||
    (drillSubmittedHere &&
      drillState.state !== 'idle' &&
      drillState.mode === 'snapshot_dry_run');

  const total = restoreState.total ?? 0;
  const current = restoreState.current ?? 0;
  const pct = total > 0 ? Math.min(100, Math.round((current / total) * 100)) : 0;
  const adbReady = Boolean(adbDevices?.available) && readyDevices.length > 0;
  const isSandboxRoot = remoteRoot.trim().startsWith(SANDBOX_PREFIX);
  const sandboxPresetPath = `${SANDBOX_PREFIX}${snapshot.id.slice(0, 12)}`;

  const activeTarget = modalMode === 'restore' ? target : dryRunTarget;
  const showTargetConfigSection =
    activeTarget === 'local' || (activeTarget === 'adb' && adbReady);

  const effectiveVerifyStructured = drillScope === 'full' ? verifyStructured : false;

  const canStart =
    !submitting &&
    !isAnyRunning &&
    (modalMode === 'dryrun'
      ? (verifyChunks || effectiveVerifyStructured || dryRunTarget !== 'none') &&
        (dryRunTarget === 'none' ||
          (dryRunTarget === 'local'
            ? destDir.trim().length > 0
            : adbReady && remoteRoot.trim().length > 0))
      : target === 'local'
        ? destDir.trim().length > 0
        : adbReady && remoteRoot.trim().length > 0);

  const canCleanupSandbox =
    !isRunning &&
    !cleaningSandbox &&
    (restoreState.state === 'succeeded' || restoreState.state === 'canceled') &&
    restoreState.target === 'adb' &&
    Boolean(restoreState.remote_root?.startsWith(SANDBOX_PREFIX)) &&
    adbReady;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canStart) {
      return;
    }
    setLocalError(null);
    setSandboxCleanedMsg(null);
    setSubmitting(true);
    try {
      if (modalMode === 'dryrun') {
        const req: StartDryRunReq = {
          verify_chunks: verifyChunks,
          verify_structured: effectiveVerifyStructured,
          target: dryRunTarget,
          conflict,
          ...(paths.length > 0 ? { paths } : {}),
        };
        if (dryRunTarget === 'local') {
          req.dest_dir = destDir.trim();
        } else if (dryRunTarget === 'adb') {
          req.serial = serial || readyDevices[0]?.serial;
          req.remote_root = remoteRoot.trim() || '/sdcard';
        }
        await onStartDryRun(snapshot.id, req);
        setDrillSubmittedHere(true);
      } else {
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
          if (isSandboxRoot && writeNoMedia) {
            req.write_nomedia = true;
          }
        }
        await onStartRestore(snapshot.id, req);
        setJobSubmittedHere(true);
      }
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
      if (modalMode === 'dryrun') {
        await onCancelDrill();
      } else {
        await onCancelRestore();
      }
    } catch (err) {
      setLocalError(err instanceof Error ? err.message : String(err));
    } finally {
      setCanceling(false);
    }
  };

  const handleCleanupSandbox = async () => {
    if (!restoreState.remote_root) return;
    setLocalError(null);
    setSandboxCleanedMsg(null);
    setCleaningSandbox(true);
    try {
      const res = await cleanupADBSandbox(
        restoreState.serial || serial || readyDevices[0]?.serial,
        restoreState.remote_root,
      );
      setSandboxCleanedMsg(t('restore.sandboxCleaned', { path: res.sandbox_dir }));
    } catch (err) {
      setLocalError(err instanceof Error ? err.message : String(err));
    } finally {
      setCleaningSandbox(false);
    }
  };

  const handleToggleSandbox = (checked: boolean) => {
    if (checked) {
      setRemoteRoot(sandboxPresetPath);
    } else if (isSandboxRoot) {
      setRemoteRoot('/sdcard');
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
      style={{
        width: modalMode === 'dryrun' ? 'min(780px, calc(100vw - 32px))' : 'min(620px, calc(100vw - 32px))',
      }}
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
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {/* Tier 1: Primary Mode Switcher */}
          <div className="ds-segmented" role="tablist" aria-label={t('restore.modeLabel')}>
            <button
              type="button"
              role="tab"
              aria-selected={modalMode === 'restore'}
              className="ds-segmented-btn"
              disabled={isAnyRunning}
              onClick={() => setModalMode('restore')}
            >
              <FolderIcon size={14} />
              <span>{t('restore.modeRestore')}</span>
            </button>
            <button
              type="button"
              role="tab"
              data-tone="emerald"
              aria-selected={modalMode === 'dryrun'}
              className="ds-segmented-btn"
              disabled={isAnyRunning}
              onClick={() => setModalMode('dryrun')}
            >
              <ShieldVaultIcon size={14} />
              <span>{t('restore.modeDryRun')}</span>
            </button>
          </div>

          {modalMode === 'dryrun' && (
            <div className="restore-mode-note">
              <ShieldVaultIcon size={14} />
              <span>{t('drill.modeSubtitle')}</span>
            </div>
          )}

          {/* Tier 2 (Dry-Run): What to Verify */}
          {modalMode === 'dryrun' && (
            <div className="restore-section">
              <div className="restore-section-head">{t('drill.secWhatToVerify')}</div>
              <label className="drill-check-label">
                <input
                  type="checkbox"
                  checked={verifyChunks}
                  disabled={isAnyRunning || submitting}
                  onChange={(e) => setVerifyChunks(e.target.checked)}
                />
                <span>{t('drill.optVerifyChunks')}</span>
              </label>
              {drillScope === 'full' && (
                <label className="drill-check-label">
                  <input
                    type="checkbox"
                    checked={verifyStructured}
                    disabled={isAnyRunning || submitting}
                    onChange={(e) => setVerifyStructured(e.target.checked)}
                  />
                  <span>{t('drill.optVerifyStructured')}</span>
                </label>
              )}
            </div>
          )}

          {/* Tier 2: Destination / Target Comparison */}
          <div className="restore-section">
            <div className="restore-section-head">
              {modalMode === 'dryrun' ? t('drill.secTargetCompare') : t('restore.secDestination')}
            </div>
            <div className="tab-bar" role="tablist" aria-label={t('restore.targetLabel')}>
              {modalMode === 'dryrun' && (
                <button
                  type="button"
                  role="tab"
                  aria-selected={dryRunTarget === 'none'}
                  className="tab-btn"
                  disabled={isAnyRunning}
                  onClick={() => setDryRunTarget('none')}
                >
                  <span>{t('drill.targetNone')}</span>
                </button>
              )}
              <button
                type="button"
                role="tab"
                aria-selected={activeTarget === 'local'}
                className="tab-btn"
                disabled={isAnyRunning}
                onClick={() =>
                  modalMode === 'restore' ? setTarget('local') : setDryRunTarget('local')
                }
              >
                <FolderIcon size={14} />
                <span>{modalMode === 'dryrun' ? t('drill.targetLocal') : t('restore.tabLocal')}</span>
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={activeTarget === 'adb'}
                className="tab-btn"
                disabled={isAnyRunning}
                onClick={() =>
                  modalMode === 'restore' ? setTarget('adb') : setDryRunTarget('adb')
                }
              >
                <SmartphoneIcon size={14} />
                <span>{modalMode === 'dryrun' ? t('drill.targetAdb') : t('restore.tabAdb')}</span>
              </button>
            </div>

            {modalMode === 'dryrun' && (
              <span style={{ fontSize: 11.5, color: 'var(--fg-muted)', lineHeight: 1.45 }}>
                {dryRunTarget === 'none'
                  ? t('drill.targetNoneDesc')
                  : dryRunTarget === 'local'
                    ? t('drill.targetLocalDesc')
                    : t('drill.targetAdbDesc')}
              </span>
            )}

            {activeTarget === 'adb' && !adbDevices?.available && (
              <div className="alert-banner alert-warn">{t('restore.adbUnavailable')}</div>
            )}
            {activeTarget === 'adb' && adbDevices?.available && readyDevices.length === 0 && (
              <div className="alert-banner alert-warn">{t('restore.adbNoDevice')}</div>
            )}
          </div>

          {/* Tier 3: Path & Conflict Policy (shown only when needed & device ready) */}
          {showTargetConfigSection && (
            <div className="restore-section">
              <div className="restore-section-head">{t('restore.secPathAndPolicy')}</div>

              {activeTarget === 'local' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                  <label className="wifi-field-label">
                    <span>{t('restore.destDirLabel')}</span>
                    <input
                      type="text"
                      className="input-field input-field-plain font-mono-num"
                      value={destDir}
                      disabled={isAnyRunning || submitting}
                      onChange={(e) => setDestDir(e.target.value)}
                      placeholder="~/DroidShadowRestored"
                      required
                    />
                  </label>
                  <span style={{ fontSize: 11.5, color: 'var(--fg-subtle)' }}>
                    {modalMode === 'dryrun' ? t('drill.localDiffHint') : t('restore.destDirHint')}
                  </span>
                </div>
              )}

              {activeTarget === 'adb' && adbReady && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  {readyDevices.length === 1 ? (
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
                        disabled={isAnyRunning || submitting}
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
                    <span>
                      {modalMode === 'dryrun'
                        ? t('drill.adbComparePathLabel')
                        : t('restore.remoteRootLabel')}
                    </span>
                    <input
                      type="text"
                      className="input-field input-field-plain font-mono-num"
                      value={remoteRoot}
                      disabled={isAnyRunning || submitting}
                      onChange={(e) => setRemoteRoot(e.target.value)}
                      placeholder="/sdcard"
                      required
                    />
                  </label>

                  <div className="wifi-mdns-chips">
                    <button
                      type="button"
                      className="tag-chip tag-chip-btn"
                      disabled={isAnyRunning || submitting}
                      onClick={() => setRemoteRoot('/sdcard')}
                    >
                      <span className="font-mono-num">/sdcard</span>
                      <span>· {t('restore.presetOriginal')}</span>
                    </button>
                    <button
                      type="button"
                      className="tag-chip tag-chip-btn"
                      disabled={isAnyRunning || submitting}
                      onClick={() => setRemoteRoot('/sdcard/DroidShadowRestored')}
                    >
                      <span className="font-mono-num">/sdcard/DroidShadowRestored</span>
                      <span>· {t('restore.presetStaging')}</span>
                    </button>
                  </div>

                  {modalMode === 'restore' && (
                    <div className="restore-sandbox-box" data-active={isSandboxRoot ? 'true' : 'false'}>
                      <label className="drill-check-label" style={{ fontWeight: 600 }}>
                        <input
                          type="checkbox"
                          checked={isSandboxRoot}
                          disabled={isAnyRunning || submitting}
                          onChange={(e) => handleToggleSandbox(e.target.checked)}
                        />
                        <span>{t('restore.sandboxCardTitle')}</span>
                      </label>
                      <span style={{ fontSize: 11.5, color: 'var(--fg-muted)' }}>
                        {t('restore.sandboxCardDesc')}
                      </span>
                      {isSandboxRoot && (
                        <label className="drill-check-label" style={{ marginTop: 2 }}>
                          <input
                            type="checkbox"
                            checked={writeNoMedia}
                            disabled={isAnyRunning || submitting}
                            onChange={(e) => setWriteNoMedia(e.target.checked)}
                          />
                          <span>{t('restore.sandboxNoMediaLabel')}</span>
                        </label>
                      )}
                    </div>
                  )}

                  <span style={{ fontSize: 11.5, color: 'var(--fg-subtle)' }}>
                    {modalMode === 'dryrun' ? t('drill.adbDiffHint') : t('restore.remoteRootHint')}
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
                        disabled={isAnyRunning || submitting}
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
            </div>
          )}

          {modalMode === 'restore' && showJobPanel && (
            <div className="restore-section">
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

              {canCleanupSandbox && (
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
                  <span className="font-mono-num" style={{ fontSize: 11.5, color: 'var(--fg-muted)' }}>
                    {restoreState.remote_root}
                  </span>
                  <button
                    type="button"
                    className="editorial-btn"
                    style={{ borderColor: 'var(--danger)', color: 'var(--danger)', fontSize: 12, padding: '5px 10px' }}
                    disabled={cleaningSandbox}
                    onClick={() => void handleCleanupSandbox()}
                  >
                    {cleaningSandbox ? t('restore.sandboxCleaning') : t('restore.sandboxCleanupBtn')}
                  </button>
                </div>
              )}

              {sandboxCleanedMsg && (
                <div className="alert-banner alert-ok" style={{ fontSize: 12 }}>
                  <span>{sandboxCleanedMsg}</span>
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

          {modalMode === 'dryrun' && showDrillPanel && (
            <DrillReportView
              drillState={drillState}
              compact
              onCancel={onCancelDrill}
              onProceedToRestore={() => setModalMode('restore')}
              onUnauthorized={onUnauthorized}
            />
          )}

          {localError && <div className="alert-banner alert-err">{localError}</div>}

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10, paddingTop: 4 }}>
            <button
              type="button"
              className="editorial-btn"
              onClick={onClose}
              disabled={submitting}
            >
              {isAnyRunning ? t('restore.runInBackground') : t('restore.close')}
            </button>
            {isAnyRunning ? (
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
                {submitting
                  ? t('restore.starting')
                  : modalMode === 'dryrun'
                    ? t('drill.startBtn')
                    : t('restore.startBtn')}
              </button>
            )}
          </div>
        </div>
      </form>
    </dialog>
  );
};
