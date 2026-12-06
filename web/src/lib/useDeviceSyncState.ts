import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { TranslationKey } from '../i18n';
import {
  fetchADBExcludes,
  fetchADBPrefs,
  fetchADBScreenState,
  fetchPairedDevices,
  installCompanionAPK,
  pushADBExcludes,
  pushADBPrefs,
  type ADBDevicesResponse,
  type ADBDeviceView,
  type ADBPrefsEvent,
  type PairedDevicesResponse,
} from './api';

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

export interface LockPromptState {
  serial: string;
  excludes: string[];
  stillLocked?: boolean;
  checking?: boolean;
}

export interface ApkBannerState {
  ok: boolean;
  key: TranslationKey;
  vars?: Record<string, string | number>;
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

export function isWifiSerial(serial: string): boolean {
  return serial.includes('._tcp') || serial.includes(':');
}

export function isWifiDevice(d: ADBDeviceView): boolean {
  if (d.transport === 'wifi') return true;
  if (d.transport === 'usb') return false;
  return isWifiSerial(d.serial);
}

interface UseDeviceSyncStateParams {
  isUnlocked: boolean;
  adbDevices: ADBDevicesResponse | null;
  adbPrefs: ADBPrefsEvent | null;
  latestSnapshotId?: string | null;
  guideOpen: boolean;
  onStartBackup: (serial?: string, excludes?: string[], captureHomescreen?: boolean) => void;
}

export function useDeviceSyncState({
  isUnlocked,
  adbDevices,
  adbPrefs,
  latestSnapshotId,
  guideOpen,
  onStartBackup,
}: UseDeviceSyncStateParams) {
  const serverDefaultExcludes = adbDevices?.default_excludes ?? FALLBACK_DEFAULT_EXCLUDES;
  const [excludesState, setExcludesState] = useState<ExcludesStorageState>(() =>
    loadSavedExcludes(serverDefaultExcludes),
  );
  const [excludesSyncError, setExcludesSyncError] = useState<string | null>(null);
  const [prefsState, setPrefsState] = useState<AdbPrefsStorageState>(() => loadSavedPrefs());
  const [pairedInfo, setPairedInfo] = useState<PairedDevicesResponse | null>(null);
  const [installingApk, setInstallingApk] = useState(false);
  const [apkGuideOpen, setApkGuideOpen] = useState(false);
  const [apkBanner, setApkBanner] = useState<ApkBannerState | null>(null);
  const [startingBackup, setStartingBackup] = useState(false);
  const [lockPrompt, setLockPrompt] = useState<LockPromptState | null>(null);

  const lastSyncedSerialRef = useRef<string | null>(null);
  const readySerialRef = useRef<string | null>(null);
  const excludesPushSeqRef = useRef(0);

  const readyDevices = useMemo(
    () => (adbDevices?.devices ?? []).filter((d) => d.state === 'device'),
    [adbDevices],
  );
  const readyDevice = useMemo(
    () => readyDevices.find((d) => !isWifiDevice(d)) ?? readyDevices[0] ?? null,
    [readyDevices],
  );
  const unauthDevices = useMemo(
    () => (adbDevices?.devices ?? []).filter((d) => d.state === 'unauthorized'),
    [adbDevices],
  );
  const unauthDevice = useMemo(
    () => unauthDevices.find((d) => !isWifiDevice(d)) ?? unauthDevices[0] ?? null,
    [unauthDevices],
  );
  const readyIsWifi = readyDevice ? isWifiDevice(readyDevice) : false;
  const unauthIsWifi = unauthDevice ? isWifiDevice(unauthDevice) : false;
  const connectedWifiDevices = useMemo(
    () => (adbDevices?.devices ?? []).filter((d) => d.transport === 'wifi' && d.state === 'device'),
    [adbDevices],
  );
  const companionApkMissing = adbDevices?.companion_apk_available === false;

  readySerialRef.current = readyDevice?.serial ?? null;

  const refreshPairedInfo = useCallback(async () => {
    if (!isUnlocked) {
      setPairedInfo(null);
      return;
    }
    try {
      const info = await fetchPairedDevices();
      setPairedInfo(info);
    } catch {
      // Non-blocking: mTLS status is optional on Overview/Devices.
    }
  }, [isUnlocked]);

  useEffect(() => {
    void refreshPairedInfo();
  }, [refreshPairedInfo, latestSnapshotId]);

  useEffect(() => {
    if (!guideOpen) {
      void refreshPairedInfo();
    }
  }, [guideOpen, refreshPairedInfo]);

  useEffect(() => {
    if (!companionApkMissing) {
      setApkGuideOpen(false);
    }
  }, [companionApkMissing]);

  useEffect(() => {
    if (!excludesState.customized && adbDevices?.default_excludes) {
      setExcludesState({
        items: adbDevices.default_excludes,
        updatedAt: 0,
        customized: false,
      });
    }
  }, [adbDevices?.default_excludes, excludesState.customized]);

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

  const handleExcludesChange = useCallback((next: string[]) => {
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
  }, []);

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
    if (!isUnlocked) {
      lastSyncedSerialRef.current = null;
      return;
    }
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
  }, [isUnlocked, readyDevice?.serial, syncExcludesWithDevice, syncPrefsWithDevice]);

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

  const triggerBackupWithPrecheck = useCallback(() => {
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
  }, [readyDevice, startingBackup, syncExcludesWithDevice, syncPrefsWithDevice, onStartBackup]);

  return {
    serverDefaultExcludes,
    excludes: excludesState.items,
    excludesSyncError,
    handleExcludesChange,
    captureHomescreen: prefsState.captureHomescreen,
    toggleCaptureHomescreen,
    pairedInfo,
    refreshPairedInfo,
    installingApk,
    apkBanner,
    apkGuideOpen,
    setApkGuideOpen,
    handleInstallCompanion,
    startingBackup,
    lockPrompt,
    setLockPrompt,
    triggerBackupWithPrecheck,
    readyDevices,
    readyDevice,
    unauthDevice,
    readyIsWifi,
    unauthIsWifi,
    connectedWifiDevices,
    companionApkMissing,
  };
}
