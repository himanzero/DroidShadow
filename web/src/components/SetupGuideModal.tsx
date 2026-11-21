import React, { useEffect, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import { CloseIcon, UsbIcon, WifiIcon } from './Icons';

interface SetupGuideModalProps {
  open: boolean;
  onClose: () => void;
  adbAvailable: boolean;
  hasReadyDevice: boolean;
  hasUnauthDevice: boolean;
}

type GuideBrand = 'coloros' | 'generic';

const WIFI_ADB_COMMANDS = 'adb pair <IP>:<PAIR_PORT>\nadb connect <IP>:<CONNECT_PORT>';

export const SetupGuideModal: React.FC<SetupGuideModalProps> = ({
  open,
  onClose,
  adbAvailable,
  hasReadyDevice,
  hasUnauthDevice,
}) => {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const copyTimerRef = useRef<number | null>(null);
  const [brand, setBrand] = useState<GuideBrand>('coloros');
  const [copiedWifi, setCopiedWifi] = useState(false);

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

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  const handleCopyWifiCommands = async () => {
    let copied = false;
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(WIFI_ADB_COMMANDS);
        copied = true;
      } catch {
        copied = false;
      }
    }
    if (!copied) {
      try {
        const area = document.createElement('textarea');
        area.value = WIFI_ADB_COMMANDS;
        area.setAttribute('readonly', 'true');
        area.style.position = 'fixed';
        area.style.opacity = '0';
        document.body.appendChild(area);
        area.select();
        copied = document.execCommand('copy');
        document.body.removeChild(area);
      } catch {
        copied = false;
      }
    }
    if (copied) {
      setCopiedWifi(true);
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
      copyTimerRef.current = window.setTimeout(() => {
        setCopiedWifi(false);
        copyTimerRef.current = null;
      }, 1800);
    }
  };

  const steps =
    brand === 'coloros'
      ? [
          {
            num: '01',
            title: t('guide.coloros.step1Title'),
            path: t('guide.coloros.step1Path'),
            desc: t('guide.coloros.step1Desc'),
          },
          {
            num: '02',
            title: t('guide.coloros.step2Title'),
            path: t('guide.coloros.step2Path'),
            desc: t('guide.coloros.step2Desc'),
          },
          {
            num: '03',
            title: t('guide.coloros.step3Title'),
            path: t('guide.coloros.step3Path'),
            desc: t('guide.coloros.step3Desc'),
          },
        ]
      : [
          {
            num: '01',
            title: t('guide.generic.step1Title'),
            path: t('guide.generic.step1Path'),
            desc: t('guide.generic.step1Desc'),
          },
          {
            num: '02',
            title: t('guide.generic.step2Title'),
            path: t('guide.generic.step2Path'),
            desc: t('guide.generic.step2Desc'),
          },
          {
            num: '03',
            title: t('guide.generic.step3Title'),
            path: t('guide.generic.step3Path'),
            desc: t('guide.generic.step3Desc'),
          },
        ];

  let statusBanner: React.ReactNode = null;
  if (!adbAvailable) {
    statusBanner = <div className="alert-banner alert-err">{t('guide.statusAdbMissing')}</div>;
  } else if (hasReadyDevice) {
    statusBanner = <div className="alert-banner alert-ok">{t('guide.statusReady')}</div>;
  } else if (hasUnauthDevice) {
    statusBanner = <div className="alert-banner alert-warn">{t('guide.statusUnauthorized')}</div>;
  }

  return (
    <dialog
      ref={dialogRef}
      className="ds-dialog ds-dialog-guide"
      aria-labelledby="setup-guide-title"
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
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
          <span className="guide-head-icon" aria-hidden="true">
            <UsbIcon size={16} />
          </span>
          <div style={{ minWidth: 0 }}>
            <div className="kicker">{t('guide.kicker')}</div>
            <h3
              id="setup-guide-title"
              className="font-serif-display"
              style={{ margin: '2px 0 0', fontSize: 20, lineHeight: 1.2 }}
            >
              {t('guide.title')}
            </h3>
          </div>
        </div>

        <button
          type="button"
          className="editorial-btn editorial-btn-icon"
          onClick={onClose}
          aria-label={t('guide.close')}
        >
          <CloseIcon size={15} />
        </button>
      </div>

      <div className="dialog-body" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        {statusBanner}

        <div className="guide-tabs" role="tablist" aria-label={t('guide.title')}>
          <button
            type="button"
            role="tab"
            className="tab-btn"
            aria-selected={brand === 'coloros'}
            onClick={() => setBrand('coloros')}
          >
            {t('guide.tabColorOS')}
          </button>
          <button
            type="button"
            role="tab"
            className="tab-btn"
            aria-selected={brand === 'generic'}
            onClick={() => setBrand('generic')}
          >
            {t('guide.tabGeneric')}
          </button>
        </div>

        <div className="guide-steps" role="tabpanel">
          {steps.map((step) => (
            <div key={step.num} className="guide-step-card">
              <div className="guide-step-num font-mono-num" aria-hidden="true">
                {step.num}
              </div>
              <div className="guide-step-content">
                <div className="guide-step-title">{step.title}</div>
                <div className="guide-path-chip">{step.path}</div>
                <p className="guide-step-desc">{step.desc}</p>
              </div>
            </div>
          ))}
        </div>

        <div className="guide-wifi-card">
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 10,
              flexWrap: 'wrap',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <WifiIcon size={15} />
              <span style={{ fontSize: 13.5, fontWeight: 600 }}>{t('guide.wifiTitle')}</span>
              <span className="tag-chip tag-chip-accent">{t('guide.wifiBadge')}</span>
            </div>

            <button
              type="button"
              className="file-action-btn"
              onClick={() => void handleCopyWifiCommands()}
            >
              {copiedWifi ? t('guide.wifiCopied') : t('guide.wifiCopy')}
            </button>
          </div>

          <p className="guide-step-desc">{t('guide.wifiDesc')}</p>

          <div className="guide-code-wrap">
            <pre className="guide-code-pre font-mono-num">{WIFI_ADB_COMMANDS}</pre>
          </div>
        </div>

        <div className="guide-footer">
          <button
            type="button"
            className="editorial-btn editorial-btn-primary"
            onClick={onClose}
          >
            {t('guide.done')}
          </button>
        </div>
      </div>
    </dialog>
  );
};
