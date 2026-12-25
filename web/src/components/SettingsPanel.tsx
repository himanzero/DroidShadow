import React from 'react';
import { LOCALE_OPTIONS, type Locale, useI18n } from '../i18n';
import type {
  ADBDevicesResponse,
  DrillJobState,
  HealthResponse,
  Snapshot,
  StartVaultVerifyReq,
} from '../lib/api';
import { shortHash } from '../lib/format';
import type { Theme } from '../lib/theme';
import { AgentAccessCard } from './AgentAccessCard';
import { DiagnosticsPanel } from './DiagnosticsPanel';
import { DopamineSwitch } from './DopamineSwitch';
import { EditorialCard } from './EditorialCard';
import {
  ChevronRightIcon,
  GlobeIcon,
  LockIcon,
  PaletteIcon,
  PowerIcon,
  SlidersIcon,
} from './Icons';
import { ThemePicker } from './ThemePicker';

interface SettingsPanelProps {
  theme: Theme;
  onSelectTheme: (next: Theme, clientX: number, clientY: number) => void;
  captureHomescreen: boolean;
  onToggleCaptureHomescreen: (checked: boolean) => void;
  excludes: string[];
  excludesSyncError: string | null;
  onOpenExcludesModal: () => void;
  health: HealthResponse | null;
  adbDevices: ADBDevicesResponse | null;
  snapshot: Snapshot | null;
  drillState: DrillJobState;
  backupRunning: boolean;
  jobsRunning: boolean;
  onLockVault: () => void;
  onRequestQuit: () => void;
  onGCComplete: () => void;
  onRefreshADB: () => void;
  onStartVaultVerify: (req?: StartVaultVerifyReq) => Promise<void>;
  onCancelDrill: () => Promise<void>;
  onUnauthorized: () => void;
}

export const SettingsPanel: React.FC<SettingsPanelProps> = ({
  theme,
  onSelectTheme,
  captureHomescreen,
  onToggleCaptureHomescreen,
  excludes,
  excludesSyncError,
  onOpenExcludesModal,
  health,
  adbDevices,
  snapshot,
  drillState,
  backupRunning,
  jobsRunning,
  onLockVault,
  onRequestQuit,
  onGCComplete,
  onRefreshADB,
  onStartVaultVerify,
  onCancelDrill,
  onUnauthorized,
}) => {
  const { t, locale, setLocale } = useI18n();

  return (
    <div className="settings-stack">
      {/* 1. Backup Preferences */}
      <EditorialCard stagger={0} tilt={false}>
        <div className="settings-card-head">
          <div>
            <span className="kicker">{t('settings.backupKicker')}</span>
            <h3 className="font-serif-display" style={{ margin: '3px 0 0', fontSize: 19 }}>
              {t('settings.backupTitle')}
            </h3>
          </div>
          <SlidersIcon size={17} />
        </div>

        <div className="settings-rows">
          <div className="settings-row">
            <DopamineSwitch
              checked={captureHomescreen}
              disabled={backupRunning}
              onChange={onToggleCaptureHomescreen}
              label={t('stage.captureHomescreenLabel')}
              hint={t('stage.captureHomescreenHint')}
            />
          </div>

          <div className="settings-row settings-row-split">
            <div style={{ minWidth: 0 }}>
              <div style={{ fontWeight: 600, fontSize: 13.5 }}>
                {t('settings.excludesTitle')}
              </div>
              <div style={{ fontSize: 12, color: 'var(--fg-muted)', marginTop: 2 }}>
                {t('settings.excludesDesc')}
              </div>
              {excludes.length > 0 && (
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 5, marginTop: 8 }}>
                  {excludes.slice(0, 5).map((rule) => (
                    <span key={rule} className="tag-chip font-mono-num">
                      {rule}
                    </span>
                  ))}
                  {excludes.length > 5 && (
                    <span className="tag-chip">+{excludes.length - 5}</span>
                  )}
                </div>
              )}
              {excludesSyncError && (
                <div className="alert-banner alert-err" style={{ marginTop: 8 }}>
                  <span>{t('stage.excludesSyncFailed', { error: excludesSyncError })}</span>
                </div>
              )}
            </div>
            <button
              type="button"
              className="editorial-btn"
              disabled={backupRunning}
              onClick={onOpenExcludesModal}
            >
              <span>{t('stage.excludesBtn', { count: excludes.length })}</span>
            </button>
          </div>
        </div>
      </EditorialCard>

      {/* 2. AI Agents (MCP & CLI) */}
      <AgentAccessCard onUnauthorized={onUnauthorized} />

      {/* 3. Appearance & Language (Duplicated with Header) */}
      <EditorialCard stagger={2} tilt={false}>
        <div className="settings-card-head">
          <div>
            <span className="kicker">{t('settings.appearanceKicker')}</span>
            <h3 className="font-serif-display" style={{ margin: '3px 0 0', fontSize: 19 }}>
              {t('settings.appearanceTitle')}
            </h3>
          </div>
          <PaletteIcon size={17} />
        </div>

        <div className="settings-rows">
          <div className="settings-row settings-row-split">
            <div style={{ minWidth: 0 }}>
              <div style={{ fontWeight: 600, fontSize: 13.5, display: 'flex', alignItems: 'center', gap: 7 }}>
                <GlobeIcon size={14} />
                <span>{t('settings.languageTitle')}</span>
              </div>
              <div style={{ fontSize: 12, color: 'var(--fg-muted)', marginTop: 2 }}>
                {t('settings.languageDesc')}
              </div>
            </div>
            <select
              className="editorial-btn"
              value={locale}
              onChange={(e) => setLocale(e.target.value as Locale)}
              aria-label={t('header.switchLang')}
              style={{ paddingInline: 12, fontSize: 12.5, cursor: 'pointer' }}
            >
              {LOCALE_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
          </div>

          <div className="settings-row">
            <div style={{ marginBottom: 10 }}>
              <div style={{ fontWeight: 600, fontSize: 13.5 }}>{t('settings.paletteTitle')}</div>
              <div style={{ fontSize: 12, color: 'var(--fg-muted)', marginTop: 2 }}>
                {t('settings.paletteDesc')}
              </div>
            </div>
            <ThemePicker theme={theme} onSelectTheme={onSelectTheme} variant="gallery" />
          </div>
        </div>
      </EditorialCard>

      {/* 3. Vault & Maintenance */}
      <EditorialCard stagger={2} tilt={false}>
        <div className="settings-card-head">
          <div>
            <span className="kicker">{t('settings.vaultKicker')}</span>
            <h3 className="font-serif-display" style={{ margin: '3px 0 0', fontSize: 19 }}>
              {t('settings.vaultTitle')}
            </h3>
          </div>
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <button
              type="button"
              className="editorial-btn"
              disabled={jobsRunning}
              onClick={onLockVault}
            >
              <LockIcon size={14} />
              <span>{t('header.lockVault')}</span>
            </button>
            {health?.can_shutdown && (
              <button
                type="button"
                className="editorial-btn"
                disabled={jobsRunning}
                onClick={onRequestQuit}
              >
                <PowerIcon size={14} />
                <span>{t('header.quitServer')}</span>
              </button>
            )}
          </div>
        </div>

        <div style={{ fontSize: 12, color: 'var(--fg-muted)', marginBottom: 14 }}>
          {t('settings.vaultRepoNote')}{' '}
          <span className="font-mono-num" style={{ color: 'var(--fg)' }}>
            {health?.repo_id ? shortHash(health.repo_id) : '—'}
          </span>
        </div>

        <DiagnosticsPanel
          section="maintenance"
          embedded
          health={health}
          adbDevices={adbDevices}
          snapshot={snapshot}
          drillState={drillState}
          backupRunning={backupRunning}
          onGCComplete={onGCComplete}
          onRefreshADB={onRefreshADB}
          onStartVaultVerify={onStartVaultVerify}
          onCancelDrill={onCancelDrill}
          onUnauthorized={onUnauthorized}
        />
      </EditorialCard>

      {/* 4. Advanced Diagnostics (Collapsed by Default) */}
      <details className="settings-advanced-details">
        <summary className="settings-advanced-summary">
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <ChevronRightIcon size={14} className="settings-advanced-chevron" />
            <span style={{ fontWeight: 600, fontSize: 13.5 }}>{t('settings.advancedTitle')}</span>
          </div>
          <span style={{ fontSize: 12, color: 'var(--fg-subtle)' }}>
            {t('settings.advancedHint')}
          </span>
        </summary>
        <div className="settings-advanced-body">
          <DiagnosticsPanel
            section="advanced"
            embedded
            health={health}
            adbDevices={adbDevices}
            snapshot={snapshot}
            drillState={drillState}
            backupRunning={backupRunning}
            onGCComplete={onGCComplete}
            onRefreshADB={onRefreshADB}
            onStartVaultVerify={onStartVaultVerify}
            onCancelDrill={onCancelDrill}
            onUnauthorized={onUnauthorized}
          />
        </div>
      </details>
    </div>
  );
};
