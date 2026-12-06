import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { DedupVictoryCard } from './components/DedupVictoryCard';
import { DevicesPanel } from './components/DevicesPanel';
import { EditorialCard } from './components/EditorialCard';
import { ExcludesModal } from './components/ExcludesModal';
import { FileExplorer } from './components/FileExplorer';
import {
  ChevronRightIcon,
  GridIcon,
  HomeIcon,
  LayersIcon,
  LockIcon,
  PowerIcon,
  RefreshIcon,
  SettingsIcon,
  ShieldOrbitEmblem,
  ShieldVaultIcon,
  SmartphoneIcon,
  UsersIcon,
} from './components/Icons';
import { LiquidDot } from './components/LiquidDot';
import { OnboardingGuide } from './components/OnboardingGuide';
import { RestoreModal } from './components/RestoreModal';
import { SettingsPanel } from './components/SettingsPanel';
import { SetupGuideModal, type GuideMode } from './components/SetupGuideModal';
import { SnapshotTimeline } from './components/SnapshotTimeline';
import { StructuredViewer } from './components/StructuredViewer';
import { ThemePicker } from './components/ThemePicker';
import { TokenModal } from './components/TokenModal';
import { VaultGate } from './components/VaultGate';
import { VaultStage } from './components/VaultStage';
import { WarningsModal } from './components/WarningsModal';
import { LOCALE_OPTIONS, type Locale, useI18n } from './i18n';
import {
  APIError,
  cancelDrill,
  cancelRestore,
  deleteSnapshot,
  fetchADBBackupStatus,
  fetchADBDevices,
  fetchADBScreenState,
  fetchDrillStatus,
  fetchHealth,
  fetchRestoreStatus,
  fetchSnapshot,
  fetchSnapshots,
  fetchVaultStatus,
  lockVault,
  setStoredToken,
  shutdownServer,
  startADBBackup,
  startSnapshotDryRun,
  startSnapshotRestore,
  startVaultVerify,
  subscribeEvents,
  type ADBBackupState,
  type ADBDevicesResponse,
  type ADBPrefsEvent,
  type DrillJobState,
  type HealthResponse,
  type RestoreJobState,
  type Snapshot,
  type StartDryRunReq,
  type StartRestoreReq,
  type StartVaultVerifyReq,
  type VaultStatus,
  type WirelessSyncState,
  UnauthorizedError,
} from './lib/api';
import { formatBytes, formatDateTime, shortHash } from './lib/format';
import { getInitialTheme, toggleThemeWithIris, type Theme } from './lib/theme';
import { useDeviceSyncState } from './lib/useDeviceSyncState';

type NavSection = 'overview' | 'explore' | 'devices' | 'settings';
type ExploreTab = 'files' | 'personal' | 'apps' | 'device';

const INITIAL_ADB_STATE: ADBBackupState = {
  state: 'idle',
  current: 0,
  total: 0,
  skipped_files: 0,
};

const INITIAL_RESTORE_STATE: RestoreJobState = {
  state: 'idle',
  current: 0,
  total: 0,
  restored_files: 0,
  skipped_files: 0,
  restored_bytes: 0,
};

const INITIAL_DRILL_STATE: DrillJobState = {
  state: 'idle',
  current: 0,
  total: 0,
};

export const App: React.FC = () => {
  const { t, locale, setLocale } = useI18n();

  const [theme, setTheme] = useState<Theme>(getInitialTheme);
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [vaultStatus, setVaultStatus] = useState<VaultStatus | null>(null);
  const [snapshots, setSnapshots] = useState<Snapshot[]>([]);
  const [selectedSnapshotId, setSelectedSnapshotId] = useState<string | null>(null);
  const [snapshotDetail, setSnapshotDetail] = useState<Snapshot | null>(null);
  const [adbDevices, setAdbDevices] = useState<ADBDevicesResponse | null>(null);
  const [adbPrefs, setAdbPrefs] = useState<ADBPrefsEvent | null>(null);
  const [adbBackup, setAdbBackup] = useState<ADBBackupState>(INITIAL_ADB_STATE);
  const [restoreState, setRestoreState] = useState<RestoreJobState>(INITIAL_RESTORE_STATE);
  const [drillState, setDrillState] = useState<DrillJobState>(INITIAL_DRILL_STATE);
  const [wirelessSync, setWirelessSync] = useState<WirelessSyncState | null>(null);

  const [navSection, setNavSection] = useState<NavSection>('overview');
  const [activeTab, setActiveTab] = useState<ExploreTab>('files');
  const [authNeeded, setAuthNeeded] = useState(false);
  const [authInvalid, setAuthInvalid] = useState(false);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [quitDialogOpen, setQuitDialogOpen] = useState(false);
  const [quitting, setQuitting] = useState(false);
  const [quitError, setQuitError] = useState<string | null>(null);
  const [serverStopped, setServerStopped] = useState(false);
  const [timelineDrillOpen, setTimelineDrillOpen] = useState(false);

  const [guideOpen, setGuideOpen] = useState(false);
  const [guideInitialMode, setGuideInitialMode] = useState<GuideMode>('choose');
  const [excludesOpen, setExcludesOpen] = useState(false);
  const [warningsOpen, setWarningsOpen] = useState(false);

  const tabPanelRef = useRef<HTMLDivElement>(null);
  const quitDialogRef = useRef<HTMLDialogElement>(null);
  const lockDialogRef = useRef<HTMLDialogElement>(null);

  const handleUnauthorized = useCallback(() => {
    setAuthNeeded(true);
  }, []);

  const refreshAll = useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    try {
      const h = await fetchHealth();
      setHealth(h);

      const vs = await fetchVaultStatus();
      setVaultStatus(vs);
      setAuthNeeded(false);
      setAuthInvalid(false);

      if (vs.state !== 'unlocked') {
        setSnapshots([]);
        setSelectedSnapshotId(null);
        setAdbDevices(null);
        setAdbBackup(INITIAL_ADB_STATE);
        setRestoreState(INITIAL_RESTORE_STATE);
        setDrillState(INITIAL_DRILL_STATE);
        setWirelessSync(null);
        return;
      }

      const [snaps, devs, job, restoreJob, drillJob] = await Promise.all([
        fetchSnapshots(),
        fetchADBDevices(),
        fetchADBBackupStatus(),
        fetchRestoreStatus(),
        fetchDrillStatus(),
      ]);

      setSnapshots(snaps);
      setSnapshotDetail(null);
      setAdbDevices(devs);
      setAdbBackup(job);
      setRestoreState(restoreJob);
      setDrillState(drillJob);

      setSelectedSnapshotId((prev) => {
        if (prev && snaps.some((s) => s.id === prev)) {
          return prev;
        }
        return snaps[0]?.id ?? null;
      });
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        setAuthNeeded(true);
      } else {
        setLoadError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setLoading(false);
    }
  }, []);

  const refreshDevicesOnly = useCallback(() => {
    fetchADBDevices()
      .then((devs) => setAdbDevices(devs))
      .catch((err: unknown) => {
        if (err instanceof UnauthorizedError) {
          setAuthNeeded(true);
        }
      });
  }, []);

  useEffect(() => {
    void refreshAll();
  }, [refreshAll]);

  // Subscribe to Server-Sent Events for live backup progress, device hotplug, and new snapshots.
  useEffect(() => {
    if (serverStopped || authNeeded) {
      return;
    }
    return subscribeEvents({
      onADBBackup: (next) => {
        setAdbBackup(next);
      },
      onRestoreState: (next) => {
        setRestoreState(next);
      },
      onDrillState: (next) => {
        setDrillState(next);
      },
      onADBDevices: (devs) => {
        setAdbDevices(devs);
      },
      onADBPrefs: (prefs) => {
        setAdbPrefs(prefs);
      },
      onSnapshotCommitted: (snap) => {
        void refreshAll().then(() => {
          if (snap?.id) {
            setSelectedSnapshotId(snap.id);
          }
        });
      },
      onWirelessSync: (next) => {
        setWirelessSync(next.state === 'idle' ? null : next);
        if (next.state === 'committed') {
          void refreshAll().then(() => {
            if (next.snapshot_id) {
              setSelectedSnapshotId(next.snapshot_id);
            }
          });
        }
      },
      onUnauthorized: () => {
        setAuthNeeded(true);
      },
    });
  }, [serverStopped, authNeeded, refreshAll]);

  // Sync native top-layer <dialog> for graceful quit confirmation.
  useEffect(() => {
    const dialog = quitDialogRef.current;
    if (!dialog) {
      return;
    }
    if (quitDialogOpen && !dialog.open) {
      dialog.showModal();
    } else if (!quitDialogOpen && dialog.open) {
      dialog.close();
    }
  }, [quitDialogOpen]);

  const handleStartBackup = useCallback(
    async (serial?: string, excludes?: string[], captureHomescreen?: boolean) => {
      try {
        const started = await startADBBackup(serial, excludes, captureHomescreen);
        setAdbBackup(started);
      } catch (err) {
        if (err instanceof UnauthorizedError) {
          setAuthNeeded(true);
          return;
        }
        setAdbBackup({
          state: 'failed',
          current: 0,
          total: 0,
          skipped_files: 0,
          error: err instanceof Error ? err.message : String(err),
        });
      }
    },
    [],
  );

  const isUnlocked = vaultStatus?.state === 'unlocked';

  const deviceSync = useDeviceSyncState({
    isUnlocked,
    adbDevices,
    adbPrefs,
    latestSnapshotId: snapshots[0]?.id ?? null,
    guideOpen,
    onStartBackup: handleStartBackup,
  });

  // Sync native top-layer <dialog> for phone screen-unlock prompt when capturing homescreen.
  useEffect(() => {
    const dlg = lockDialogRef.current;
    if (!dlg) return;
    if (deviceSync.lockPrompt) {
      if (!dlg.open) dlg.showModal();
    } else if (dlg.open) {
      dlg.close();
    }
  }, [deviceSync.lockPrompt]);

  const openConnectWizard = useCallback((mode: GuideMode = 'choose') => {
    setGuideInitialMode(mode);
    setGuideOpen(true);
  }, []);

  const handleStartRestore = useCallback(
    async (snapshotId: string, req: StartRestoreReq) => {
      try {
        const started = await startSnapshotRestore(snapshotId, req);
        setRestoreState(started);
      } catch (err) {
        if (err instanceof UnauthorizedError) {
          setAuthNeeded(true);
        }
        throw err;
      }
    },
    [],
  );

  const handleCancelRestore = useCallback(async () => {
    try {
      const canceled = await cancelRestore();
      setRestoreState(canceled);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        setAuthNeeded(true);
      }
      throw err;
    }
  }, []);

  const handleStartDryRun = useCallback(
    async (snapshotId: string, req: StartDryRunReq) => {
      try {
        const started = await startSnapshotDryRun(snapshotId, req);
        setDrillState(started);
      } catch (err) {
        if (err instanceof UnauthorizedError) {
          setAuthNeeded(true);
        }
        throw err;
      }
    },
    [],
  );

  const handleStartVaultVerify = useCallback(async (req?: StartVaultVerifyReq) => {
    try {
      const started = await startVaultVerify(req);
      setDrillState(started);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        setAuthNeeded(true);
      }
      throw err;
    }
  }, []);

  const handleCancelDrill = useCallback(async () => {
    try {
      const canceled = await cancelDrill();
      setDrillState(canceled);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        setAuthNeeded(true);
      }
      throw err;
    }
  }, []);

  const handleLockVault = useCallback(async () => {
    try {
      const next = await lockVault();
      setVaultStatus(next);
      setSnapshots([]);
      setSelectedSnapshotId(null);
      setSnapshotDetail(null);
      setAdbDevices(null);
      setAdbBackup(INITIAL_ADB_STATE);
      setRestoreState(INITIAL_RESTORE_STATE);
      setDrillState(INITIAL_DRILL_STATE);
      setWirelessSync(null);
      setHealth((prev) =>
        prev ? { ...prev, vault_state: next.state, repo_id: undefined, snapshots: 0, chunks: 0 } : prev,
      );
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        setAuthNeeded(true);
      } else {
        setLoadError(err instanceof Error ? err.message : String(err));
      }
    }
  }, []);

  const handleSelectTheme = useCallback(
    (nextTheme: Theme, clientX: number, clientY: number) => {
      if (nextTheme === theme) {
        return;
      }
      toggleThemeWithIris(nextTheme, clientX, clientY, setTheme);
    },
    [theme],
  );

  const handleConfirmShutdown = useCallback(async () => {
    setQuitError(null);
    setQuitting(true);
    try {
      await shutdownServer();
      setQuitDialogOpen(false);
      setServerStopped(true);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        setQuitDialogOpen(false);
        setAuthNeeded(true);
        return;
      }
      if (err instanceof APIError && err.code === 'backup_running') {
        setQuitError(t('quit.errBackupRunning'));
      } else if (err instanceof APIError && err.code === 'restore_running') {
        setQuitError(t('quit.errRestoreRunning'));
      } else {
        setQuitError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setQuitting(false);
    }
  }, [t]);

  const handleTokenSubmit = useCallback(
    async (token: string) => {
      setStoredToken(token);
      setAuthInvalid(false);
      try {
        await fetchVaultStatus();
        setAuthNeeded(false);
        await refreshAll();
      } catch (err) {
        if (err instanceof UnauthorizedError) {
          setAuthInvalid(true);
        }
      }
    },
    [refreshAll],
  );

  const switchTab = useCallback((next: ExploreTab) => {
    setActiveTab(next);
    window.requestAnimationFrame(() => {
      tabPanelRef.current?.focus({ preventScroll: true });
    });
  }, []);

  const selectedSnapshot = useMemo(
    () => snapshots.find((s) => s.id === selectedSnapshotId) ?? snapshots[0] ?? null,
    [snapshots, selectedSnapshotId],
  );

  // Lazily load the selected snapshot's full file list only when Time Machine -> Files is active.
  const activeSnapshotId = selectedSnapshot?.id ?? null;
  useEffect(() => {
    if (!isUnlocked || !activeSnapshotId || navSection !== 'explore' || activeTab !== 'files') {
      return;
    }
    if (snapshotDetail?.id === activeSnapshotId && Array.isArray(snapshotDetail.files)) {
      return;
    }
    let cancelled = false;
    fetchSnapshot(activeSnapshotId)
      .then((full) => {
        if (!cancelled) {
          setSnapshotDetail(full);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled && err instanceof UnauthorizedError) {
          setAuthNeeded(true);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [isUnlocked, activeSnapshotId, navSection, activeTab, snapshotDetail]);

  const selectedSnapshotForFiles = useMemo(() => {
    if (!selectedSnapshot) {
      return null;
    }
    if (snapshotDetail && snapshotDetail.id === selectedSnapshot.id) {
      return snapshotDetail;
    }
    return selectedSnapshot;
  }, [selectedSnapshot, snapshotDetail]);

  const jobsRunning =
    adbBackup.state === 'running' ||
    restoreState.state === 'running' ||
    drillState.state === 'running';
  const hasConnectedOrPaired =
    Boolean(deviceSync.readyDevice) ||
    Boolean(deviceSync.pairedInfo && deviceSync.pairedInfo.devices.length > 0);
  const recentSnapshots = snapshots.slice(0, 3);

  return (
    <>
      <div className="ds-backdrop" aria-hidden="true" />
      <div className="ds-shell">
        <header className="ds-header">
          <div className="ds-brand">
            <span className="ds-brand-mark" aria-hidden="true">
              <ShieldOrbitEmblem size={28} />
            </span>
            <div className="ds-brand-copy">
              <h1 className="ds-wordmark font-serif-display">{t('app.name')}</h1>
              <span className="ds-tagline">{t('app.tagline')}</span>
            </div>
          </div>

          <div className="ds-header-actions">
            {!serverStopped && isUnlocked && vaultStatus?.repo_id && (
              <span className="pill-badge">
                <LiquidDot tone="protected" pulse />
                <span>{t('header.vaultOnline')}</span>
                <span className="font-mono-num" style={{ color: 'var(--fg-subtle)' }}>
                  {shortHash(vaultStatus.repo_id)}
                </span>
              </span>
            )}

            <ThemePicker theme={theme} onSelectTheme={handleSelectTheme} variant="header" />

            <select
              className="editorial-btn ds-lang-select"
              value={locale}
              onChange={(e) => setLocale(e.target.value as Locale)}
              title={t('header.switchLang')}
              aria-label={t('header.switchLang')}
            >
              {LOCALE_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
          </div>
        </header>

        {loadError && !serverStopped && <div className="alert-banner alert-err">{loadError}</div>}

        {serverStopped ? (
          <main style={{ maxWidth: 560, width: '100%', margin: '48px auto' }}>
            <EditorialCard stagger={0} tilt={false}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 16 }}>
                <div className="vault-emblem-btn" style={{ cursor: 'default' }} aria-hidden="true">
                  <ShieldVaultIcon size={30} />
                </div>
                <div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    <LiquidDot tone="idle" />
                    <span className="kicker">{t('app.name')}</span>
                  </div>
                  <h2 className="vault-headline font-serif-display" style={{ marginTop: 6 }}>
                    {t('quit.stoppedTitle')}
                  </h2>
                  <p className="vault-subtitle">{t('quit.stoppedDesc')}</p>
                </div>
              </div>
            </EditorialCard>
          </main>
        ) : vaultStatus && !isUnlocked ? (
          <main>
            <VaultGate
              vaultStatus={vaultStatus}
              onUnlocked={() => void refreshAll()}
              onStatusUpdated={setVaultStatus}
              onUnauthorized={handleUnauthorized}
            />
          </main>
        ) : (
          <div className="ds-workspace-layout">
            <aside className="ds-sidebar" aria-label={t('nav.ariaLabel')}>
              <div className="ds-nav-group">
                <div className="ds-nav-heading">{t('nav.groupWorkspace')}</div>
                <button
                  type="button"
                  className="ds-nav-item"
                  aria-current={navSection === 'overview' ? 'page' : undefined}
                  onClick={() => setNavSection('overview')}
                >
                  <span className="ds-nav-item-left">
                    <HomeIcon size={15} />
                    <span>{t('nav.overview')}</span>
                  </span>
                </button>
                <button
                  type="button"
                  className="ds-nav-item"
                  aria-current={navSection === 'explore' ? 'page' : undefined}
                  onClick={() => setNavSection('explore')}
                >
                  <span className="ds-nav-item-left">
                    <LayersIcon size={15} />
                    <span>{t('nav.explore')}</span>
                  </span>
                  {snapshots.length > 0 && (
                    <span className="tag-chip font-mono-num" style={{ fontSize: 10.5, padding: '1px 7px' }}>
                      {snapshots.length}
                    </span>
                  )}
                </button>
                <button
                  type="button"
                  className="ds-nav-item"
                  aria-current={navSection === 'devices' ? 'page' : undefined}
                  onClick={() => setNavSection('devices')}
                >
                  <span className="ds-nav-item-left">
                    <SmartphoneIcon size={15} />
                    <span>{t('nav.devices')}</span>
                  </span>
                  <LiquidDot
                    tone={
                      adbBackup.state === 'running' || wirelessSync?.state === 'syncing'
                        ? 'active'
                        : deviceSync.unauthDevice
                          ? 'warning'
                          : hasConnectedOrPaired
                            ? 'protected'
                            : 'idle'
                    }
                    pulse={Boolean(deviceSync.unauthDevice) || adbBackup.state === 'running'}
                  />
                </button>
              </div>

              <div className="ds-nav-divider" />

              <div className="ds-nav-group">
                <div className="ds-nav-heading">{t('nav.groupPreferences')}</div>
                <button
                  type="button"
                  className="ds-nav-item"
                  aria-current={navSection === 'settings' ? 'page' : undefined}
                  onClick={() => setNavSection('settings')}
                >
                  <span className="ds-nav-item-left">
                    <SettingsIcon size={15} />
                    <span>{t('nav.settings')}</span>
                  </span>
                </button>
              </div>

              <div className="ds-sidebar-footer">
                <button
                  type="button"
                  className="editorial-btn"
                  style={{ width: '100%', justifyContent: 'flex-start' }}
                  disabled={loading}
                  onClick={() => void refreshAll()}
                >
                  <RefreshIcon size={14} />
                  <span>{t('header.refresh')}</span>
                </button>
                <button
                  type="button"
                  className="editorial-btn"
                  style={{ width: '100%', justifyContent: 'flex-start' }}
                  disabled={jobsRunning}
                  onClick={() => void handleLockVault()}
                >
                  <LockIcon size={14} />
                  <span>{t('header.lockVault')}</span>
                </button>
                {health?.can_shutdown && (
                  <button
                    type="button"
                    className="editorial-btn"
                    style={{ width: '100%', justifyContent: 'flex-start' }}
                    disabled={jobsRunning}
                    onClick={() => {
                      setQuitError(null);
                      setQuitDialogOpen(true);
                    }}
                  >
                    <PowerIcon size={14} />
                    <span>{t('header.quitServer')}</span>
                  </button>
                )}
              </div>
            </aside>

            <main className="ds-main-stage">
              {navSection === 'overview' && (
                <>
                  <OnboardingGuide
                    hasConnectedDevice={hasConnectedOrPaired}
                    hasSnapshots={snapshots.length > 0}
                    onOpenConnectWizard={() => openConnectWizard('choose')}
                    canStartBackup={Boolean(deviceSync.readyDevice) && adbBackup.state !== 'running'}
                    onStartBackup={deviceSync.triggerBackupWithPrecheck}
                  />

                  <div className="hero-grid">
                    <VaultStage
                      latestSnapshot={snapshots[0] ?? null}
                      adbDevices={adbDevices}
                      readyDevice={deviceSync.readyDevice}
                      unauthDevice={deviceSync.unauthDevice}
                      readyIsWifi={deviceSync.readyIsWifi}
                      unauthIsWifi={deviceSync.unauthIsWifi}
                      pairedInfo={deviceSync.pairedInfo}
                      adbBackup={adbBackup}
                      wirelessSync={wirelessSync}
                      captureHomescreen={deviceSync.captureHomescreen}
                      onToggleCaptureHomescreen={deviceSync.toggleCaptureHomescreen}
                      startingBackup={deviceSync.startingBackup}
                      onTriggerBackup={deviceSync.triggerBackupWithPrecheck}
                      onOpenConnectWizard={openConnectWizard}
                      onOpenWarnings={() => setWarningsOpen(true)}
                    />
                    <DedupVictoryCard snapshot={selectedSnapshot} health={health} />
                  </div>

                  <EditorialCard stagger={2} tilt={false}>
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 12,
                        marginBottom: 12,
                        flexWrap: 'wrap',
                      }}
                    >
                      <div>
                        <span className="kicker">{t('timeline.kicker')}</span>
                        <h3 className="font-serif-display" style={{ margin: '3px 0 0', fontSize: 18 }}>
                          {t('overview.recentTitle')}
                        </h3>
                      </div>
                      <button
                        type="button"
                        className="editorial-btn"
                        style={{ padding: '5px 12px', fontSize: 12 }}
                        onClick={() => setNavSection('explore')}
                      >
                        <span>{t('overview.viewAllSnapshots')}</span>
                        <ChevronRightIcon size={13} />
                      </button>
                    </div>

                    {recentSnapshots.length === 0 ? (
                      <p className="vault-subtitle" style={{ fontSize: 13 }}>
                        {t('timeline.empty')}
                      </p>
                    ) : (
                      <div className="recent-snaps-grid">
                        {recentSnapshots.map((snap, idx) => (
                          <button
                            key={snap.id}
                            type="button"
                            className="recent-snap-card"
                            onClick={() => {
                              setSelectedSnapshotId(snap.id);
                              setNavSection('explore');
                            }}
                          >
                            <div className="recent-snap-top">
                              <span className="tag-chip recent-snap-device">
                                {snap.device_model?.trim() || snap.device_id || t('timeline.unknownDevice')}
                              </span>
                              {idx === 0 && !snap.incomplete && (
                                <span className="tag-chip tag-chip-accent">{t('timeline.latestBadge')}</span>
                              )}
                            </div>
                            <div className="recent-snap-date">
                              {formatDateTime(snap.created_at, locale)}
                            </div>
                            <div className="recent-snap-meta font-mono-num">
                              {t('timeline.filesCount', { count: snap.stats.total_files })} ·{' '}
                              {formatBytes(snap.stats.total_bytes)}
                            </div>
                          </button>
                        ))}
                      </div>
                    )}
                  </EditorialCard>
                </>
              )}

              {navSection === 'explore' && (
                <>
                  <SnapshotTimeline
                    snapshots={snapshots}
                    selectedId={selectedSnapshot?.id ?? null}
                    onSelect={setSelectedSnapshotId}
                    onDrillSnapshot={(snap) => {
                      setSelectedSnapshotId(snap.id);
                      setTimelineDrillOpen(true);
                    }}
                    drillRunning={drillState.state === 'running'}
                    disabled={adbBackup.state === 'running'}
                    onDelete={(id) => {
                      void deleteSnapshot(id)
                        .then(() => refreshAll())
                        .catch((err: unknown) => {
                          if (err instanceof UnauthorizedError) {
                            setAuthNeeded(true);
                          }
                        });
                    }}
                  />

                  <EditorialCard stagger={3} tilt={false}>
                    <div className="tabs-bar" role="tablist" aria-label={t('nav.explore')}>
                      <button
                        type="button"
                        role="tab"
                        aria-selected={activeTab === 'files'}
                        className="tab-btn"
                        onClick={() => switchTab('files')}
                      >
                        <LayersIcon size={14} />
                        <span>{t('tabs.files')}</span>
                      </button>
                      <button
                        type="button"
                        role="tab"
                        aria-selected={activeTab === 'personal'}
                        className="tab-btn"
                        onClick={() => switchTab('personal')}
                      >
                        <UsersIcon size={14} />
                        <span>{t('tabs.personal')}</span>
                      </button>
                      <button
                        type="button"
                        role="tab"
                        aria-selected={activeTab === 'apps'}
                        className="tab-btn"
                        onClick={() => switchTab('apps')}
                      >
                        <GridIcon size={14} />
                        <span>{t('tabs.apps')}</span>
                      </button>
                      <button
                        type="button"
                        role="tab"
                        aria-selected={activeTab === 'device'}
                        className="tab-btn"
                        onClick={() => switchTab('device')}
                      >
                        <SmartphoneIcon size={14} />
                        <span>{t('tabs.device')}</span>
                      </button>
                    </div>

                    <div
                      ref={tabPanelRef}
                      role="tabpanel"
                      tabIndex={-1}
                      style={{ marginTop: 16, outline: 'none' }}
                    >
                      {activeTab === 'files' && (
                        <FileExplorer
                          snapshot={selectedSnapshotForFiles}
                          adbDevices={adbDevices}
                          restoreState={restoreState}
                          drillState={drillState}
                          onStartRestore={handleStartRestore}
                          onCancelRestore={handleCancelRestore}
                          onStartDryRun={handleStartDryRun}
                          onCancelDrill={handleCancelDrill}
                          onUnauthorized={handleUnauthorized}
                        />
                      )}
                      {activeTab === 'personal' && (
                        <StructuredViewer
                          snapshot={selectedSnapshot}
                          adbDevices={adbDevices}
                          mode="personal"
                          drillState={drillState}
                          onStartDryRun={handleStartDryRun}
                          onCancelDrill={handleCancelDrill}
                          onUnauthorized={handleUnauthorized}
                        />
                      )}
                      {activeTab === 'apps' && (
                        <StructuredViewer
                          snapshot={selectedSnapshot}
                          snapshots={snapshots}
                          adbDevices={adbDevices}
                          mode="apps"
                          onUnauthorized={handleUnauthorized}
                        />
                      )}
                      {activeTab === 'device' && (
                        <StructuredViewer
                          snapshot={selectedSnapshot}
                          adbDevices={adbDevices}
                          mode="device"
                          onUnauthorized={handleUnauthorized}
                        />
                      )}
                    </div>
                  </EditorialCard>
                </>
              )}

              {navSection === 'devices' && (
                <DevicesPanel
                  adbDevices={adbDevices}
                  readyDevice={deviceSync.readyDevice}
                  pairedInfo={deviceSync.pairedInfo}
                  wirelessSync={wirelessSync}
                  backupRunning={adbBackup.state === 'running'}
                  installingApk={deviceSync.installingApk}
                  companionApkMissing={deviceSync.companionApkMissing}
                  apkGuideOpen={deviceSync.apkGuideOpen}
                  apkBanner={deviceSync.apkBanner}
                  onInstallCompanion={deviceSync.handleInstallCompanion}
                  onRefreshDevices={refreshDevicesOnly}
                  onRefreshPaired={deviceSync.refreshPairedInfo}
                  onOpenConnectWizard={openConnectWizard}
                />
              )}

              {navSection === 'settings' && (
                <SettingsPanel
                  theme={theme}
                  onSelectTheme={handleSelectTheme}
                  captureHomescreen={deviceSync.captureHomescreen}
                  onToggleCaptureHomescreen={deviceSync.toggleCaptureHomescreen}
                  excludes={deviceSync.excludes}
                  excludesSyncError={deviceSync.excludesSyncError}
                  onOpenExcludesModal={() => setExcludesOpen(true)}
                  health={health}
                  adbDevices={adbDevices}
                  snapshot={selectedSnapshot}
                  drillState={drillState}
                  backupRunning={adbBackup.state === 'running' || restoreState.state === 'running'}
                  jobsRunning={jobsRunning}
                  onLockVault={() => void handleLockVault()}
                  onRequestQuit={() => {
                    setQuitError(null);
                    setQuitDialogOpen(true);
                  }}
                  onGCComplete={() => void refreshAll()}
                  onRefreshADB={refreshDevicesOnly}
                  onStartVaultVerify={handleStartVaultVerify}
                  onCancelDrill={handleCancelDrill}
                  onUnauthorized={handleUnauthorized}
                />
              )}
            </main>
          </div>
        )}

        <footer className="ds-footer font-mono-num">
          <span>{t('footer.version', { version: health?.version ?? '0.2.0 (001)' })}</span>
          <span>{t('footer.encryptionNote')}</span>
        </footer>
      </div>

      <SetupGuideModal
        open={guideOpen}
        onClose={() => setGuideOpen(false)}
        adbAvailable={Boolean(adbDevices?.available)}
        hasReadyDevice={Boolean(deviceSync.readyDevice)}
        hasUnauthDevice={Boolean(deviceSync.unauthDevice)}
        readyDevice={deviceSync.readyDevice}
        connectedWifiDevices={deviceSync.connectedWifiDevices}
        initialMode={guideInitialMode}
        companionApkMissing={deviceSync.companionApkMissing}
        installingApk={deviceSync.installingApk}
        apkBanner={deviceSync.apkBanner}
        onInstallCompanion={deviceSync.handleInstallCompanion}
        onDeviceConnected={refreshDevicesOnly}
        onStartBackup={deviceSync.triggerBackupWithPrecheck}
      />

      <ExcludesModal
        open={excludesOpen}
        excludes={deviceSync.excludes}
        defaultExcludes={deviceSync.serverDefaultExcludes}
        onChange={deviceSync.handleExcludesChange}
        onClose={() => setExcludesOpen(false)}
      />

      <WarningsModal
        open={warningsOpen}
        warnings={adbBackup.warnings ?? []}
        snapshotId={adbBackup.snapshot?.id ?? snapshots[0]?.id ?? null}
        onClose={() => setWarningsOpen(false)}
      />

      <RestoreModal
        open={timelineDrillOpen}
        snapshot={selectedSnapshot}
        paths={[]}
        adbDevices={adbDevices}
        restoreState={restoreState}
        drillState={drillState}
        initialMode="dryrun"
        drillScope="full"
        onClose={() => setTimelineDrillOpen(false)}
        onStartRestore={handleStartRestore}
        onCancelRestore={handleCancelRestore}
        onStartDryRun={handleStartDryRun}
        onCancelDrill={handleCancelDrill}
        onUnauthorized={handleUnauthorized}
      />

      <dialog
        ref={lockDialogRef}
        className="preview-dialog"
        onClose={() => deviceSync.setLockPrompt(null)}
      >
        {deviceSync.lockPrompt && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12, maxWidth: 440 }}>
            <h3 className="font-serif-display" style={{ margin: 0, fontSize: 18 }}>
              {t('stage.lockPromptTitle')}
            </h3>
            <p className="vault-subtitle" style={{ margin: 0, fontSize: 13, lineHeight: 1.55 }}>
              {t('stage.lockPromptDesc')}
            </p>
            {deviceSync.lockPrompt.stillLocked && (
              <div className="alert-banner alert-err" style={{ margin: 0 }}>
                <span>{t('stage.lockPromptStillLocked')}</span>
              </div>
            )}
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, flexWrap: 'wrap', marginTop: 4 }}>
              <button
                type="button"
                className="editorial-btn"
                disabled={deviceSync.lockPrompt.checking}
                onClick={() => deviceSync.setLockPrompt(null)}
              >
                {t('stage.lockPromptCancel')}
              </button>
              <button
                type="button"
                className="editorial-btn"
                disabled={deviceSync.lockPrompt.checking}
                onClick={() => {
                  const prompt = deviceSync.lockPrompt;
                  if (!prompt) return;
                  deviceSync.setLockPrompt(null);
                  void handleStartBackup(prompt.serial, prompt.excludes, false);
                }}
              >
                {t('stage.lockPromptSkip')}
              </button>
              <button
                type="button"
                className="editorial-btn editorial-btn-primary"
                disabled={deviceSync.lockPrompt.checking}
                onClick={() => {
                  const prompt = deviceSync.lockPrompt;
                  if (!prompt) return;
                  const { serial, excludes } = prompt;
                  deviceSync.setLockPrompt((p) => (p ? { ...p, checking: true, stillLocked: false } : null));
                  void fetchADBScreenState(serial)
                    .then((screen) => {
                      if (screen.unlocked) {
                        deviceSync.setLockPrompt(null);
                        void handleStartBackup(serial, excludes, true);
                      } else {
                        deviceSync.setLockPrompt((p) =>
                          p ? { ...p, checking: false, stillLocked: true } : null,
                        );
                      }
                    })
                    .catch(() => {
                      deviceSync.setLockPrompt(null);
                      void handleStartBackup(serial, excludes, true);
                    });
                }}
              >
                {deviceSync.lockPrompt.checking
                  ? t('stage.lockPromptChecking')
                  : t('stage.lockPromptRetry')}
              </button>
            </div>
          </div>
        )}
      </dialog>

      <dialog
        ref={quitDialogRef}
        className="ds-dialog"
        style={{ maxWidth: 460 }}
        onClose={() => setQuitDialogOpen(false)}
        onCancel={(e) => {
          if (quitting) {
            e.preventDefault();
            return;
          }
          e.preventDefault();
          setQuitDialogOpen(false);
        }}
      >
        <div className="dialog-head">
          <h3 className="font-serif-display" style={{ margin: 0, fontSize: 20 }}>
            {t('quit.confirmTitle')}
          </h3>
        </div>
        <div className="dialog-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <p className="vault-subtitle">{t('quit.confirmDesc')}</p>
          {quitError && <div className="alert-banner alert-err">{quitError}</div>}
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
            <button
              type="button"
              className="editorial-btn"
              disabled={quitting}
              onClick={() => setQuitDialogOpen(false)}
            >
              {t('quit.cancel')}
            </button>
            <button
              type="button"
              className="editorial-btn editorial-btn-primary"
              disabled={quitting}
              onClick={() => void handleConfirmShutdown()}
            >
              <PowerIcon size={14} />
              <span>{quitting ? t('quit.quittingBtn') : t('quit.confirmBtn')}</span>
            </button>
          </div>
        </div>
      </dialog>

      <TokenModal open={authNeeded} errorInvalid={authInvalid} onSubmit={handleTokenSubmit} />
    </>
  );
};
