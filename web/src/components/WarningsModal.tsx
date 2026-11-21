import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import { CloseIcon, SearchIcon } from './Icons';

interface WarningsModalProps {
  open: boolean;
  warnings: string[];
  onClose: () => void;
}

export const WarningsModal: React.FC<WarningsModalProps> = ({ open, warnings, onClose }) => {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const copyTimerRef = useRef<number | null>(null);
  const [query, setQuery] = useState('');
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    if (open && !dialog.open) {
      setQuery('');
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  const filteredWarnings = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) {
      return warnings;
    }
    return warnings.filter((w) => w.toLowerCase().includes(q));
  }, [warnings, query]);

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
        <p className="vault-subtitle">
          {t('warnings.summary', { shown: filteredWarnings.length, total: warnings.length })}
        </p>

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

        <div className="guide-footer">
          <button type="button" className="editorial-btn editorial-btn-primary" onClick={onClose}>
            {t('warnings.done')}
          </button>
        </div>
      </div>
    </dialog>
  );
};
