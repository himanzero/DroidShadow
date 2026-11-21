import React, { useCallback, useState } from 'react';
import { useI18n } from '../i18n';
import type { ADBBackupState, ADBDevicesResponse, Snapshot } from '../lib/api';
import { installCompanionAPK } from '../lib/api';
import { formatBytes, formatRelativeTime } from '../lib/format';
import { EditorialCard } from './EditorialCard';
import { ShieldVaultIcon, SmartphoneIcon, UsbIcon, WifiIcon } from './Icons';
import { LiquidDot, type DotTone } from './LiquidDot';
import { SetupGuideModal, type GuideTab } from './SetupGuideModal';
import { WarningsModal } from './WarningsModal';

interface VaultStageProps {
  latestSnapshot: Snapshot | null;
  adbDevices: ADBDevicesResponse | null;
  adbBackup: ADBBackupState;
  onStartBackup: (serial?: string) => void;
  onRefreshDevices?: () => void;
}

export const VaultStage: React.FC<VaultStageProps> = ({
  latestSnapshot,
  adbDevices,
  adbBackup,
  onStartBackup,
  onRefreshDevices,
}) => {
  const { t, locale } = useI18n();
  const [sparkling, setSparkling] = useState(false);
  const [guideOpen, setGuideOpen] = useState(false);
  const [guideTab, setGuideTab] = useState<GuideTab>('coloros');
  const [warningsOpen, setWarningsOpen] = useState(false);
  const [installingApk, setInstallingApk] = useState(false);
  const [apkBanner, setApkBanner] = useState<{ ok: boolean; text: string } | null>(null);

  const isRunning = adbBackup.state === 'running';
  const readyDevice = adbDevices?.devices.find((d) => d.state === 'device') ?? null;
  const unauthDevice = adbDevices?.devices.find((d) => d.state === 'unauthorized') ?? null;

  const triggerEmblemBounce = useCallback(() => {
    setSparkling(true);
    window.setTimeout(() => setSparkling(false), 540);
  }, []);

  const openGuideModal = useCallback(
    (tab: GuideTab) => {
      setGuideTab(tab);
      setGuideOpen(true);
    },
    [],
  );

  const handleOpenGuide = useCallback(() => {
    triggerEmblemBounce();
    openGuideModal('coloros');
  }, [triggerEmblemBounce, openGuideModal]);

  const handleInstallCompanion = useCallback(async () => {
    if (!readyDevice) {
      return;
    }
    setInstallingApk(true);
    setApkBanner(null);
    try {
      const resp = await installCompanionAPK(readyDevice.serial);
      setApkBanner({
        ok: true,
        text: resp.reverse_ok
          ? t('stage.installCompanionSuccess', {
              serial: resp.serial,
              port: resp.reversed_port,
            })
          : t('stage.installCompanionSuccessNoRev', {
              serial: resp.serial,
              port: resp.reversed_port,
            }),
      });
    } catch (err) {
      setApkBanner({
        ok: false,
        text: t('stage.installCompanionFailed', {
          error: err instanceof Error ? err.message : String(err),
        }),
      });
    } finally {
      setInstallingApk(false);
    }
  }, [readyDevice, t]);

  let dotTone: DotTone = 'idle';
  let statusBadge = t('stage.stateEmpty');
  let headline = t('stage.headlineEmpty');
  let subtitle = t('stage.subtitleEmpty');

  if (isRunning) {
    dotTone = 'active';
    statusBadge = t('stage.stateSyncing');
    headline = t('stage.headlineSyncing');
    subtitle = t('stage.subtitleSyncing', {
      current: adbBackup.current,
      total: adbBackup.total,
    });
  } else if (latestSnapshot) {
    dotTone = 'protected';
    statusBadge = t('stage.stateProtected');
    const devName =
      latestSnapshot.device_model || latestSnapshot.device_id || 'Android';
    headline = t('stage.headlineProtected', { device: devName });
    subtitle = t('stage.subtitleProtected', {
      time: formatRelativeTime(latestSnapshot.created_at, locale),
      files: latestSnapshot.stats.total_files,
    });
  }

  let usbStatusNode: React.ReactNode;
  if (!adbDevices || !adbDevices.available) {
    usbStatusNode = (
      <button
        type="button"
        className="pill-badge pill-badge-btn"
        onClick={() => openGuideModal('coloros')}
        title={t('stage.emblemGuideAria')}
      >
        <LiquidDot tone="idle" />
        <span>{t('stage.adbUnavailable')}</span>
      </button>
    );
  } else if (readyDevice) {
    usbStatusNode = (
      <span className="pill-badge">
        <LiquidDot tone="protected" pulse={isRunning} />
        <span>
          {t('stage.deviceConnected', {
            model: readyDevice.market_name || readyDevice.model || readyDevice.serial,
            android: readyDevice.android_version || '—',
          })}
        </span>
      </span>
    );
  } else if (unauthDevice) {
    usbStatusNode = (
      <button
        type="button"
        className="pill-badge pill-badge-btn"
        onClick={() => openGuideModal('coloros')}
        title={t('stage.emblemGuideAria')}
      >
        <LiquidDot tone="warning" pulse />
        <span>{t('stage.deviceUnauthorized', { serial: unauthDevice.serial })}</span>
      </button>
    );
  } else {
    usbStatusNode = (
      <button
        type="button"
        className="pill-badge pill-badge-btn"
        onClick={() => openGuideModal('coloros')}
        title={t('stage.emblemGuideAria')}
      >
        <LiquidDot tone="idle" />
        <span>{t('stage.noUsbDevice')}</span>
      </button>
    );
  }

  let phaseText = '';
  if (isRunning) {
    switch (adbBackup.phase) {
      case 'pull':
        phaseText = t('stage.phasePull', {
          current: adbBackup.current,
          total: adbBackup.total,
          path: adbBackup.path || '…',
        });
        break;
      case 'apps':
        phaseText = t('stage.phaseApps');
        break;
      case 'commit':
        phaseText = t('stage.phaseCommit');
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

  return (
    <>
      <EditorialCard stagger={0} className="vault-stage">
        <div>
          <div className="vault-stage-top">
            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                <span className="kicker">{t('stage.kicker')}</span>
                <span className="tag-chip">
                  <LiquidDot tone={dotTone} pulse={isRunning || dotTone === 'protected'} />
                  <span>{statusBadge}</span>
                </span>
              </div>
              <h2 className="vault-headline font-serif-display">{headline}</h2>
              <p className="vault-subtitle">{subtitle}</p>
            </div>

            <div className="vault-emblem-wrap">
              <button
                type="button"
                className="vault-emblem-btn"
                data-active={isRunning ? 'true' : 'false'}
                data-spark={sparkling ? 'true' : 'false'}
                onClick={handleOpenGuide}
                aria-label={t('stage.emblemGuideAria')}
                title={t('stage.emblemGuideAria')}
              >
                <span className="vault-halo-ring" aria-hidden="true" />
                <span className="vault-sparkle" aria-hidden="true">
                  ✦
                </span>
                <ShieldVaultIcon size={32} />
              </button>
              <span className="vault-emblem-hint">{t('stage.emblemGuideHint')}</span>
            </div>
          </div>

        {isRunning && (
          <div style={{ marginTop: 14 }}>
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                fontSize: 12,
                color: 'var(--fg-muted)',
                marginBottom: 6,
              }}
            >
              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                {phaseText}
              </span>
              {adbBackup.total > 0 && (
                <span className="font-mono-num" style={{ marginLeft: 10 }}>
                  {pct}%
                </span>
              )}
            </div>
            <div className="usb-progress-track">
              {adbBackup.total > 0 ? (
                <div className="usb-progress-fill" style={{ width: `${pct}%` }} />
              ) : (
                <div className="usb-progress-indeterminate" />
              )}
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
                onClick={() => setWarningsOpen(true)}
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

        {apkBanner && (
          <div
            className={`alert-banner ${apkBanner.ok ? 'alert-ok' : 'alert-err'}`}
            style={{ marginTop: 12 }}
          >
            <span>{apkBanner.text}</span>
          </div>
        )}
      </div>

        <div className="vault-stage-footer">
          {usbStatusNode}
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <button
              type="button"
              className="editorial-btn"
              disabled={isRunning || installingApk || !adbDevices?.available}
              onClick={() => openGuideModal('wifi')}
            >
              <WifiIcon size={14} />
              <span>{t('stage.wifiConnectBtn')}</span>
            </button>
            {readyDevice && (
              <button
                type="button"
                className="editorial-btn"
                disabled={isRunning || installingApk}
                onClick={() => void handleInstallCompanion()}
              >
                <SmartphoneIcon size={14} />
                <span>
                  {installingApk
                    ? t('stage.installingCompanionBtn')
                    : t('stage.installCompanionBtn')}
                </span>
              </button>
            )}
            <button
              type="button"
              className="editorial-btn editorial-btn-primary"
              disabled={isRunning || !readyDevice}
              onClick={() => onStartBackup(readyDevice?.serial)}
            >
              <UsbIcon size={15} />
              <span>{isRunning ? t('stage.backingUp') : t('stage.backupNow')}</span>
            </button>
          </div>
        </div>
      </EditorialCard>

      <SetupGuideModal
        open={guideOpen}
        onClose={() => setGuideOpen(false)}
        adbAvailable={Boolean(adbDevices?.available)}
        hasReadyDevice={Boolean(readyDevice)}
        hasUnauthDevice={Boolean(unauthDevice)}
        initialTab={guideTab}
        onDeviceConnected={onRefreshDevices}
      />

      <WarningsModal
        open={warningsOpen}
        warnings={adbBackup.warnings ?? []}
        onClose={() => setWarningsOpen(false)}
      />
    </>
  );
};
