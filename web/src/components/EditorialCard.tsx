import React, { useCallback, useRef } from 'react';

interface EditorialCardProps {
  children: React.ReactNode;
  stagger?: number;
  tilt?: boolean;
  className?: string;
}

export const EditorialCard: React.FC<EditorialCardProps> = ({
  children,
  stagger = 0,
  tilt = true,
  className = '',
}) => {
  const ref = useRef<HTMLElement>(null);

  const handlePointerMove = useCallback(
    (e: React.PointerEvent<HTMLElement>) => {
      if (!tilt || !ref.current || e.pointerType === 'touch') {
        return;
      }
      const rect = ref.current.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) {
        return;
      }
      const nx = ((e.clientX - rect.left) / rect.width - 0.5) * 2;
      const ny = ((e.clientY - rect.top) / rect.height - 0.5) * 2;
      ref.current.style.setProperty('--tilt-x', `${(-ny * 1.8).toFixed(2)}deg`);
      ref.current.style.setProperty('--tilt-y', `${(nx * 1.8).toFixed(2)}deg`);
    },
    [tilt],
  );

  const handlePointerLeave = useCallback(() => {
    if (!ref.current) {
      return;
    }
    ref.current.style.setProperty('--tilt-x', '0deg');
    ref.current.style.setProperty('--tilt-y', '0deg');
  }, []);

  return (
    <section
      ref={ref}
      className={`editorial-card ${tilt ? 'editorial-card-tilt' : ''} ${className}`.trim()}
      style={{ '--stagger': stagger } as React.CSSProperties}
      onPointerMove={handlePointerMove}
      onPointerLeave={handlePointerLeave}
    >
      {children}
    </section>
  );
};
