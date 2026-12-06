import React, { useRef } from 'react';
import { useI18n } from '../i18n';
import {
  revokePairedDevice,
  type ADBDevicesResponse,
  type ADBDeviceView,
  type PairedDevicesResponse,
  type WirelessSyncState,
} from '../lib/api';
import { formatBytes } from '../lib/format';
import { isWifiDevice, type ApkBannerState } from '../lib/useDeviceSyncState';
import { ADBEnvGuide } from './ADBEnvGuide';
import { EditorialCard } from './EditorialCard';
import {
  QrCodeIcon,
  RefreshIcon,
  ShieldVaultIcon,
  SmartphoneIcon,
  SparklesIcon,
  UsbIcon,
  WifiIcon,
} from './Icons';
import { LiquidDot } from './LiquidDot';
import type { GuideMode } from './SetupGuideModal';

interface DevicesPanelProps {
  adbDevices: ADBDevicesResponse | null;
  readyDevice: ADBDeviceView | null;
  pairedInfo: PairedDevicesResponse | null;
  wirelessSync?: WirelessSyncState | null;
  backupRunning: boolean;
  installingApk: boolean;
  companionApkMissing: boolean;
  apkGuideOpen: boolean;
  apkBanner: ApkBannerState | null;
  onInstallCompanion: (file?: File) => Promise<void>;
  onRefreshDevices: () => void;
  onRefreshPaired: () => Promise<void>;
  onOpenConnectWizard: (mode: GuideMode) => void;
}

export const DevicesPanel: React.FC<DevicesPanelProps> = ({
  adbDevices,
  readyDevice,
  pairedInfo,
  wirelessSync,
  backupRunning,
  installingApk,
  companionApkMissing,
  apkGuideOpen,
  apkBanner,
  onInstallCompanion,
  onRefreshDevices,
  onRefreshPaired,
  onOpenConnectWizard,
}) => {
  const { t } = useI18n();
  const apkFileInputRef = useRef<HTMLInputElement | null>(null);
  const [revokeError, setRevokeError] = React.useState<string | null>(null);

  const devices = adbDevices?.devices ?? [];
  const wirelessSyncing = wirelessSync?.state === 'syncing';
  const wirelessDeviceName =
    wirelessSync?.device_model?.trim() || wirelessSync?.device_id?.trim() || 'Android';

  const handleRevoke = async (deviceId: string) => {
    setRevokeError(null);
    try {
      await revokePairedDevice(deviceId);
      await onRefreshPaired();
    } catch (err) {
      setRevokeError(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <EditorialCard stagger={0} tilt={false}>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 14,
            flexWrap: 'wrap',
          }}
        >
          <div>
            <span className="kicker">{t('devices.kicker')}</span>
            <h2 className="font-serif-display" style={{ margin: '4px 0 4px', fontSize: 22 }}>
              {t('devices.title')}
            </h2>
            <p className="vault-subtitle" style={{ fontSize: 13 }}>
              {t('devices.subtitle')}
            </p>
          </div>
          <button
            type="button"
            className="editorial-btn editorial-btn-primary"
            disabled={backupRunning}
            onClick={() => onOpenConnectWizard('choose')}
          >
            <SparklesIcon size={15} />
            <span>{t('devices.launchWizardBtn')}</span>
          </button>
        </div>
      </EditorialCard>

      <div className="devices-grid">
        <EditorialCard stagger={1} tilt={false} className="panel-flex-card">
          <div className="panel-card-head">
            <div>
              <span className="kicker">{t('devices.adbCardKicker')}</span>
              <h3 className="font-serif-display" style={{ margin: '3px 0 0', fontSize: 18 }}>
                {t('devices.adbCardTitle')}
              </h3>
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <button
                type="button"
                className="editorial-btn editorial-btn-sm"
                onClick={onRefreshDevices}
              >
                <RefreshIcon size={13} />
                <span>{t('adbEnv.redetectBtn')}</span>
              </button>
              <button
                type="button"
                className="editorial-btn editorial-btn-sm"
                disabled={backupRunning || !adbDevices?.available}
                onClick={() => onOpenConnectWizard('wifi')}
              >
                <WifiIcon size={13} />
                <span>{t('stage.wifiConnectBtn')}</span>
              </button>
            </div>
          </div>

          <div className="kv-list" style={{ marginTop: 14 }}>
            {devices.length > 0 ? (
              devices.map((dev) => {
                const wifi = isWifiDevice(dev);
                const isMdns = wifi && dev.serial.includes('._tcp');
                const ready = dev.state === 'device';
                const unauth = dev.state === 'unauthorized';
                const stateLabel = ready
                  ? t('devices.stateReady')
                  : unauth
                    ? t('devices.stateUnauthorized')
                    : dev.state === 'offline'
                      ? t('devices.stateOffline')
                      : dev.state;
                const transportLabel = !wifi
                  ? t('devices.transportUsb')
                  : isMdns
                    ? t('devices.transportWifiMdns')
                    : t('devices.transportWifiIp');
                return (
                  <div key={dev.serial} className="kv-row">
                    <div className="device-row-main">
                      <LiquidDot tone={ready ? 'protected' : unauth ? 'warning' : 'idle'} pulse={ready || unauth} />
                      {wifi ? <WifiIcon size={14} /> : <UsbIcon size={14} />}
                      <div className="device-row-text">
                        <div style={{ fontWeight: 600, fontSize: 13 }}>
                          {dev.market_name || dev.model || dev.serial}
                        </div>
                        <div className="device-row-sub font-mono-num" title={dev.serial}>
                          {transportLabel} · {dev.serial}
                          {dev.android_version ? ` · Android ${dev.android_version}` : ''}
                        </div>
                      </div>
                    </div>
                    <span className={`tag-chip ${ready ? 'tag-chip-ok' : unauth ? 'tag-chip-warn' : ''}`}>
                      {stateLabel}
                    </span>
                  </div>
                );
              })
            ) : (
              <div className="devices-empty-box">
                <p className="vault-subtitle" style={{ fontSize: 12.5, margin: 0 }}>
                  {adbDevices?.available ? t('devices.adbEmpty') : t('stage.adbUnavailable')}
                </p>
                {adbDevices?.available && (
                  <button
                    type="button"
                    className="editorial-btn"
                    style={{ padding: '5px 11px', fontSize: 12 }}
                    onClick={() => onOpenConnectWizard('usb')}
                  >
                    <UsbIcon size={13} />
                    <span>{t('devices.openUsbGuideBtn')}</span>
                  </button>
                )}
              </div>
            )}
          </div>

          {adbDevices !== null && !adbDevices.available && (
            <ADBEnvGuide adbDevices={adbDevices} onRedetect={onRefreshDevices} compact />
          )}

          {readyDevice && (
            <div className="devices-companion-box">
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 10,
                  flexWrap: 'wrap',
                }}
              >
                <div>
                  <div style={{ fontWeight: 600, fontSize: 13 }}>{t('devices.companionTitle')}</div>
                  <div style={{ fontSize: 12, color: 'var(--fg-muted)' }}>
                    {t('devices.companionDesc')}
                  </div>
                </div>
                <button
                  type="button"
                  className="editorial-btn"
                  disabled={backupRunning || installingApk}
                  onClick={() => void onInstallCompanion()}
                >
                  <SmartphoneIcon size={14} />
                  <span>
                    {installingApk
                      ? t('stage.installingCompanionBtn')
                      : t('stage.installCompanionBtn')}
                  </span>
                </button>
              </div>

              {apkBanner && (
                <div className={`alert-banner ${apkBanner.ok ? 'alert-ok' : 'alert-err'}`}>
                  <span>{t(apkBanner.key, apkBanner.vars)}</span>
                </div>
              )}

              {apkGuideOpen && companionApkMissing && (
                <div
                  className="alert-banner alert-warn"
                  style={{ flexDirection: 'column', alignItems: 'stretch', gap: 10 }}
                >
                  <div style={{ fontWeight: 600 }}>{t('stage.installCompanionMissingTitle')}</div>
                  <div style={{ fontSize: 12.5, color: 'var(--fg-muted)', lineHeight: 1.5 }}>
                    {t('stage.installCompanionMissingDesc')}
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      className="editorial-btn editorial-btn-primary"
                      disabled={backupRunning || installingApk}
                      onClick={() => apkFileInputRef.current?.click()}
                    >
                      <SmartphoneIcon size={14} />
                      <span>
                        {installingApk
                          ? t('stage.installingCompanionBtn')
                          : t('stage.installCompanionUploadBtn')}
                      </span>
                    </button>
                    <a
                      className="editorial-btn"
                      href="https://github.com/himanzero/DroidShadow/releases/latest"
                      target="_blank"
                      rel="noopener noreferrer"
                      style={{ textDecoration: 'none' }}
                    >
                      <span>{t('stage.installCompanionDownloadBtn')}</span>
                    </a>
                  </div>
                  <details style={{ fontSize: 12, color: 'var(--fg-subtle)' }}>
                    <summary style={{ cursor: 'pointer', userSelect: 'none' }}>
                      {t('stage.installCompanionDevSummary')}
                    </summary>
                    <div style={{ marginTop: 6, lineHeight: 1.5 }}>
                      {t('stage.installCompanionDevHint')}
                    </div>
                  </details>
                </div>
              )}

              <input
                ref={apkFileInputRef}
                type="file"
                accept=".apk"
                style={{ display: 'none' }}
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  e.target.value = '';
                  if (file) {
                    void onInstallCompanion(file);
                  }
                }}
              />
            </div>
          )}
        </EditorialCard>

        <EditorialCard stagger={2} tilt={false} className="panel-flex-card">
          <div className="panel-card-head">
            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <span className="kicker">{t('stage.wirelessTitle')}</span>
                <span className="tag-chip tag-chip-accent">{t('stage.wirelessBadge')}</span>
              </div>
              <h3 className="font-serif-display" style={{ margin: '3px 0 0', fontSize: 18 }}>
                {t('devices.wirelessCardTitle')}
              </h3>
            </div>
            <button
              type="button"
              className="editorial-btn editorial-btn-sm"
              disabled={backupRunning}
              onClick={() => onOpenConnectWizard('mtls')}
            >
              <QrCodeIcon size={13} />
              <span>
                {pairedInfo && pairedInfo.devices.length > 0
                  ? t('stage.wirelessManageBtn')
                  : t('stage.wirelessPairBtn')}
              </span>
            </button>
          </div>

          <p className="vault-subtitle" style={{ fontSize: 12.5, marginTop: 8 }}>
            {pairedInfo && !pairedInfo.enabled
              ? t('stage.wirelessDisabled')
              : pairedInfo && pairedInfo.devices.length > 0
                ? t('stage.wirelessPairedDesc', { count: pairedInfo.devices.length })
                : t('stage.wirelessUnpairedDesc')}
          </p>

          {wirelessSyncing && wirelessSync && (
            <div className="vault-wireless-progress" style={{ marginTop: 12 }} role="status">
              <div className="vault-wireless-progress-meta">
                <span className="vault-wireless-progress-title">
                  {t('stage.wirelessSyncingTitle', { device: wirelessDeviceName })}
                </span>
                <span className="vault-wireless-progress-stats font-mono-num">
                  {t('stage.wirelessProgressStats', {
                    chunks: wirelessSync.chunks_uploaded,
                    bytes: formatBytes(wirelessSync.bytes_uploaded),
                  })}
                </span>
              </div>
            </div>
          )}

          {revokeError && (
            <div className="alert-banner alert-err" style={{ marginTop: 10 }}>
              <span>{revokeError}</span>
            </div>
          )}

          <div className="kv-list" style={{ marginTop: 14 }}>
            {pairedInfo && pairedInfo.devices.length > 0 ? (
              pairedInfo.devices.map((dev) => (
                <div key={dev.device_id} className="kv-row">
                  <div className="device-row-main">
                    <LiquidDot tone="protected" />
                    <ShieldVaultIcon size={14} />
                    <div className="device-row-text">
                      <div style={{ fontWeight: 600, fontSize: 13 }}>
                        {dev.device_name?.trim() || dev.device_id}
                      </div>
                      <div className="device-row-sub font-mono-num" title={dev.device_id}>
                        {dev.device_id} · {dev.fingerprint.slice(0, 16)}…
                      </div>
                    </div>
                  </div>
                  <button
                    type="button"
                    className="file-action-btn"
                    onClick={() => void handleRevoke(dev.device_id)}
                  >
                    {t('guide.mtls.revokeBtn')}
                  </button>
                </div>
              ))
            ) : (
              <div className="devices-empty-box">
                <p className="vault-subtitle" style={{ fontSize: 12.5, margin: 0 }}>
                  {t('guide.mtls.devicesEmpty')}
                </p>
                <button
                  type="button"
                  className="editorial-btn editorial-btn-primary"
                  style={{ padding: '5px 12px', fontSize: 12 }}
                  disabled={backupRunning || (pairedInfo !== null && !pairedInfo.enabled)}
                  onClick={() => onOpenConnectWizard('mtls')}
                >
                  <QrCodeIcon size={13} />
                  <span>{t('stage.wirelessPairBtn')}</span>
                </button>
              </div>
            )}
          </div>
        </EditorialCard>
      </div>
    </div>
  );
};
