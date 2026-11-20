import React, { useEffect, useRef, useState } from 'react';
import { useI18n } from '../i18n';

interface TokenModalProps {
  open: boolean;
  errorInvalid: boolean;
  onSubmit: (token: string) => void;
}

export const TokenModal: React.FC<TokenModalProps> = ({ open, errorInvalid, onSubmit }) => {
  const { t } = useI18n();
  const [value, setValue] = useState('');
  const dialogRef = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    if (open && !dialog.open) {
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  return (
    <dialog
      ref={dialogRef}
      className="ds-dialog"
      style={{ maxWidth: 460 }}
      onCancel={(e) => e.preventDefault()}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          onSubmit(value.trim());
        }}
      >
        <div className="dialog-head">
          <h3 className="font-serif-display" style={{ margin: 0, fontSize: 20 }}>
            {t('auth.title')}
          </h3>
        </div>
        <div className="dialog-body" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <p className="vault-subtitle">{t('auth.desc')}</p>
          {errorInvalid && <div className="alert-banner alert-err">{t('auth.invalid')}</div>}
          <input
            type="password"
            className="input-field input-field-plain"
            value={value}
            onChange={(e) => setValue(e.target.value)}
            placeholder={t('auth.placeholder')}
            autoFocus
          />
          <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
            <button type="submit" className="editorial-btn editorial-btn-primary">
              {t('auth.submit')}
            </button>
          </div>
        </div>
      </form>
    </dialog>
  );
};
