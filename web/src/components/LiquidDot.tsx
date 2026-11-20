import React from 'react';

export type DotTone = 'idle' | 'active' | 'protected' | 'warning';

interface LiquidDotProps {
  tone?: DotTone;
  pulse?: boolean;
}

const toneColorMap: Record<DotTone, string> = {
  idle: 'var(--fg-subtle)',
  active: 'var(--accent)',
  protected: 'var(--emerald)',
  warning: 'var(--danger)',
};

export const LiquidDot: React.FC<LiquidDotProps> = ({ tone = 'idle', pulse = false }) => {
  return (
    <span
      className="liquid-dot-wrap"
      data-pulse={pulse ? 'true' : 'false'}
      style={{ '--dot-color': toneColorMap[tone] } as React.CSSProperties}
      aria-hidden="true"
    >
      <span className="liquid-dot-halo" />
      <span className="liquid-dot-core" />
    </span>
  );
};
