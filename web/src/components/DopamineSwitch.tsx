import React from 'react';

interface DopamineSwitchProps {
  checked: boolean;
  disabled?: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  hint?: string;
  compact?: boolean;
  id?: string;
}

export const DopamineSwitch: React.FC<DopamineSwitchProps> = ({
  checked,
  disabled = false,
  onChange,
  label,
  hint,
  compact = false,
  id,
}) => {
  return (
    <button
      id={id}
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      className={`dopamine-switch${compact ? ' dopamine-switch-compact' : ''}`}
      data-checked={checked ? 'true' : 'false'}
      onClick={() => onChange(!checked)}
    >
      <span className="dopamine-switch-track" aria-hidden="true">
        <span className="dopamine-switch-thumb" />
      </span>
      <span className="dopamine-switch-text">
        <span className="dopamine-switch-label">{label}</span>
        {hint && <span className="dopamine-switch-hint">{hint}</span>}
      </span>
    </button>
  );
};
