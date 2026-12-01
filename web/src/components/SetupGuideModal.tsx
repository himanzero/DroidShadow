import React, { useCallback, useEffect, useRef, useState } from 'react';
import QRCode from 'qrcode';
import { useI18n } from '../i18n';
import {
  connectADBWiFi,
  fetchADBMDNS,
  fetchPairedDevices,
  pairADBWiFi,
  restartADBServer,
  revokePairedDevice,
  startPairing,
  type ADBDeviceView,
  type ADBMDNSService,
  type PairedDevicesResponse,
  type PairingSession,
} from '../lib/api';
import { CloseIcon, RefreshIcon, ShieldVaultIcon, UsbIcon, WifiIcon } from './Icons';

export type GuideTab = 'coloros' | 'generic' | 'wifi' | 'mtls';

interface SetupGuideModalProps {
  open: boolean;
  onClose: () => void;
  adbAvailable: boolean;
  hasReadyDevice: boolean;
  hasUnauthDevice: boolean;
  connectedWifiDevices?: ADBDeviceView[];
  initialTab?: GuideTab;
  onDeviceConnected?: () => void;
}

const WIFI_ADB_COMMANDS = 'adb pair <IP>:<PAIR_PORT>\nadb connect <IP>:<CONNECT_PORT>';

export const SetupGuideModal: React.FC<SetupGuideModalProps> = ({
  open,
  onClose,
  adbAvailable,
  hasReadyDevice,
  hasUnauthDevice,
  connectedWifiDevices = [],
  initialTab = 'coloros',
  onDeviceConnected,
}) => {
  const { t } = useI18n();
  const dialogRef = useRef<HTMLDialogElement>(null);
  const copyTimerRef = useRef<number | null>(null);
  const mdnsInFlightRef = useRef(false);

  const [brand, setBrand] = useState<GuideTab>(initialTab);
  const [copiedWifi, setCopiedWifi] = useState(false);

  const [mdnsLoading, setMdnsLoading] = useState(false);
  const [mdnsServices, setMdnsServices] = useState<ADBMDNSService[]>([]);
  const [mdnsError, setMdnsError] = useState<string | null>(null);
  const [restartingADB, setRestartingADB] = useState(false);
  const [restartNotice, setRestartNotice] = useState<string | null>(null);

  const [pairAddr, setPairAddr] = useState('');
  const [pairCode, setPairCode] = useState('');
  const [pairing, setPairing] = useState(false);
  const [pairMessage, setPairMessage] = useState<string | null>(null);
  const [pairError, setPairError] = useState<string | null>(null);

  const [connectAddr, setConnectAddr] = useState('');
  const [connecting, setConnecting] = useState(false);
  const [connectMessage, setConnectMessage] = useState<string | null>(null);
  const [connectError, setConnectError] = useState<string | null>(null);

  const [pairedInfo, setPairedInfo] = useState<PairedDevicesResponse | null>(null);
  const [pairSession, setPairSession] = useState<PairingSession | null>(null);
  const [qrDataUrl, setQrDataUrl] = useState<string>('');
  const [mtlsLoading, setMtlsLoading] = useState(false);
  const [mtlsError, setMtlsError] = useState<string | null>(null);
  const [copiedUri, setCopiedUri] = useState(false);
  const [secondsLeft, setSecondsLeft] = useState<number>(0);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) {
      return;
    }
    if (open && !dialog.open) {
      setBrand(initialTab);
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open, initialTab]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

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
        setMdnsServices(resp.services ?? []);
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
    if (!open || brand !== 'wifi' || !adbAvailable) {
      return;
    }
    void scanMDNS(false);
    const pollId = window.setInterval(() => {
      void scanMDNS(true);
    }, 5000);
    return () => window.clearInterval(pollId);
  }, [open, brand, adbAvailable, scanMDNS]);

  const loadPairedAndMaybeGenerateQR = useCallback(async (forceNewQR: boolean) => {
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
  }, [pairSession]);

  useEffect(() => {
    if (!open || brand !== 'mtls') {
      return;
    }
    void loadPairedAndMaybeGenerateQR(false);
    const devPoll = window.setInterval(() => {
      fetchPairedDevices()
        .then((info) => setPairedInfo(info))
        .catch(() => {});
    }, 3000);
    return () => window.clearInterval(devPoll);
  }, [open, brand, loadPairedAndMaybeGenerateQR]);

  useEffect(() => {
    if (!open || brand !== 'mtls' || !pairSession) {
      return;
    }
    const updateCountdown = () => {
      const diff = Math.max(0, Math.floor((Date.parse(pairSession.expires_at) - Date.now()) / 1000));
      setSecondsLeft(diff);
    };
    updateCountdown();
    const timer = window.setInterval(updateCountdown, 1000);
    return () => window.clearInterval(timer);
  }, [open, brand, pairSession]);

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
    } catch (err) {
      setMtlsError(err instanceof Error ? err.message : String(err));
    }
  };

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

  const handleApplyMdnsService = (svc: ADBMDNSService) => {
    if (svc.role === 'pair') {
      setPairAddr(svc.address);
      setPairError(null);
      return;
    }
    setConnectAddr(svc.address);
    setConnectError(null);
  };

  const handlePairSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setPairError(null);
    setPairMessage(null);
    setPairing(true);
    try {
      const resp = await pairADBWiFi(pairAddr.trim(), pairCode.trim());
      setPairMessage(t('guide.wifiPairSuccess', { output: resp.output || 'OK' }));
      setPairCode('');
      if (!connectAddr.trim()) {
        const idx = pairAddr.trim().lastIndexOf(':');
        if (idx > 0) {
          setConnectAddr(pairAddr.trim().slice(0, idx + 1));
        }
      }
      void scanMDNS();
    } catch (err) {
      setPairError(err instanceof Error ? err.message : String(err));
    } finally {
      setPairing(false);
    }
  };

  const handleConnectSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setConnectError(null);
    setConnectMessage(null);
    setConnecting(true);
    try {
      const resp = await connectADBWiFi(connectAddr.trim());
      setConnectMessage(t('guide.wifiConnectSuccess', { output: resp.output || connectAddr.trim() }));
      onDeviceConnected?.();
    } catch (err) {
      setConnectError(err instanceof Error ? err.message : String(err));
    } finally {
      setConnecting(false);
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
            {brand === 'wifi' ? <WifiIcon size={16} /> : <UsbIcon size={16} />}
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
          <button
            type="button"
            role="tab"
            className="tab-btn"
            aria-selected={brand === 'wifi'}
            onClick={() => setBrand('wifi')}
          >
            <WifiIcon size={13} />
            <span>{t('guide.tabWifi')}</span>
          </button>
          <button
            type="button"
            role="tab"
            className="tab-btn"
            aria-selected={brand === 'mtls'}
            onClick={() => setBrand('mtls')}
          >
            <ShieldVaultIcon size={13} />
            <span>{t('guide.tabMtls')}</span>
          </button>
        </div>

        {brand === 'mtls' ? (
          <div className="guide-steps" role="tabpanel">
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
                      gap: 16,
                      flexWrap: 'wrap',
                      alignItems: 'center',
                      marginTop: 10,
                    }}
                  >
                    {qrDataUrl && (
                      <div
                        style={{
                          padding: 10,
                          background: '#ffffff',
                          borderRadius: 12,
                          border: '1px solid var(--border)',
                          display: 'inline-flex',
                          flexDirection: 'column',
                          alignItems: 'center',
                          gap: 6,
                        }}
                      >
                        <img
                          src={qrDataUrl}
                          alt="mTLS Pairing QR"
                          width={180}
                          height={180}
                          style={{ display: 'block', borderRadius: 6 }}
                        />
                        <span
                          className="font-mono-num"
                          style={{ fontSize: 11, color: '#475569' }}
                        >
                          {secondsLeft > 0
                            ? t('guide.mtls.expiresIn', { sec: secondsLeft })
                            : t('guide.mtls.expired')}
                        </span>
                      </div>
                    )}

                    <div style={{ flex: 1, minWidth: 220, display: 'flex', flexDirection: 'column', gap: 8 }}>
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
                      <div style={{ display: 'flex', gap: 8, marginTop: 4 }}>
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

            <div className="guide-step-card" style={{ flexDirection: 'column', alignItems: 'stretch' }}>
              <div style={{ fontSize: 13.5, fontWeight: 600, marginBottom: 8 }}>
                {t('guide.mtls.devicesTitle')}
              </div>
              {!pairedInfo || pairedInfo.devices.length === 0 ? (
                <div style={{ fontSize: 12.5, color: 'var(--fg-subtle)' }}>
                  {t('guide.mtls.devicesEmpty')}
                </div>
              ) : (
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
              )}
            </div>
          </div>
        ) : brand === 'wifi' ? (
          <div className="guide-steps" role="tabpanel">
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
                      if (isHostPort) {
                        return (
                          <button
                            key={dev.serial}
                            type="button"
                            className="wifi-chip-btn font-mono-num"
                            onClick={() => {
                              setConnectAddr(dev.serial);
                              setConnectError(null);
                            }}
                          >
                            <span className="tag-chip tag-chip-ok">
                              {t('guide.wifiMdnsConnectedBadge')}
                            </span>
                            <span>{text}</span>
                          </button>
                        );
                      }
                      return (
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
                    className="editorial-btn"
                    disabled={!adbAvailable || pairing || !pairAddr.trim() || !pairCode.trim()}
                  >
                    {pairing ? t('guide.wifiPairingBtn') : t('guide.wifiPairBtn')}
                  </button>
                </div>
                {pairMessage && <div className="alert-banner alert-ok">{pairMessage}</div>}
                {pairError && <div className="alert-banner alert-err">{pairError}</div>}
              </div>
            </form>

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
                {connectError && <div className="alert-banner alert-err">{connectError}</div>}
              </div>
            </form>
          </div>
        ) : (
          <>
            <div className="guide-steps" role="tabpanel">
              {steps.map((step) => (
                <div key={`${brand}-${step.num}`} className="guide-step-card">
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

                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <button
                    type="button"
                    className="file-action-btn"
                    onClick={() => void handleCopyWifiCommands()}
                  >
                    {copiedWifi ? t('guide.wifiCopied') : t('guide.wifiCopy')}
                  </button>
                  <button
                    type="button"
                    className="editorial-btn"
                    style={{ padding: '5px 11px', fontSize: 12 }}
                    onClick={() => setBrand('wifi')}
                  >
                    <WifiIcon size={13} />
                    <span>{t('guide.tabWifi')}</span>
                  </button>
                </div>
              </div>

              <p className="guide-step-desc">{t('guide.wifiDesc')}</p>

              <div className="guide-code-wrap">
                <pre className="guide-code-pre font-mono-num">{WIFI_ADB_COMMANDS}</pre>
              </div>
            </div>
          </>
        )}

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
