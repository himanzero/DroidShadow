import React, { useEffect, useMemo, useRef, useState } from 'react';
import { type Locale, useI18n } from '../i18n';
import {
  APIError,
  fetchStructured,
  triggerCompanionRestore,
  UnauthorizedError,
  type ADBDevicesResponse,
  type CalendarEventRecord,
  type CallLogRecord,
  type ContactRecord,
  type DeviceInfo,
  type DrillJobState,
  type InstalledApp,
  type SmsRecord,
  type Snapshot,
  type StartDryRunReq,
} from '../lib/api';
import {
  buildContactsCSV,
  buildContactsVCard,
  downloadTextFile,
} from '../lib/contactsExport';
import { formatDateTime, shortHash } from '../lib/format';
import { DrillReportView } from './DrillReportView';
import { CloseIcon, SearchIcon, ShieldVaultIcon, SmartphoneIcon } from './Icons';
import { HomescreenGallery } from './HomescreenGallery';
import { LiquidDot } from './LiquidDot';

export type StructuredViewMode = 'all' | 'personal' | 'apps' | 'device';

interface StructuredViewerProps {
  snapshot: Snapshot | null;
  snapshots?: Snapshot[];
  adbDevices: ADBDevicesResponse | null;
  mode?: StructuredViewMode;
  drillState?: DrillJobState;
  onStartDryRun?: (snapshotId: string, req: StartDryRunReq) => Promise<void>;
  onCancelDrill?: () => Promise<void>;
  onUnauthorized: () => void;
}

interface LoadedPayload {
  snapshotId: string;
  kind: string;
  contentHash: string;
  data: unknown;
}

function formatEpochMs(ms: number | undefined | null, locale: Locale): string {
  if (typeof ms !== 'number' || !Number.isFinite(ms) || ms <= 0) {
    return '—';
  }
  try {
    const d = new Date(ms);
    if (Number.isNaN(d.getTime())) {
      return '—';
    }
    return formatDateTime(d.toISOString(), locale);
  } catch {
    return '—';
  }
}

export const StructuredViewer: React.FC<StructuredViewerProps> = ({
  snapshot,
  snapshots,
  adbDevices,
  mode = 'all',
  drillState,
  onStartDryRun,
  onCancelDrill,
  onUnauthorized,
}) => {
  const { t, locale } = useI18n();
  const datasetKeys = useMemo(
    () => (snapshot?.structured ? Object.keys(snapshot.structured).sort() : []),
    [snapshot],
  );
  const visibleDatasetKeys = useMemo(() => {
    switch (mode) {
      case 'apps':
        return datasetKeys.filter((k) => k === 'installed_apps');
      case 'device':
        return datasetKeys.filter((k) => k === 'device_info');
      case 'personal':
        return datasetKeys.filter((k) => k !== 'installed_apps' && k !== 'device_info');
      default:
        return datasetKeys;
    }
  }, [datasetKeys, mode]);
  const restorableKinds = useMemo(
    () =>
      visibleDatasetKeys.filter(
        (k) => k === 'contacts' || k === 'sms' || k === 'call_logs' || k === 'calendar',
      ),
    [visibleDatasetKeys],
  );
  const readyDevice = useMemo(
    () => (adbDevices?.devices ?? []).find((d) => d.state === 'device') ?? null,
    [adbDevices],
  );

  const [selectedKind, setSelectedKind] = useState<string>('');
  const [loaded, setLoaded] = useState<LoadedPayload | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [appSearch, setAppSearch] = useState('');
  const [smsTypeFilter, setSmsTypeFilter] = useState<'all' | 'inbox' | 'sent'>('all');
  const [visibleLimit, setVisibleLimit] = useState(200);
  const [copiedPkg, setCopiedPkg] = useState<string | null>(null);
  const [selectedContact, setSelectedContact] = useState<ContactRecord | null>(null);
  const [companionBusy, setCompanionBusy] = useState(false);
  const [companionBanner, setCompanionBanner] = useState<string | null>(null);
  const [companionError, setCompanionError] = useState<string | null>(null);
  const [selectedIdsByKind, setSelectedIdsByKind] = useState<Record<string, Record<string, boolean>>>({});
  const [pendingRestoreReq, setPendingRestoreReq] = useState<{
    kinds: string[];
    recordIds?: Record<string, string[]>;
  } | null>(null);
  const [personalDrillOpen, setPersonalDrillOpen] = useState(false);
  const [personalDrillStartedHere, setPersonalDrillStartedHere] = useState(false);
  const [personalDrillBusy, setPersonalDrillBusy] = useState(false);
  const contactDialogRef = useRef<HTMLDialogElement | null>(null);
  const restoreConfirmDialogRef = useRef<HTMLDialogElement | null>(null);
  const personalDrillDialogRef = useRef<HTMLDialogElement | null>(null);

  useEffect(() => {
    setVisibleLimit(200);
    setSelectedContact(null);
  }, [snapshot?.id, selectedKind, appSearch, smsTypeFilter]);

  useEffect(() => {
    setCompanionBanner(null);
    setCompanionError(null);
    setSelectedIdsByKind({});
    setPendingRestoreReq(null);
    setSmsTypeFilter('all');
  }, [snapshot?.id]);

  useEffect(() => {
    const dlg = contactDialogRef.current;
    if (!dlg) return;
    if (selectedContact) {
      if (!dlg.open) dlg.showModal();
    } else if (dlg.open) {
      dlg.close();
    }
  }, [selectedContact]);

  useEffect(() => {
    const dlg = restoreConfirmDialogRef.current;
    if (!dlg) return;
    if (pendingRestoreReq && pendingRestoreReq.kinds.length > 0) {
      if (!dlg.open) dlg.showModal();
    } else if (dlg.open) {
      dlg.close();
    }
  }, [pendingRestoreReq]);

  useEffect(() => {
    const dlg = personalDrillDialogRef.current;
    if (!dlg) return;
    if (personalDrillOpen) {
      if (!dlg.open) dlg.showModal();
    } else if (dlg.open) {
      dlg.close();
    }
  }, [personalDrillOpen]);

  const handleOpenPersonalDrillModal = () => {
    setCompanionError(null);
    setPersonalDrillStartedHere(
      drillState?.state === 'running' &&
        drillState.mode === 'snapshot_dry_run' &&
        drillState.snapshot_id === snapshot?.id,
    );
    setPersonalDrillOpen(true);
  };

  const handleStartPersonalDrill = async () => {
    if (!snapshot || !onStartDryRun) return;
    setCompanionError(null);
    setPersonalDrillBusy(true);
    try {
      await onStartDryRun(snapshot.id, {
        verify_chunks: false,
        verify_structured: true,
        target: 'none',
      });
      setPersonalDrillStartedHere(true);
    } catch (err) {
      if (!(err instanceof UnauthorizedError)) {
        setCompanionError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setPersonalDrillBusy(false);
    }
  };

  const handleListScroll = (totalCount: number) => (e: React.UIEvent<HTMLDivElement>) => {
    if (visibleLimit >= totalCount) {
      return;
    }
    const el = e.currentTarget;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 240) {
      setVisibleLimit((prev) => Math.min(prev + 200, totalCount));
    }
  };

  useEffect(() => {
    if (visibleDatasetKeys.length === 0) {
      setSelectedKind('');
      setLoaded(null);
      return;
    }
    if (!selectedKind || !visibleDatasetKeys.includes(selectedKind)) {
      const preferred =
        mode === 'personal' && visibleDatasetKeys.includes('contacts')
          ? 'contacts'
          : visibleDatasetKeys.includes('installed_apps')
            ? 'installed_apps'
            : visibleDatasetKeys[0];
      setSelectedKind(preferred);
    }
  }, [visibleDatasetKeys, selectedKind, mode]);

  const currentHash =
    snapshot && selectedKind ? (snapshot.structured?.[selectedKind]?.content_hash ?? '') : '';

  useEffect(() => {
    if (!snapshot || !selectedKind) {
      return;
    }
    const snapId = snapshot.id;
    const kind = selectedKind;
    const hash = currentHash;
    let cancelled = false;
    setLoading(true);
    setError(null);
    fetchStructured(snapId, kind)
      .then((data) => {
        if (!cancelled) {
          setLoaded({ snapshotId: snapId, kind, contentHash: hash, data });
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
  }, [snapshot?.id, selectedKind, currentHash, onUnauthorized]);

  const payload =
    snapshot &&
    loaded &&
    loaded.snapshotId === snapshot.id &&
    loaded.kind === selectedKind
      ? loaded.data
      : null;

  const contacts =
    selectedKind === 'contacts' && Array.isArray(payload)
      ? (payload as ContactRecord[])
      : null;
  const smsList =
    selectedKind === 'sms' && Array.isArray(payload)
      ? (payload as SmsRecord[])
      : null;
  const callLogs =
    selectedKind === 'call_logs' && Array.isArray(payload)
      ? (payload as CallLogRecord[])
      : null;
  const calendarEvents =
    selectedKind === 'calendar' && Array.isArray(payload)
      ? (payload as CalendarEventRecord[])
      : null;
  const apps =
    selectedKind === 'installed_apps' && Array.isArray(payload)
      ? (payload as InstalledApp[])
      : null;
  const devInfo =
    selectedKind === 'device_info' && payload && typeof payload === 'object' && !Array.isArray(payload)
      ? (payload as DeviceInfo)
      : null;

  const filteredContacts = useMemo(() => {
    if (!contacts) return [];
    const q = appSearch.trim().toLowerCase();
    if (!q) return contacts;
    return contacts.filter(
      (c) =>
        (c.display_name ?? '').toLowerCase().includes(q) ||
        (c.nickname ?? '').toLowerCase().includes(q) ||
        (c.organization ?? '').toLowerCase().includes(q) ||
        (c.title ?? '').toLowerCase().includes(q) ||
        (c.note ?? '').toLowerCase().includes(q) ||
        (c.phones ?? []).some((p) => String(p).toLowerCase().includes(q)) ||
        (c.emails ?? []).some((e) => String(e).toLowerCase().includes(q)) ||
        (c.addresses ?? []).some((a) => String(a).toLowerCase().includes(q)) ||
        (c.websites ?? []).some((w) => String(w).toLowerCase().includes(q)) ||
        (c.events ?? []).some((ev) => String(ev).toLowerCase().includes(q)),
    );
  }, [contacts, appSearch]);

  const smsCounts = useMemo(() => {
    let inbox = 0;
    let sent = 0;
    for (const m of smsList ?? []) {
      const typ = (m.type ?? '').toLowerCase();
      if (typ === 'inbox') inbox++;
      else if (typ === 'sent') sent++;
    }
    return { all: smsList?.length ?? 0, inbox, sent };
  }, [smsList]);

  const filteredSms = useMemo(() => {
    if (!smsList) return [];
    const q = appSearch.trim().toLowerCase();
    return smsList.filter((m) => {
      if (smsTypeFilter !== 'all' && (m.type ?? '').toLowerCase() !== smsTypeFilter) {
        return false;
      }
      if (!q) return true;
      return (
        (m.address ?? '').toLowerCase().includes(q) ||
        (m.body ?? '').toLowerCase().includes(q)
      );
    });
  }, [smsList, appSearch, smsTypeFilter]);

  const filteredCalls = useMemo(() => {
    if (!callLogs) return [];
    const q = appSearch.trim().toLowerCase();
    if (!q) return callLogs;
    return callLogs.filter(
      (c) =>
        (c.number ?? '').toLowerCase().includes(q) ||
        (c.cached_name ?? '').toLowerCase().includes(q),
    );
  }, [callLogs, appSearch]);

  const filteredEvents = useMemo(() => {
    if (!calendarEvents) return [];
    const q = appSearch.trim().toLowerCase();
    if (!q) return calendarEvents;
    return calendarEvents.filter(
      (ev) =>
        (ev.title ?? '').toLowerCase().includes(q) ||
        (ev.location ?? '').toLowerCase().includes(q) ||
        (ev.calendar_name ?? '').toLowerCase().includes(q),
    );
  }, [calendarEvents, appSearch]);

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
        (a.package_name ?? '').toLowerCase().includes(q) ||
        (a.installer ?? '').toLowerCase().includes(q),
    );
  }, [apps, appSearch]);

  if (!snapshot || visibleDatasetKeys.length === 0) {
    const emptyKey =
      mode === 'personal'
        ? 'structured.emptyPersonal'
        : mode === 'apps'
          ? 'structured.emptyApps'
          : mode === 'device'
            ? 'structured.emptyDevice'
            : 'structured.empty';
    return <p className="vault-subtitle">{t(emptyKey)}</p>;
  }

  const labelForKind = (kind: string) => {
    switch (kind) {
      case 'installed_apps':
        return t('structured.datasetTabApps');
      case 'device_info':
        return t('structured.datasetTabDevice');
      case 'contacts':
        return t('structured.datasetTabContacts');
      case 'sms':
        return t('structured.datasetTabSms');
      case 'call_logs':
        return t('structured.datasetTabCallLogs');
      case 'calendar':
        return t('structured.datasetTabCalendar');
      default:
        return kind;
    }
  };

  const toggleRecordSelection = (kind: string, id: string) => {
    if (!id) return;
    setSelectedIdsByKind((prev) => {
      const curr = prev[kind] ?? {};
      const nextKind = { ...curr };
      if (nextKind[id]) {
        delete nextKind[id];
      } else {
        nextKind[id] = true;
      }
      return { ...prev, [kind]: nextKind };
    });
  };

  const selectAllForKind = (kind: string, ids: string[]) => {
    setSelectedIdsByKind((prev) => {
      const nextKind: Record<string, boolean> = {};
      for (const id of ids) {
        if (id) nextKind[id] = true;
      }
      return { ...prev, [kind]: nextKind };
    });
  };

  const clearKindSelection = (kind: string) => {
    setSelectedIdsByKind((prev) => {
      const next = { ...prev };
      delete next[kind];
      return next;
    });
  };

  const selectedIdsFor = (kind: string): string[] =>
    Object.keys(selectedIdsByKind[kind] ?? {});

  const handleCompanionRestore = async (
    kinds: string[],
    recordIds?: Record<string, string[]>,
  ) => {
    if (!snapshot || kinds.length === 0 || !readyDevice) {
      return;
    }
    setCompanionBusy(true);
    setCompanionBanner(null);
    setCompanionError(null);
    try {
      const resp = await triggerCompanionRestore(
        snapshot.id,
        kinds,
        readyDevice.serial,
        recordIds,
      );
      const kindLabels = resp.kinds.map((k) => labelForKind(k)).join(', ');
      setCompanionBanner(
        t('structured.restoreLaunched', {
          serial: resp.serial,
          kinds: kindLabels,
        }),
      );
      setPendingRestoreReq(null);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      if (err instanceof APIError && err.code === 'companion_not_installed') {
        setCompanionError(t('structured.restoreCompanionMissing'));
      } else {
        setCompanionError(err instanceof Error ? err.message : String(err));
      }
      setPendingRestoreReq(null);
    } finally {
      setCompanionBusy(false);
    }
  };

  const activeIsPersonal = restorableKinds.some((k) => k === selectedKind);
  const activeSelectedIds = activeIsPersonal ? selectedIdsFor(selectedKind) : [];
  const totalSelectedMap: Record<string, string[]> = {};
  let totalSelectedCount = 0;
  for (const k of restorableKinds) {
    const ids = selectedIdsFor(k);
    if (ids.length > 0) {
      totalSelectedMap[k] = ids;
      totalSelectedCount += ids.length;
    }
  }

  const showKindChips = visibleDatasetKeys.length > 1 || (mode !== 'apps' && mode !== 'device');
  const showSearchBox = Boolean(apps || contacts || smsList || callLogs || calendarEvents);

  return (
    <div>
      {(showKindChips || showSearchBox) && (
        <div className="toolbar">
          {showKindChips ? (
            <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
              {visibleDatasetKeys.map((k) => (
                <button
                  key={k}
                  type="button"
                  className="editorial-btn"
                  style={
                    selectedKind === k
                      ? { borderColor: 'var(--accent)', background: 'var(--accent-soft)' }
                      : undefined
                  }
                  onClick={() => {
                    setSelectedKind(k);
                    setAppSearch('');
                  }}
                >
                  {labelForKind(k)}
                </button>
              ))}
            </div>
          ) : (
            <div />
          )}

          {showSearchBox && (
            <div className="search-box">
              <SearchIcon size={15} className="search-icon" />
              <input
                type="search"
                className="input-field"
                value={appSearch}
                onChange={(e) => setAppSearch(e.target.value)}
                placeholder={
                  contacts
                    ? t('structured.contactsSearchPlaceholder')
                    : smsList
                      ? t('structured.smsSearchPlaceholder')
                      : callLogs
                        ? t('structured.callsSearchPlaceholder')
                        : calendarEvents
                          ? t('structured.calendarSearchPlaceholder')
                          : t('structured.appsSearchPlaceholder')
                }
                aria-label={t('structured.appsSearchPlaceholder')}
              />
            </div>
          )}
        </div>
      )}

      {restorableKinds.length > 0 && (
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: '10px 14px',
            flexWrap: 'wrap',
            padding: '10px 14px',
            marginBottom: 14,
            borderRadius: 12,
            border: '1px solid var(--hairline)',
            background: 'var(--surface-elevated)',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 12.5 }}>
            <LiquidDot tone={readyDevice ? 'protected' : 'idle'} />
            <span style={{ color: readyDevice ? 'var(--fg)' : 'var(--fg-muted)' }}>
              {readyDevice
                ? `${readyDevice.market_name || readyDevice.model || readyDevice.serial} (${readyDevice.serial})`
                : t('structured.restoreNoDevice')}
            </span>
          </div>

          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
            {mode === 'personal' && onStartDryRun && snapshot && (
              <button
                type="button"
                className="editorial-btn"
                style={{ borderColor: 'var(--emerald)', color: 'var(--emerald)' }}
                disabled={drillState?.state === 'running'}
                onClick={handleOpenPersonalDrillModal}
              >
                <ShieldVaultIcon size={14} />
                <span>{t('structured.dryRunBtn')}</span>
              </button>
            )}
            {totalSelectedCount > 0 && (
              <>
                <button
                  type="button"
                  className="editorial-btn"
                  disabled={companionBusy}
                  onClick={() => setSelectedIdsByKind({})}
                >
                  {t('structured.clearSelection')}
                </button>
                <button
                  type="button"
                  className="editorial-btn"
                  style={
                    readyDevice
                      ? { borderColor: 'var(--accent)', background: 'var(--accent-soft)' }
                      : undefined
                  }
                  disabled={companionBusy || !readyDevice}
                  onClick={() =>
                    setPendingRestoreReq({
                      kinds: Object.keys(totalSelectedMap),
                      recordIds: totalSelectedMap,
                    })
                  }
                >
                  <SmartphoneIcon size={14} />
                  <span>
                    {companionBusy
                      ? t('structured.restoreLaunching')
                      : t('structured.restoreSelectedBtn', { count: totalSelectedCount })}
                  </span>
                </button>
              </>
            )}

            {activeIsPersonal && activeSelectedIds.length === 0 && (
              <button
                type="button"
                className="editorial-btn"
                disabled={companionBusy || !readyDevice}
                onClick={() => setPendingRestoreReq({ kinds: [selectedKind] })}
              >
                <SmartphoneIcon size={14} />
                <span>
                  {companionBusy
                    ? t('structured.restoreLaunching')
                    : t('structured.restoreCurrentBtn')}
                </span>
              </button>
            )}

            {totalSelectedCount === 0 && (!activeIsPersonal || restorableKinds.length > 1) && (
              <button
                type="button"
                className="editorial-btn"
                style={
                  readyDevice
                    ? { borderColor: 'var(--accent)', background: 'var(--accent-soft)' }
                    : undefined
                }
                disabled={companionBusy || !readyDevice}
                onClick={() => setPendingRestoreReq({ kinds: restorableKinds })}
              >
                <SmartphoneIcon size={14} />
                <span>
                  {companionBusy
                    ? t('structured.restoreLaunching')
                    : t('structured.restoreAllBtn')}
                </span>
              </button>
            )}
          </div>
        </div>
      )}

      {companionBanner && (
        <div className="alert-banner alert-ok" style={{ marginBottom: 12 }}>
          <span>{companionBanner}</span>
        </div>
      )}
      {companionError && (
        <div className="alert-banner alert-err" style={{ marginBottom: 12 }}>
          <span>{companionError}</span>
        </div>
      )}

      {loading && <p className="vault-subtitle">{t('files.previewLoading')}</p>}
      {error && <div className="alert-banner alert-err">{error}</div>}

      {!loading && !error && apps && (
        <div>
          <HomescreenGallery
            snapshot={snapshot}
            snapshots={snapshots}
            onUnauthorized={onUnauthorized}
          />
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
            {filteredApps.map((app, idx) => (
              <div key={`${app.package_name}-${idx}`} className="app-item">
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

      {!loading && !error && contacts && (
        <div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12, gap: 10, flexWrap: 'wrap' }}>
            <h4 className="font-serif-display" style={{ margin: 0, fontSize: 18 }}>
              {t('structured.datasetTabContacts')}
            </h4>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <span className="font-mono-num" style={{ fontSize: 12, color: 'var(--fg-muted)' }}>
                {t('structured.recordsCount', { shown: filteredContacts.length, total: contacts.length })}
              </span>
              {filteredContacts.length > 0 && (
                <>
                  <button
                    type="button"
                    className="file-action-btn"
                    onClick={() =>
                      selectedIdsFor('contacts').length > 0
                        ? clearKindSelection('contacts')
                        : selectAllForKind(
                            'contacts',
                            filteredContacts.map((c) => c.id),
                          )
                    }
                  >
                    {selectedIdsFor('contacts').length > 0
                      ? t('structured.clearSelection')
                      : t('structured.selectAllVisible')}
                  </button>
                  <button
                    type="button"
                    className="file-action-btn"
                    onClick={() => {
                      const vcf = buildContactsVCard(filteredContacts);
                      downloadTextFile(
                        `contacts-${snapshot.id}.vcf`,
                        vcf,
                        'text/vcard;charset=utf-8',
                      );
                    }}
                  >
                    {t('structured.exportVcf')}
                  </button>
                  <button
                    type="button"
                    className="file-action-btn"
                    onClick={() => {
                      const csv = buildContactsCSV(filteredContacts);
                      downloadTextFile(
                        `contacts-${snapshot.id}.csv`,
                        csv,
                        'text/csv;charset=utf-8',
                      );
                    }}
                  >
                    {t('structured.exportCsv')}
                  </button>
                </>
              )}
            </div>
          </div>
          <div
            className="apps-grid"
            style={{ maxHeight: '60vh', overflowY: 'auto', paddingRight: 4 }}
            onScroll={handleListScroll(filteredContacts.length)}
          >
            {filteredContacts.slice(0, visibleLimit).map((c, idx) => {
              const extraCount =
                (c.emails?.length ?? 0) +
                (c.addresses?.length ?? 0) +
                (c.websites?.length ?? 0) +
                (c.events?.length ?? 0) +
                (c.nickname ? 1 : 0) +
                (c.note ? 1 : 0);
              const orgLine = [c.organization, c.title].filter(Boolean).join(' · ');
              const isSelected = Boolean(selectedIdsByKind.contacts?.[c.id]);
              return (
                <div
                  key={`${c.id}-${idx}`}
                  role="button"
                  tabIndex={0}
                  className="app-item"
                  style={{
                    cursor: 'pointer',
                    borderColor: isSelected ? 'var(--accent)' : undefined,
                  }}
                  onClick={() => setSelectedContact(c)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      setSelectedContact(c);
                    }
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 8 }}>
                    <div style={{ display: 'flex', alignItems: 'flex-start', gap: 8, minWidth: 0 }}>
                      <input
                        type="checkbox"
                        checked={isSelected}
                        style={{ marginTop: 3, flexShrink: 0 }}
                        aria-label={c.display_name || c.id}
                        onClick={(e) => e.stopPropagation()}
                        onChange={() => toggleRecordSelection('contacts', c.id)}
                      />
                      <div style={{ fontWeight: 600, fontSize: 13.5 }}>
                        {c.display_name || t('structured.unnamedContact')}
                      </div>
                    </div>
                    {extraCount > 0 && (
                      <span className="tag-chip" style={{ fontSize: 11 }}>
                        {t('structured.contactMoreDetails', { count: extraCount })}
                      </span>
                    )}
                  </div>
                  {orgLine && (
                    <div style={{ fontSize: 12, color: 'var(--fg-muted)' }}>{orgLine}</div>
                  )}
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                    {(c.phones ?? []).map((ph, pIdx) => (
                      <span key={`${ph}-${pIdx}`} className="tag-chip font-mono-num">{ph}</span>
                    ))}
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {!loading && !error && smsList && (
        <div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12, gap: 10, flexWrap: 'wrap' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <h4 className="font-serif-display" style={{ margin: 0, fontSize: 18 }}>
                {t('structured.datasetTabSms')}
              </h4>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                {(['all', 'inbox', 'sent'] as const).map((filterKey) => {
                  const active = smsTypeFilter === filterKey;
                  const label =
                    filterKey === 'all'
                      ? t('structured.smsFilterAll', { count: smsCounts.all })
                      : filterKey === 'inbox'
                        ? t('structured.smsFilterInbox', { count: smsCounts.inbox })
                        : t('structured.smsFilterSent', { count: smsCounts.sent });
                  return (
                    <button
                      key={filterKey}
                      type="button"
                      className="file-action-btn"
                      aria-pressed={active}
                      style={
                        active
                          ? { borderColor: 'var(--accent)', background: 'var(--accent-soft)', color: 'var(--fg)' }
                          : undefined
                      }
                      onClick={() => setSmsTypeFilter(filterKey)}
                    >
                      {label}
                    </button>
                  );
                })}
              </div>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <span className="font-mono-num" style={{ fontSize: 12, color: 'var(--fg-muted)' }}>
                {t('structured.recordsCount', { shown: filteredSms.length, total: smsList.length })}
              </span>
              {filteredSms.length > 0 && (
                <button
                  type="button"
                  className="file-action-btn"
                  onClick={() =>
                    selectedIdsFor('sms').length > 0
                      ? clearKindSelection('sms')
                      : selectAllForKind(
                          'sms',
                          filteredSms.map((m) => m.id),
                        )
                  }
                >
                  {selectedIdsFor('sms').length > 0
                    ? t('structured.clearSelection')
                    : t('structured.selectAllVisible')}
                </button>
              )}
            </div>
          </div>
          <div
            className="alert-banner"
            style={{
              marginBottom: 10,
              padding: '8px 12px',
              background: 'var(--surface-elevated)',
              color: 'var(--fg-muted)',
              fontSize: 12,
              lineHeight: 1.5,
            }}
          >
            <span>{t('structured.smsSandboxNote')}</span>
          </div>
          <div
            className="kv-list"
            style={{ maxHeight: '60vh', overflowY: 'auto', paddingRight: 4 }}
            onScroll={handleListScroll(filteredSms.length)}
          >
            {filteredSms.slice(0, visibleLimit).map((m, idx) => {
              const isSelected = Boolean(selectedIdsByKind.sms?.[m.id]);
              return (
                <div
                  key={`${m.id}-${idx}`}
                  className="app-item"
                  style={{ borderColor: isSelected ? 'var(--accent)' : undefined }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                      <input
                        type="checkbox"
                        checked={isSelected}
                        aria-label={m.address || m.id}
                        onChange={() => toggleRecordSelection('sms', m.id)}
                      />
                      <span className="font-mono-num" style={{ fontWeight: 600, fontSize: 13 }}>{m.address}</span>
                    </div>
                    <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                      <span className="tag-chip">{m.type}</span>
                      <span className="font-mono-num" style={{ fontSize: 11.5, color: 'var(--fg-subtle)' }}>
                        {formatEpochMs(m.date_ms, locale)}
                      </span>
                    </div>
                  </div>
                  <div style={{ fontSize: 12.5, lineHeight: 1.5, color: 'var(--fg-muted)', whiteSpace: 'pre-wrap' }}>
                    {m.body}
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {!loading && !error && callLogs && (
        <div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12, gap: 10, flexWrap: 'wrap' }}>
            <h4 className="font-serif-display" style={{ margin: 0, fontSize: 18 }}>
              {t('structured.datasetTabCallLogs')}
            </h4>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <span className="font-mono-num" style={{ fontSize: 12, color: 'var(--fg-muted)' }}>
                {t('structured.recordsCount', { shown: filteredCalls.length, total: callLogs.length })}
              </span>
              {filteredCalls.length > 0 && (
                <button
                  type="button"
                  className="file-action-btn"
                  onClick={() =>
                    selectedIdsFor('call_logs').length > 0
                      ? clearKindSelection('call_logs')
                      : selectAllForKind(
                          'call_logs',
                          filteredCalls.map((c) => c.id),
                        )
                  }
                >
                  {selectedIdsFor('call_logs').length > 0
                    ? t('structured.clearSelection')
                    : t('structured.selectAllVisible')}
                </button>
              )}
            </div>
          </div>
          <div
            className="apps-grid"
            style={{ maxHeight: '60vh', overflowY: 'auto', paddingRight: 4 }}
            onScroll={handleListScroll(filteredCalls.length)}
          >
            {filteredCalls.slice(0, visibleLimit).map((c, idx) => {
              const isSelected = Boolean(selectedIdsByKind.call_logs?.[c.id]);
              return (
                <div
                  key={`${c.id}-${idx}`}
                  className="app-item"
                  style={{ borderColor: isSelected ? 'var(--accent)' : undefined }}
                >
                  <div style={{ display: 'flex', alignItems: 'flex-start', gap: 8 }}>
                    <input
                      type="checkbox"
                      checked={isSelected}
                      style={{ marginTop: 3, flexShrink: 0 }}
                      aria-label={c.cached_name || c.number || c.id}
                      onChange={() => toggleRecordSelection('call_logs', c.id)}
                    />
                    <div style={{ fontWeight: 600, fontSize: 13 }}>
                      {c.cached_name || c.number}
                    </div>
                  </div>
                  {c.cached_name && (
                    <div className="font-mono-num" style={{ fontSize: 12, color: 'var(--fg-muted)' }}>{c.number}</div>
                  )}
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
                    <span className="tag-chip">{c.type}</span>
                    <span className="tag-chip font-mono-num">
                      {t('structured.callDurationSec', { sec: c.duration_sec ?? 0 })}
                    </span>
                    <span className="font-mono-num" style={{ fontSize: 11, color: 'var(--fg-subtle)' }}>
                      {formatEpochMs(c.date_ms, locale)}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {!loading && !error && calendarEvents && (
        <div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12, gap: 10, flexWrap: 'wrap' }}>
            <h4 className="font-serif-display" style={{ margin: 0, fontSize: 18 }}>
              {t('structured.datasetTabCalendar')}
            </h4>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <span className="font-mono-num" style={{ fontSize: 12, color: 'var(--fg-muted)' }}>
                {t('structured.recordsCount', { shown: filteredEvents.length, total: calendarEvents.length })}
              </span>
              {filteredEvents.length > 0 && (
                <button
                  type="button"
                  className="file-action-btn"
                  onClick={() =>
                    selectedIdsFor('calendar').length > 0
                      ? clearKindSelection('calendar')
                      : selectAllForKind(
                          'calendar',
                          filteredEvents.map((ev) => ev.id),
                        )
                  }
                >
                  {selectedIdsFor('calendar').length > 0
                    ? t('structured.clearSelection')
                    : t('structured.selectAllVisible')}
                </button>
              )}
            </div>
          </div>
          <div
            className="apps-grid"
            style={{ maxHeight: '60vh', overflowY: 'auto', paddingRight: 4 }}
            onScroll={handleListScroll(filteredEvents.length)}
          >
            {filteredEvents.slice(0, visibleLimit).map((ev, idx) => {
              const isSelected = Boolean(selectedIdsByKind.calendar?.[ev.id]);
              return (
                <div
                  key={`${ev.id}-${idx}`}
                  className="app-item"
                  style={{ borderColor: isSelected ? 'var(--accent)' : undefined }}
                >
                  <div style={{ display: 'flex', alignItems: 'flex-start', gap: 8 }}>
                    <input
                      type="checkbox"
                      checked={isSelected}
                      style={{ marginTop: 3, flexShrink: 0 }}
                      aria-label={ev.title || ev.id}
                      onChange={() => toggleRecordSelection('calendar', ev.id)}
                    />
                    <div style={{ fontWeight: 600, fontSize: 13.5 }}>{ev.title || '—'}</div>
                  </div>
                  {ev.location && (
                    <div style={{ fontSize: 12, color: 'var(--fg-muted)' }}>{ev.location}</div>
                  )}
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
                    {ev.calendar_name && <span className="tag-chip">{ev.calendar_name}</span>}
                    {ev.all_day && <span className="tag-chip tag-chip-ok">{t('structured.allDay')}</span>}
                    <span className="font-mono-num" style={{ fontSize: 11, color: 'var(--fg-subtle)' }}>
                      {formatEpochMs(ev.start_ms, locale)}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {!loading &&
        !error &&
        !apps &&
        !devInfo &&
        !contacts &&
        !smsList &&
        !callLogs &&
        !calendarEvents &&
        payload !== null && (
        <div>
          <h4 className="font-serif-display" style={{ margin: '0 0 10px', fontSize: 18 }}>
            {t('structured.genericTitle', { name: selectedKind })}
          </h4>
          <pre className="preview-text font-mono-num">{JSON.stringify(payload, null, 2)}</pre>
        </div>
      )}

      <dialog
        ref={contactDialogRef}
        className="ds-dialog"
        aria-modal="true"
        aria-labelledby="contact-detail-dialog-title"
        style={{ width: 'min(580px, calc(100vw - 32px))' }}
        onClose={() => setSelectedContact(null)}
        onClick={(e) => {
          if (e.target === contactDialogRef.current) {
            setSelectedContact(null);
          }
        }}
      >
        {selectedContact && (
          <>
            <div className="dialog-head">
              <div style={{ minWidth: 0 }}>
                <span className="kicker">{t('structured.contactDetailKicker')}</span>
                <h3
                  id="contact-detail-dialog-title"
                  className="font-serif-display"
                  style={{ margin: '4px 0 0', fontSize: 21, lineHeight: 1.2, wordBreak: 'break-word' }}
                >
                  {selectedContact.display_name || t('structured.unnamedContact')}
                </h3>
                {(selectedContact.organization || selectedContact.title) && (
                  <div style={{ fontSize: 12.5, color: 'var(--fg-muted)', marginTop: 3 }}>
                    {[selectedContact.organization, selectedContact.title].filter(Boolean).join(' · ')}
                  </div>
                )}
              </div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0 }}>
                <button
                  type="button"
                  className="editorial-btn"
                  onClick={() => {
                    const safeName =
                      (selectedContact.display_name || 'contact')
                        .replace(/[^a-zA-Z0-9\u4e00-\u9fff._-]+/g, '_')
                        .slice(0, 48) || 'contact';
                    downloadTextFile(
                      `${safeName}.vcf`,
                      buildContactsVCard([selectedContact]),
                      'text/vcard;charset=utf-8',
                    );
                  }}
                >
                  {t('structured.exportVcf')}
                </button>
                <button
                  type="button"
                  className="editorial-btn editorial-btn-icon"
                  onClick={() => setSelectedContact(null)}
                  aria-label={t('files.closePreview')}
                >
                  <CloseIcon size={15} />
                </button>
              </div>
            </div>

            <div className="dialog-body">
              <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
                <div
                  className="kv-list"
                  style={{
                    marginTop: 0,
                    padding: '14px 16px',
                    borderRadius: 12,
                    border: '1px solid var(--hairline)',
                    background: 'var(--surface-elevated)',
                  }}
                >
                  {selectedContact.nickname && (
                    <div className="kv-row">
                      <span style={{ color: 'var(--fg-muted)' }}>{t('structured.contactNickname')}</span>
                      <span style={{ textAlign: 'right' }}>{selectedContact.nickname}</span>
                    </div>
                  )}
                  {selectedContact.organization && (
                    <div className="kv-row">
                      <span style={{ color: 'var(--fg-muted)' }}>{t('structured.contactOrg')}</span>
                      <span style={{ textAlign: 'right' }}>{selectedContact.organization}</span>
                    </div>
                  )}
                  {selectedContact.title && (
                    <div className="kv-row">
                      <span style={{ color: 'var(--fg-muted)' }}>{t('structured.contactJobTitle')}</span>
                      <span style={{ textAlign: 'right' }}>{selectedContact.title}</span>
                    </div>
                  )}
                  {(selectedContact.phones?.length ?? 0) > 0 && (
                    <div className="kv-row" style={{ alignItems: 'flex-start' }}>
                      <span style={{ color: 'var(--fg-muted)' }}>{t('structured.contactPhones')}</span>
                      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', justifyContent: 'flex-end', flex: 1, minWidth: 0 }}>
                        {selectedContact.phones.map((ph, i) => (
                          <span key={`${ph}-${i}`} className="tag-chip font-mono-num">{ph}</span>
                        ))}
                      </div>
                    </div>
                  )}
                  {(selectedContact.emails?.length ?? 0) > 0 && (
                    <div className="kv-row" style={{ alignItems: 'flex-start' }}>
                      <span style={{ color: 'var(--fg-muted)' }}>{t('structured.contactEmails')}</span>
                      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', justifyContent: 'flex-end', flex: 1, minWidth: 0 }}>
                        {selectedContact.emails.map((em, i) => (
                          <span key={`${em}-${i}`} className="tag-chip">{em}</span>
                        ))}
                      </div>
                    </div>
                  )}
                  {(selectedContact.addresses?.length ?? 0) > 0 && (
                    <div className="kv-row" style={{ alignItems: 'flex-start' }}>
                      <span style={{ color: 'var(--fg-muted)' }}>{t('structured.contactAddresses')}</span>
                      <div style={{ display: 'flex', flexDirection: 'column', gap: 4, textAlign: 'right', flex: 1, minWidth: 0 }}>
                        {selectedContact.addresses!.map((addr, i) => (
                          <span key={`${addr}-${i}`}>{addr}</span>
                        ))}
                      </div>
                    </div>
                  )}
                  {(selectedContact.websites?.length ?? 0) > 0 && (
                    <div className="kv-row" style={{ alignItems: 'flex-start' }}>
                      <span style={{ color: 'var(--fg-muted)' }}>{t('structured.contactWebsites')}</span>
                      <div style={{ display: 'flex', flexDirection: 'column', gap: 4, textAlign: 'right', flex: 1, minWidth: 0 }}>
                        {selectedContact.websites!.map((site, i) => (
                          <span key={`${site}-${i}`} className="font-mono-num">{site}</span>
                        ))}
                      </div>
                    </div>
                  )}
                  {(selectedContact.events?.length ?? 0) > 0 && (
                    <div className="kv-row" style={{ alignItems: 'flex-start' }}>
                      <span style={{ color: 'var(--fg-muted)' }}>{t('structured.contactEvents')}</span>
                      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', justifyContent: 'flex-end', flex: 1, minWidth: 0 }}>
                        {selectedContact.events!.map((ev, i) => (
                          <span key={`${ev}-${i}`} className="tag-chip font-mono-num">{ev}</span>
                        ))}
                      </div>
                    </div>
                  )}
                  {selectedContact.note && (
                    <div className="kv-row" style={{ alignItems: 'flex-start' }}>
                      <span style={{ color: 'var(--fg-muted)' }}>{t('structured.contactNote')}</span>
                      <span style={{ whiteSpace: 'pre-wrap', textAlign: 'right', flex: 1, minWidth: 0 }}>
                        {selectedContact.note}
                      </span>
                    </div>
                  )}
                </div>

                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
                  <button
                    type="button"
                    className="editorial-btn"
                    onClick={() => setSelectedContact(null)}
                  >
                    {t('files.closePreview')}
                  </button>
                  {selectedContact.id && (
                    <button
                      type="button"
                      className="editorial-btn"
                      style={
                        readyDevice
                          ? { borderColor: 'var(--accent)', background: 'var(--accent-soft)' }
                          : undefined
                      }
                      disabled={!readyDevice || companionBusy}
                      title={!readyDevice ? t('structured.restoreNoDevice') : undefined}
                      onClick={() => {
                        const targetId = selectedContact.id;
                        setSelectedContact(null);
                        setPendingRestoreReq({
                          kinds: ['contacts'],
                          recordIds: { contacts: [targetId] },
                        });
                      }}
                    >
                      <SmartphoneIcon size={14} />
                      <span>{t('structured.restoreThisContactBtn')}</span>
                    </button>
                  )}
                </div>
              </div>
            </div>
          </>
        )}
      </dialog>

      <dialog
        ref={restoreConfirmDialogRef}
        className="ds-dialog"
        aria-modal="true"
        aria-labelledby="companion-restore-confirm-title"
        onClose={() => {
          if (!companionBusy) setPendingRestoreReq(null);
        }}
        style={{ width: 'min(520px, calc(100vw - 32px))' }}
      >
        {pendingRestoreReq && pendingRestoreReq.kinds.length > 0 && snapshot && (
          <>
            <div className="dialog-head">
              <div
                id="companion-restore-confirm-title"
                style={{ fontWeight: 600, fontSize: 15, color: 'var(--fg)' }}
              >
                {t('structured.restoreConfirmTitle')}
              </div>
              <button
                type="button"
                className="editorial-btn editorial-btn-icon"
                disabled={companionBusy}
                onClick={() => setPendingRestoreReq(null)}
                aria-label={t('structured.restoreConfirmClose')}
              >
                <CloseIcon size={15} />
              </button>
            </div>

            <div className="dialog-body">
              <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                <div className="kv-list" style={{ marginTop: 0 }}>
                  {readyDevice && (
                    <div className="kv-row">
                      <span style={{ color: 'var(--fg-muted)' }}>
                        {t('structured.restoreConfirmDevice')}
                      </span>
                      <span className="font-mono-num">
                        {(readyDevice.market_name || readyDevice.model || readyDevice.serial) +
                          ` (${readyDevice.serial})`}
                      </span>
                    </div>
                  )}
                  <div className="kv-row">
                    <span style={{ color: 'var(--fg-muted)' }}>
                      {t('structured.restoreConfirmSnapshot')}
                    </span>
                    <span className="font-mono-num">{shortHash(snapshot.id)}</span>
                  </div>
                  <div className="kv-row" style={{ alignItems: 'flex-start' }}>
                    <span style={{ color: 'var(--fg-muted)' }}>
                      {t('structured.restoreConfirmDatasets')}
                    </span>
                    <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', justifyContent: 'flex-end' }}>
                      {pendingRestoreReq.kinds.map((k) => {
                        const cnt = pendingRestoreReq.recordIds?.[k]?.length ?? 0;
                        return (
                          <span key={k} className="tag-chip tag-chip-accent">
                            {labelForKind(k)}
                            {cnt > 0 ? ` · ${t('structured.restoreConfirmSelectedCount', { count: cnt })}` : ''}
                          </span>
                        );
                      })}
                    </div>
                  </div>
                </div>

                <div className="alert-banner alert-ok">
                  <span>{t('structured.restoreConfirmDedupNote')}</span>
                </div>

                {pendingRestoreReq.kinds.includes('sms') && (
                  <div className="alert-banner alert-warn">
                    <span>{t('structured.restoreConfirmSmsNote')}</span>
                  </div>
                )}

                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10, paddingTop: 4 }}>
                  <button
                    type="button"
                    className="editorial-btn"
                    disabled={companionBusy}
                    onClick={() => setPendingRestoreReq(null)}
                  >
                    {t('structured.restoreConfirmCancel')}
                  </button>
                  <button
                    type="button"
                    className="editorial-btn editorial-btn-primary"
                    disabled={companionBusy || !readyDevice}
                    onClick={() =>
                      void handleCompanionRestore(
                        pendingRestoreReq.kinds,
                        pendingRestoreReq.recordIds,
                      )
                    }
                  >
                    <SmartphoneIcon size={14} />
                    <span>
                      {companionBusy
                        ? t('structured.restoreLaunching')
                        : t('structured.restoreConfirmProceed')}
                    </span>
                  </button>
                </div>
              </div>
            </div>
          </>
        )}
      </dialog>

      <dialog
        ref={personalDrillDialogRef}
        className="ds-dialog"
        aria-modal="true"
        aria-labelledby="personal-drill-dialog-title"
        onClose={() => setPersonalDrillOpen(false)}
        style={{ width: 'min(760px, calc(100vw - 32px))' }}
      >
        <div className="dialog-head">
          <div style={{ minWidth: 0 }}>
            <div
              id="personal-drill-dialog-title"
              style={{ fontWeight: 600, fontSize: 15, color: 'var(--fg)' }}
            >
              {t('structured.dryRunModalTitle')}
            </div>
            {snapshot && (
              <span className="tag-chip tag-chip-accent" style={{ marginTop: 4 }}>
                {shortHash(snapshot.id)}
              </span>
            )}
          </div>
          <button
            type="button"
            className="editorial-btn editorial-btn-icon"
            onClick={() => setPersonalDrillOpen(false)}
            aria-label={t('restore.close')}
          >
            <CloseIcon size={15} />
          </button>
        </div>
        <div className="dialog-body">
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div className="restore-mode-note">
              <ShieldVaultIcon size={14} />
              <span>{t('structured.dryRunModalDesc')}</span>
            </div>

            {restorableKinds.length > 0 && (
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
                {restorableKinds.map((k) => (
                  <span key={k} className="tag-chip font-mono-num">
                    {k}.md
                  </span>
                ))}
              </div>
            )}

            {personalDrillStartedHere && drillState && drillState.state !== 'idle' && (
              <DrillReportView
                drillState={drillState}
                compact
                onCancel={onCancelDrill}
                onUnauthorized={onUnauthorized}
              />
            )}

            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10, paddingTop: 4 }}>
              <button
                type="button"
                className="editorial-btn"
                disabled={personalDrillBusy}
                onClick={() => setPersonalDrillOpen(false)}
              >
                {t('restore.close')}
              </button>
              {drillState?.state !== 'running' && (
                <button
                  type="button"
                  className="editorial-btn editorial-btn-primary"
                  disabled={personalDrillBusy || !snapshot}
                  onClick={() => void handleStartPersonalDrill()}
                >
                  <ShieldVaultIcon size={14} />
                  <span>{personalDrillBusy ? t('restore.starting') : t('drill.startBtn')}</span>
                </button>
              )}
            </div>
          </div>
        </div>
      </dialog>
    </div>
  );
};
