import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import { fetchStructured } from '../lib/api';
import { CloseIcon, SearchIcon } from './Icons';

interface WarningsModalProps {
  open: boolean;
  warnings: string[];
  snapshotId?: string | null;
  onClose: () => void;
}

type RestrictedScope = 'data' | 'obb' | 'media';

interface RestrictedAppGroup {
  packageName: string;
  scopes: RestrictedScope[];
  items: string[];
}

type DrillFilter =
  | { type: 'all' }
  | { type: 'app'; packageName: string }
  | { type: 'other' };

const ANDROID_SCOPED_PKG_RE = /Android\/(data|obb|media)\/([A-Za-z0-9_]+(?:\.[A-Za-z0-9_]+)+)/i;

function parseWarningsSummary(warnings: string[]): {
  apps: RestrictedAppGroup[];
  other: string[];
} {
  const byPkg = new Map<string, { scopes: Set<RestrictedScope>; items: string[] }>();
  const other: string[] = [];

  for (const w of warnings) {
    const match = ANDROID_SCOPED_PKG_RE.exec(w);
    if (!match) {
      other.push(w);
      continue;
    }
    const scope = match[1].toLowerCase() as RestrictedScope;
    const pkg = match[2];
    let entry = byPkg.get(pkg);
    if (!entry) {
      entry = { scopes: new Set<RestrictedScope>(), items: [] };
      byPkg.set(pkg, entry);
    }
    entry.scopes.add(scope);
    entry.items.push(w);
  }

  const apps: RestrictedAppGroup[] = Array.from(byPkg.entries())
    .map(([packageName, info]) => ({
      packageName,
      scopes: Array.from(info.scopes).sort(),
      items: info.items,
    }))
    .sort((a, b) => b.items.length - a.items.length || a.packageName.localeCompare(b.packageName));

  return { apps, other };
}

export const WarningsModal: React.FC<WarningsModalProps> = ({
  open,
  warnings,
  snapshotId,
  onClose,
}) => {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const copyTimerRef = useRef<number | null>(null);
  const [query, setQuery] = useState('');
  const [copied, setCopied] = useState(false);
  const [viewMode, setViewMode] = useState<'summary' | 'raw'>('summary');
  const [drillFilter, setDrillFilter] = useState<DrillFilter>({ type: 'all' });
  const [appNames, setAppNames] = useState<Record<string, string>>({});

  const parsed = useMemo(() => parseWarningsSummary(warnings), [warnings]);
  const hasAppGroups = parsed.apps.length > 0;

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    if (open && !dialog.open) {
      setQuery('');
      setDrillFilter({ type: 'all' });
      setViewMode(hasAppGroups ? 'summary' : 'raw');
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open, hasAppGroups]);

  useEffect(() => {
    if (!open || !snapshotId || !hasAppGroups) {
      return;
    }
    let canceled = false;
    fetchStructured<Array<{ package_name?: string; label?: string; app_name?: string; name?: string }>>(
      snapshotId,
      'installed_apps',
    )
      .then((rows) => {
        if (canceled || !Array.isArray(rows)) {
          return;
        }
        const map: Record<string, string> = {};
        for (const row of rows) {
          const pkg = row.package_name?.trim();
          const label = (row.label || row.app_name || row.name || '').trim();
          if (pkg && label) {
            map[pkg] = label;
          }
        }
        setAppNames(map);
      })
      .catch(() => {
        // Optional enrichment: fall back silently to package names if installed_apps is absent.
      });
    return () => {
      canceled = true;
    };
  }, [open, snapshotId, hasAppGroups]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  const filteredApps = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) {
      return parsed.apps;
    }
    return parsed.apps.filter((app) => {
      const label = (appNames[app.packageName] || '').toLowerCase();
      return app.packageName.toLowerCase().includes(q) || label.includes(q);
    });
  }, [parsed.apps, appNames, query]);

  const scopedRawWarnings = useMemo(() => {
    if (drillFilter.type === 'app') {
      return parsed.apps.find((a) => a.packageName === drillFilter.packageName)?.items ?? [];
    }
    if (drillFilter.type === 'other') {
      return parsed.other;
    }
    return warnings;
  }, [drillFilter, parsed, warnings]);

  const filteredWarnings = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) {
      return scopedRawWarnings;
    }
    return scopedRawWarnings.filter((w) => w.toLowerCase().includes(q));
  }, [scopedRawWarnings, query]);

  const handleCopyAll = async () => {
    const text = filteredWarnings.join('\n');
    if (!text) {
      return;
    }
    let ok = false;
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(text);
        ok = true;
      } catch {
        ok = false;
      }
    }
    if (!ok) {
      try {
        const area = document.createElement('textarea');
        area.value = text;
        area.setAttribute('readonly', 'true');
        area.style.position = 'fixed';
        area.style.opacity = '0';
        document.body.appendChild(area);
        area.select();
        ok = document.execCommand('copy');
        document.body.removeChild(area);
      } catch {
        ok = false;
      }
    }
    if (ok) {
      setCopied(true);
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
      copyTimerRef.current = window.setTimeout(() => {
        setCopied(false);
        copyTimerRef.current = null;
      }, 1800);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      className="ds-dialog ds-dialog-guide"
      aria-labelledby="warnings-modal-title"
      onClose={onClose}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onClick={(e) => {
        if (e.target === dialogRef.current) {
          onClose();
        }
      }}
    >
      <div className="dialog-head">
        <div style={{ minWidth: 0 }}>
          <div className="kicker">{t('warnings.kicker')}</div>
          <h3
            id="warnings-modal-title"
            className="font-serif-display"
            style={{ margin: '2px 0 0', fontSize: 20, lineHeight: 1.2 }}
          >
            {t('warnings.title')}
          </h3>
        </div>

        <button
          type="button"
          className="editorial-btn editorial-btn-icon"
          onClick={onClose}
          aria-label={t('warnings.close')}
        >
          <CloseIcon size={15} />
        </button>
      </div>

      <div className="dialog-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        {hasAppGroups && (
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
            <div className="warnings-tabs" role="tablist">
              <button
                type="button"
                role="tab"
                aria-selected={viewMode === 'summary'}
                data-active={viewMode === 'summary' ? 'true' : 'false'}
                className="warnings-tab"
                onClick={() => {
                  setViewMode('summary');
                  setDrillFilter({ type: 'all' });
                  setQuery('');
                }}
              >
                {t('warnings.tabApps', { count: parsed.apps.length })}
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={viewMode === 'raw' && drillFilter.type === 'all'}
                data-active={viewMode === 'raw' && drillFilter.type === 'all' ? 'true' : 'false'}
                className="warnings-tab"
                onClick={() => {
                  setViewMode('raw');
                  setDrillFilter({ type: 'all' });
                  setQuery('');
                }}
              >
                {t('warnings.tabRaw', { count: warnings.length })}
              </button>
            </div>
          </div>
        )}

        {viewMode === 'summary' && hasAppGroups ? (
          <>
            <p className="vault-subtitle">
              {t('warnings.appsSummary', {
                apps: parsed.apps.length,
                other: parsed.other.length,
              })}
            </p>

            <div className="toolbar" style={{ marginBottom: 0 }}>
              <div className="search-box" style={{ maxWidth: 'none' }}>
                <SearchIcon size={14} className="search-icon" />
                <input
                  type="search"
                  className="input-field"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={t('warnings.searchAppsPlaceholder')}
                />
              </div>
            </div>

            <div className="warnings-list">
              {filteredApps.length === 0 && (query.trim() !== '' || parsed.other.length === 0) ? (
                <div style={{ padding: '18px 12px', textAlign: 'center', color: 'var(--fg-muted)', fontSize: 12.5 }}>
                  {t('warnings.emptyFilter')}
                </div>
              ) : (
                <>
                  {filteredApps.map((app) => {
                    const label = appNames[app.packageName];
                    return (
                      <button
                        key={app.packageName}
                        type="button"
                        className="warning-app-card"
                        onClick={() => {
                          setDrillFilter({ type: 'app', packageName: app.packageName });
                          setViewMode('raw');
                          setQuery('');
                        }}
                      >
                        <div className="warning-app-meta">
                          <span className="warning-app-title">
                            {label || app.packageName}
                          </span>
                          {label && (
                            <span className="warning-app-pkg font-mono-num">
                              {app.packageName}
                            </span>
                          )}
                        </div>
                        <div className="warning-app-right">
                          {app.scopes.map((scope) => (
                            <span key={scope} className="tag-chip font-mono-num">
                              Android/{scope}
                            </span>
                          ))}
                          <span className="tag-chip tag-chip-warn font-mono-num">
                            {t('warnings.appCountBadge', { count: app.items.length })}
                          </span>
                          <span style={{ color: 'var(--fg-subtle)', fontSize: 13 }}>›</span>
                        </div>
                      </button>
                    );
                  })}

                  {query.trim() === '' && parsed.other.length > 0 && (
                    <button
                      type="button"
                      className="warning-app-card"
                      onClick={() => {
                        setDrillFilter({ type: 'other' });
                        setViewMode('raw');
                        setQuery('');
                      }}
                    >
                      <div className="warning-app-meta">
                        <span className="warning-app-title">{t('warnings.otherGroupTitle')}</span>
                        <span className="warning-app-pkg">{t('warnings.otherGroupDesc')}</span>
                      </div>
                      <div className="warning-app-right">
                        <span className="tag-chip font-mono-num">
                          {t('warnings.appCountBadge', { count: parsed.other.length })}
                        </span>
                        <span style={{ color: 'var(--fg-subtle)', fontSize: 13 }}>›</span>
                      </div>
                    </button>
                  )}
                </>
              )}
            </div>
          </>
        ) : (
          <>
            {hasAppGroups && drillFilter.type !== 'all' ? (
              <div className="warnings-breadcrumb">
                <button
                  type="button"
                  className="file-action-btn"
                  onClick={() => {
                    setViewMode('summary');
                    setDrillFilter({ type: 'all' });
                    setQuery('');
                  }}
                >
                  {t('warnings.backToApps')}
                </button>
                <span className="font-mono-num" style={{ color: 'var(--fg-muted)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                  {drillFilter.type === 'app'
                    ? `${appNames[drillFilter.packageName] ? `${appNames[drillFilter.packageName]} (${drillFilter.packageName})` : drillFilter.packageName} · ${scopedRawWarnings.length}`
                    : `${t('warnings.otherGroupTitle')} · ${scopedRawWarnings.length}`}
                </span>
              </div>
            ) : (
              <p className="vault-subtitle">
                {t('warnings.summary', { shown: filteredWarnings.length, total: warnings.length })}
              </p>
            )}

            <div className="toolbar" style={{ marginBottom: 0 }}>
              <div className="search-box" style={{ maxWidth: 'none' }}>
                <SearchIcon size={14} className="search-icon" />
                <input
                  type="search"
                  className="input-field"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={t('warnings.searchPlaceholder')}
                />
              </div>
              <button
                type="button"
                className="file-action-btn"
                disabled={filteredWarnings.length === 0}
                onClick={() => void handleCopyAll()}
              >
                {copied ? t('warnings.copied') : t('warnings.copyAll')}
              </button>
            </div>

            <div className="warnings-list">
              {filteredWarnings.length === 0 ? (
                <div style={{ padding: '18px 12px', textAlign: 'center', color: 'var(--fg-muted)', fontSize: 12.5 }}>
                  {t('warnings.emptyFilter')}
                </div>
              ) : (
                filteredWarnings.map((item, idx) => (
                  <div key={`${idx}-${item}`} className="warning-row font-mono-num">
                    <span className="warning-idx">{idx + 1}</span>
                    <span className="warning-text">{item}</span>
                  </div>
                ))
              )}
            </div>
          </>
        )}

        <div className="guide-footer">
          <button type="button" className="editorial-btn editorial-btn-primary" onClick={onClose}>
            {t('warnings.done')}
          </button>
        </div>
      </div>
    </dialog>
  );
};
