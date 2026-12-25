import React, { useCallback, useEffect, useState } from 'react';
import { useI18n } from '../i18n';
import {
  type AgentConfigResponse,
  type AgentPolicy,
  type SensitiveDatasetKind,
  UnauthorizedError,
  getAgentConfig,
  updateAgentPolicy,
} from '../lib/api';
import { DopamineSwitch } from './DopamineSwitch';
import { EditorialCard } from './EditorialCard';
import { CheckIcon, LockIcon, SparklesIcon } from './Icons';

interface AgentAccessCardProps {
  onUnauthorized: () => void;
}

const KIND_I18N_KEY = {
  contacts: 'agent.kindContacts',
  sms: 'agent.kindSms',
  call_logs: 'agent.kindCallLogs',
  calendar: 'agent.kindCalendar',
} as const;

export const AgentAccessCard: React.FC<AgentAccessCardProps> = ({ onUnauthorized }) => {
  const { t } = useI18n();
  const [config, setConfig] = useState<AgentConfigResponse | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [snippetTab, setSnippetTab] = useState<'http' | 'stdio' | 'cli'>('http');
  const [copied, setCopied] = useState(false);

  const loadConfig = useCallback(async () => {
    try {
      const data = await getAgentConfig();
      setConfig(data);
      setError(null);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [onUnauthorized]);

  useEffect(() => {
    void loadConfig();
  }, [loadConfig]);

  const applyPolicy = useCallback(
    async (next: AgentPolicy) => {
      if (!config) return;
      const prev = config.policy;
      setConfig({ ...config, policy: next });
      setSaving(true);
      setError(null);
      try {
        const res = await updateAgentPolicy(next);
        setConfig((curr) => (curr ? { ...curr, policy: res.policy } : curr));
      } catch (err) {
        if (err instanceof UnauthorizedError) {
          onUnauthorized();
          return;
        }
        setConfig((curr) => (curr ? { ...curr, policy: prev } : curr));
        setError(err instanceof Error ? err.message : String(err));
      } finally {
        setSaving(false);
      }
    },
    [config, onUnauthorized],
  );

  const policy = config?.policy;
  const allowedKinds: SensitiveDatasetKind[] = config?.allowed_sensitive_kinds ?? [
    'contacts',
    'sms',
    'call_logs',
    'calendar',
  ];

  const handleToggleEnabled = (checked: boolean) => {
    if (!policy) return;
    void applyPolicy({
      ...policy,
      enabled: checked,
      allow_operations: checked ? policy.allow_operations : false,
      allow_sensitive_read: checked ? policy.allow_sensitive_read : false,
    });
  };

  const handleToggleOperations = (checked: boolean) => {
    if (!policy) return;
    void applyPolicy({ ...policy, enabled: true, allow_operations: checked });
  };

  const handleToggleSensitive = (checked: boolean) => {
    if (!policy) return;
    const nextKinds =
      checked && policy.sensitive_kinds.length === 0
        ? (['contacts'] as SensitiveDatasetKind[])
        : policy.sensitive_kinds;
    void applyPolicy({
      ...policy,
      enabled: true,
      allow_sensitive_read: checked,
      sensitive_kinds: nextKinds,
    });
  };

  const handleToggleKind = (kind: SensitiveDatasetKind) => {
    if (!policy || !policy.enabled || !policy.allow_sensitive_read) return;
    const exists = policy.sensitive_kinds.includes(kind);
    const nextKinds = exists
      ? policy.sensitive_kinds.filter((k) => k !== kind)
      : [...policy.sensitive_kinds, kind];
    void applyPolicy({ ...policy, sensitive_kinds: nextKinds });
  };

  const activeSnippet =
    snippetTab === 'http'
      ? (config?.mcp_http_json ?? '')
      : snippetTab === 'stdio'
        ? (config?.mcp_json ?? '')
        : (config?.claude_http_cli_command ?? config?.claude_cli_command ?? '');

  const handleCopySnippet = async () => {
    if (!activeSnippet) return;
    try {
      await navigator.clipboard.writeText(activeSnippet);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      // Fallback ignored if clipboard API is unavailable.
    }
  };

  return (
    <EditorialCard stagger={1} tilt={false}>
      <div className="settings-card-head">
        <div>
          <span className="kicker">{t('agent.kicker')}</span>
          <h3 className="font-serif-display" style={{ margin: '3px 0 0', fontSize: 19 }}>
            {t('agent.title')}
          </h3>
        </div>
        <SparklesIcon size={17} />
      </div>

      <p style={{ fontSize: 12.5, color: 'var(--fg-muted)', margin: '0 0 14px', lineHeight: 1.5 }}>
        {t('agent.subtitle')}
      </p>

      {error && (
        <div className="alert-banner alert-err" style={{ marginBottom: 12 }}>
          <span>{error}</span>
        </div>
      )}

      {policy && (
        <div className="settings-rows">
          <div className="settings-row">
            <DopamineSwitch
              checked={policy.enabled}
              disabled={saving}
              onChange={handleToggleEnabled}
              label={t('agent.tier0Label')}
              hint={t('agent.tier0Hint')}
            />
          </div>

          <div className="settings-row">
            <DopamineSwitch
              checked={policy.allow_operations}
              disabled={saving || !policy.enabled}
              onChange={handleToggleOperations}
              label={t('agent.tier1Label')}
              hint={t('agent.tier1Hint')}
            />
          </div>

          <div className="settings-row">
            <DopamineSwitch
              checked={policy.allow_sensitive_read}
              disabled={saving || !policy.enabled}
              onChange={handleToggleSensitive}
              label={t('agent.tier2Label')}
              hint={t('agent.tier2Hint')}
            />

            {policy.enabled && policy.allow_sensitive_read && (
              <div style={{ marginTop: 10, display: 'flex', flexDirection: 'column', gap: 8 }}>
                <div className="alert-banner" style={{ margin: 0, fontSize: 12 }}>
                  <span>{t('agent.tier2Warning')}</span>
                </div>
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                  {allowedKinds.map((kind) => {
                    const active = policy.sensitive_kinds.includes(kind);
                    return (
                      <button
                        key={kind}
                        type="button"
                        className={`editorial-btn ${active ? 'editorial-btn-primary' : ''}`}
                        disabled={saving}
                        onClick={() => handleToggleKind(kind)}
                        style={{ padding: '5px 11px', fontSize: 12 }}
                      >
                        {active && <CheckIcon size={12} />}
                        <span>{t(KIND_I18N_KEY[kind])}</span>
                      </button>
                    );
                  })}
                </div>
              </div>
            )}
          </div>

          <div
            className="settings-row"
            style={{
              display: 'flex',
              alignItems: 'flex-start',
              gap: 8,
              fontSize: 12,
              color: 'var(--fg-muted)',
              lineHeight: 1.5,
            }}
          >
            <LockIcon size={14} />
            <span>{t('agent.tier3Note')}</span>
          </div>

          <div className="settings-row">
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
                flexWrap: 'wrap',
                marginBottom: 8,
              }}
            >
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                <button
                  type="button"
                  className={`editorial-btn ${snippetTab === 'http' ? 'editorial-btn-primary' : ''}`}
                  onClick={() => {
                    setSnippetTab('http');
                    setCopied(false);
                  }}
                  style={{ padding: '5px 10px', fontSize: 12 }}
                >
                  <span>{t('agent.tabMcpHttp')}</span>
                </button>
                <button
                  type="button"
                  className={`editorial-btn ${snippetTab === 'stdio' ? 'editorial-btn-primary' : ''}`}
                  onClick={() => {
                    setSnippetTab('stdio');
                    setCopied(false);
                  }}
                  style={{ padding: '5px 10px', fontSize: 12 }}
                >
                  <span>{t('agent.tabMcpJson')}</span>
                </button>
                <button
                  type="button"
                  className={`editorial-btn ${snippetTab === 'cli' ? 'editorial-btn-primary' : ''}`}
                  onClick={() => {
                    setSnippetTab('cli');
                    setCopied(false);
                  }}
                  style={{ padding: '5px 10px', fontSize: 12 }}
                >
                  <span>{t('agent.tabClaudeCli')}</span>
                </button>
              </div>
              <button
                type="button"
                className="editorial-btn"
                onClick={() => void handleCopySnippet()}
                style={{ padding: '5px 11px', fontSize: 12 }}
              >
                {copied && <CheckIcon size={12} />}
                <span>{copied ? t('agent.copied') : t('agent.copyBtn')}</span>
              </button>
            </div>

            {snippetTab === 'stdio' && config?.is_ephemeral_binary && (
              <div className="alert-banner" style={{ marginBottom: 8, fontSize: 12 }}>
                <span>{t('agent.ephemeralWarning')}</span>
              </div>
            )}

            <pre
              className="font-mono-num"
              style={{
                margin: 0,
                padding: '10px 12px',
                borderRadius: 10,
                background: 'var(--surface-sunken, rgba(0, 0, 0, 0.05))',
                border: '1px solid var(--border-subtle)',
                fontSize: 11.5,
                lineHeight: 1.5,
                overflowX: 'auto',
                whiteSpace: 'pre',
              }}
            >
              {activeSnippet}
            </pre>
            <div style={{ fontSize: 11.5, color: 'var(--fg-subtle)', marginTop: 6 }}>
              {t('agent.setupHint')}
            </div>
          </div>
        </div>
      )}
    </EditorialCard>
  );
};
