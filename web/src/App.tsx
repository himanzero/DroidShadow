import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { DedupVictoryCard } from './components/DedupVictoryCard';
import { DiagnosticsPanel } from './components/DiagnosticsPanel';
import { EditorialCard } from './components/EditorialCard';
import { FileExplorer } from './components/FileExplorer';
import {
  CpuIcon,
  LayersIcon,
  LockIcon,
  MoonIcon,
  RefreshIcon,
  SmartphoneIcon,
  SunIcon,
} from './components/Icons';
import { LiquidDot } from './components/LiquidDot';
import { SnapshotTimeline } from './components/SnapshotTimeline';
import { StructuredViewer } from './components/StructuredViewer';
import { TokenModal } from './components/TokenModal';
import { VaultGate } from './components/VaultGate';
import { VaultStage } from './components/VaultStage';
import { useI18n } from './i18n';
import {
  fetchADBBackupStatus,
  fetchADBDevices,
  fetchHealth,
  fetchSnapshots,
  fetchVaultStatus,
  lockVault,
  setStoredToken,
  startADBBackup,
  type ADBBackupState,
  type ADBDevicesResponse,
  type HealthResponse,
  type Snapshot,
  type VaultStatus,
  UnauthorizedError,
} from './lib/api';
import { shortHash } from './lib/format';
import { getInitialTheme, toggleThemeWithIris, type Theme } from './lib/theme';

type WorkspaceTab = 'files' | 'structured' | 'diagnostics';

const INITIAL_ADB_STATE: ADBBackupState = {
  state: 'idle',
  current: 0,
  total: 0,
  skipped_files: 0,
};

export const App: React.FC = () => {
  const { t, toggleLocale } = useI18n();

  const [theme, setTheme] = useState<Theme>(getInitialTheme);
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [vaultStatus, setVaultStatus] = useState<VaultStatus | null>(null);
  const [snapshots, setSnapshots] = useState<Snapshot[]>([]);
  const [selectedSnapshotId, setSelectedSnapshotId] = useState<string | null>(null);
  const [adbDevices, setAdbDevices] = useState<ADBDevicesResponse | null>(null);
  const [adbBackup, setAdbBackup] = useState<ADBBackupState>(INITIAL_ADB_STATE);

  const [activeTab, setActiveTab] = useState<WorkspaceTab>('files');
  const [authNeeded, setAuthNeeded] = useState(false);
  const [authInvalid, setAuthInvalid] = useState(false);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);

  const tabPanelRef = useRef<HTMLDivElement>(null);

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
        return;
      }

      const [snaps, devs, job] = await Promise.all([
        fetchSnapshots(),
        fetchADBDevices(),
        fetchADBBackupStatus(),
      ]);

      setSnapshots(snaps);
      setAdbDevices(devs);
      setAdbBackup(job);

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

  useEffect(() => {
    void refreshAll();
  }, [refreshAll]);

  // Poll live ADB backup progress while a job is running.
  useEffect(() => {
    if (adbBackup.state !== 'running') {
      return;
    }
    const timer = window.setInterval(async () => {
      try {
        const next = await fetchADBBackupStatus();
        setAdbBackup(next);
        if (next.state === 'succeeded') {
          await refreshAll();
          if (next.snapshot?.id) {
            setSelectedSnapshotId(next.snapshot.id);
          }
        }
      } catch (err) {
        if (err instanceof UnauthorizedError) {
          setAuthNeeded(true);
        }
      }
    }, 450);
    return () => window.clearInterval(timer);
  }, [adbBackup.state, refreshAll]);

  // Gently detect USB ADB plug-in / disconnect while vault is unlocked and tab is visible.
  useEffect(() => {
    if (vaultStatus?.state !== 'unlocked' || adbBackup.state === 'running') {
      return;
    }
    const timer = window.setInterval(() => {
      if (document.visibilityState !== 'visible') {
        return;
      }
      fetchADBDevices()
        .then((devs) => setAdbDevices(devs))
        .catch((err: unknown) => {
          if (err instanceof UnauthorizedError) {
            setAuthNeeded(true);
          }
        });
    }, 4000);
    return () => window.clearInterval(timer);
  }, [vaultStatus?.state, adbBackup.state]);

  const handleStartBackup = useCallback(async (serial?: string) => {
    try {
      const started = await startADBBackup(serial);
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
  }, []);

  const handleLockVault = useCallback(async () => {
    try {
      const next = await lockVault();
      setVaultStatus(next);
      setSnapshots([]);
      setSelectedSnapshotId(null);
      setAdbDevices(null);
      setAdbBackup(INITIAL_ADB_STATE);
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

  const handleThemeToggle = useCallback(
    (e: React.MouseEvent<HTMLButtonElement>) => {
      const nextTheme: Theme = theme === 'alabaster' ? 'obsidian' : 'alabaster';
      toggleThemeWithIris(nextTheme, e.clientX, e.clientY, setTheme);
    },
    [theme],
  );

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

  const switchTab = useCallback((next: WorkspaceTab) => {
    setActiveTab(next);
    window.requestAnimationFrame(() => {
      tabPanelRef.current?.focus({ preventScroll: true });
    });
  }, []);

  const selectedSnapshot = useMemo(
    () => snapshots.find((s) => s.id === selectedSnapshotId) ?? snapshots[0] ?? null,
    [snapshots, selectedSnapshotId],
  );

  const isUnlocked = vaultStatus?.state === 'unlocked';

  return (
    <>
      <div className="ds-backdrop" aria-hidden="true" />
      <div className="ds-shell">
        <header className="ds-header">
          <div className="ds-brand">
            <h1 className="ds-wordmark font-serif-display">{t('app.name')}</h1>
            <span className="ds-tagline">{t('app.tagline')}</span>
          </div>

          <div className="ds-header-actions">
            {isUnlocked && vaultStatus?.repo_id && (
              <span className="pill-badge">
                <LiquidDot tone="protected" pulse />
                <span>{t('header.vaultOnline')}</span>
                <span className="font-mono-num" style={{ color: 'var(--fg-subtle)' }}>
                  {shortHash(vaultStatus.repo_id)}
                </span>
              </span>
            )}

            {isUnlocked && (
              <button
                type="button"
                className="editorial-btn"
                disabled={adbBackup.state === 'running'}
                onClick={() => void handleLockVault()}
              >
                <LockIcon size={14} />
                <span>{t('header.lockVault')}</span>
              </button>
            )}

            <button
              type="button"
              className="editorial-btn editorial-btn-icon"
              onClick={toggleLocale}
              title={t('header.switchLang')}
              aria-label={t('header.switchLang')}
            >
              <span className="font-mono-num" style={{ fontSize: 12 }}>
                {t('header.langBadge')}
              </span>
            </button>

            <button
              type="button"
              className="editorial-btn editorial-btn-icon"
              onClick={handleThemeToggle}
              title={
                theme === 'alabaster'
                  ? t('header.switchToObsidian')
                  : t('header.switchToAlabaster')
              }
              aria-label={
                theme === 'alabaster'
                  ? t('header.switchToObsidian')
                  : t('header.switchToAlabaster')
              }
            >
              {theme === 'alabaster' ? <MoonIcon size={15} /> : <SunIcon size={15} />}
            </button>

            <button
              type="button"
              className="editorial-btn"
              disabled={loading}
              onClick={() => void refreshAll()}
            >
              <RefreshIcon size={14} />
              <span>{t('header.refresh')}</span>
            </button>
          </div>
        </header>

        {loadError && <div className="alert-banner alert-err">{loadError}</div>}

        {vaultStatus && !isUnlocked ? (
          <main>
            <VaultGate
              vaultStatus={vaultStatus}
              onUnlocked={() => void refreshAll()}
              onUnauthorized={handleUnauthorized}
            />
          </main>
        ) : (
          <main style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <div className="hero-grid">
              <VaultStage
                latestSnapshot={snapshots[0] ?? null}
                adbDevices={adbDevices}
                adbBackup={adbBackup}
                onStartBackup={handleStartBackup}
              />
              <DedupVictoryCard snapshot={selectedSnapshot} health={health} />
            </div>

            <SnapshotTimeline
              snapshots={snapshots}
              selectedId={selectedSnapshot?.id ?? null}
              onSelect={setSelectedSnapshotId}
            />

            <EditorialCard stagger={3} tilt={false}>
              <div className="tabs-bar" role="tablist" aria-label={t('app.name')}>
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
                  aria-selected={activeTab === 'structured'}
                  className="tab-btn"
                  onClick={() => switchTab('structured')}
                >
                  <SmartphoneIcon size={14} />
                  <span>{t('tabs.structured')}</span>
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={activeTab === 'diagnostics'}
                  className="tab-btn"
                  onClick={() => switchTab('diagnostics')}
                >
                  <CpuIcon size={14} />
                  <span>{t('tabs.diagnostics')}</span>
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
                    snapshot={selectedSnapshot}
                    onUnauthorized={handleUnauthorized}
                  />
                )}
                {activeTab === 'structured' && (
                  <StructuredViewer
                    snapshot={selectedSnapshot}
                    onUnauthorized={handleUnauthorized}
                  />
                )}
                {activeTab === 'diagnostics' && (
                  <DiagnosticsPanel
                    health={health}
                    adbDevices={adbDevices}
                    snapshot={selectedSnapshot}
                  />
                )}
              </div>
            </EditorialCard>
          </main>
        )}

        <footer className="ds-footer font-mono-num">
          <span>{t('footer.version', { version: health?.version ?? '0.3.0' })}</span>
          <span>{t('footer.encryptionNote')}</span>
        </footer>
      </div>

      <TokenModal open={authNeeded} errorInvalid={authInvalid} onSubmit={handleTokenSubmit} />
    </>
  );
};
