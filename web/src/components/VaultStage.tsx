import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import type {
  ADBBackupState,
  ADBDevicesResponse,
  ADBDeviceView,
  PairedDevicesResponse,
  Snapshot,
  WirelessSyncState,
} from '../lib/api';
import { cancelADBBackup } from '../lib/api';
import { formatBytes, formatRelativeTime } from '../lib/format';
import { isWifiSerial } from '../lib/useDeviceSyncState';
import { DopamineSwitch } from './DopamineSwitch';
import { EditorialCard } from './EditorialCard';
import {
  ShieldOrbitEmblem,
  ShieldVaultIcon,
  SmartphoneIcon,
  SparklesIcon,
  UsbIcon,
  WifiIcon,
} from './Icons';
import { LiquidDot, type DotTone } from './LiquidDot';
import type { GuideMode } from './SetupGuideModal';

interface VaultStageProps {
  latestSnapshot: Snapshot | null;
  adbDevices: ADBDevicesResponse | null;
  readyDevice: ADBDeviceView | null;
  unauthDevice: ADBDeviceView | null;
  readyIsWifi: boolean;
  unauthIsWifi: boolean;
  pairedInfo: PairedDevicesResponse | null;
  adbBackup: ADBBackupState;
  wirelessSync?: WirelessSyncState | null;
  captureHomescreen: boolean;
  onToggleCaptureHomescreen: (checked: boolean) => void;
  startingBackup: boolean;
  onTriggerBackup: () => void;
  onOpenConnectWizard: (mode: GuideMode) => void;
  onOpenWarnings: () => void;
}

export const VaultStage: React.FC<VaultStageProps> = ({
  latestSnapshot,
  adbDevices,
  readyDevice,
  unauthDevice,
  readyIsWifi,
  unauthIsWifi,
  pairedInfo,
  adbBackup,
  wirelessSync,
  captureHomescreen,
  onToggleCaptureHomescreen,
  startingBackup,
  onTriggerBackup,
  onOpenConnectWizard,
  onOpenWarnings,
}) => {
  const { t, locale } = useI18n();
  const [sparkling, setSparkling] = useState(false);
  const [dismissedSyncKey, setDismissedSyncKey] = useState<string | null>(null);
  const [nowMs, setNowMs] = useState<number>(() => Date.now());
  const [lastProgressAt, setLastProgressAt] = useState<number>(() => Date.now());
  const [reconnectedNotice, setReconnectedNotice] = useState(false);
  const wasRetryingRef = useRef(false);
  const [cancelingBackup, setCancelingBackup] = useState(false);

  const isRunning = adbBackup.state === 'running';

  useEffect(() => {
    if (!isRunning) {
      wasRetryingRef.current = false;
      setReconnectedNotice(false);
      setCancelingBackup(false);
      return;
    }
    setNowMs(Date.now());
    const id = window.setInterval(() => {
      setNowMs(Date.now());
    }, 500);
    return () => window.clearInterval(id);
  }, [isRunning]);

  useEffect(() => {
    setLastProgressAt(Date.now());
  }, [
    isRunning,
    adbBackup.phase,
    adbBackup.current,
    adbBackup.total,
    adbBackup.path,
    adbBackup.retry?.attempt,
    adbBackup.retry?.probing,
    adbBackup.retry?.next_retry_at,
  ]);

  useEffect(() => {
    const retryingNow = isRunning && Boolean(adbBackup.retry);
    if (retryingNow) {
      wasRetryingRef.current = true;
      setReconnectedNotice(false);
      return;
    }
    if (isRunning && wasRetryingRef.current) {
      wasRetryingRef.current = false;
      setReconnectedNotice(true);
      const timer = window.setTimeout(() => {
        setReconnectedNotice(false);
      }, 2200);
      return () => window.clearTimeout(timer);
    }
  }, [isRunning, adbBackup.retry]);

  useEffect(() => {
    if (wirelessSync?.state !== 'committed') {
      return;
    }
    const key = `${wirelessSync.session_id || ''}:${wirelessSync.updated_at || ''}`;
    const timer = window.setTimeout(() => {
      setDismissedSyncKey(key);
    }, 6000);
    return () => window.clearTimeout(timer);
  }, [wirelessSync?.state, wirelessSync?.session_id, wirelessSync?.updated_at]);

  // Trigger dopamine sparkle burst when a backup succeeds.
  useEffect(() => {
    if (adbBackup.state === 'succeeded') {
      setSparkling(true);
      const timer = window.setTimeout(() => setSparkling(false), 750);
      return () => window.clearTimeout(timer);
    }
  }, [adbBackup.state, adbBackup.snapshot?.id]);

  const handleCancelBackup = useCallback(async () => {
    setCancelingBackup(true);
    try {
      await cancelADBBackup();
    } catch {
      setCancelingBackup(false);
    }
  }, []);

  const triggerEmblemBounce = useCallback(() => {
    setSparkling(true);
    window.setTimeout(() => setSparkling(false), 540);
  }, []);

  const wirelessSyncing = wirelessSync?.state === 'syncing';
  const wirelessSyncKey = `${wirelessSync?.session_id || ''}:${wirelessSync?.updated_at || ''}`;
  const wirelessCommitted =
    wirelessSync?.state === 'committed' && dismissedSyncKey !== wirelessSyncKey;
  const wirelessDeviceName =
    wirelessSync?.device_model?.trim() || wirelessSync?.device_id?.trim() || 'Android';
  const wirelessPct =
    wirelessSyncing && wirelessSync && wirelessSync.files_total > 0
      ? Math.min(100, Math.round((wirelessSync.files_done / wirelessSync.files_total) * 100))
      : 0;

  let dotTone: DotTone = 'idle';
  let statusBadge = t('stage.stateEmpty');
  let headline = t('stage.headlineEmpty');
  let subtitle = t('stage.subtitleEmpty');

  if (isRunning) {
    if (adbBackup.retry) {
      dotTone = 'warning';
      statusBadge = t('stage.stateReconnecting', {
        attempt: adbBackup.retry.attempt,
        max: adbBackup.retry.max_attempts,
      });
    } else {
      dotTone = 'active';
      statusBadge = t('stage.stateSyncing');
    }
    headline = t('stage.headlineSyncing');
    const syncingIsWifi = adbBackup.serial ? isWifiSerial(adbBackup.serial) : readyIsWifi;
    const subtitleKey =
      adbBackup.transport_mode === 'hybrid'
        ? 'stage.subtitleSyncingHybrid'
        : syncingIsWifi
          ? 'stage.subtitleSyncingWifi'
          : 'stage.subtitleSyncing';
    subtitle = t(subtitleKey, {
      current: adbBackup.current,
      total: adbBackup.total,
    });
  } else if (wirelessSyncing) {
    dotTone = 'active';
    statusBadge = t('stage.stateSyncing');
    headline = t('stage.wirelessSyncingTitle', { device: wirelessDeviceName });
    subtitle = t('stage.wirelessProgressStats', {
      chunks: wirelessSync?.chunks_uploaded ?? 0,
      bytes: formatBytes(wirelessSync?.bytes_uploaded ?? 0),
    });
  } else if (latestSnapshot) {
    dotTone = 'protected';
    statusBadge = t('stage.stateProtected');
    const devName = latestSnapshot.device_model || latestSnapshot.device_id || 'Android';
    headline = t('stage.headlineProtected', { device: devName });
    subtitle = t('stage.subtitleProtected', {
      time: formatRelativeTime(latestSnapshot.created_at, locale),
      files: latestSnapshot.stats.total_files,
    });
  }

  let connectionPillNode: React.ReactNode;
  if (readyDevice) {
    connectionPillNode = (
      <span className="pill-badge">
        <LiquidDot tone="protected" pulse={isRunning} />
        {readyIsWifi ? <WifiIcon size={13} /> : <UsbIcon size={13} />}
        <span>
          {t(readyIsWifi ? 'stage.deviceConnectedWifi' : 'stage.deviceConnected', {
            model: readyDevice.market_name || readyDevice.model || readyDevice.serial,
            android: readyDevice.android_version || '—',
          })}
        </span>
      </span>
    );
  } else if (unauthDevice) {
    connectionPillNode = (
      <button
        type="button"
        className="pill-badge pill-badge-btn"
        onClick={() => onOpenConnectWizard(unauthIsWifi ? 'wifi' : 'usb')}
        title={t('stage.emblemGuideAria')}
      >
        <LiquidDot tone="warning" pulse />
        {unauthIsWifi ? <WifiIcon size={13} /> : <UsbIcon size={13} />}
        <span>
          {t(unauthIsWifi ? 'stage.deviceUnauthorizedWifi' : 'stage.deviceUnauthorized', {
            serial: unauthDevice.serial,
          })}
        </span>
      </button>
    );
  } else if (pairedInfo && pairedInfo.enabled && pairedInfo.devices.length > 0) {
    connectionPillNode = (
      <button
        type="button"
        className="pill-badge pill-badge-btn"
        onClick={() => onOpenConnectWizard('mtls')}
      >
        <LiquidDot tone={wirelessSyncing ? 'active' : 'protected'} pulse={wirelessSyncing} />
        <ShieldVaultIcon size={13} />
        <span>
          {t('stage.wirelessReadyPill', { count: pairedInfo.devices.length })}
        </span>
      </button>
    );
  } else {
    connectionPillNode = (
      <button
        type="button"
        className="pill-badge pill-badge-btn"
        onClick={() => onOpenConnectWizard('choose')}
        title={t('stage.emblemGuideAria')}
      >
        <LiquidDot tone="idle" />
        <SmartphoneIcon size={13} />
        <span>
          {adbDevices && !adbDevices.available ? t('stage.adbUnavailable') : t('stage.noUsbDevice')}
        </span>
      </button>
    );
  }

  let phaseText = '';
  if (isRunning) {
    switch (adbBackup.phase) {
      case 'hybrid_handshake':
        phaseText = t('stage.phaseHybridHandshake');
        break;
      case 'hybrid_mtls':
        phaseText =
          adbBackup.total > 0
            ? t('stage.phaseHybridMtlsProgress', {
                current: adbBackup.current,
                total: adbBackup.total,
                path: adbBackup.path || '…',
              })
            : t('stage.phaseHybridMtls');
        break;
      case 'hybrid_adb_scoped':
        phaseText = t('stage.phaseHybridAdbScoped');
        break;
      case 'pull':
        phaseText = t('stage.phasePull', {
          current: adbBackup.current,
          total: adbBackup.total,
          path: adbBackup.path || '…',
        });
        break;
      case 'homescreen':
        phaseText = t('stage.phaseHomescreen', { page: adbBackup.current || 1 });
        break;
      case 'apps':
        phaseText = t('stage.phaseApps');
        break;
      case 'commit':
        phaseText = t('stage.phaseCommit');
        break;
      case 'canceling':
        phaseText = t('stage.phaseCanceling');
        break;
      default:
        phaseText = t('stage.phaseScan');
        break;
    }
  }

  const pct =
    isRunning && adbBackup.total > 0
      ? Math.min(100, Math.round((adbBackup.current / adbBackup.total) * 100))
      : 0;
  const activeRetry = isRunning ? adbBackup.retry : undefined;
  const retryRemainingSec =
    activeRetry?.next_retry_at
      ? Math.max(0, Math.ceil((Date.parse(activeRetry.next_retry_at) - nowMs) / 1000))
      : 0;
  const probingElapsedSec =
    activeRetry && (activeRetry.probing || retryRemainingSec <= 0)
      ? Math.max(0, Math.floor((nowMs - lastProgressAt) / 1000))
      : 0;
  const stalledWaitSec =
    isRunning && !activeRetry && adbBackup.phase !== 'canceling'
      ? Math.max(0, Math.floor((nowMs - lastProgressAt) / 1000))
      : 0;

  let wirelessPhaseText = '';
  if (wirelessSyncing && wirelessSync) {
    switch (wirelessSync.phase) {
      case 'manifest':
        wirelessPhaseText = t('stage.wirelessPhaseManifest', {
          total: wirelessSync.files_total,
        });
        break;
      case 'chunks':
        wirelessPhaseText = t('stage.wirelessPhaseChunks');
        break;
      case 'files':
        wirelessPhaseText = t('stage.wirelessPhaseFiles', {
          done: wirelessSync.files_done,
          total: wirelessSync.files_total,
        });
        break;
      case 'structured':
        wirelessPhaseText = t('stage.wirelessPhaseStructured');
        break;
      default:
        wirelessPhaseText = t('stage.wirelessPhaseStart');
        break;
    }
  }

  return (
    <EditorialCard stagger={0} className="vault-stage">
      <div className="vault-stage-body">
        <div className="vault-stage-top">
          <div className="vault-stage-copy">
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <span className="kicker">{t('stage.kicker')}</span>
              <span className="tag-chip">
                <LiquidDot
                  tone={dotTone}
                  pulse={isRunning || wirelessSyncing || dotTone === 'protected'}
                />
                <span>{statusBadge}</span>
              </span>
            </div>
            <h2 className="vault-headline font-serif-display">{headline}</h2>
          </div>

          <div className="vault-emblem-wrap">
            <button
              type="button"
              className="vault-emblem-btn living-emblem"
              data-active={isRunning || wirelessSyncing ? 'true' : 'false'}
              data-protected={latestSnapshot ? 'true' : 'false'}
              data-spark={sparkling ? 'true' : 'false'}
              onClick={() => {
                triggerEmblemBounce();
                onOpenConnectWizard('choose');
              }}
              aria-label={t('stage.emblemGuideAria')}
              title={t('stage.emblemGuideAria')}
            >
              <span className="vault-halo-ring" aria-hidden="true" />
              <span className="vault-sparkle" aria-hidden="true">
                ✦
              </span>
              <ShieldOrbitEmblem size={42} />
            </button>
            <span className="vault-emblem-hint">{t('stage.emblemWizardHint')}</span>
          </div>
        </div>

        <p
          className={`vault-subtitle vault-stage-subtitle${
            isRunning || wirelessSyncing ? ' vault-stage-subtitle--live' : ''
          }`}
        >
          {subtitle}
        </p>

        {isRunning && (
          <div style={{ marginTop: 14 }}>
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 10,
                fontSize: 12,
                color: 'var(--fg-muted)',
                marginBottom: 6,
              }}
            >
              <span
                style={{
                  minWidth: 0,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                  fontVariantNumeric: 'tabular-nums',
                }}
              >
                {phaseText}
              </span>
              <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexShrink: 0 }}>
                {!activeRetry && stalledWaitSec >= 3 && (
                  <span className="font-mono-num" style={{ fontSize: 11.5, color: 'var(--fg-muted)' }}>
                    {t('stage.waitingDevice', { seconds: stalledWaitSec })}
                  </span>
                )}
                {adbBackup.total > 0 && <span className="font-mono-num">{pct}%</span>}
                <button
                  type="button"
                  className="file-action-btn"
                  disabled={cancelingBackup || adbBackup.phase === 'canceling'}
                  onClick={() => void handleCancelBackup()}
                >
                  {cancelingBackup || adbBackup.phase === 'canceling'
                    ? t('stage.cancelingBackupBtn')
                    : t('stage.cancelBackupBtn')}
                </button>
              </div>
            </div>
            <div className="usb-progress-track">
              {adbBackup.total > 0 ? (
                <div
                  className={`usb-progress-fill${activeRetry ? ' usb-progress-fill--retrying' : ' usb-progress-shimmer'}`}
                  style={{ width: `${pct}%` }}
                />
              ) : (
                <div
                  className={`usb-progress-indeterminate${activeRetry ? ' usb-progress-indeterminate--retrying' : ''}`}
                />
              )}
            </div>
            {activeRetry && (
              <div className="vault-retry-banner" role="status" aria-live="polite">
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 7 }}>
                  <LiquidDot tone="warning" pulse />
                  <span>
                    {t('stage.retryAttempt', {
                      attempt: activeRetry.attempt,
                      max: activeRetry.max_attempts,
                    })}
                  </span>
                </span>
                <span className="font-mono-num" style={{ flexShrink: 0 }}>
                  {activeRetry.probing || retryRemainingSec <= 0
                    ? probingElapsedSec > 0
                      ? t('stage.retryProbingElapsed', { seconds: probingElapsedSec })
                      : t('stage.retryProbing')
                    : t('stage.retryCountdown', { seconds: retryRemainingSec })}
                </span>
              </div>
            )}
            {!activeRetry && reconnectedNotice && (
              <div className="vault-reconnected-toast" role="status" aria-live="polite">
                <LiquidDot tone="protected" />
                <span>{t('stage.retryRecovered')}</span>
              </div>
            )}
            {adbBackup.transport_mode === 'wifi_adb_fallback' && adbBackup.fallback_reason && (
              <div
                style={{
                  marginTop: 6,
                  fontSize: 11.5,
                  color: 'var(--fg-muted)',
                }}
              >
                {t('stage.hybridFallbackNote', { reason: adbBackup.fallback_reason })}
              </div>
            )}
          </div>
        )}

        {wirelessSyncing && wirelessSync && (
          <div className="vault-wireless-progress" style={{ marginTop: 14 }} role="status" aria-live="polite">
            <div className="vault-wireless-progress-meta">
              <div className="vault-wireless-progress-left">
                <span className="vault-wireless-progress-title">
                  {t('stage.wirelessSyncingTitle', { device: wirelessDeviceName })}
                </span>
                <span className="vault-wireless-progress-phase">{wirelessPhaseText}</span>
              </div>
              <span className="vault-wireless-progress-stats font-mono-num">
                {t('stage.wirelessProgressStats', {
                  chunks: wirelessSync.chunks_uploaded,
                  bytes: formatBytes(wirelessSync.bytes_uploaded),
                })}
                {wirelessSync.files_total > 0 ? ` · ${wirelessPct}%` : ''}
              </span>
            </div>
            <div className="usb-progress-track">
              {wirelessSync.files_total > 0 && wirelessSync.files_done > 0 ? (
                <div className="usb-progress-fill usb-progress-shimmer" style={{ width: `${wirelessPct}%` }} />
              ) : (
                <div className="usb-progress-indeterminate" />
              )}
            </div>
          </div>
        )}

        {wirelessCommitted && wirelessSync && (
          <div className="vault-wireless-done" style={{ marginTop: 12 }} role="status" aria-live="polite">
            <LiquidDot tone="protected" />
            <span>
              {t('stage.wirelessCommitted', {
                device: wirelessDeviceName,
                bytes: formatBytes(wirelessSync.bytes_uploaded),
              })}
            </span>
          </div>
        )}

        {wirelessSync?.state === 'interrupted' && (
          <div className="vault-wireless-interrupted" style={{ marginTop: 12 }} role="status" aria-live="polite">
            <LiquidDot tone="warning" />
            <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
              <span style={{ fontWeight: 600 }}>
                {t('stage.wirelessInterruptedTitle', { device: wirelessDeviceName })}
              </span>
              <span style={{ opacity: 0.9 }}>{t('stage.wirelessInterruptedHint')}</span>
            </div>
          </div>
        )}

        {adbBackup.state === 'succeeded' && adbBackup.snapshot && (
          <div className="alert-banner alert-ok" style={{ marginTop: 12 }}>
            <span>
              {t('stage.backupSucceeded', {
                id: adbBackup.snapshot.id,
                saved: formatBytes(adbBackup.snapshot.stats.dedup_saved_bytes),
              })}
            </span>
            {adbBackup.warnings && adbBackup.warnings.length > 0 && (
              <button
                type="button"
                className="tag-chip tag-chip-btn"
                onClick={onOpenWarnings}
                title={t('stage.warningsViewAria')}
              >
                {t('stage.warningsSummary', { count: adbBackup.warnings.length })}
              </button>
            )}
          </div>
        )}

        {adbBackup.state === 'failed' && adbBackup.error && (
          <div className="alert-banner alert-err" style={{ marginTop: 12 }}>
            <span>{t('stage.backupFailed', { error: adbBackup.error })}</span>
          </div>
        )}
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        <div className="vault-stage-footer">
          {connectionPillNode}
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            {readyDevice ? (
              <button
                type="button"
                className="editorial-btn editorial-btn-primary"
                disabled={isRunning || startingBackup}
                onClick={onTriggerBackup}
              >
                {readyIsWifi ? <WifiIcon size={15} /> : <UsbIcon size={15} />}
                <span>
                  {isRunning
                    ? t('stage.backingUp')
                    : t(readyIsWifi ? 'stage.backupNowWifi' : 'stage.backupNow')}
                </span>
              </button>
            ) : (
              <button
                type="button"
                className="editorial-btn editorial-btn-primary"
                disabled={isRunning}
                onClick={() => onOpenConnectWizard('choose')}
              >
                <SparklesIcon size={15} />
                <span>{t('stage.connectWizardBtn')}</span>
              </button>
            )}
          </div>
        </div>

        {/* Duplicated Capture Homescreen Toggle placed prominently beside Backup CTA */}
        <div className="stage-homescreen-bar">
          <DopamineSwitch
            compact
            checked={captureHomescreen}
            disabled={isRunning}
            onChange={onToggleCaptureHomescreen}
            label={t('stage.captureHomescreenLabel')}
            hint={t('stage.captureHomescreenHint')}
          />
        </div>
      </div>
    </EditorialCard>
  );
};
