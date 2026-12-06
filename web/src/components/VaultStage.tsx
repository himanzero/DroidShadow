import React, { useCallback, useEffect, useRef, useState } from 'react';
import { type TranslationKey, useI18n } from '../i18n';
import type {
  ADBBackupState,
  ADBDevicesResponse,
  ADBDeviceView,
  ADBPrefsEvent,
  PairedDevicesResponse,
  Snapshot,
  WirelessSyncState,
} from '../lib/api';
import {
  cancelADBBackup,
  fetchADBExcludes,
  fetchADBPrefs,
  fetchADBScreenState,
  fetchPairedDevices,
  installCompanionAPK,
  pushADBExcludes,
  pushADBPrefs,
} from '../lib/api';
import { formatBytes, formatRelativeTime } from '../lib/format';
import { EditorialCard } from './EditorialCard';
import { ExcludesModal } from './ExcludesModal';
import { ADBEnvGuide } from './ADBEnvGuide';
import { ShieldVaultIcon, SmartphoneIcon, UsbIcon, WifiIcon } from './Icons';
import { LiquidDot, type DotTone } from './LiquidDot';
import { SetupGuideModal, type GuideTab } from './SetupGuideModal';
import { WarningsModal } from './WarningsModal';

const ADB_EXCLUDES_STORAGE_KEY = 'droidshadow.adb.excludes.v1';
const ADB_PREFS_STORAGE_KEY = 'droidshadow.adb.prefs.v1';
const LEGACY_CAPTURE_HOMESCREEN_KEY = 'droidshadow.captureHomescreen';
const FALLBACK_DEFAULT_EXCLUDES = ['.thumbnails', 'DCIM/.thumbnails', '*.tmp', '.[Cc]ache', '[Cc]ache'];

interface ExcludesStorageState {
  items: string[];
  updatedAt: number;
  customized: boolean;
}

interface AdbPrefsStorageState {
  captureHomescreen: boolean;
  updatedAt: number;
  customized: boolean;
}

function loadSavedPrefs(): AdbPrefsStorageState {
  try {
    const raw = window.localStorage.getItem(ADB_PREFS_STORAGE_KEY);
    if (raw !== null) {
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object' && typeof parsed.captureHomescreen === 'boolean') {
        return {
          captureHomescreen: parsed.captureHomescreen,
          updatedAt: typeof parsed.updatedAt === 'number' ? parsed.updatedAt : 0,
          customized: Boolean(parsed.customized),
        };
      }
    }
    const legacy = window.localStorage.getItem(LEGACY_CAPTURE_HOMESCREEN_KEY);
    if (legacy === '1' || legacy === '0') {
      return {
        captureHomescreen: legacy === '1',
        updatedAt: 1,
        customized: true,
      };
    }
  } catch {
    // Ignore storage read errors and fall back to defaults.
  }
  return { captureHomescreen: false, updatedAt: 0, customized: false };
}

function savePrefsToStorage(state: AdbPrefsStorageState): void {
  try {
    window.localStorage.setItem(ADB_PREFS_STORAGE_KEY, JSON.stringify(state));
    window.localStorage.setItem(LEGACY_CAPTURE_HOMESCREEN_KEY, state.captureHomescreen ? '1' : '0');
  } catch {
    // Ignore storage quota errors.
  }
}

function loadSavedExcludes(defaults: string[]): ExcludesStorageState {
  try {
    const raw = window.localStorage.getItem(ADB_EXCLUDES_STORAGE_KEY);
    if (raw !== null) {
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed) && parsed.every((v) => typeof v === 'string')) {
        return { items: parsed, updatedAt: 1, customized: true };
      }
      if (
        parsed &&
        typeof parsed === 'object' &&
        Array.isArray(parsed.items) &&
        parsed.items.every((v: unknown) => typeof v === 'string')
      ) {
        return {
          items: parsed.items,
          updatedAt: typeof parsed.updatedAt === 'number' ? parsed.updatedAt : 0,
          customized: Boolean(parsed.customized),
        };
      }
    }
  } catch {
    // Ignore storage read errors and fall back to defaults.
  }
  return { items: defaults, updatedAt: 0, customized: false };
}

function saveExcludesToStorage(state: ExcludesStorageState): void {
  try {
    window.localStorage.setItem(ADB_EXCLUDES_STORAGE_KEY, JSON.stringify(state));
  } catch {
    // Ignore storage quota errors.
  }
}

function isWifiSerial(serial: string): boolean {
  return serial.includes('._tcp') || serial.includes(':');
}

function isWifiDevice(d: ADBDeviceView): boolean {
  if (d.transport === 'wifi') return true;
  if (d.transport === 'usb') return false;
  return isWifiSerial(d.serial);
}

interface VaultStageProps {
  latestSnapshot: Snapshot | null;
  adbDevices: ADBDevicesResponse | null;
  adbBackup: ADBBackupState;
  adbPrefs?: ADBPrefsEvent | null;
  wirelessSync?: WirelessSyncState | null;
  onStartBackup: (serial?: string, excludes?: string[], captureHomescreen?: boolean) => void;
  onRefreshDevices?: () => void;
}

export const VaultStage: React.FC<VaultStageProps> = ({
  latestSnapshot,
  adbDevices,
  adbBackup,
  adbPrefs,
  wirelessSync,
  onStartBackup,
  onRefreshDevices,
}) => {
  const { t, locale } = useI18n();
  const [sparkling, setSparkling] = useState(false);
  const [guideOpen, setGuideOpen] = useState(false);
  const [guideTab, setGuideTab] = useState<GuideTab>('coloros');
  const [warningsOpen, setWarningsOpen] = useState(false);
  const [excludesOpen, setExcludesOpen] = useState(false);
  const serverDefaultExcludes = adbDevices?.default_excludes ?? FALLBACK_DEFAULT_EXCLUDES;
  const [excludesState, setExcludesState] = useState<ExcludesStorageState>(() =>
    loadSavedExcludes(serverDefaultExcludes),
  );
  const lastSyncedSerialRef = React.useRef<string | null>(null);
  const readySerialRef = React.useRef<string | null>(null);
  const excludesPushSeqRef = React.useRef(0);
  const [excludesSyncError, setExcludesSyncError] = useState<string | null>(null);
  const [startingBackup, setStartingBackup] = useState(false);
  const [lockPrompt, setLockPrompt] = useState<{
    serial: string;
    excludes: string[];
    stillLocked?: boolean;
    checking?: boolean;
  } | null>(null);
  const lockDialogRef = React.useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dlg = lockDialogRef.current;
    if (!dlg) return;
    if (lockPrompt) {
      if (!dlg.open) dlg.showModal();
    } else if (dlg.open) {
      dlg.close();
    }
  }, [lockPrompt]);
  const [prefsState, setPrefsState] = useState<AdbPrefsStorageState>(() => loadSavedPrefs());
  const captureHomescreen = prefsState.captureHomescreen;
  const toggleCaptureHomescreen = useCallback((checked: boolean) => {
    const updatedAt = Date.now();
    const nextState: AdbPrefsStorageState = {
      captureHomescreen: checked,
      updatedAt,
      customized: true,
    };
    setPrefsState(nextState);
    savePrefsToStorage(nextState);
    const activeSerial = readySerialRef.current ?? '';
    void pushADBPrefs(activeSerial, checked, updatedAt).catch(() => {
      // Non-blocking: local preference will re-sync on next device connect or backup.
    });
  }, []);
  const [installingApk, setInstallingApk] = useState(false);
  const [pairedInfo, setPairedInfo] = useState<PairedDevicesResponse | null>(null);
  const [dismissedSyncKey, setDismissedSyncKey] = useState<string | null>(null);
  const [nowMs, setNowMs] = useState<number>(() => Date.now());
  const [lastProgressAt, setLastProgressAt] = useState<number>(() => Date.now());
  const [reconnectedNotice, setReconnectedNotice] = useState(false);
  const wasRetryingRef = useRef(false);
  const apkFileInputRef = useRef<HTMLInputElement | null>(null);
  const [apkGuideOpen, setApkGuideOpen] = useState(false);
  const [apkBanner, setApkBanner] = useState<{
    ok: boolean;
    key: TranslationKey;
    vars?: Record<string, string | number>;
  } | null>(null);

  const loadPairedDevices = useCallback(async () => {
    try {
      const info = await fetchPairedDevices();
      setPairedInfo(info);
    } catch {
      // Non-blocking: mTLS status is optional on the stage card.
    }
  }, []);

  useEffect(() => {
    void loadPairedDevices();
  }, [loadPairedDevices, latestSnapshot?.id]);

  useEffect(() => {
    if (!guideOpen) {
      void loadPairedDevices();
    }
  }, [guideOpen, loadPairedDevices]);

  const backupRunning = adbBackup.state === 'running';
  useEffect(() => {
    if (!backupRunning) {
      wasRetryingRef.current = false;
      setReconnectedNotice(false);
      return;
    }
    setNowMs(Date.now());
    const id = window.setInterval(() => {
      setNowMs(Date.now());
    }, 500);
    return () => window.clearInterval(id);
  }, [backupRunning]);

  useEffect(() => {
    setLastProgressAt(Date.now());
  }, [
    backupRunning,
    adbBackup.phase,
    adbBackup.current,
    adbBackup.total,
    adbBackup.path,
    adbBackup.retry?.attempt,
    adbBackup.retry?.probing,
    adbBackup.retry?.next_retry_at,
  ]);

  useEffect(() => {
    const retryingNow = backupRunning && Boolean(adbBackup.retry);
    if (retryingNow) {
      wasRetryingRef.current = true;
      setReconnectedNotice(false);
      return;
    }
    if (backupRunning && wasRetryingRef.current) {
      wasRetryingRef.current = false;
      setReconnectedNotice(true);
      const timer = window.setTimeout(() => {
        setReconnectedNotice(false);
      }, 2200);
      return () => window.clearTimeout(timer);
    }
  }, [backupRunning, adbBackup.retry]);

  const handleExcludesChange = useCallback(
    (next: string[]) => {
      const updatedAt = Date.now();
      const nextState: ExcludesStorageState = {
        items: next,
        updatedAt,
        customized: true,
      };
      setExcludesState(nextState);
      saveExcludesToStorage(nextState);
      const activeSerial = readySerialRef.current ?? '';
      const seq = ++excludesPushSeqRef.current;
      void pushADBExcludes(activeSerial, next, updatedAt)
        .then(() => {
          if (excludesPushSeqRef.current === seq) {
            setExcludesSyncError(null);
          }
        })
        .catch((err) => {
          if (excludesPushSeqRef.current === seq) {
            setExcludesSyncError(err instanceof Error ? err.message : String(err));
          }
        });
    },
    [],
  );

  useEffect(() => {
    if (!excludesState.customized && adbDevices?.default_excludes) {
      setExcludesState({
        items: adbDevices.default_excludes,
        updatedAt: 0,
        customized: false,
      });
    }
  }, [adbDevices?.default_excludes, excludesState.customized]);

  const syncExcludesWithDevice = useCallback(
    async (serial: string): Promise<string[]> => {
      const latestLocal = loadSavedExcludes(serverDefaultExcludes);
      try {
        const remote = await fetchADBExcludes(serial);
        if (
          remote.exists &&
          (remote.updated_at >= latestLocal.updatedAt || !latestLocal.customized)
        ) {
          const synced: ExcludesStorageState = {
            items: remote.excludes,
            updatedAt: remote.updated_at,
            customized: true,
          };
          setExcludesState(synced);
          saveExcludesToStorage(synced);
          setExcludesSyncError(null);
          return remote.excludes;
        }
        if (
          latestLocal.customized &&
          (!remote.exists || latestLocal.updatedAt > remote.updated_at)
        ) {
          const pushTs = latestLocal.updatedAt > 0 ? latestLocal.updatedAt : Date.now();
          if (latestLocal.updatedAt === 0) {
            const stamped: ExcludesStorageState = { ...latestLocal, updatedAt: pushTs };
            setExcludesState(stamped);
            saveExcludesToStorage(stamped);
          }
          await pushADBExcludes(serial, latestLocal.items, pushTs);
          setExcludesSyncError(null);
          return latestLocal.items;
        }
        if (!remote.exists && !latestLocal.customized) {
          const nextItems = Array.isArray(remote.excludes) ? remote.excludes : latestLocal.items;
          const synced: ExcludesStorageState = {
            items: nextItems,
            updatedAt: 0,
            customized: false,
          };
          setExcludesState(synced);
          saveExcludesToStorage(synced);
          setExcludesSyncError(null);
          return nextItems;
        }
        setExcludesSyncError(null);
      } catch (err) {
        setExcludesSyncError(err instanceof Error ? err.message : String(err));
      }
      return latestLocal.items;
    },
    [serverDefaultExcludes],
  );

  const syncPrefsWithDevice = useCallback(async (serial: string): Promise<boolean> => {
    const latestLocal = loadSavedPrefs();
    try {
      const remote = await fetchADBPrefs(serial);
      if (
        remote.exists &&
        (remote.updated_at >= latestLocal.updatedAt || !latestLocal.customized)
      ) {
        const synced: AdbPrefsStorageState = {
          captureHomescreen: Boolean(remote.capture_homescreen),
          updatedAt: remote.updated_at,
          customized: true,
        };
        setPrefsState(synced);
        savePrefsToStorage(synced);
        return synced.captureHomescreen;
      }
      if (
        latestLocal.customized &&
        (!remote.exists || latestLocal.updatedAt > remote.updated_at)
      ) {
        const pushTs = latestLocal.updatedAt > 1 ? latestLocal.updatedAt : Date.now();
        if (pushTs !== latestLocal.updatedAt) {
          const stamped: AdbPrefsStorageState = { ...latestLocal, updatedAt: pushTs };
          setPrefsState(stamped);
          savePrefsToStorage(stamped);
        }
        await pushADBPrefs(serial, latestLocal.captureHomescreen, pushTs);
        return latestLocal.captureHomescreen;
      }
    } catch {
      // Non-blocking: keep local preference on transient error.
    }
    return latestLocal.captureHomescreen;
  }, []);

  useEffect(() => {
    if (!adbPrefs || !adbPrefs.exists) {
      return;
    }
    const latestLocal = loadSavedPrefs();
    if (adbPrefs.updated_at >= latestLocal.updatedAt || !latestLocal.customized) {
      const synced: AdbPrefsStorageState = {
        captureHomescreen: Boolean(adbPrefs.capture_homescreen),
        updatedAt: adbPrefs.updated_at,
        customized: true,
      };
      setPrefsState(synced);
      savePrefsToStorage(synced);
    }
  }, [adbPrefs]);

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

  const isRunning = adbBackup.state === 'running';
  const [cancelingBackup, setCancelingBackup] = useState(false);

  useEffect(() => {
    if (!isRunning) {
      setCancelingBackup(false);
    }
  }, [isRunning]);

  const handleCancelBackup = useCallback(async () => {
    setCancelingBackup(true);
    try {
      await cancelADBBackup();
    } catch {
      setCancelingBackup(false);
    }
  }, []);
  const readyDevices = (adbDevices?.devices ?? []).filter((d) => d.state === 'device');
  const readyDevice = readyDevices.find((d) => !isWifiDevice(d)) ?? readyDevices[0] ?? null;
  const unauthDevices = (adbDevices?.devices ?? []).filter((d) => d.state === 'unauthorized');
  const unauthDevice = unauthDevices.find((d) => !isWifiDevice(d)) ?? unauthDevices[0] ?? null;
  const readyIsWifi = readyDevice ? isWifiDevice(readyDevice) : false;
  const unauthIsWifi = unauthDevice ? isWifiDevice(unauthDevice) : false;
  readySerialRef.current = readyDevice?.serial ?? null;

  useEffect(() => {
    const serial = readyDevice?.serial;
    if (!serial) {
      if (lastSyncedSerialRef.current !== '__server__') {
        lastSyncedSerialRef.current = '__server__';
        void syncExcludesWithDevice('');
        void syncPrefsWithDevice('');
      }
      return;
    }
    if (lastSyncedSerialRef.current === serial) {
      return;
    }
    lastSyncedSerialRef.current = serial;
    void syncExcludesWithDevice(serial);
    void syncPrefsWithDevice(serial);
  }, [readyDevice?.serial, syncExcludesWithDevice, syncPrefsWithDevice]);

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

  const companionApkMissing = adbDevices?.companion_apk_available === false;

  useEffect(() => {
    if (!companionApkMissing) {
      setApkGuideOpen(false);
    }
  }, [companionApkMissing]);

  const handleInstallCompanion = useCallback(
    async (file?: File) => {
      if (!readyDevice) {
        return;
      }
      if (!file && companionApkMissing) {
        setApkBanner(null);
        setApkGuideOpen((prev) => !prev);
        return;
      }
      setInstallingApk(true);
      setApkBanner(null);
      try {
        const resp = await installCompanionAPK(readyDevice.serial, file);
        setApkGuideOpen(false);
        setApkBanner({
          ok: true,
          key: resp.reverse_ok ? 'stage.installCompanionSuccess' : 'stage.installCompanionSuccessNoRev',
          vars: {
            serial: resp.serial,
            port: resp.reversed_port,
          },
        });
      } catch (err) {
        setApkBanner({
          ok: false,
          key: 'stage.installCompanionFailed',
          vars: {
            error: err instanceof Error ? err.message : String(err),
          },
        });
      } finally {
        setInstallingApk(false);
      }
    },
    [readyDevice, companionApkMissing],
  );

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
    subtitle = t(syncingIsWifi ? 'stage.subtitleSyncingWifi' : 'stage.subtitleSyncing', {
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
    usbStatusNode = (
      <button
        type="button"
        className="pill-badge pill-badge-btn"
        onClick={() => openGuideModal(unauthIsWifi ? 'wifi' : 'coloros')}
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
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 10,
                fontSize: 12,
                color: 'var(--fg-muted)',
                marginBottom: 6,
              }}
            >
              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                {phaseText}
              </span>
              <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexShrink: 0 }}>
                {!activeRetry && stalledWaitSec >= 3 && (
                  <span className="font-mono-num" style={{ fontSize: 11.5, color: 'var(--fg-muted)' }}>
                    {t('stage.waitingDevice', { seconds: stalledWaitSec })}
                  </span>
                )}
                {adbBackup.total > 0 && (
                  <span className="font-mono-num">{pct}%</span>
                )}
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
                  className={`usb-progress-fill${activeRetry ? ' usb-progress-fill--retrying' : ''}`}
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
            <span>{t(apkBanner.key, apkBanner.vars)}</span>
          </div>
        )}

        {apkGuideOpen && companionApkMissing && readyDevice && (
          <div
            className="alert-banner alert-warn"
            style={{
              marginTop: 12,
              display: 'flex',
              flexDirection: 'column',
              alignItems: 'stretch',
              gap: 10,
            }}
          >
            <div style={{ fontWeight: 600 }}>{t('stage.installCompanionMissingTitle')}</div>
            <div style={{ fontSize: 12.5, color: 'var(--fg-muted)', lineHeight: 1.5 }}>
              {t('stage.installCompanionMissingDesc')}
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <button
                type="button"
                className="editorial-btn editorial-btn-primary"
                disabled={isRunning || installingApk}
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
              void handleInstallCompanion(file);
            }
          }}
        />

        {excludesSyncError && (
          <div className="alert-banner alert-err" style={{ marginTop: 12 }}>
            <span>{t('stage.excludesSyncFailed', { error: excludesSyncError })}</span>
          </div>
        )}

        {adbDevices !== null && !adbDevices.available && (
          <ADBEnvGuide adbDevices={adbDevices} onRedetect={onRefreshDevices} />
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
              className="editorial-btn"
              disabled={isRunning}
              onClick={() => setExcludesOpen(true)}
            >
              <span>{t('stage.excludesBtn', { count: excludesState.items.length })}</span>
            </button>
            <button
              type="button"
              className="editorial-btn editorial-btn-primary"
              disabled={isRunning || startingBackup || !readyDevice}
              onClick={() => {
                if (!readyDevice || startingBackup) return;
                setStartingBackup(true);
                void Promise.all([
                  syncExcludesWithDevice(readyDevice.serial),
                  syncPrefsWithDevice(readyDevice.serial),
                ])
                  .then(async ([latestExcludes, latestCaptureHomescreen]) => {
                    if (latestCaptureHomescreen) {
                      try {
                        const screen = await fetchADBScreenState(readyDevice.serial);
                        if (!screen.unlocked) {
                          setLockPrompt({ serial: readyDevice.serial, excludes: latestExcludes });
                          return;
                        }
                      } catch {
                        // Fall through to backup if screen-state check fails.
                      }
                    }
                    onStartBackup(readyDevice.serial, latestExcludes, latestCaptureHomescreen);
                  })
                  .finally(() => setStartingBackup(false));
              }}
            >
              {readyIsWifi ? <WifiIcon size={15} /> : <UsbIcon size={15} />}
              <span>
                {isRunning
                  ? t('stage.backingUp')
                  : t(readyIsWifi ? 'stage.backupNowWifi' : 'stage.backupNow')}
              </span>
            </button>
          </div>
        </div>

        <label
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 8,
            marginTop: 10,
            fontSize: 12,
            color: 'var(--fg-muted)',
            cursor: isRunning ? 'not-allowed' : 'pointer',
            userSelect: 'none',
          }}
        >
          <input
            type="checkbox"
            checked={captureHomescreen}
            disabled={isRunning}
            onChange={(e) => toggleCaptureHomescreen(e.target.checked)}
          />
          <span style={{ fontWeight: 500, color: 'var(--fg)' }}>
            {t('stage.captureHomescreenLabel')}
          </span>
          <span>— {t('stage.captureHomescreenHint')}</span>
        </label>

        <div className="vault-wireless-zone">
          <div className="vault-wireless-info">
            <div className="vault-wireless-title-row">
              <LiquidDot
                tone={
                  wirelessSyncing
                    ? 'active'
                    : pairedInfo && pairedInfo.enabled && pairedInfo.devices.length > 0
                      ? 'protected'
                      : 'idle'
                }
                pulse={
                  wirelessSyncing ||
                  Boolean(pairedInfo && pairedInfo.enabled && pairedInfo.devices.length > 0)
                }
              />
              <span>{t('stage.wirelessTitle')}</span>
              <span className="tag-chip tag-chip-accent">{t('stage.wirelessBadge')}</span>
              {pairedInfo?.devices.map((dev) => (
                <span key={dev.device_id} className="tag-chip">
                  <SmartphoneIcon size={11} />
                  <span>{dev.device_name?.trim() || dev.device_id}</span>
                </span>
              ))}
            </div>
            <div className="vault-wireless-desc">
              {pairedInfo && !pairedInfo.enabled
                ? t('stage.wirelessDisabled')
                : pairedInfo && pairedInfo.devices.length > 0
                  ? t('stage.wirelessPairedDesc', { count: pairedInfo.devices.length })
                  : t('stage.wirelessUnpairedDesc')}
            </div>
          </div>

          <button
            type="button"
            className="editorial-btn"
            disabled={isRunning}
            onClick={() => openGuideModal('mtls')}
          >
            <ShieldVaultIcon size={14} />
            <span>
              {pairedInfo && pairedInfo.devices.length > 0
                ? t('stage.wirelessManageBtn')
                : t('stage.wirelessPairBtn')}
            </span>
          </button>

          {wirelessSyncing && wirelessSync && (
            <div className="vault-wireless-progress" role="status" aria-live="polite">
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
                  <div className="usb-progress-fill" style={{ width: `${wirelessPct}%` }} />
                ) : (
                  <div className="usb-progress-indeterminate" />
                )}
              </div>
            </div>
          )}

          {wirelessCommitted && wirelessSync && (
            <div className="vault-wireless-done" role="status" aria-live="polite">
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
            <div className="vault-wireless-interrupted" role="status" aria-live="polite">
              <LiquidDot tone="warning" />
              <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                <span style={{ fontWeight: 600 }}>
                  {t('stage.wirelessInterruptedTitle', { device: wirelessDeviceName })}
                </span>
                <span style={{ opacity: 0.9 }}>{t('stage.wirelessInterruptedHint')}</span>
              </div>
            </div>
          )}
        </div>
      </EditorialCard>

      <SetupGuideModal
        open={guideOpen}
        onClose={() => setGuideOpen(false)}
        adbAvailable={Boolean(adbDevices?.available)}
        hasReadyDevice={Boolean(readyDevice)}
        hasUnauthDevice={Boolean(unauthDevice)}
        connectedWifiDevices={(adbDevices?.devices ?? []).filter(
          (d) => d.transport === 'wifi' && d.state === 'device',
        )}
        initialTab={guideTab}
        onDeviceConnected={onRefreshDevices}
      />

      <WarningsModal
        open={warningsOpen}
        warnings={adbBackup.warnings ?? []}
        snapshotId={adbBackup.snapshot?.id ?? latestSnapshot?.id ?? null}
        onClose={() => setWarningsOpen(false)}
      />

      <ExcludesModal
        open={excludesOpen}
        excludes={excludesState.items}
        defaultExcludes={serverDefaultExcludes}
        onChange={handleExcludesChange}
        onClose={() => setExcludesOpen(false)}
      />

      <dialog
        ref={lockDialogRef}
        className="preview-dialog"
        onClose={() => setLockPrompt(null)}
      >
        {lockPrompt && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12, maxWidth: 440 }}>
            <h3 className="font-serif-display" style={{ margin: 0, fontSize: 18 }}>
              {t('stage.lockPromptTitle')}
            </h3>
            <p className="vault-subtitle" style={{ margin: 0, fontSize: 13, lineHeight: 1.55 }}>
              {t('stage.lockPromptDesc')}
            </p>
            {lockPrompt.stillLocked && (
              <div className="alert-banner alert-err" style={{ margin: 0 }}>
                <span>{t('stage.lockPromptStillLocked')}</span>
              </div>
            )}
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, flexWrap: 'wrap', marginTop: 4 }}>
              <button
                type="button"
                className="editorial-btn"
                disabled={lockPrompt.checking}
                onClick={() => setLockPrompt(null)}
              >
                {t('stage.lockPromptCancel')}
              </button>
              <button
                type="button"
                className="editorial-btn"
                disabled={lockPrompt.checking}
                onClick={() => {
                  const { serial, excludes } = lockPrompt;
                  setLockPrompt(null);
                  onStartBackup(serial, excludes, false);
                }}
              >
                {t('stage.lockPromptSkip')}
              </button>
              <button
                type="button"
                className="editorial-btn editorial-btn-primary"
                disabled={lockPrompt.checking}
                onClick={() => {
                  const { serial, excludes } = lockPrompt;
                  setLockPrompt((p) => (p ? { ...p, checking: true, stillLocked: false } : null));
                  void fetchADBScreenState(serial)
                    .then((screen) => {
                      if (screen.unlocked) {
                        setLockPrompt(null);
                        onStartBackup(serial, excludes, true);
                      } else {
                        setLockPrompt((p) =>
                          p ? { ...p, checking: false, stillLocked: true } : null,
                        );
                      }
                    })
                    .catch(() => {
                      setLockPrompt(null);
                      onStartBackup(serial, excludes, true);
                    });
                }}
              >
                {lockPrompt.checking
                  ? t('stage.lockPromptChecking')
                  : t('stage.lockPromptRetry')}
              </button>
            </div>
          </div>
        )}
      </dialog>
    </>
  );
};
