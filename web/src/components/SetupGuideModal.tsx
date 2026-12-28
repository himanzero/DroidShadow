import React, { useCallback, useEffect, useRef, useState } from 'react';
import QRCode from 'qrcode';
import { useI18n } from '../i18n';
import {
  APIError,
  connectADBWiFi,
  fetchADBMDNS,
  fetchPairedDevices,
  pairADBWiFi,
  restartADBServer,
  revokePairedDevice,
  startPairing,
  type ADBConnectErrorDetails,
  type ADBDeviceView,
  type ADBMDNSService,
  type PairedDevicesResponse,
  type PairingSession,
} from '../lib/api';
import type { ApkBannerState } from '../lib/useDeviceSyncState';
import {
  CheckIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  CloseIcon,
  QrCodeIcon,
  RefreshIcon,
  ShieldVaultIcon,
  SmartphoneIcon,
  SparklesIcon,
  UsbIcon,
  WifiIcon,
} from './Icons';
import { LiquidDot } from './LiquidDot';

export type GuideMode = 'choose' | 'usb' | 'wifi' | 'mtls';
type WizardStage = 'choose' | 'setup' | 'ready';
type ActiveConnectMode = 'usb' | 'wifi' | 'mtls';
type UsbBrand = 'coloros' | 'generic';

interface ConnectErrorState {
  message: string;
  code?: string;
  details?: ADBConnectErrorDetails;
}

function splitHostPort(addr: string): { host: string; port: string } {
  const trimmed = addr.trim();
  const idx = trimmed.lastIndexOf(':');
  if (idx <= 0) {
    return { host: trimmed, port: '' };
  }
  return { host: trimmed.slice(0, idx), port: trimmed.slice(idx + 1) };
}

interface SetupGuideModalProps {
  open: boolean;
  onClose: () => void;
  adbAvailable: boolean;
  hasReadyDevice: boolean;
  hasUnauthDevice: boolean;
  readyDevice?: ADBDeviceView | null;
  connectedWifiDevices?: ADBDeviceView[];
  initialMode?: GuideMode;
  companionApkMissing?: boolean;
  installingApk?: boolean;
  apkBanner?: ApkBannerState | null;
  onInstallCompanion?: (file?: File) => Promise<void>;
  onDeviceConnected?: () => void;
  onStartBackup?: () => void;
}

export const SetupGuideModal: React.FC<SetupGuideModalProps> = ({
  open,
  onClose,
  adbAvailable,
  hasReadyDevice,
  hasUnauthDevice,
  readyDevice = null,
  connectedWifiDevices = [],
  initialMode = 'choose',
  companionApkMissing = false,
  installingApk = false,
  apkBanner = null,
  onInstallCompanion,
  onDeviceConnected,
  onStartBackup,
}) => {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const apkFileInputRef = useRef<HTMLInputElement | null>(null);
  const pairAddrInputRef = useRef<HTMLInputElement | null>(null);
  const pairCodeInputRef = useRef<HTMLInputElement | null>(null);
  const mdnsInFlightRef = useRef(false);

  const [stage, setStage] = useState<WizardStage>('choose');
  const [mode, setMode] = useState<ActiveConnectMode>('mtls');
  const [usbBrand, setUsbBrand] = useState<UsbBrand>('coloros');
  const [usbStep, setUsbStep] = useState<number>(0);
  const [mtlsSubStep, setMtlsSubStep] = useState<'install' | 'qr'>('install');
  const [wifiSubStep, setWifiSubStep] = useState<'pair' | 'connect'>('pair');

  const hadReadyOnEnterRef = useRef(false);
  const initialPairedIdsRef = useRef<Set<string>>(new Set());
  const [newlyPairedName, setNewlyPairedName] = useState<string | null>(null);

  const [mdnsLoading, setMdnsLoading] = useState(false);
  const [mdnsServices, setMdnsServices] = useState<ADBMDNSService[]>([]);
  const [mdnsError, setMdnsError] = useState<string | null>(null);
  const [adbKeyChanged, setAdbKeyChanged] = useState(false);
  const [dismissedKeyBanner, setDismissedKeyBanner] = useState(false);
  const [restartingADB, setRestartingADB] = useState(false);
  const [restartNotice, setRestartNotice] = useState<string | null>(null);

  const [pairAddr, setPairAddr] = useState('');
  const [pairCode, setPairCode] = useState('');
  const [pairing, setPairing] = useState(false);
  const [pairMessage, setPairMessage] = useState<string | null>(null);
  const [pairError, setPairError] = useState<string | null>(null);
  const [pairChipHint, setPairChipHint] = useState<{ ip: string; connectPort: string } | null>(null);
  const [pendingAutoConnectAddr, setPendingAutoConnectAddr] = useState<string | null>(null);

  const [connectAddr, setConnectAddr] = useState('');
  const [connecting, setConnecting] = useState(false);
  const [connectMessage, setConnectMessage] = useState<string | null>(null);
  const [connectError, setConnectError] = useState<ConnectErrorState | null>(null);

  const [pairedInfo, setPairedInfo] = useState<PairedDevicesResponse | null>(null);
  const [pairSession, setPairSession] = useState<PairingSession | null>(null);
  const [qrDataUrl, setQrDataUrl] = useState<string>('');
  const [mtlsLoading, setMtlsLoading] = useState(false);
  const [mtlsError, setMtlsError] = useState<string | null>(null);
  const [copiedUri, setCopiedUri] = useState(false);
  const [secondsLeft, setSecondsLeft] = useState<number>(0);

  const enterSetupMode = useCallback(
    (nextMode: ActiveConnectMode) => {
      setMode(nextMode);
      setStage('setup');
      setNewlyPairedName(null);
      hadReadyOnEnterRef.current = hasReadyDevice;
      if (nextMode === 'usb') {
        setUsbStep(hasUnauthDevice ? 2 : 0);
      } else if (nextMode === 'mtls') {
        setMtlsSubStep('install');
        fetchPairedDevices()
          .then((info) => {
            setPairedInfo(info);
            initialPairedIdsRef.current = new Set(info.devices.map((d) => d.device_id));
          })
          .catch(() => {
            initialPairedIdsRef.current = new Set();
          });
      } else if (nextMode === 'wifi') {
        setWifiSubStep('pair');
      }
    },
    [hasReadyDevice, hasUnauthDevice],
  );

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    if (open && !dialog.open) {
      setPairError(null);
      setPairMessage(null);
      setPairChipHint(null);
      setPendingAutoConnectAddr(null);
      setConnectError(null);
      setConnectMessage(null);
      setRestartNotice(null);
      setMdnsError(null);
      setDismissedKeyBanner(false);
      setNewlyPairedName(null);
      if (initialMode === 'choose') {
        setStage('choose');
      } else {
        enterSetupMode(initialMode);
      }
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open, initialMode, enterSetupMode]);

  // Auto-advance USB/Wi-Fi setup when a newly authorized device comes online.
  useEffect(() => {
    if (!open || stage !== 'setup') {
      return;
    }
    if ((mode === 'usb' || mode === 'wifi') && hasReadyDevice && !hadReadyOnEnterRef.current) {
      setStage('ready');
    }
    if (mode === 'usb' && hasUnauthDevice && usbStep < 2) {
      setUsbStep(2);
    }
  }, [open, stage, mode, hasReadyDevice, hasUnauthDevice, usbStep]);

  const scanMDNS = useCallback(
    async (silent = false) => {
      if (!adbAvailable || mdnsInFlightRef.current) {
        return;
      }
      mdnsInFlightRef.current = true;
      if (!silent) {
        setMdnsLoading(true);
        setMdnsError(null);
      }
      try {
        const resp = await fetchADBMDNS();
        if (resp.error) {
          if (!silent) {
            setMdnsError(resp.error);
          }
        } else {
          setMdnsError(null);
        }
        const services = resp.services ?? [];
        setMdnsServices(services);
        setAdbKeyChanged(Boolean(resp.adb_key_changed));
        // If the user is waiting for a pairing port on a specific IP (e.g. "192.168.5.205:"),
        // auto-fill the freshly discovered _adb-tls-pairing._tcp endpoint without clobbering typed ports.
        const pairServices = services.filter((svc) => svc.role === 'pair');
        if (pairServices.length > 0) {
          let filledPair = false;
          setPairAddr((prev) => {
            const trimmed = prev.trim();
            if (!trimmed.endsWith(':')) {
              return prev;
            }
            const prefixHost = trimmed.slice(0, -1);
            const match = pairServices.find((svc) => splitHostPort(svc.address).host === prefixHost);
            if (match) {
              filledPair = true;
              return match.address;
            }
            return prev;
          });
          if (filledPair) {
            setPairChipHint(null);
            window.requestAnimationFrame(() => pairCodeInputRef.current?.focus());
          }
        }
      } catch (err) {
        if (!silent) {
          setMdnsError(err instanceof Error ? err.message : String(err));
        }
      } finally {
        mdnsInFlightRef.current = false;
        if (!silent) {
          setMdnsLoading(false);
        }
      }
    },
    [adbAvailable],
  );

  useEffect(() => {
    if (!open || stage !== 'setup' || mode !== 'wifi' || !adbAvailable) {
      return;
    }
    void scanMDNS(false);
    const pollId = window.setInterval(() => {
      void scanMDNS(true);
    }, 5000);
    return () => window.clearInterval(pollId);
  }, [open, stage, mode, adbAvailable, scanMDNS]);

  const loadPairedAndMaybeGenerateQR = useCallback(
    async (forceNewQR: boolean) => {
      setMtlsLoading(true);
      setMtlsError(null);
      try {
        const info = await fetchPairedDevices();
        setPairedInfo(info);
        if (info.enabled && (forceNewQR || !pairSession)) {
          const sess = await startPairing();
          setPairSession(sess);
          const dataUrl = await QRCode.toDataURL(sess.qr_payload, { width: 220, margin: 2 });
          setQrDataUrl(dataUrl);
        }
      } catch (err) {
        setMtlsError(err instanceof Error ? err.message : String(err));
      } finally {
        setMtlsLoading(false);
      }
    },
    [pairSession],
  );

  useEffect(() => {
    if (!open || stage !== 'setup' || mode !== 'mtls' || mtlsSubStep !== 'qr') {
      return;
    }
    void loadPairedAndMaybeGenerateQR(false);
    const devPoll = window.setInterval(() => {
      fetchPairedDevices()
        .then((info) => {
          setPairedInfo(info);
          const newlyAdded = info.devices.find(
            (d) => !initialPairedIdsRef.current.has(d.device_id),
          );
          if (newlyAdded) {
            setNewlyPairedName(newlyAdded.device_name?.trim() || newlyAdded.device_id);
            setStage('ready');
          }
        })
        .catch(() => {});
    }, 2500);
    return () => window.clearInterval(devPoll);
  }, [open, stage, mode, mtlsSubStep, loadPairedAndMaybeGenerateQR]);

  useEffect(() => {
    if (!open || stage !== 'setup' || mode !== 'mtls' || !pairSession) {
      return;
    }
    const updateCountdown = () => {
      const diff = Math.max(0, Math.floor((Date.parse(pairSession.expires_at) - Date.now()) / 1000));
      setSecondsLeft(diff);
    };
    updateCountdown();
    const timer = window.setInterval(updateCountdown, 1000);
    return () => window.clearInterval(timer);
  }, [open, stage, mode, pairSession]);

  const handleCopyPairingUri = async () => {
    if (!pairSession?.qr_payload) return;
    let copied = false;
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(pairSession.qr_payload);
        copied = true;
      } catch {
        copied = false;
      }
    }
    if (copied) {
      setCopiedUri(true);
      window.setTimeout(() => setCopiedUri(false), 1800);
    }
  };

  const handleRevokePaired = async (deviceId: string) => {
    try {
      await revokePairedDevice(deviceId);
      const info = await fetchPairedDevices();
      setPairedInfo(info);
      initialPairedIdsRef.current = new Set(info.devices.map((d) => d.device_id));
    } catch (err) {
      setMtlsError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleApplyMdnsService = (svc: ADBMDNSService) => {
    if (svc.role === 'pair') {
      setPairAddr(svc.address);
      setPairError(null);
      setPairChipHint(null);
      setWifiSubStep('pair');
      window.requestAnimationFrame(() => pairCodeInputRef.current?.focus());
      return;
    }
    setConnectAddr(svc.address);
    setConnectError(null);
    if (wifiSubStep === 'pair') {
      const colonIdx = svc.address.lastIndexOf(':');
      const ip = colonIdx > 0 ? svc.address.slice(0, colonIdx) : svc.address;
      const connectPort = colonIdx > 0 ? svc.address.slice(colonIdx + 1) : '';
      setPairAddr((prev) => (prev.startsWith(`${ip}:`) && prev.length > ip.length + 1 ? prev : `${ip}:`));
      setPairError(null);
      setPairChipHint({ ip, connectPort });
      window.requestAnimationFrame(() => pairAddrInputRef.current?.focus());
    }
  };

  const connectToAddress = useCallback(
    async (rawAddr: string) => {
      const target = rawAddr.trim();
      if (!target) {
        return;
      }
      setConnectAddr(target);
      setConnectError(null);
      setConnectMessage(null);
      setConnecting(true);
      try {
        const resp = await connectADBWiFi(target);
        setAdbKeyChanged(false);
        setPendingAutoConnectAddr(null);
        setConnectMessage(t('guide.wifiConnectSuccess', { output: resp.output || target }));
        onDeviceConnected?.();
        setStage('ready');
      } catch (err) {
        if (err instanceof APIError) {
          setConnectError({
            message: err.message,
            code: err.code,
            details: err.details as ADBConnectErrorDetails | undefined,
          });
        } else {
          setConnectError({
            message: err instanceof Error ? err.message : String(err),
          });
        }
      } finally {
        setConnecting(false);
      }
    },
    [onDeviceConnected, t],
  );

  const handleGoRepair = (failedAddr: string, discoveredPairAddr?: string) => {
    const cleanFailed = failedAddr.trim();
    const { host, port } = splitHostPort(cleanFailed);
    setPendingAutoConnectAddr(cleanFailed);
    setConnectAddr(cleanFailed);
    setConnectError(null);
    setConnectMessage(null);
    setPairError(null);
    setPairMessage(null);

    const livePair =
      discoveredPairAddr ||
      mdnsServices.find((svc) => svc.role === 'pair' && splitHostPort(svc.address).host === host)
        ?.address;

    if (livePair) {
      setPairAddr(livePair);
      setPairChipHint(null);
      setWifiSubStep('pair');
      window.requestAnimationFrame(() => pairCodeInputRef.current?.focus());
    } else {
      if (host) {
        setPairAddr((prev) =>
          prev.startsWith(`${host}:`) && prev.length > host.length + 1 ? prev : `${host}:`,
        );
        setPairChipHint({ ip: host, connectPort: port });
      }
      setWifiSubStep('pair');
      window.requestAnimationFrame(() => pairAddrInputRef.current?.focus());
    }
    void scanMDNS(true);
  };

  const handlePairSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setPairError(null);
    setPairMessage(null);
    setPairing(true);
    try {
      const resp = await pairADBWiFi(pairAddr.trim(), pairCode.trim());
      setAdbKeyChanged(false);
      setPairMessage(t('guide.wifiPairSuccess', { output: resp.output || 'OK' }));
      setPairCode('');
      setPairChipHint(null);
      const autoTarget = pendingAutoConnectAddr;
      if (autoTarget) {
        setPendingAutoConnectAddr(null);
        setWifiSubStep('connect');
        setConnectMessage(t('guide.wifiAutoReconnecting', { addr: autoTarget }));
        setPairing(false);
        await connectToAddress(autoTarget);
        return;
      }
      if (!connectAddr.trim()) {
        const idx = pairAddr.trim().lastIndexOf(':');
        if (idx > 0) {
          setConnectAddr(pairAddr.trim().slice(0, idx + 1));
        }
      }
      setWifiSubStep('connect');
      void scanMDNS();
    } catch (err) {
      setPairError(err instanceof Error ? err.message : String(err));
    } finally {
      setPairing(false);
    }
  };

  const handleConnectSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    await connectToAddress(connectAddr);
  };

  const usbSteps =
    usbBrand === 'coloros'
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

  const currentWizardIdx = stage === 'choose' ? 0 : stage === 'setup' ? 1 : 2;
  const wizardSteps = [
    { num: '01', label: t('wizard.stepChoose') },
    { num: '02', label: t('wizard.stepSetup') },
    { num: '03', label: t('wizard.stepReady') },
  ];

  const activeDeviceLabel =
    newlyPairedName ||
    readyDevice?.market_name ||
    readyDevice?.model ||
    readyDevice?.serial ||
    t('wizard.readyDefaultDevice');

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
            {stage === 'ready' ? (
              <SparklesIcon size={16} />
            ) : mode === 'wifi' ? (
              <WifiIcon size={16} />
            ) : mode === 'mtls' ? (
              <QrCodeIcon size={16} />
            ) : (
              <UsbIcon size={16} />
            )}
          </span>
          <div style={{ minWidth: 0 }}>
            <div className="kicker">{t('wizard.kicker')}</div>
            <h3
              id="setup-guide-title"
              className="font-serif-display"
              style={{ margin: '2px 0 0', fontSize: 20, lineHeight: 1.2 }}
            >
              {t('wizard.title')}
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

      <div className="dialog-body" style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        {/* 3-Step Liquid Wizard Progress Stepper */}
        <div className="wizard-stepper" aria-label={t('wizard.title')}>
          {wizardSteps.map((ws, idx) => {
            const done = idx < currentWizardIdx;
            const active = idx === currentWizardIdx;
            return (
              <React.Fragment key={ws.num}>
                <div
                  className="wizard-step-node"
                  data-state={done ? 'done' : active ? 'active' : 'upcoming'}
                >
                  <span className="wizard-step-badge font-mono-num">
                    {done ? <CheckIcon size={12} /> : ws.num}
                  </span>
                  <span className="wizard-step-text">{ws.label}</span>
                </div>
                {idx < wizardSteps.length - 1 && (
                  <div
                    className="wizard-step-connector"
                    data-filled={idx < currentWizardIdx ? 'true' : 'false'}
                    aria-hidden="true"
                  />
                )}
              </React.Fragment>
            );
          })}
        </div>

        {stage === 'choose' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <p className="vault-subtitle" style={{ fontSize: 13 }}>
              {t('wizard.chooseSubtitle')}
            </p>

            <div className="wizard-choice-grid">
              <button
                type="button"
                className="wizard-choice-card wizard-choice-card-featured"
                onClick={() => enterSetupMode('mtls')}
              >
                <div className="wizard-choice-head">
                  <span className="wizard-choice-icon">
                    <QrCodeIcon size={18} />
                  </span>
                  <span className="tag-chip tag-chip-accent">{t('wizard.choiceMtlsBadge')}</span>
                </div>
                <div className="wizard-choice-title">{t('wizard.choiceMtlsTitle')}</div>
                <p className="wizard-choice-desc">{t('wizard.choiceMtlsDesc')}</p>
                <span className="wizard-choice-cta">
                  <span>{t('wizard.choiceSelect')}</span>
                  <ChevronRightIcon size={13} />
                </span>
              </button>

              <button
                type="button"
                className="wizard-choice-card"
                onClick={() => enterSetupMode('usb')}
              >
                <div className="wizard-choice-head">
                  <span className="wizard-choice-icon">
                    <UsbIcon size={18} />
                  </span>
                  <span className="tag-chip">{t('wizard.choiceUsbBadge')}</span>
                </div>
                <div className="wizard-choice-title">{t('wizard.choiceUsbTitle')}</div>
                <p className="wizard-choice-desc">{t('wizard.choiceUsbDesc')}</p>
                <span className="wizard-choice-cta">
                  <span>{t('wizard.choiceSelect')}</span>
                  <ChevronRightIcon size={13} />
                </span>
              </button>

              <button
                type="button"
                className="wizard-choice-card"
                onClick={() => enterSetupMode('wifi')}
              >
                <div className="wizard-choice-head">
                  <span className="wizard-choice-icon">
                    <WifiIcon size={18} />
                  </span>
                  <span className="tag-chip">{t('wizard.choiceWifiBadge')}</span>
                </div>
                <div className="wizard-choice-title">{t('wizard.choiceWifiTitle')}</div>
                <p className="wizard-choice-desc">{t('wizard.choiceWifiDesc')}</p>
                <span className="wizard-choice-cta">
                  <span>{t('wizard.choiceSelect')}</span>
                  <ChevronRightIcon size={13} />
                </span>
              </button>
            </div>
          </div>
        )}

        {stage === 'setup' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
              <button
                type="button"
                className="file-action-btn"
                onClick={() => setStage('choose')}
              >
                <ChevronLeftIcon size={13} />
                <span>{t('wizard.backToChoose')}</span>
              </button>

              {mode === 'usb' && (
                <div className="guide-tabs" role="tablist" aria-label={t('wizard.choiceUsbTitle')}>
                  <button
                    type="button"
                    role="tab"
                    className="tab-btn"
                    aria-selected={usbBrand === 'coloros'}
                    onClick={() => setUsbBrand('coloros')}
                  >
                    {t('guide.tabColorOS')}
                  </button>
                  <button
                    type="button"
                    role="tab"
                    className="tab-btn"
                    aria-selected={usbBrand === 'generic'}
                    onClick={() => setUsbBrand('generic')}
                  >
                    {t('guide.tabGeneric')}
                  </button>
                </div>
              )}
            </div>

            {mode === 'usb' && (
              <>
                {!adbAvailable && (
                  <div className="alert-banner alert-err">{t('guide.statusAdbMissing')}</div>
                )}
                {adbAvailable && hasReadyDevice && (
                  <div className="alert-banner alert-ok">
                    <span>{t('guide.statusReady')}</span>
                    <button
                      type="button"
                      className="editorial-btn editorial-btn-primary"
                      style={{ padding: '5px 12px', fontSize: 12 }}
                      onClick={() => setStage('ready')}
                    >
                      {t('wizard.continueReady')}
                    </button>
                  </div>
                )}
                {adbAvailable && !hasReadyDevice && hasUnauthDevice && (
                  <div className="alert-banner alert-warn">{t('guide.statusUnauthorized')}</div>
                )}

                <div className="wizard-substep-pills">
                  {usbSteps.map((s, idx) => (
                    <button
                      key={s.num}
                      type="button"
                      className="wizard-substep-pill"
                      data-active={usbStep === idx ? 'true' : 'false'}
                      onClick={() => setUsbStep(idx)}
                    >
                      <span className="font-mono-num">{s.num}</span>
                      <span>{s.title}</span>
                    </button>
                  ))}
                </div>

                {(() => {
                  const active = usbSteps[usbStep] ?? usbSteps[0];
                  return (
                    <div className="guide-step-card wizard-focused-card">
                      <div className="guide-step-num font-mono-num" aria-hidden="true">
                        {active.num}
                      </div>
                      <div className="guide-step-content" style={{ flex: 1 }}>
                        <div className="guide-step-title">{active.title}</div>
                        <div className="guide-path-chip">{active.path}</div>
                        <p className="guide-step-desc">{active.desc}</p>
                        {usbStep === 2 && !hasReadyDevice && adbAvailable && (
                          <div className="wizard-waiting-pill">
                            <LiquidDot tone={hasUnauthDevice ? 'warning' : 'active'} pulse />
                            <span>
                              {hasUnauthDevice
                                ? t('wizard.usbWaitingAuth')
                                : t('wizard.usbWaitingCable')}
                            </span>
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })()}

                <div className="wizard-nav-row">
                  <button
                    type="button"
                    className="editorial-btn"
                    disabled={usbStep === 0}
                    onClick={() => setUsbStep((s) => Math.max(0, s - 1))}
                  >
                    <ChevronLeftIcon size={14} />
                    <span>{t('wizard.prevStep')}</span>
                  </button>
                  <div style={{ display: 'flex', gap: 8 }}>
                    {usbStep < usbSteps.length - 1 ? (
                      <button
                        type="button"
                        className="editorial-btn editorial-btn-primary"
                        onClick={() => setUsbStep((s) => Math.min(usbSteps.length - 1, s + 1))}
                      >
                        <span>{t('wizard.nextStep')}</span>
                        <ChevronRightIcon size={14} />
                      </button>
                    ) : (
                      <button
                        type="button"
                        className="editorial-btn"
                        onClick={() => onDeviceConnected?.()}
                      >
                        <RefreshIcon size={14} />
                        <span>{t('wizard.recheckDevice')}</span>
                      </button>
                    )}
                  </div>
                </div>
              </>
            )}

            {mode === 'mtls' && (
              <>
                <div className="wizard-substep-pills">
                  <button
                    type="button"
                    className="wizard-substep-pill"
                    data-active={mtlsSubStep === 'install' ? 'true' : 'false'}
                    onClick={() => setMtlsSubStep('install')}
                  >
                    <span className="font-mono-num">A</span>
                    <span>{t('wizard.mtlsStepInstallTitle')}</span>
                  </button>
                  <button
                    type="button"
                    className="wizard-substep-pill"
                    data-active={mtlsSubStep === 'qr' ? 'true' : 'false'}
                    onClick={() => setMtlsSubStep('qr')}
                  >
                    <span className="font-mono-num">B</span>
                    <span>{t('wizard.mtlsStepQrTitle')}</span>
                  </button>
                </div>

                {mtlsSubStep === 'install' ? (
                  <div className="guide-wifi-card" style={{ gap: 12 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                      <SmartphoneIcon size={16} />
                      <span style={{ fontSize: 14, fontWeight: 600 }}>
                        {t('wizard.mtlsInstallHeadline')}
                      </span>
                    </div>
                    <p className="guide-step-desc">{t('wizard.mtlsInstallDesc')}</p>

                    {apkBanner && (
                      <div className={`alert-banner ${apkBanner.ok ? 'alert-ok' : 'alert-err'}`}>
                        <span>{t(apkBanner.key, apkBanner.vars)}</span>
                      </div>
                    )}

                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
                      {readyDevice && onInstallCompanion && !companionApkMissing && (
                        <button
                          type="button"
                          className="editorial-btn"
                          disabled={installingApk}
                          onClick={() => void onInstallCompanion()}
                        >
                          <SmartphoneIcon size={14} />
                          <span>
                            {installingApk
                              ? t('stage.installingCompanionBtn')
                              : t('stage.installCompanionBtn')}
                          </span>
                        </button>
                      )}
                      {readyDevice && onInstallCompanion && companionApkMissing && (
                        <button
                          type="button"
                          className="editorial-btn"
                          disabled={installingApk}
                          onClick={() => apkFileInputRef.current?.click()}
                        >
                          <SmartphoneIcon size={14} />
                          <span>
                            {installingApk
                              ? t('stage.installingCompanionBtn')
                              : t('stage.installCompanionUploadBtn')}
                          </span>
                        </button>
                      )}
                      <a
                        className="editorial-btn"
                        href="https://github.com/himanzero/DroidShadow/releases/latest"
                        target="_blank"
                        rel="noopener noreferrer"
                        style={{ textDecoration: 'none' }}
                      >
                        <span>{t('stage.installCompanionDownloadBtn')}</span>
                      </a>
                      <input
                        ref={apkFileInputRef}
                        type="file"
                        accept=".apk"
                        style={{ display: 'none' }}
                        onChange={(e) => {
                          const file = e.target.files?.[0];
                          e.target.value = '';
                          if (file && onInstallCompanion) {
                            void onInstallCompanion(file);
                          }
                        }}
                      />
                    </div>

                    <div className="wizard-nav-row" style={{ paddingTop: 8, borderTop: '1px solid var(--hairline)' }}>
                      <span style={{ fontSize: 12, color: 'var(--fg-muted)' }}>
                        {t('wizard.mtlsAlreadyInstalledHint')}
                      </span>
                      <button
                        type="button"
                        className="editorial-btn editorial-btn-primary"
                        onClick={() => setMtlsSubStep('qr')}
                      >
                        <QrCodeIcon size={14} />
                        <span>{t('wizard.mtlsGoToQrBtn')}</span>
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="guide-steps">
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
                          <ShieldVaultIcon size={15} />
                          <span style={{ fontSize: 13.5, fontWeight: 600 }}>{t('guide.mtls.title')}</span>
                          <span className="tag-chip tag-chip-accent">{t('guide.mtls.badge')}</span>
                        </div>
                        <button
                          type="button"
                          className="file-action-btn"
                          disabled={mtlsLoading}
                          onClick={() => void loadPairedAndMaybeGenerateQR(true)}
                        >
                          <RefreshIcon size={12} />
                          <span>
                            {mtlsLoading
                              ? t('guide.mtls.generatingBtn')
                              : pairSession
                                ? t('guide.mtls.refreshBtn')
                                : t('guide.mtls.generateBtn')}
                          </span>
                        </button>
                      </div>
                      <p className="guide-step-desc">{t('guide.mtls.desc')}</p>

                      {mtlsError && <div className="alert-banner alert-err">{mtlsError}</div>}

                      {pairedInfo && !pairedInfo.enabled ? (
                        <div className="alert-banner alert-err">{t('guide.mtls.disabled')}</div>
                      ) : (
                        pairSession && (
                          <div
                            style={{
                              display: 'flex',
                              gap: 18,
                              flexWrap: 'wrap',
                              alignItems: 'center',
                              marginTop: 8,
                            }}
                          >
                            {qrDataUrl && (
                              <div className="wizard-qr-card">
                                <img
                                  src={qrDataUrl}
                                  alt="mTLS Pairing QR"
                                  width={196}
                                  height={196}
                                  style={{ display: 'block', borderRadius: 8 }}
                                />
                                <span
                                  className="font-mono-num"
                                  style={{ fontSize: 11.5, color: '#475569' }}
                                >
                                  {secondsLeft > 0
                                    ? t('guide.mtls.expiresIn', { sec: secondsLeft })
                                    : t('guide.mtls.expired')}
                                </span>
                              </div>
                            )}

                            <div style={{ flex: 1, minWidth: 220, display: 'flex', flexDirection: 'column', gap: 10 }}>
                              <div className="wizard-waiting-pill">
                                <LiquidDot tone="active" pulse />
                                <span>{t('wizard.mtlsWaitingScan')}</span>
                              </div>
                              <div>
                                <div style={{ fontSize: 11, color: 'var(--fg-subtle)' }}>
                                  {t('guide.mtls.serverUrlLabel')}
                                </div>
                                <div className="font-mono-num" style={{ fontSize: 12.5, fontWeight: 600 }}>
                                  {pairSession.server_url}
                                </div>
                              </div>
                              <div>
                                <div style={{ fontSize: 11, color: 'var(--fg-subtle)' }}>
                                  {t('guide.mtls.fingerprintLabel')}
                                </div>
                                <div
                                  className="font-mono-num"
                                  style={{ fontSize: 11, wordBreak: 'break-all', color: 'var(--fg-muted)' }}
                                >
                                  {pairSession.ca_fingerprint}
                                </div>
                              </div>
                              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                                <button
                                  type="button"
                                  className="file-action-btn"
                                  onClick={() => void handleCopyPairingUri()}
                                >
                                  {copiedUri ? t('guide.mtls.copiedUri') : t('guide.mtls.copyUri')}
                                </button>
                              </div>
                            </div>
                          </div>
                        )
                      )}
                    </div>

                    {pairedInfo && pairedInfo.devices.length > 0 && (
                      <div className="guide-step-card" style={{ flexDirection: 'column', alignItems: 'stretch' }}>
                        <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 6 }}>
                          {t('guide.mtls.devicesTitle')}
                        </div>
                        <div className="kv-list">
                          {pairedInfo.devices.map((dev) => (
                            <div key={dev.device_id} className="kv-row">
                              <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                                <span style={{ fontWeight: 600, fontSize: 13 }}>
                                  {dev.device_name || dev.device_id}
                                </span>
                                <span className="font-mono-num" style={{ fontSize: 11, color: 'var(--fg-muted)' }}>
                                  {dev.device_id} · {dev.fingerprint.slice(0, 16)}…
                                </span>
                              </div>
                              <button
                                type="button"
                                className="file-action-btn"
                                onClick={() => void handleRevokePaired(dev.device_id)}
                              >
                                {t('guide.mtls.revokeBtn')}
                              </button>
                            </div>
                          ))}
                        </div>
                      </div>
                    )}
                  </div>
                )}
              </>
            )}

            {mode === 'wifi' && (
              <>
                {!adbAvailable && (
                  <div className="alert-banner alert-err">{t('guide.statusAdbMissing')}</div>
                )}

                <div className="wizard-substep-pills">
                  <button
                    type="button"
                    className="wizard-substep-pill"
                    data-active={wifiSubStep === 'pair' ? 'true' : 'false'}
                    onClick={() => setWifiSubStep('pair')}
                  >
                    <span className="font-mono-num">01</span>
                    <span>{t('guide.wifiStep1Title')}</span>
                  </button>
                  <button
                    type="button"
                    className="wizard-substep-pill"
                    data-active={wifiSubStep === 'connect' ? 'true' : 'false'}
                    onClick={() => setWifiSubStep('connect')}
                  >
                    <span className="font-mono-num">02</span>
                    <span>{t('guide.wifiStep2Title')}</span>
                  </button>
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
                      <span style={{ fontSize: 13.5, fontWeight: 600 }}>{t('guide.wifiMdnsTitle')}</span>
                      <span className="tag-chip tag-chip-accent">{t('guide.wifiBadge')}</span>
                    </div>

                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <button
                        type="button"
                        className="file-action-btn"
                        disabled={!adbAvailable || restartingADB}
                        onClick={() => {
                          setRestartingADB(true);
                          setRestartNotice(null);
                          setMdnsError(null);
                          void restartADBServer()
                            .then(() => {
                              setRestartNotice(t('adbEnv.restartSucceeded'));
                              onDeviceConnected?.();
                              return scanMDNS(true);
                            })
                            .catch((err: unknown) => {
                              setMdnsError(err instanceof Error ? err.message : String(err));
                            })
                            .finally(() => {
                              setRestartingADB(false);
                            });
                        }}
                      >
                        <RefreshIcon size={12} />
                        <span>
                          {restartingADB ? t('adbEnv.restartingBtn') : t('adbEnv.restartBtn')}
                        </span>
                      </button>
                      <button
                        type="button"
                        className="file-action-btn"
                        disabled={!adbAvailable || mdnsLoading || restartingADB}
                        onClick={() => void scanMDNS(false)}
                      >
                        <RefreshIcon size={12} />
                        <span>
                          {mdnsLoading ? t('guide.wifiMdnsScanning') : t('guide.wifiMdnsScanBtn')}
                        </span>
                      </button>
                    </div>
                  </div>

                  <p className="guide-step-desc">{t('guide.wifiDesc')}</p>

                  {restartNotice && <div className="alert-banner alert-ok">{restartNotice}</div>}
                  {adbKeyChanged && !dismissedKeyBanner && (
                    <div className="wifi-diag-card wifi-diag-warn" role="status">
                      <div className="wifi-diag-header">
                        <div className="wifi-diag-title">{t('guide.wifiKeyChangedTitle')}</div>
                      </div>
                      <p className="wifi-diag-desc">{t('guide.wifiKeyChangedDesc')}</p>
                      <div className="wifi-diag-actions">
                        {wifiSubStep === 'connect' && (
                          <button
                            type="button"
                            className="editorial-btn editorial-btn-primary"
                            onClick={() => {
                              if (connectAddr.trim()) {
                                handleGoRepair(connectAddr.trim());
                              } else {
                                setWifiSubStep('pair');
                              }
                            }}
                          >
                            {t('guide.wifiKeyChangedAction')}
                          </button>
                        )}
                        <button
                          type="button"
                          className="file-action-btn"
                          onClick={() => setDismissedKeyBanner(true)}
                        >
                          {t('guide.wifiKeyChangedDismiss')}
                        </button>
                      </div>
                    </div>
                  )}
                  {mdnsError && <div className="alert-banner alert-warn">{mdnsError}</div>}

                  {mdnsServices.length > 0 ? (
                    <div className="wifi-mdns-chips">
                      {mdnsServices.map((svc) => (
                        <button
                          key={`${svc.role}-${svc.address}`}
                          type="button"
                          className="wifi-chip-btn font-mono-num"
                          onClick={() => handleApplyMdnsService(svc)}
                        >
                          <span
                            className={`tag-chip ${svc.role === 'pair' ? 'tag-chip-accent' : 'tag-chip-ok'}`}
                          >
                            {svc.role === 'pair'
                              ? t('guide.wifiMdnsRolePair')
                              : t('guide.wifiMdnsRoleConnect')}
                          </span>
                          <span>{svc.address}</span>
                        </button>
                      ))}
                    </div>
                  ) : connectedWifiDevices.length > 0 ? (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                      <p className="guide-step-desc">{t('guide.wifiMdnsConnectedHint')}</p>
                      <div className="wifi-mdns-chips">
                        {connectedWifiDevices.map((dev) => {
                          const label = dev.market_name || dev.model || dev.device;
                          const text = label ? `${label} · ${dev.serial}` : dev.serial;
                          const isHostPort = !dev.serial.includes('._tcp') && /:\d+$/.test(dev.serial);
                          return isHostPort ? (
                            <button
                              key={dev.serial}
                              type="button"
                              className="wifi-chip-btn font-mono-num"
                              onClick={() => {
                                setConnectAddr(dev.serial);
                                setConnectError(null);
                                setWifiSubStep('connect');
                              }}
                            >
                              <span className="tag-chip tag-chip-ok">
                                {t('guide.wifiMdnsConnectedBadge')}
                              </span>
                              <span>{text}</span>
                            </button>
                          ) : (
                            <div
                              key={dev.serial}
                              className="wifi-chip-btn font-mono-num"
                              style={{ cursor: 'default' }}
                            >
                              <span className="tag-chip tag-chip-ok">
                                {t('guide.wifiMdnsConnectedBadge')}
                              </span>
                              <span>{text}</span>
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  ) : (
                    !mdnsLoading && <p className="guide-step-desc">{t('guide.wifiMdnsEmpty')}</p>
                  )}
                </div>

                {wifiSubStep === 'pair' ? (
                  <form className="guide-step-card" onSubmit={(e) => void handlePairSubmit(e)}>
                    <div className="guide-step-num font-mono-num" aria-hidden="true">
                      01
                    </div>
                    <div className="guide-step-content" style={{ flex: 1 }}>
                      <div className="guide-step-title">{t('guide.wifiStep1Title')}</div>
                      <p className="guide-step-desc">{t('guide.wifiStep1Desc')}</p>
                      <div className="wifi-form-grid">
                        <label className="wifi-field-label">
                          <span>{t('guide.wifiPairAddrLabel')}</span>
                          <input
                            ref={pairAddrInputRef}
                            type="text"
                            className="input-field input-field-plain font-mono-num"
                            value={pairAddr}
                            onChange={(e) => setPairAddr(e.target.value)}
                            placeholder={t('guide.wifiPairAddrPlaceholder')}
                            disabled={!adbAvailable || pairing}
                            required
                          />
                        </label>
                        <label className="wifi-field-label">
                          <span>{t('guide.wifiCodeLabel')}</span>
                          <input
                            ref={pairCodeInputRef}
                            type="text"
                            className="input-field input-field-plain font-mono-num"
                            value={pairCode}
                            onChange={(e) => setPairCode(e.target.value)}
                            placeholder={t('guide.wifiCodePlaceholder')}
                            disabled={!adbAvailable || pairing}
                            required
                          />
                        </label>
                        <button
                          type="submit"
                          className="editorial-btn editorial-btn-primary"
                          disabled={!adbAvailable || pairing || !pairAddr.trim() || !pairCode.trim()}
                        >
                          {pairing ? t('guide.wifiPairingBtn') : t('guide.wifiPairBtn')}
                        </button>
                      </div>
                      {pendingAutoConnectAddr && (
                        <div className="alert-banner alert-ok" style={{ fontSize: 12 }}>
                          <span>
                            {t('guide.wifiPendingReconnectHint', { addr: pendingAutoConnectAddr })}
                          </span>
                        </div>
                      )}
                      {pairChipHint && (
                        <div className="alert-banner alert-ok" style={{ fontSize: 12 }}>
                          <span>
                            {t('wizard.wifiConnectChipPairHint', {
                              ip: pairChipHint.ip,
                              port: pairChipHint.connectPort || '—',
                            })}
                          </span>
                        </div>
                      )}
                      {pairMessage && <div className="alert-banner alert-ok">{pairMessage}</div>}
                      {pairError && <div className="alert-banner alert-err">{pairError}</div>}

                      <div className="wizard-nav-row" style={{ marginTop: 6 }}>
                        <span />
                        <button
                          type="button"
                          className="file-action-btn"
                          onClick={() => setWifiSubStep('connect')}
                        >
                          <span>{t('wizard.wifiSkipToConnect')}</span>
                          <ChevronRightIcon size={13} />
                        </button>
                      </div>
                    </div>
                  </form>
                ) : (
                  <form className="guide-step-card" onSubmit={(e) => void handleConnectSubmit(e)}>
                    <div className="guide-step-num font-mono-num" aria-hidden="true">
                      02
                    </div>
                    <div className="guide-step-content" style={{ flex: 1 }}>
                      <div className="guide-step-title">{t('guide.wifiStep2Title')}</div>
                      <p className="guide-step-desc">{t('guide.wifiStep2Desc')}</p>
                      <div className="wifi-form-grid wifi-form-grid-connect">
                        <label className="wifi-field-label">
                          <span>{t('guide.wifiConnectAddrLabel')}</span>
                          <input
                            type="text"
                            className="input-field input-field-plain font-mono-num"
                            value={connectAddr}
                            onChange={(e) => setConnectAddr(e.target.value)}
                            placeholder={t('guide.wifiConnectAddrPlaceholder')}
                            disabled={!adbAvailable || connecting}
                            required
                          />
                        </label>
                        <button
                          type="submit"
                          className="editorial-btn editorial-btn-primary"
                          disabled={!adbAvailable || connecting || !connectAddr.trim()}
                        >
                          <WifiIcon size={14} />
                          <span>
                            {connecting ? t('guide.wifiConnectingBtn') : t('guide.wifiConnectBtn')}
                          </span>
                        </button>
                      </div>
                      {connectMessage && <div className="alert-banner alert-ok">{connectMessage}</div>}
                      {connectError &&
                        (() => {
                          const failedAddr =
                            connectError.details?.address || connectAddr.trim() || '—';
                          const failedHost = splitHostPort(failedAddr).host;
                          const liveSuggestedAddr =
                            connectError.details?.suggested_address ||
                            (connectError.code === 'port_refused'
                              ? mdnsServices.find(
                                  (svc) =>
                                    svc.role === 'connect' &&
                                    splitHostPort(svc.address).host === failedHost &&
                                    svc.address !== failedAddr,
                                )?.address
                              : undefined);
                          const livePairingAddr =
                            connectError.details?.pairing_address ||
                            (connectError.code === 'pairing_required'
                              ? mdnsServices.find(
                                  (svc) =>
                                    svc.role === 'pair' &&
                                    splitHostPort(svc.address).host === failedHost,
                                )?.address
                              : undefined);

                          if (connectError.code === 'pairing_required') {
                            return (
                              <div className="wifi-diag-card wifi-diag-warn" role="alert">
                                <div className="wifi-diag-title">
                                  {t('guide.wifiErrPairingTitle')}
                                </div>
                                <p className="wifi-diag-desc">
                                  {t('guide.wifiErrPairingDesc', { addr: failedAddr })}
                                </p>
                                <div className="wifi-diag-actions">
                                  <button
                                    type="button"
                                    className="editorial-btn editorial-btn-primary"
                                    onClick={() => handleGoRepair(failedAddr, livePairingAddr)}
                                  >
                                    {t('guide.wifiErrPairingAction')}
                                  </button>
                                </div>
                                <p className="wifi-diag-hint">
                                  {t('guide.wifiErrPairingUsbHint')}
                                </p>
                                <details className="wifi-diag-details">
                                  <summary>{t('guide.wifiErrTechDetails')}</summary>
                                  <code className="wifi-diag-raw font-mono-num">
                                    {connectError.message}
                                  </code>
                                </details>
                              </div>
                            );
                          }

                          if (connectError.code === 'port_refused') {
                            return (
                              <div className="wifi-diag-card wifi-diag-warn" role="alert">
                                {liveSuggestedAddr ? (
                                  <>
                                    <div className="wifi-diag-title">
                                      {t('guide.wifiErrPortChangedTitle')}
                                    </div>
                                    <p className="wifi-diag-desc">
                                      {t('guide.wifiErrPortChangedDesc', {
                                        suggested: liveSuggestedAddr,
                                      })}
                                    </p>
                                    <div className="wifi-diag-actions">
                                      <button
                                        type="button"
                                        className="editorial-btn editorial-btn-primary"
                                        disabled={connecting}
                                        onClick={() => void connectToAddress(liveSuggestedAddr)}
                                      >
                                        {t('guide.wifiErrPortChangedAction', {
                                          suggested: liveSuggestedAddr,
                                        })}
                                      </button>
                                    </div>
                                  </>
                                ) : (
                                  <>
                                    <div className="wifi-diag-title">
                                      {t('guide.wifiErrPortRefusedTitle')}
                                    </div>
                                    <p className="wifi-diag-desc">
                                      {t('guide.wifiErrPortRefusedDesc', { addr: failedAddr })}
                                    </p>
                                    <ol className="wifi-diag-steps">
                                      <li>{t('guide.wifiErrPortStep1')}</li>
                                      <li>{t('guide.wifiErrPortStep2')}</li>
                                      <li>{t('guide.wifiErrPortStep3')}</li>
                                    </ol>
                                    <div className="wifi-diag-actions">
                                      <button
                                        type="button"
                                        className="file-action-btn"
                                        disabled={!adbAvailable || mdnsLoading}
                                        onClick={() => void scanMDNS(false)}
                                      >
                                        <RefreshIcon size={12} />
                                        <span>
                                          {mdnsLoading
                                            ? t('guide.wifiMdnsScanning')
                                            : t('guide.wifiMdnsScanBtn')}
                                        </span>
                                      </button>
                                    </div>
                                  </>
                                )}
                                <details className="wifi-diag-details">
                                  <summary>{t('guide.wifiErrTechDetails')}</summary>
                                  <code className="wifi-diag-raw font-mono-num">
                                    {connectError.message}
                                  </code>
                                </details>
                              </div>
                            );
                          }

                          if (connectError.code === 'network_unreachable') {
                            return (
                              <div className="wifi-diag-card wifi-diag-err" role="alert">
                                <div className="wifi-diag-title">
                                  {t('guide.wifiErrNetworkTitle')}
                                </div>
                                <p className="wifi-diag-desc">
                                  {t('guide.wifiErrNetworkDesc', { addr: failedAddr })}
                                </p>
                                <ul className="wifi-diag-list">
                                  <li>{t('guide.wifiErrNetworkItem1')}</li>
                                  <li>{t('guide.wifiErrNetworkItem2')}</li>
                                  <li>{t('guide.wifiErrNetworkItem3')}</li>
                                </ul>
                                <div className="wifi-diag-actions">
                                  <button
                                    type="button"
                                    className="file-action-btn"
                                    disabled={!adbAvailable || mdnsLoading}
                                    onClick={() => void scanMDNS(false)}
                                  >
                                    <RefreshIcon size={12} />
                                    <span>
                                      {mdnsLoading
                                        ? t('guide.wifiMdnsScanning')
                                        : t('guide.wifiMdnsScanBtn')}
                                    </span>
                                  </button>
                                </div>
                                <details className="wifi-diag-details">
                                  <summary>{t('guide.wifiErrTechDetails')}</summary>
                                  <code className="wifi-diag-raw font-mono-num">
                                    {connectError.message}
                                  </code>
                                </details>
                              </div>
                            );
                          }

                          return <div className="alert-banner alert-err">{connectError.message}</div>;
                        })()}

                      <div className="wizard-nav-row" style={{ marginTop: 6 }}>
                        <button
                          type="button"
                          className="file-action-btn"
                          onClick={() => setWifiSubStep('pair')}
                        >
                          <ChevronLeftIcon size={13} />
                          <span>{t('wizard.wifiBackToPair')}</span>
                        </button>
                      </div>
                    </div>
                  </form>
                )}
              </>
            )}
          </div>
        )}

        {stage === 'ready' && (
          <div className="wizard-celebration">
            <div className="wizard-celebration-badge" aria-hidden="true">
              <span className="wizard-celebration-halo" />
              <CheckIcon size={28} />
            </div>
            <div className="tag-chip tag-chip-ok">
              <LiquidDot tone="protected" pulse />
              <span>{t('wizard.readyBadge')}</span>
            </div>
            <h4 className="font-serif-display" style={{ margin: 0, fontSize: 24 }}>
              {t('wizard.readyTitle', { device: activeDeviceLabel })}
            </h4>
            <p className="vault-subtitle" style={{ maxWidth: 420, textAlign: 'center' }}>
              {mode === 'mtls' ? t('wizard.readyMtlsDesc') : t('wizard.readyAdbDesc')}
            </p>
            <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', justifyContent: 'center', marginTop: 6 }}>
              {mode !== 'mtls' && onStartBackup && (
                <button
                  type="button"
                  className="editorial-btn editorial-btn-primary"
                  onClick={() => {
                    onClose();
                    onStartBackup();
                  }}
                >
                  <SparklesIcon size={15} />
                  <span>{t('wizard.readyStartBackupBtn')}</span>
                </button>
              )}
              <button
                type="button"
                className={`editorial-btn${mode === 'mtls' ? ' editorial-btn-primary' : ''}`}
                onClick={onClose}
              >
                {t('wizard.readyDoneBtn')}
              </button>
            </div>
          </div>
        )}
      </div>
    </dialog>
  );
};
