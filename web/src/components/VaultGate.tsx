import React, { useEffect, useState } from 'react';
import { useI18n } from '../i18n';
import {
  APIError,
  initVault,
  inspectVaultPath,
  removeRecentVault,
  unlockVault,
  type VaultStatus,
  UnauthorizedError,
} from '../lib/api';
import { EditorialCard } from './EditorialCard';
import { LockIcon, ShieldVaultIcon } from './Icons';
import { LiquidDot } from './LiquidDot';

interface VaultGateProps {
  vaultStatus: VaultStatus;
  onUnlocked: (next: VaultStatus) => void;
  onStatusUpdated: (next: VaultStatus) => void;
  onUnauthorized: () => void;
}

export const VaultGate: React.FC<VaultGateProps> = ({
  vaultStatus,
  onUnlocked,
  onStatusUpdated,
  onUnauthorized,
}) => {
  const { t } = useI18n();
  const [mode, setMode] = useState<'create' | 'unlock'>(
    vaultStatus.repo_exists ? 'unlock' : 'create',
  );
  const [repoPath, setRepoPath] = useState(
    vaultStatus.current_repo_path || vaultStatus.default_repo_path,
  );
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [pathIsRepo, setPathIsRepo] = useState<boolean>(vaultStatus.repo_exists);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  useEffect(() => {
    setMode(vaultStatus.repo_exists ? 'unlock' : 'create');
    setRepoPath(vaultStatus.current_repo_path || vaultStatus.default_repo_path);
    setPathIsRepo(vaultStatus.repo_exists);
  }, [vaultStatus.current_repo_path, vaultStatus.default_repo_path, vaultStatus.repo_exists]);

  // Debounced live inspection of the entered directory path.
  useEffect(() => {
    const trimmed = repoPath.trim();
    if (!trimmed) {
      return;
    }
    let cancelled = false;
    const timer = window.setTimeout(async () => {
      try {
        const res = await inspectVaultPath(trimmed);
        if (!cancelled) {
          setPathIsRepo(res.is_repo);
        }
      } catch (err) {
        if (!cancelled && err instanceof UnauthorizedError) {
          onUnauthorized();
        }
      }
    }, 280);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [repoPath, onUnauthorized]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg(null);

    if (!password) {
      setErrorMsg(t('vault.errPasswordRequired'));
      return;
    }
    if (mode === 'create' && password !== confirm) {
      setErrorMsg(t('vault.errPasswordMismatch'));
      return;
    }

    setSubmitting(true);
    try {
      const next =
        mode === 'create'
          ? await initVault(repoPath.trim(), password)
          : await unlockVault(repoPath.trim(), password);
      setPassword('');
      setConfirm('');
      onUnlocked(next);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      if (err instanceof APIError) {
        if (err.code === 'invalid_password') {
          setErrorMsg(t('vault.errInvalidPassword'));
        } else if (err.code === 'repo_not_found') {
          setErrorMsg(t('vault.errRepoNotFound'));
        } else if (err.code === 'repo_exists') {
          setErrorMsg(t('vault.errRepoExists'));
        } else {
          setErrorMsg(err.message);
        }
      } else {
        setErrorMsg(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div style={{ maxWidth: 660, width: '100%', margin: '18px auto 0' }}>
      <EditorialCard stagger={0}>
        <div
          style={{
            display: 'flex',
            alignItems: 'flex-start',
            justifyContent: 'space-between',
            gap: 16,
            marginBottom: 18,
          }}
        >
          <div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <span className="kicker">{t('vault.kicker')}</span>
              <span className="tag-chip">
                <LiquidDot tone={pathIsRepo ? 'protected' : 'active'} pulse />
                <span>
                  {pathIsRepo ? t('vault.pathStatusExisting') : t('vault.pathStatusNew')}
                </span>
              </span>
            </div>
            <h2 className="vault-headline font-serif-display" style={{ marginTop: 8 }}>
              {mode === 'create' ? t('vault.setupTitle') : t('vault.unlockTitle')}
            </h2>
            <p className="vault-subtitle">
              {mode === 'create' ? t('vault.setupSubtitle') : t('vault.unlockSubtitle')}
            </p>
          </div>

          <div className="vault-emblem-btn" style={{ cursor: 'default' }} aria-hidden="true">
            <ShieldVaultIcon size={32} />
          </div>
        </div>

        <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div>
            <label
              htmlFor="vault-repo-path"
              style={{ display: 'block', fontSize: 12, fontWeight: 600, marginBottom: 6 }}
            >
              {t('vault.repoPathLabel')}
            </label>
            <input
              id="vault-repo-path"
              type="text"
              className="input-field input-field-plain font-mono-num"
              value={repoPath}
              onChange={(e) => setRepoPath(e.target.value)}
              disabled={submitting}
            />
            <div style={{ fontSize: 11.5, color: 'var(--fg-subtle)', marginTop: 5 }}>
              {t('vault.repoPathHint')}
            </div>
          </div>

          {vaultStatus.recent_repos.length > 0 && (
            <div>
              <div style={{ fontSize: 11.5, color: 'var(--fg-subtle)', marginBottom: 6 }}>
                {t('vault.recentRepos')}
              </div>
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                {vaultStatus.recent_repos.map((rp) => {
                  const selected = repoPath === rp;
                  return (
                    <div
                      key={rp}
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        borderRadius: 'var(--radius-sm, 8px)',
                        border: `1px solid ${selected ? 'var(--accent)' : 'var(--border)'}`,
                        background: 'var(--surface-2, var(--surface))',
                        overflow: 'hidden',
                      }}
                    >
                      <button
                        type="button"
                        className="file-action-btn font-mono-num"
                        style={{
                          border: 'none',
                          borderRadius: 0,
                          color: selected ? 'var(--fg)' : undefined,
                        }}
                        onClick={() => {
                          setRepoPath(rp);
                          setMode('unlock');
                          setErrorMsg(null);
                        }}
                      >
                        {rp}
                      </button>
                      <button
                        type="button"
                        aria-label={`${t('vault.removeRecent')}: ${rp}`}
                        title={t('vault.removeRecent')}
                        className="file-action-btn"
                        style={{
                          border: 'none',
                          borderLeft: '1px solid var(--border)',
                          borderRadius: 0,
                          paddingInline: 7,
                          fontSize: 13,
                          lineHeight: 1,
                          opacity: 0.7,
                        }}
                        onClick={async () => {
                          try {
                            const next = await removeRecentVault(rp);
                            onStatusUpdated(next);
                            if (repoPath === rp) {
                              setRepoPath(next.current_repo_path || next.default_repo_path);
                              setMode(next.repo_exists ? 'unlock' : 'create');
                              setErrorMsg(null);
                            }
                          } catch (err) {
                            if (err instanceof UnauthorizedError) {
                              onUnauthorized();
                            } else if (err instanceof APIError) {
                              setErrorMsg(err.message);
                            }
                          }
                        }}
                      >
                        ×
                      </button>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          <div>
            <label
              htmlFor="vault-passphrase"
              style={{ display: 'block', fontSize: 12, fontWeight: 600, marginBottom: 6 }}
            >
              {t('vault.passphraseLabel')}
            </label>
            <input
              id="vault-passphrase"
              type="password"
              className="input-field input-field-plain"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder={t('vault.passphrasePlaceholder')}
              autoFocus
              disabled={submitting}
            />
          </div>

          {mode === 'create' && (
            <>
              <div>
                <label
                  htmlFor="vault-confirm-passphrase"
                  style={{ display: 'block', fontSize: 12, fontWeight: 600, marginBottom: 6 }}
                >
                  {t('vault.confirmLabel')}
                </label>
                <input
                  id="vault-confirm-passphrase"
                  type="password"
                  className="input-field input-field-plain"
                  value={confirm}
                  onChange={(e) => setConfirm(e.target.value)}
                  placeholder={t('vault.confirmPlaceholder')}
                  disabled={submitting}
                />
              </div>
              <div className="alert-banner alert-warn" style={{ fontSize: 12 }}>
                <span>{t('vault.passphraseWarning')}</span>
              </div>
            </>
          )}

          {errorMsg && <div className="alert-banner alert-err">{errorMsg}</div>}

          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 12,
              flexWrap: 'wrap',
              paddingTop: 8,
              borderTop: '1px solid var(--hairline)',
            }}
          >
            <button
              type="button"
              className="file-action-btn"
              disabled={submitting}
              onClick={() => {
                setMode((prev) => (prev === 'create' ? 'unlock' : 'create'));
                setErrorMsg(null);
              }}
            >
              {mode === 'create' ? t('vault.switchToUnlock') : t('vault.switchToCreate')}
            </button>

            <button
              type="submit"
              className="editorial-btn editorial-btn-primary"
              disabled={submitting}
            >
              <LockIcon size={14} />
              <span>
                {submitting
                  ? mode === 'create'
                    ? t('vault.creatingBtn')
                    : t('vault.unlockingBtn')
                  : mode === 'create'
                  ? t('vault.createBtn')
                  : t('vault.unlockBtn')}
              </span>
            </button>
          </div>
        </form>
      </EditorialCard>
    </div>
  );
};
