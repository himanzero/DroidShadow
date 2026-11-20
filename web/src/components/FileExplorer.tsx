import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import {
  buildFileURL,
  fetchAuthenticatedBlobURL,
  fetchAuthenticatedText,
  getStoredToken,
  type FileEntry,
  type Snapshot,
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
} from './Icons';

interface FileExplorerProps {
  snapshot: Snapshot | null;
  onUnauthorized: () => void;
}

type FilterMode = 'all' | 'media' | 'docs';

interface FolderItem {
  name: string;
  fullPath: string;
  count: number;
}

const MAX_INLINE_TEXT_BYTES = 1024 * 1024;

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

export const FileExplorer: React.FC<FileExplorerProps> = ({ snapshot, onUnauthorized }) => {
  const { t, locale } = useI18n();
  const [currentDir, setCurrentDir] = useState('');
  const [search, setSearch] = useState('');
  const [filterMode, setFilterMode] = useState<FilterMode>('all');
  const [previewEntry, setPreviewEntry] = useState<FileEntry | null>(null);
  const [previewText, setPreviewText] = useState<string | null>(null);
  const [previewBlobURL, setPreviewBlobURL] = useState<string | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [copiedPath, setCopiedPath] = useState<string | null>(null);

  const dialogRef = useRef<HTMLDialogElement>(null);

  // Reset directory when switching snapshots.
  useEffect(() => {
    setCurrentDir('');
    setPreviewEntry(null);
  }, [snapshot?.id]);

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
      const filtered = allFiles.filter((f) => {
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
      });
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

    const folderList: FolderItem[] = Array.from(folderCounts.entries())
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([name, count]) => ({
        name,
        fullPath: prefix + name,
        count,
      }));

    return { folders: folderList, files: directFiles };
  }, [snapshot, currentDir, isFlatFilter, search, filterMode]);

  if (!snapshot) {
    return <p className="vault-subtitle">{t('files.emptySnapshot')}</p>;
  }

  const crumbs = currentDir ? currentDir.split('/') : [];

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

        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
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
        </div>
      </div>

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
        <div className="file-table-wrap">
          <table className="file-table">
            <thead>
              <tr>
                <th>{t('files.colName')}</th>
                <th>{t('files.colSize')}</th>
                <th>{t('files.colModified')}</th>
                <th>{t('files.colChunks')}</th>
                <th style={{ textAlign: 'right' }}>{t('files.colActions')}</th>
              </tr>
            </thead>
            <tbody>
              {folders.map((folder) => (
                <tr key={`dir:${folder.fullPath}`}>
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
                  <td />
                </tr>
              ))}
              {files.map((entry) => {
                const kind = classifyFileKind(entry.path);
                const displayName = isFlatFilter
                  ? entry.path
                  : entry.path.split('/').pop() || entry.path;
                const mtimeISO =
                  entry.mtime_ns > 0
                    ? new Date(Math.floor(entry.mtime_ns / 1_000_000)).toISOString()
                    : '';
                return (
                  <tr key={entry.path}>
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
    </div>
  );
};
