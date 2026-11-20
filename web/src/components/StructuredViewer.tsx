import React, { useEffect, useMemo, useState } from 'react';
import { useI18n } from '../i18n';
import {
  fetchStructured,
  type DeviceInfo,
  type InstalledApp,
  type Snapshot,
} from '../lib/api';
import { SearchIcon } from './Icons';

interface StructuredViewerProps {
  snapshot: Snapshot | null;
  onUnauthorized: () => void;
}

export const StructuredViewer: React.FC<StructuredViewerProps> = ({
  snapshot,
  onUnauthorized,
}) => {
  const { t } = useI18n();
  const datasetKeys = useMemo(
    () => (snapshot?.structured ? Object.keys(snapshot.structured).sort() : []),
    [snapshot],
  );

  const [selectedKind, setSelectedKind] = useState<string>('');
  const [payload, setPayload] = useState<unknown>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [appSearch, setAppSearch] = useState('');
  const [copiedPkg, setCopiedPkg] = useState<string | null>(null);

  useEffect(() => {
    if (datasetKeys.length === 0) {
      setSelectedKind('');
      setPayload(null);
      return;
    }
    if (!selectedKind || !datasetKeys.includes(selectedKind)) {
      const preferred = datasetKeys.includes('installed_apps')
        ? 'installed_apps'
        : datasetKeys[0];
      setSelectedKind(preferred);
    }
  }, [datasetKeys, selectedKind]);

  useEffect(() => {
    if (!snapshot || !selectedKind) {
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError(null);
    fetchStructured(snapshot.id, selectedKind)
      .then((data) => {
        if (!cancelled) {
          setPayload(data);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          if (err instanceof Error && err.name === 'UnauthorizedError') {
            onUnauthorized();
          }
          setError(err instanceof Error ? err.message : String(err));
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [snapshot, selectedKind, onUnauthorized]);

  if (!snapshot || datasetKeys.length === 0) {
    return <p className="vault-subtitle">{t('structured.empty')}</p>;
  }

  const labelForKind = (kind: string) => {
    if (kind === 'installed_apps') {
      return t('structured.datasetTabApps');
    }
    if (kind === 'device_info') {
      return t('structured.datasetTabDevice');
    }
    return kind;
  };

  const apps =
    selectedKind === 'installed_apps' && Array.isArray(payload)
      ? (payload as InstalledApp[])
      : null;

  const filteredApps = useMemo(() => {
    if (!apps) {
      return [];
    }
    const q = appSearch.trim().toLowerCase();
    if (!q) {
      return apps;
    }
    return apps.filter(
      (a) =>
        a.package_name.toLowerCase().includes(q) ||
        (a.installer ?? '').toLowerCase().includes(q),
    );
  }, [apps, appSearch]);

  const devInfo =
    selectedKind === 'device_info' && payload && typeof payload === 'object' && !Array.isArray(payload)
      ? (payload as DeviceInfo)
      : null;

  return (
    <div>
      <div className="toolbar">
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {datasetKeys.map((k) => (
            <button
              key={k}
              type="button"
              className="editorial-btn"
              style={
                selectedKind === k
                  ? { borderColor: 'var(--accent)', background: 'var(--accent-soft)' }
                  : undefined
              }
              onClick={() => setSelectedKind(k)}
            >
              {labelForKind(k)}
            </button>
          ))}
        </div>

        {apps && (
          <div className="search-box">
            <SearchIcon size={15} className="search-icon" />
            <input
              type="search"
              className="input-field"
              value={appSearch}
              onChange={(e) => setAppSearch(e.target.value)}
              placeholder={t('structured.appsSearchPlaceholder')}
              aria-label={t('structured.appsSearchPlaceholder')}
            />
          </div>
        )}
      </div>

      {loading && <p className="vault-subtitle">{t('files.previewLoading')}</p>}
      {error && <div className="alert-banner alert-err">{error}</div>}

      {!loading && !error && apps && (
        <div>
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'baseline',
              marginBottom: 12,
              flexWrap: 'wrap',
              gap: 8,
            }}
          >
            <div>
              <h4 className="font-serif-display" style={{ margin: 0, fontSize: 18 }}>
                {t('structured.appsTitle')}
              </h4>
              <p className="vault-subtitle" style={{ fontSize: 12 }}>
                {t('structured.appsSubtitle')}
              </p>
            </div>
            <span className="font-mono-num" style={{ fontSize: 12, color: 'var(--fg-muted)' }}>
              {t('structured.appsCount', { shown: filteredApps.length, total: apps.length })}
            </span>
          </div>

          <div className="apps-grid">
            {filteredApps.map((app) => (
              <div key={app.package_name} className="app-item">
                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    gap: 8,
                  }}
                >
                  <span
                    className="font-mono-num"
                    style={{
                      fontSize: 12.5,
                      fontWeight: 600,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {app.package_name}
                  </span>
                  <button
                    type="button"
                    className="file-action-btn"
                    onClick={() => {
                      navigator.clipboard?.writeText(app.package_name).catch(() => {});
                      setCopiedPkg(app.package_name);
                      window.setTimeout(
                        () => setCopiedPkg((p) => (p === app.package_name ? null : p)),
                        1300,
                      );
                    }}
                  >
                    {copiedPkg === app.package_name
                      ? t('structured.pkgCopied')
                      : t('structured.copyPkg')}
                  </button>
                </div>

                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                  {app.version_code && (
                    <span className="tag-chip font-mono-num">v{app.version_code}</span>
                  )}
                  <span className={`tag-chip ${app.is_system ? '' : 'tag-chip-ok'}`}>
                    {app.is_system ? t('structured.systemApp') : t('structured.userApp')}
                  </span>
                  <span className="tag-chip">
                    {app.installer || t('structured.installerUnknown')}
                  </span>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {!loading && !error && devInfo && (
        <div>
          <h4 className="font-serif-display" style={{ margin: '0 0 10px', fontSize: 18 }}>
            {t('structured.deviceTitle')}
          </h4>
          <div className="kv-list">
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('structured.deviceSerial')}</span>
              <span className="font-mono-num">{devInfo.serial}</span>
            </div>
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('structured.deviceBrand')}</span>
              <span>{devInfo.manufacturer || '—'}</span>
            </div>
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('structured.deviceModel')}</span>
              <span>{devInfo.market_name || devInfo.model || '—'}</span>
            </div>
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('structured.deviceAndroid')}</span>
              <span className="font-mono-num">{devInfo.android_version || '—'}</span>
            </div>
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('structured.deviceSdk')}</span>
              <span className="font-mono-num">{devInfo.sdk_int || '—'}</span>
            </div>
            <div className="kv-row">
              <span style={{ color: 'var(--fg-muted)' }}>{t('structured.deviceFingerprint')}</span>
              <span className="font-mono-num" style={{ wordBreak: 'break-all', textAlign: 'right' }}>
                {devInfo.fingerprint || '—'}
              </span>
            </div>
          </div>
        </div>
      )}

      {!loading && !error && !apps && !devInfo && payload !== null && (
        <div>
          <h4 className="font-serif-display" style={{ margin: '0 0 10px', fontSize: 18 }}>
            {t('structured.genericTitle', { name: selectedKind })}
          </h4>
          <pre className="preview-text font-mono-num">{JSON.stringify(payload, null, 2)}</pre>
        </div>
      )}
    </div>
  );
};
