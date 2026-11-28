import React, { useEffect, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import type { ADBDevicesResponse } from '../lib/api';
import { RefreshIcon } from './Icons';

export type HostOS = 'darwin' | 'linux' | 'windows' | 'unknown';

export function detectHostOS(adbDevices: ADBDevicesResponse | null): HostOS {
  const raw = (adbDevices?.host_os || '').toLowerCase();
  if (raw === 'darwin' || raw === 'linux' || raw === 'windows') {
    return raw;
  }
  if (typeof navigator !== 'undefined') {
    const ua = navigator.userAgent.toLowerCase();
    if (ua.includes('mac')) return 'darwin';
    if (ua.includes('win')) return 'windows';
    if (ua.includes('linux')) return 'linux';
  }
  return 'unknown';
}

export function formatHostEnvLabel(adbDevices: ADBDevicesResponse | null): string {
  const os = detectHostOS(adbDevices);
  const arch = adbDevices?.host_arch;
  const osName =
    os === 'darwin'
      ? 'macOS'
      : os === 'windows'
        ? 'Windows'
        : os === 'linux'
          ? 'Linux'
          : 'Unknown OS';
  return arch ? `${osName} (${arch})` : osName;
}

function getInstallCommand(os: HostOS): string {
  switch (os) {
    case 'darwin':
      return 'brew install android-platform-tools';
    case 'windows':
      return 'winget install Google.PlatformTools';
    case 'linux':
      return 'sudo apt install adb';
    default:
      return 'brew install android-platform-tools';
  }
}

interface ADBEnvGuideProps {
  adbDevices: ADBDevicesResponse | null;
  onRedetect?: () => void;
  compact?: boolean;
}

export const ADBEnvGuide: React.FC<ADBEnvGuideProps> = ({
  adbDevices,
  onRedetect,
  compact = false,
}) => {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);
  const [checking, setChecking] = useState(false);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
      }
    };
  }, []);

  const os = detectHostOS(adbDevices);
  const envLabel = formatHostEnvLabel(adbDevices);
  const cmd = getInstallCommand(os);

  const handleCopy = () => {
    if (navigator.clipboard?.writeText) {
      void navigator.clipboard.writeText(cmd).then(() => {
        setCopied(true);
        if (timerRef.current !== null) window.clearTimeout(timerRef.current);
        timerRef.current = window.setTimeout(() => setCopied(false), 1800);
      });
    }
  };

  const handleRedetect = () => {
    if (!onRedetect) return;
    setChecking(true);
    onRedetect();
    window.setTimeout(() => setChecking(false), 600);
  };

  return (
    <div
      className="alert-banner alert-warn"
      style={{
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'stretch',
        gap: compact ? 8 : 10,
        marginTop: compact ? 8 : 12,
      }}
    >
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 8,
          flexWrap: 'wrap',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <span style={{ fontWeight: 600 }}>{t('adbEnv.missingTitle')}</span>
          <span className="tag-chip font-mono-num">{envLabel}</span>
        </div>
        {onRedetect && (
          <button
            type="button"
            className="editorial-btn"
            style={{ padding: '4px 10px', fontSize: 12 }}
            onClick={handleRedetect}
            disabled={checking}
          >
            <RefreshIcon size={13} className={checking ? 'spin' : undefined} />
            <span>{checking ? t('adbEnv.checkingBtn') : t('adbEnv.redetectBtn')}</span>
          </button>
        )}
      </div>

      <div style={{ fontSize: 12, color: 'var(--fg-muted)', lineHeight: 1.5 }}>
        {os === 'linux'
          ? t('adbEnv.hintLinux')
          : os === 'windows'
            ? t('adbEnv.hintWindows')
            : os === 'darwin'
              ? t('adbEnv.hintMacos')
              : t('adbEnv.hintGeneric')}
      </div>

      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 8,
          padding: '6px 10px',
          borderRadius: 8,
          background: 'rgba(0, 0, 0, 0.06)',
          flexWrap: 'wrap',
        }}
      >
        <code className="font-mono-num" style={{ fontSize: 12, userSelect: 'all' }}>
          {cmd}
        </code>
        <button
          type="button"
          className="editorial-btn"
          style={{ padding: '3px 9px', fontSize: 11 }}
          onClick={handleCopy}
        >
          {copied ? t('adbEnv.copiedBtn') : t('adbEnv.copyBtn')}
        </button>
      </div>

      <div style={{ fontSize: 11.5, color: 'var(--fg-subtle)' }}>
        {t('adbEnv.wirelessAlt')}
      </div>
    </div>
  );
};
