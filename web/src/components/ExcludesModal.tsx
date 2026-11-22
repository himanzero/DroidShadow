import React, { useEffect, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import { CloseIcon } from './Icons';

interface ExcludesModalProps {
  open: boolean;
  excludes: string[];
  defaultExcludes: string[];
  onChange: (next: string[]) => void;
  onClose: () => void;
}

const QUICK_SUGGESTIONS = ['Android/data', 'Android/obb', 'DCIM/Screenshots', 'Download/Temp'];
const LOOKS_LIKE_REGEX_RE = /(\^|\$|\.\*|\.\+|\\\.)/;

function normalizeExcludeInput(raw: string): string {
  return raw
    .trim()
    .replace(/\\/g, '/')
    .replace(/^\/+sdcard\//, '')
    .replace(/^\/+|\/+$/g, '');
}

export const ExcludesModal: React.FC<ExcludesModalProps> = ({
  open,
  excludes,
  defaultExcludes,
  onChange,
  onClose,
}) => {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const [input, setInput] = useState('');
  const [errorText, setErrorText] = useState('');
  const [syntaxOpen, setSyntaxOpen] = useState(false);

  const looksLikeRegex = LOOKS_LIKE_REGEX_RE.test(input.trim());

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    if (open && !dialog.open) {
      setInput('');
      setErrorText('');
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  const addPattern = (raw: string) => {
    const norm = normalizeExcludeInput(raw);
    if (!norm) {
      return;
    }
    if (norm.split('/').some((seg) => seg === '..')) {
      setErrorText(t('excludes.invalidPattern'));
      return;
    }
    setErrorText('');
    if (!excludes.includes(norm)) {
      onChange([...excludes, norm]);
    }
    setInput('');
  };

  const removePattern = (pat: string) => {
    onChange(excludes.filter((item) => item !== pat));
  };

  const availableSuggestions = QUICK_SUGGESTIONS.filter((s) => !excludes.includes(s));

  return (
    <dialog
      ref={dialogRef}
      className="ds-dialog ds-dialog-guide"
      aria-labelledby="excludes-modal-title"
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
          <div className="kicker">{t('excludes.kicker')}</div>
          <h3
            id="excludes-modal-title"
            className="font-serif-display"
            style={{ margin: '2px 0 0', fontSize: 20, lineHeight: 1.2 }}
          >
            {t('excludes.title')}
          </h3>
        </div>

        <button
          type="button"
          className="editorial-btn editorial-btn-icon"
          onClick={onClose}
          aria-label={t('excludes.close')}
        >
          <CloseIcon size={15} />
        </button>
      </div>

      <div className="dialog-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        <p className="vault-subtitle">{t('excludes.desc')}</p>

        <form
          style={{ display: 'flex', gap: 8 }}
          onSubmit={(e) => {
            e.preventDefault();
            addPattern(input);
          }}
        >
          <input
            type="text"
            className="input-field"
            value={input}
            onChange={(e) => {
              setInput(e.target.value);
              if (errorText) setErrorText('');
            }}
            placeholder={t('excludes.placeholder')}
            style={{ flex: 1 }}
          />
          <button type="submit" className="editorial-btn editorial-btn-primary">
            {t('excludes.addBtn')}
          </button>
        </form>

        {errorText && (
          <div className="alert-banner alert-err" style={{ marginTop: 0 }}>
            <span>{errorText}</span>
          </div>
        )}

        {looksLikeRegex && !errorText && (
          <div
            className="vault-wireless-interrupted"
            role="note"
            style={{ padding: '7px 10px', fontSize: 12 }}
          >
            <span>{t('excludes.regexWarn')}</span>
          </div>
        )}

        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <button
            type="button"
            className="file-action-btn"
            style={{ alignSelf: 'flex-start', fontSize: 11.5, padding: '3px 9px' }}
            aria-expanded={syntaxOpen}
            onClick={() => setSyntaxOpen((v) => !v)}
          >
            {syntaxOpen ? t('excludes.syntaxHide') : t('excludes.syntaxShow')}
          </button>
          {syntaxOpen && (
            <div
              style={{
                padding: '10px 12px',
                borderRadius: 10,
                border: '1px solid var(--hairline)',
                background: 'var(--surface-elevated)',
                fontSize: 12,
                color: 'var(--fg-muted)',
                display: 'grid',
                gap: 5,
              }}
            >
              <div>
                <code className="font-mono-num">Android/data</code> — {t('excludes.syntaxDir')}
              </div>
              <div>
                <code className="font-mono-num">*.tmp</code> — {t('excludes.syntaxStar')}
              </div>
              <div>
                <code className="font-mono-num">[Cc]ache</code> — {t('excludes.syntaxBracket')}
              </div>
              <div>
                <code className="font-mono-num">log_?.txt</code> — {t('excludes.syntaxQuestion')}
              </div>
              <div style={{ color: 'var(--fg-subtle)', fontSize: 11.5, marginTop: 2 }}>
                {t('excludes.syntaxNote')}
              </div>
            </div>
          )}
        </div>

        {availableSuggestions.length > 0 && (
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 12, color: 'var(--fg-muted)' }}>
              {t('excludes.quickAdd')}
            </span>
            {availableSuggestions.map((sug) => (
              <button
                key={sug}
                type="button"
                className="tag-chip tag-chip-btn font-mono-num"
                onClick={() => addPattern(sug)}
              >
                + {sug}
              </button>
            ))}
          </div>
        )}

        <div
          style={{
            display: 'flex',
            flexWrap: 'wrap',
            gap: 8,
            padding: 12,
            borderRadius: 12,
            border: '1px solid var(--hairline)',
            background: 'var(--surface-elevated)',
            minHeight: 56,
          }}
        >
          {excludes.length === 0 ? (
            <span style={{ fontSize: 12.5, color: 'var(--fg-muted)' }}>
              {t('excludes.empty')}
            </span>
          ) : (
            excludes.map((pat) => (
              <span
                key={pat}
                className="tag-chip font-mono-num"
                style={{ display: 'inline-flex', alignItems: 'center', gap: 6, paddingRight: 6 }}
              >
                <span>{pat}</span>
                <button
                  type="button"
                  onClick={() => removePattern(pat)}
                  aria-label={t('excludes.removeAria', { pattern: pat })}
                  style={{
                    border: 'none',
                    background: 'transparent',
                    color: 'var(--fg-muted)',
                    cursor: 'pointer',
                    padding: '0 2px',
                    fontSize: 13,
                    lineHeight: 1,
                  }}
                >
                  ×
                </button>
              </span>
            ))
          )}
        </div>

        <div
          className="guide-footer"
          style={{ justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}
        >
          <div style={{ display: 'flex', gap: 8 }}>
            <button
              type="button"
              className="file-action-btn"
              onClick={() => onChange([...defaultExcludes])}
            >
              {t('excludes.resetDefault')}
            </button>
            <button
              type="button"
              className="file-action-btn"
              disabled={excludes.length === 0}
              onClick={() => onChange([])}
            >
              {t('excludes.clearAll')}
            </button>
          </div>
          <button type="button" className="editorial-btn editorial-btn-primary" onClick={onClose}>
            {t('excludes.done')}
          </button>
        </div>
      </div>
    </dialog>
  );
};
