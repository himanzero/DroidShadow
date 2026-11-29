import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import {
  buildFileURL,
  downloadSnapshotZip,
  fetchAuthenticatedBlobURL,
  fetchAuthenticatedText,
  getStoredToken,
  UnauthorizedError,
  type ADBDevicesResponse,
  type DrillJobState,
  type FileEntry,
  type RestoreJobState,
  type Snapshot,
  type StartDryRunReq,
  type StartRestoreReq,
} from '../lib/api';
import {
  classifyFileKind,
  formatBytes,
  formatDateTime,
  type FileKind,
} from '../lib/format';
import {
  CloseIcon,
  DownloadIcon,
  FileGenericIcon,
  FileImageIcon,
  FileTextIcon,
  FileVideoIcon,
  FolderIcon,
  SearchIcon,
  SortIcon,
} from './Icons';
import { RestoreModal } from './RestoreModal';

interface FileExplorerProps {
  snapshot: Snapshot | null;
  adbDevices: ADBDevicesResponse | null;
  restoreState: RestoreJobState;
  drillState: DrillJobState;
  onStartRestore: (snapshotId: string, req: StartRestoreReq) => Promise<void>;
  onCancelRestore: () => Promise<void>;
  onStartDryRun: (snapshotId: string, req: StartDryRunReq) => Promise<void>;
  onCancelDrill: () => Promise<void>;
  onUnauthorized: () => void;
}

type FilterMode = 'all' | 'media' | 'docs';
type SortKey = 'name' | 'size' | 'modified' | 'chunks';
type SortDir = 'asc' | 'desc';

interface FolderItem {
  name: string;
  fullPath: string;
  count: number;
}

const MAX_INLINE_TEXT_BYTES = 1024 * 1024;

function compareNames(a: string, b: string): number {
  return a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' });
}

function compareFileEntries(
  a: FileEntry,
  b: FileEntry,
  sortKey: SortKey,
  sortDir: SortDir,
  isFlatFilter: boolean,
): number {
  const dir = sortDir === 'asc' ? 1 : -1;
  const nameA = isFlatFilter ? a.path : a.path.split('/').pop() || a.path;
  const nameB = isFlatFilter ? b.path : b.path.split('/').pop() || b.path;
  const tieBreak = () => compareNames(nameA, nameB) || a.path.localeCompare(b.path);

  switch (sortKey) {
    case 'name':
      return tieBreak() * dir;
    case 'size':
      return (a.size - b.size) * dir || tieBreak();
    case 'modified':
      return (a.mtime_ns - b.mtime_ns) * dir || tieBreak();
    case 'chunks':
      return ((a.chunks?.length ?? 0) - (b.chunks?.length ?? 0)) * dir || tieBreak();
  }
}

function renderFileIcon(kind: FileKind) {
  switch (kind) {
    case 'image':
      return <FileImageIcon size={16} />;
    case 'video':
      return <FileVideoIcon size={16} />;
    case 'text':
      return <FileTextIcon size={16} />;
    default:
      return <FileGenericIcon size={16} />;
  }
}

export const FileExplorer: React.FC<FileExplorerProps> = ({
  snapshot,
  adbDevices,
  restoreState,
  drillState,
  onStartRestore,
  onCancelRestore,
  onStartDryRun,
  onCancelDrill,
  onUnauthorized,
}) => {
  const { t, locale } = useI18n();
  const [currentDir, setCurrentDir] = useState('');
  const [search, setSearch] = useState('');
  const [filterMode, setFilterMode] = useState<FilterMode>('all');
  const [sortKey, setSortKey] = useState<SortKey>('modified');
  const [sortDir, setSortDir] = useState<SortDir>('desc');
  const [visibleLimit, setVisibleLimit] = useState(200);
  const [selectedPaths, setSelectedPaths] = useState<Set<string>>(() => new Set());
  const [restoreModalOpen, setRestoreModalOpen] = useState(false);
  const [restoreTargetPaths, setRestoreTargetPaths] = useState<string[]>([]);
  const [zipBusy, setZipBusy] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [previewEntry, setPreviewEntry] = useState<FileEntry | null>(null);
  const [previewText, setPreviewText] = useState<string | null>(null);
  const [previewBlobURL, setPreviewBlobURL] = useState<string | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [copiedPath, setCopiedPath] = useState<string | null>(null);

  const dialogRef = useRef<HTMLDialogElement>(null);
  const selectAllRef = useRef<HTMLInputElement>(null);

  // Reset directory and selection when switching snapshots.
  useEffect(() => {
    setCurrentDir('');
    setSelectedPaths(new Set());
    setRestoreModalOpen(false);
    setRestoreTargetPaths([]);
    setActionError(null);
    setPreviewEntry(null);
  }, [snapshot?.id]);

  // Reset lazy-render window when directory, snapshot, search, filter, or sort changes.
  useEffect(() => {
    setVisibleLimit(200);
  }, [snapshot?.id, currentDir, search, filterMode, sortKey, sortDir]);

  const handleSort = useCallback(
    (key: SortKey) => {
      if (sortKey === key) {
        setSortDir((prev) => (prev === 'asc' ? 'desc' : 'asc'));
      } else {
        setSortKey(key);
        setSortDir(key === 'name' ? 'asc' : 'desc');
      }
    },
    [sortKey],
  );

  // Control native top-layer <dialog> and load decrypted inline content.
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    if (!previewEntry || !snapshot) {
      if (dialog.open) {
        dialog.close();
      }
      return;
    }
    if (!dialog.open) {
      dialog.showModal();
    }

    let cancelled = false;
    let objectURLToRevoke: string | null = null;

    setPreviewText(null);
    setPreviewBlobURL(null);
    setPreviewError(null);

    const kind = classifyFileKind(previewEntry.path);
    const url = buildFileURL(snapshot.id, previewEntry.path, 'inline');

    if (kind === 'text' && previewEntry.size <= MAX_INLINE_TEXT_BYTES) {
      setPreviewLoading(true);
      fetchAuthenticatedText(url)
        .then((txt) => {
          if (!cancelled) {
            setPreviewText(txt);
          }
        })
        .catch((err: unknown) => {
          if (!cancelled) {
            if (err instanceof Error && err.name === 'UnauthorizedError') {
              onUnauthorized();
            }
            setPreviewError(t('files.previewError'));
          }
        })
        .finally(() => {
          if (!cancelled) {
            setPreviewLoading(false);
          }
        });
    } else if (kind === 'image' || kind === 'video' || kind === 'audio' || kind === 'pdf') {
      setPreviewLoading(true);
      fetchAuthenticatedBlobURL(url)
        .then((blobUrl) => {
          if (cancelled) {
            URL.revokeObjectURL(blobUrl);
            return;
          }
          objectURLToRevoke = blobUrl;
          setPreviewBlobURL(blobUrl);
        })
        .catch((err: unknown) => {
          if (!cancelled) {
            if (err instanceof Error && err.name === 'UnauthorizedError') {
              onUnauthorized();
            }
            setPreviewError(t('files.previewError'));
          }
        })
        .finally(() => {
          if (!cancelled) {
            setPreviewLoading(false);
          }
        });
    }

    return () => {
      cancelled = true;
      if (objectURLToRevoke) {
        URL.revokeObjectURL(objectURLToRevoke);
      }
    };
  }, [previewEntry, snapshot, onUnauthorized, t]);

  const handleDownload = useCallback(
    async (entry: FileEntry) => {
      if (!snapshot) {
        return;
      }
      const url = buildFileURL(snapshot.id, entry.path, 'download');
      const fileName = entry.path.split('/').pop() || 'download';

      if (!getStoredToken()) {
        const a = document.createElement('a');
        a.href = url;
        a.download = fileName;
        document.body.appendChild(a);
        a.click();
        a.remove();
        return;
      }

      try {
        const blobUrl = await fetchAuthenticatedBlobURL(url);
        const a = document.createElement('a');
        a.href = blobUrl;
        a.download = fileName;
        document.body.appendChild(a);
        a.click();
        a.remove();
        window.setTimeout(() => URL.revokeObjectURL(blobUrl), 5000);
      } catch (err) {
        if (err instanceof Error && err.name === 'UnauthorizedError') {
          onUnauthorized();
        }
      }
    },
    [snapshot, onUnauthorized],
  );

  const handleCopyPath = useCallback((p: string) => {
    navigator.clipboard?.writeText(p).catch(() => {});
    setCopiedPath(p);
    window.setTimeout(() => setCopiedPath((prev) => (prev === p ? null : prev)), 1400);
  }, []);

  const isFlatFilter = search.trim() !== '' || filterMode !== 'all';

  const { folders, files } = useMemo(() => {
    const allFiles = snapshot?.files ?? [];
    if (isFlatFilter) {
      const q = search.trim().toLowerCase();
      const filtered = allFiles
        .filter((f) => {
          if (q && !f.path.toLowerCase().includes(q)) {
            return false;
          }
          const kind = classifyFileKind(f.path);
          if (filterMode === 'media') {
            return kind === 'image' || kind === 'video' || kind === 'audio';
          }
          if (filterMode === 'docs') {
            return kind === 'text' || kind === 'pdf';
          }
          return true;
        })
        .sort((a, b) => compareFileEntries(a, b, sortKey, sortDir, true));
      return { folders: [] as FolderItem[], files: filtered };
    }

    const prefix = currentDir ? `${currentDir}/` : '';
    const folderCounts = new Map<string, number>();
    const directFiles: FileEntry[] = [];

    for (const f of allFiles) {
      if (prefix && !f.path.startsWith(prefix)) {
        continue;
      }
      const rest = prefix ? f.path.slice(prefix.length) : f.path;
      const slashIdx = rest.indexOf('/');
      if (slashIdx >= 0) {
        const folderName = rest.slice(0, slashIdx);
        folderCounts.set(folderName, (folderCounts.get(folderName) ?? 0) + 1);
      } else {
        directFiles.push(f);
      }
    }

    const dir = sortDir === 'asc' ? 1 : -1;
    const folderList: FolderItem[] = Array.from(folderCounts.entries())
      .map(([name, count]) => ({
        name,
        fullPath: prefix + name,
        count,
      }))
      .sort((a, b) => {
        if (sortKey === 'name') {
          return compareNames(a.name, b.name) * dir;
        }
        if (sortKey === 'size') {
          return (a.count - b.count) * dir || compareNames(a.name, b.name);
        }
        return compareNames(a.name, b.name);
      });

    directFiles.sort((a, b) => compareFileEntries(a, b, sortKey, sortDir, false));

    return { folders: folderList, files: directFiles };
  }, [snapshot, currentDir, isFlatFilter, search, filterMode, sortKey, sortDir]);

  const visibleKeys = useMemo(
    () => [...folders.map((f) => f.fullPath), ...files.map((f) => f.path)],
    [folders, files],
  );

  const totalEntryCount = folders.length + files.length;
  const renderedFolders = useMemo(
    () => folders.slice(0, visibleLimit),
    [folders, visibleLimit],
  );
  const renderedFiles = useMemo(() => {
    const remaining = Math.max(0, visibleLimit - renderedFolders.length);
    return files.slice(0, remaining);
  }, [files, visibleLimit, renderedFolders.length]);

  const handleTableScroll = useCallback(
    (e: React.UIEvent<HTMLDivElement>) => {
      if (visibleLimit >= totalEntryCount) {
        return;
      }
      const el = e.currentTarget;
      if (el.scrollTop + el.clientHeight >= el.scrollHeight - 240) {
        setVisibleLimit((prev) => Math.min(prev + 200, totalEntryCount));
      }
    },
    [visibleLimit, totalEntryCount],
  );

  const selectedVisibleCount = useMemo(
    () => visibleKeys.filter((k) => selectedPaths.has(k)).length,
    [visibleKeys, selectedPaths],
  );
  const allVisibleSelected =
    visibleKeys.length > 0 && selectedVisibleCount === visibleKeys.length;
  const someVisibleSelected = selectedVisibleCount > 0 && !allVisibleSelected;

  useEffect(() => {
    if (selectAllRef.current) {
      selectAllRef.current.indeterminate = someVisibleSelected;
    }
  }, [someVisibleSelected]);

  const togglePathSelection = useCallback((pathKey: string) => {
    setSelectedPaths((prev) => {
      const next = new Set(prev);
      if (next.has(pathKey)) {
        next.delete(pathKey);
      } else {
        next.add(pathKey);
      }
      return next;
    });
  }, []);

  const toggleSelectAllVisible = useCallback(() => {
    setSelectedPaths((prev) => {
      const next = new Set(prev);
      if (allVisibleSelected) {
        for (const k of visibleKeys) {
          next.delete(k);
        }
      } else {
        for (const k of visibleKeys) {
          next.add(k);
        }
      }
      return next;
    });
  }, [allVisibleSelected, visibleKeys]);

  const openRestoreModal = useCallback((paths: string[]) => {
    setActionError(null);
    setRestoreTargetPaths(paths);
    setRestoreModalOpen(true);
  }, []);

  const handleDownloadZip = useCallback(
    async (paths: string[]) => {
      if (!snapshot) {
        return;
      }
      setActionError(null);
      setZipBusy(true);
      try {
        await downloadSnapshotZip(snapshot.id, paths);
      } catch (err) {
        if (err instanceof UnauthorizedError) {
          onUnauthorized();
          return;
        }
        setActionError(err instanceof Error ? err.message : String(err));
      } finally {
        setZipBusy(false);
      }
    },
    [snapshot, onUnauthorized],
  );

  if (!snapshot) {
    return <p className="vault-subtitle">{t('files.emptySnapshot')}</p>;
  }

  const crumbs = currentDir ? currentDir.split('/') : [];
  const restoreRunning = restoreState.state === 'running';

  return (
    <div>
      <div className="toolbar">
        <div className="search-box">
          <SearchIcon size={15} className="search-icon" />
          <input
            type="search"
            className="input-field"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t('files.searchPlaceholder')}
            aria-label={t('files.searchPlaceholder')}
          />
        </div>

        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
          {(['all', 'media', 'docs'] as FilterMode[]).map((mode) => {
            const label =
              mode === 'all'
                ? t('files.filterAll')
                : mode === 'media'
                ? t('files.filterMedia')
                : t('files.filterDocs');
            const active = filterMode === mode;
            return (
              <button
                key={mode}
                type="button"
                className="editorial-btn"
                style={
                  active
                    ? { borderColor: 'var(--accent)', background: 'var(--accent-soft)' }
                    : undefined
                }
                onClick={() => setFilterMode(mode)}
              >
                {label}
              </button>
            );
          })}

          <button
            type="button"
            className="editorial-btn"
            style={
              restoreRunning
                ? { borderColor: 'var(--accent)', background: 'var(--accent-soft)' }
                : undefined
            }
            onClick={() => openRestoreModal([])}
          >
            {restoreRunning
              ? t('files.restoreInProgress', {
                  current: restoreState.current,
                  total: restoreState.total,
                })
              : t('files.restoreSnapshot')}
          </button>
        </div>
      </div>

      {selectedPaths.size > 0 && (
        <div className="alert-banner alert-warn" style={{ marginBottom: 12, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
            <span style={{ fontWeight: 600 }}>
              {t('files.selectedCount', { count: selectedPaths.size })}
            </span>
            <button
              type="button"
              className="file-action-btn"
              onClick={() => setSelectedPaths(new Set())}
            >
              {t('files.clearSelection')}
            </button>
          </div>
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <button
              type="button"
              className="editorial-btn"
              disabled={zipBusy}
              onClick={() => void handleDownloadZip(Array.from(selectedPaths))}
            >
              <DownloadIcon size={14} />
              <span>{zipBusy ? t('files.zipping') : t('files.downloadZip')}</span>
            </button>
            <button
              type="button"
              className="editorial-btn editorial-btn-primary"
              onClick={() => openRestoreModal(Array.from(selectedPaths))}
            >
              {t('files.restoreSelected')}
            </button>
          </div>
        </div>
      )}

      {actionError && (
        <div className="alert-banner alert-err" style={{ marginBottom: 12 }}>
          <span>{actionError}</span>
        </div>
      )}

      {!isFlatFilter && (
        <nav className="breadcrumbs" aria-label="Breadcrumb">
          <button
            type="button"
            className="crumb-btn"
            aria-current={crumbs.length === 0 ? 'page' : undefined}
            onClick={() => setCurrentDir('')}
          >
            {t('files.rootBreadcrumb')}
          </button>
          {crumbs.map((seg, i) => {
            const target = crumbs.slice(0, i + 1).join('/');
            const isLast = i === crumbs.length - 1;
            return (
              <React.Fragment key={target}>
                <span style={{ color: 'var(--fg-subtle)' }}>/</span>
                <button
                  type="button"
                  className="crumb-btn"
                  aria-current={isLast ? 'page' : undefined}
                  onClick={() => setCurrentDir(target)}
                >
                  {seg}
                </button>
              </React.Fragment>
            );
          })}
        </nav>
      )}

      {folders.length === 0 && files.length === 0 ? (
        <p className="vault-subtitle" style={{ padding: '16px 0' }}>
          {t('files.emptyDir')}
        </p>
      ) : (
        <div className="file-table-wrap" onScroll={handleTableScroll}>
          <table className="file-table">
            <thead>
              <tr>
                <th style={{ width: 38, paddingRight: 4 }}>
                  <input
                    ref={selectAllRef}
                    type="checkbox"
                    checked={allVisibleSelected}
                    onChange={toggleSelectAllVisible}
                    aria-label={t('files.selectAll')}
                  />
                </th>
                {(
                  [
                    ['name', t('files.colName')],
                    ['size', t('files.colSize')],
                    ['modified', t('files.colModified')],
                    ['chunks', t('files.colChunks')],
                  ] as ReadonlyArray<[SortKey, string]>
                ).map(([key, label]) => {
                  const active = sortKey === key;
                  return (
                    <th
                      key={key}
                      aria-sort={
                        active ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'
                      }
                    >
                      <button
                        type="button"
                        className="file-sort-btn"
                        data-active={active}
                        aria-label={t('files.sortBy', { column: label })}
                        onClick={() => handleSort(key)}
                      >
                        <span>{label}</span>
                        <SortIcon direction={active ? sortDir : null} />
                      </button>
                    </th>
                  );
                })}
                <th style={{ textAlign: 'right' }}>{t('files.colActions')}</th>
              </tr>
            </thead>
            <tbody>
              {renderedFolders.map((folder) => {
                const checked = selectedPaths.has(folder.fullPath);
                return (
                  <tr key={`dir:${folder.fullPath}`}>
                    <td style={{ width: 38, paddingRight: 4 }}>
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() => togglePathSelection(folder.fullPath)}
                        aria-label={folder.fullPath}
                      />
                    </td>
                    <td>
                      <div className="file-name-cell">
                        <span style={{ color: 'var(--accent)', display: 'inline-flex' }}>
                          <FolderIcon size={16} />
                        </span>
                        <button
                          type="button"
                          className="file-link-btn"
                          onClick={() => setCurrentDir(folder.fullPath)}
                        >
                          {folder.name}/
                        </button>
                      </div>
                    </td>
                    <td className="font-mono-num" style={{ color: 'var(--fg-muted)' }}>
                      {t('files.folderCount', { count: folder.count })}
                    </td>
                    <td style={{ color: 'var(--fg-subtle)' }}>—</td>
                    <td style={{ color: 'var(--fg-subtle)' }}>—</td>
                    <td>
                      <div style={{ display: 'flex', gap: 6, justifyContent: 'flex-end' }}>
                        <button
                          type="button"
                          className="file-action-btn"
                          disabled={zipBusy}
                          onClick={() => void handleDownloadZip([folder.fullPath])}
                        >
                          <DownloadIcon size={13} />
                          <span>{t('files.downloadZipShort')}</span>
                        </button>
                        <button
                          type="button"
                          className="file-action-btn"
                          onClick={() => openRestoreModal([folder.fullPath])}
                        >
                          {t('files.restore')}
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
              {renderedFiles.map((entry) => {
                const kind = classifyFileKind(entry.path);
                const displayName = isFlatFilter
                  ? entry.path
                  : entry.path.split('/').pop() || entry.path;
                const mtimeISO =
                  entry.mtime_ns > 0
                    ? new Date(Math.floor(entry.mtime_ns / 1_000_000)).toISOString()
                    : '';
                const checked = selectedPaths.has(entry.path);
                return (
                  <tr key={entry.path}>
                    <td style={{ width: 38, paddingRight: 4 }}>
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() => togglePathSelection(entry.path)}
                        aria-label={entry.path}
                      />
                    </td>
                    <td>
                      <div className="file-name-cell">
                        <span style={{ color: 'var(--fg-muted)', display: 'inline-flex' }}>
                          {renderFileIcon(kind)}
                        </span>
                        <button
                          type="button"
                          className="file-link-btn"
                          onClick={() => setPreviewEntry(entry)}
                        >
                          {displayName}
                        </button>
                      </div>
                    </td>
                    <td className="font-mono-num">{formatBytes(entry.size)}</td>
                    <td className="font-mono-num" style={{ color: 'var(--fg-muted)' }}>
                      {mtimeISO ? formatDateTime(mtimeISO, locale) : '—'}
                    </td>
                    <td className="font-mono-num" style={{ color: 'var(--fg-muted)' }}>
                      {entry.chunks?.length ?? 0}
                    </td>
                    <td>
                      <div style={{ display: 'flex', gap: 6, justifyContent: 'flex-end' }}>
                        <button
                          type="button"
                          className="file-action-btn"
                          onClick={() => setPreviewEntry(entry)}
                        >
                          {t('files.preview')}
                        </button>
                        <button
                          type="button"
                          className="file-action-btn"
                          onClick={() => handleDownload(entry)}
                        >
                          <DownloadIcon size={13} />
                          <span>{t('files.download')}</span>
                        </button>
                        <button
                          type="button"
                          className="file-action-btn"
                          onClick={() => openRestoreModal([entry.path])}
                        >
                          {t('files.restore')}
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <dialog
        ref={dialogRef}
        className="ds-dialog"
        onClose={() => setPreviewEntry(null)}
        onCancel={(e) => {
          e.preventDefault();
          setPreviewEntry(null);
        }}
      >
        {previewEntry && (
          <>
            <div className="dialog-head">
              <div style={{ minWidth: 0 }}>
                <div
                  style={{
                    fontSize: 14,
                    fontWeight: 600,
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                    whiteSpace: 'nowrap',
                  }}
                >
                  {previewEntry.path}
                </div>
                <div className="font-mono-num" style={{ fontSize: 11.5, color: 'var(--fg-subtle)' }}>
                  {formatBytes(previewEntry.size)} · {previewEntry.chunks?.length ?? 0}{' '}
                  {t('files.colChunks')}
                </div>
              </div>

              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <button
                  type="button"
                  className="file-action-btn"
                  onClick={() => handleCopyPath(previewEntry.path)}
                >
                  {copiedPath === previewEntry.path ? t('files.pathCopied') : t('files.copyPath')}
                </button>
                <button
                  type="button"
                  className="file-action-btn"
                  onClick={() => handleDownload(previewEntry)}
                >
                  <DownloadIcon size={13} />
                  <span>{t('files.download')}</span>
                </button>
                <button
                  type="button"
                  className="editorial-btn editorial-btn-icon"
                  onClick={() => setPreviewEntry(null)}
                  aria-label={t('files.closePreview')}
                >
                  <CloseIcon size={15} />
                </button>
              </div>
            </div>

            <div className="dialog-body">
              {previewLoading && <p className="vault-subtitle">{t('files.previewLoading')}</p>}
              {previewError && <div className="alert-banner alert-err">{previewError}</div>}

              {!previewLoading && !previewError && previewText !== null && (
                <pre className="preview-text font-mono-num">{previewText}</pre>
              )}

              {!previewLoading && !previewError && previewBlobURL && (
                <>
                  {classifyFileKind(previewEntry.path) === 'image' && (
                    <img src={previewBlobURL} alt={previewEntry.path} className="preview-media" />
                  )}
                  {classifyFileKind(previewEntry.path) === 'video' && (
                    <video src={previewBlobURL} controls className="preview-media" />
                  )}
                  {classifyFileKind(previewEntry.path) === 'audio' && (
                    <audio src={previewBlobURL} controls style={{ width: '100%' }} />
                  )}
                  {classifyFileKind(previewEntry.path) === 'pdf' && (
                    <iframe
                      src={previewBlobURL}
                      title={previewEntry.path}
                      style={{ width: '100%', height: '66vh', border: 'none', borderRadius: 10 }}
                    />
                  )}
                </>
              )}

              {!previewLoading &&
                !previewError &&
                previewText === null &&
                !previewBlobURL && (
                  <div style={{ textAlign: 'center', padding: '24px 12px' }}>
                    <p className="vault-subtitle" style={{ marginBottom: 14 }}>
                      {t('files.previewUnsupported')}
                    </p>
                    <button
                      type="button"
                      className="editorial-btn editorial-btn-primary"
                      onClick={() => handleDownload(previewEntry)}
                    >
                      <DownloadIcon size={15} />
                      <span>{t('files.download')}</span>
                    </button>
                  </div>
                )}
            </div>
          </>
        )}
      </dialog>

      <RestoreModal
        open={restoreModalOpen}
        snapshot={snapshot}
        paths={restoreTargetPaths}
        adbDevices={adbDevices}
        restoreState={restoreState}
        drillState={drillState}
        initialMode="restore"
        drillScope="files"
        onClose={() => setRestoreModalOpen(false)}
        onStartRestore={onStartRestore}
        onCancelRestore={onCancelRestore}
        onStartDryRun={onStartDryRun}
        onCancelDrill={onCancelDrill}
        onUnauthorized={onUnauthorized}
      />
    </div>
  );
};
