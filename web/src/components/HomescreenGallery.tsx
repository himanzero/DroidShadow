import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import {
  fetchHomescreenBlobUrl,
  UnauthorizedError,
  type HomescreenPage,
  type Snapshot,
} from '../lib/api';
import { formatDateTime } from '../lib/format';
import { CloseIcon, SmartphoneIcon } from './Icons';

interface HomescreenGalleryProps {
  snapshot: Snapshot | null;
  snapshots?: Snapshot[];
  onUnauthorized: () => void;
}

export const HomescreenGallery: React.FC<HomescreenGalleryProps> = ({
  snapshot,
  snapshots,
  onUnauthorized,
}) => {
  const { t, locale } = useI18n();
  const [collapsed, setCollapsed] = useState(false);
  const [urls, setUrls] = useState<Record<number, string>>({});
  const [activeIdx, setActiveIdx] = useState<number | null>(null);
  const dialogRef = useRef<HTMLDialogElement>(null);

  const resolved = useMemo(() => {
    if (!snapshot) {
      return null;
    }
    if (snapshot.homescreen_pages && snapshot.homescreen_pages.length > 0) {
      return {
        sourceSnapshot: snapshot,
        pages: snapshot.homescreen_pages,
        isFallback: false,
      };
    }
    if (!snapshots || snapshots.length === 0) {
      return null;
    }
    const fallback = snapshots.find(
      (s) =>
        s.id !== snapshot.id &&
        s.homescreen_pages &&
        s.homescreen_pages.length > 0 &&
        (s.device_id === snapshot.device_id ||
          (snapshot.device_model && s.device_model === snapshot.device_model)),
    );
    if (!fallback || !fallback.homescreen_pages) {
      return null;
    }
    return {
      sourceSnapshot: fallback,
      pages: fallback.homescreen_pages,
      isFallback: true,
    };
  }, [snapshot, snapshots]);

  const sourceId = resolved?.sourceSnapshot.id ?? '';
  const pages = resolved?.pages ?? [];
  const pagesKey = pages.map((p) => `${p.index}:${p.content_hash}`).join(',');

  useEffect(() => {
    setActiveIdx(null);
    if (!sourceId || pages.length === 0) {
      setUrls({});
      return;
    }
    const ac = new AbortController();
    const created: string[] = [];

    Promise.all(
      pages.map(async (page) => {
        try {
          const url = await fetchHomescreenBlobUrl(sourceId, page.index, ac.signal);
          created.push(url);
          return [page.index, url] as const;
        } catch (err) {
          if (err instanceof UnauthorizedError) {
            onUnauthorized();
          }
          return null;
        }
      }),
    ).then((entries) => {
      if (ac.signal.aborted) {
        for (const u of created) URL.revokeObjectURL(u);
        return;
      }
      const next: Record<number, string> = {};
      for (const item of entries) {
        if (item) {
          next[item[0]] = item[1];
        }
      }
      setUrls(next);
    });

    return () => {
      ac.abort();
      for (const u of created) {
        URL.revokeObjectURL(u);
      }
    };
  }, [sourceId, pagesKey]);

  useEffect(() => {
    const dlg = dialogRef.current;
    if (!dlg) return;
    if (activeIdx !== null) {
      if (!dlg.open) dlg.showModal();
    } else if (dlg.open) {
      dlg.close();
    }
  }, [activeIdx]);

  if (!resolved || pages.length === 0) {
    return null;
  }

  const labelForPage = (page: HomescreenPage) => {
    if (page.label === 'minus_one') {
      return t('structured.homescreenMinusOne');
    }
    if (page.label === 'home') {
      return t('structured.homescreenHome');
    }
    if (page.label.startsWith('page_')) {
      const n = page.label.slice('page_'.length);
      return t('structured.homescreenPageNum', { num: n });
    }
    return page.label;
  };

  const activePos = activeIdx !== null ? pages.findIndex((p) => p.index === activeIdx) : -1;
  const activePage = activePos >= 0 ? pages[activePos] : null;

  return (
    <div
      style={{
        marginBottom: 16,
        padding: '12px 14px',
        borderRadius: 12,
        border: '1px solid var(--hairline)',
        background: 'var(--surface-elevated)',
      }}
    >
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          gap: 10,
          flexWrap: 'wrap',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <SmartphoneIcon size={15} />
          <strong style={{ fontSize: 13.5 }}>{t('structured.homescreenTitle')}</strong>
          <span className="tag-chip font-mono-num">
            {t('structured.homescreenCount', { count: pages.length })}
          </span>
          {resolved.isFallback && (
            <span className="tag-chip">
              {t('structured.homescreenFallbackFrom', {
                date: formatDateTime(resolved.sourceSnapshot.created_at, locale),
              })}
            </span>
          )}
        </div>
        <button
          type="button"
          className="file-action-btn"
          onClick={() => setCollapsed((c) => !c)}
        >
          {collapsed ? t('structured.homescreenShow') : t('structured.homescreenHide')}
        </button>
      </div>

      {!collapsed && (
        <div
          style={{
            display: 'flex',
            gap: 12,
            overflowX: 'auto',
            paddingTop: 12,
            paddingBottom: 4,
          }}
        >
          {pages.map((page) => {
            const url = urls[page.index];
            return (
              <button
                key={page.index}
                type="button"
                onClick={() => setActiveIdx(page.index)}
                style={{
                  flex: '0 0 auto',
                  display: 'flex',
                  flexDirection: 'column',
                  alignItems: 'center',
                  gap: 6,
                  padding: 6,
                  borderRadius: 10,
                  border: '1px solid var(--hairline)',
                  background: 'var(--surface)',
                  cursor: 'pointer',
                  color: 'inherit',
                }}
              >
                <div
                  style={{
                    width: 88,
                    height: 164,
                    borderRadius: 7,
                    overflow: 'hidden',
                    background: 'var(--surface-muted, rgba(128,128,128,0.1))',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                  }}
                >
                  {url ? (
                    <img
                      src={url}
                      alt={labelForPage(page)}
                      style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                    />
                  ) : (
                    <span className="vault-subtitle" style={{ fontSize: 11 }}>
                      …
                    </span>
                  )}
                </div>
                <span style={{ fontSize: 11.5, color: 'var(--fg-muted)' }}>
                  {labelForPage(page)}
                </span>
              </button>
            );
          })}
        </div>
      )}

      <dialog
        ref={dialogRef}
        className="preview-dialog"
        onClose={() => setActiveIdx(null)}
        onKeyDown={(e) => {
          if (activePos < 0) return;
          if (e.key === 'ArrowLeft' && activePos > 0) {
            setActiveIdx(pages[activePos - 1].index);
          } else if (e.key === 'ArrowRight' && activePos < pages.length - 1) {
            setActiveIdx(pages[activePos + 1].index);
          }
        }}
      >
        {activePage && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12, maxWidth: '88vw' }}>
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                gap: 16,
              }}
            >
              <strong style={{ fontSize: 14 }}>
                {labelForPage(activePage)} ({activePos + 1}/{pages.length})
              </strong>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <button
                  type="button"
                  className="file-action-btn"
                  disabled={activePos <= 0}
                  onClick={() => activePos > 0 && setActiveIdx(pages[activePos - 1].index)}
                >
                  {t('structured.homescreenPrev')}
                </button>
                <button
                  type="button"
                  className="file-action-btn"
                  disabled={activePos >= pages.length - 1}
                  onClick={() =>
                    activePos < pages.length - 1 && setActiveIdx(pages[activePos + 1].index)
                  }
                >
                  {t('structured.homescreenNext')}
                </button>
                <button
                  type="button"
                  className="icon-btn"
                  aria-label={t('files.closePreview')}
                  onClick={() => setActiveIdx(null)}
                >
                  <CloseIcon size={16} />
                </button>
              </div>
            </div>
            {urls[activePage.index] && (
              <img
                src={urls[activePage.index]}
                alt={labelForPage(activePage)}
                style={{
                  maxHeight: '76vh',
                  maxWidth: '82vw',
                  objectFit: 'contain',
                  borderRadius: 10,
                  margin: '0 auto',
                }}
              />
            )}
          </div>
        )}
      </dialog>
    </div>
  );
};
