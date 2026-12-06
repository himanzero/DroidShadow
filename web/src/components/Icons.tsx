import React from 'react';

interface IconProps {
  size?: number;
  className?: string;
}

const baseProps = (size: number, className?: string) => ({
  width: size,
  height: size,
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 1.6,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
  className,
  'aria-hidden': true,
});

export const ShieldVaultIcon: React.FC<IconProps> = ({ size = 28, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M12 3l7.5 3.1v5.8c0 5-3.2 9.1-7.5 10.6C7.7 21 4.5 16.9 4.5 11.9V6.1L12 3z" />
    <circle cx="12" cy="12" r="2.7" />
    <path d="M12 9.3V7.5" />
  </svg>
);

export const UsbIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M12 3v14" />
    <path d="M12 3l-2.5 2.5M12 3l2.5 2.5" />
    <circle cx="12" cy="19" r="2" />
    <path d="M12 13l4-3V7.5" />
    <rect x="14.7" y="5" width="2.6" height="2.6" rx="0.5" />
    <path d="M12 15l-4-2.8V10" />
    <circle cx="8" cy="8.5" r="1.4" />
  </svg>
);

export const SunIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <circle cx="12" cy="12" r="4" />
    <path d="M12 2.5v2M12 19.5v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2.5 12h2M19.5 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
  </svg>
);

export const MoonIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M20.2 14.4A8.5 8.5 0 019.6 3.8a8.5 8.5 0 1010.6 10.6z" />
  </svg>
);

export const RefreshIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M20 11a8 8 0 00-14.6-4.4L4 8.5" />
    <path d="M4 4v4.5h4.5" />
    <path d="M4 13a8 8 0 0014.6 4.4L20 15.5" />
    <path d="M20 20v-4.5h-4.5" />
  </svg>
);

export const SearchIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <circle cx="11" cy="11" r="6.8" />
    <path d="M16.2 16.2L20.5 20.5" />
  </svg>
);

export const FolderIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M3.5 6.5a2 2 0 012-2h4.2l2 2.2h6.8a2 2 0 012 2v8.8a2 2 0 01-2 2h-13a2 2 0 01-2-2V6.5z" />
  </svg>
);

export const FileImageIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg {...baseProps(size, className)}>
    <rect x="3.5" y="4.5" width="17" height="15" rx="2" />
    <circle cx="9" cy="9.5" r="1.4" />
    <path d="M4.5 17.5l5-4.8 3.6 3.5 2.4-2.3 4 3.6" />
  </svg>
);

export const FileVideoIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg {...baseProps(size, className)}>
    <rect x="3.5" y="5.5" width="13" height="13" rx="2" />
    <path d="M16.5 10l4-2.5v9l-4-2.5V10z" />
  </svg>
);

export const FileTextIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M6.5 3.5h8l4 4v13a1.5 1.5 0 01-1.5 1.5h-10.5A1.5 1.5 0 015 20.5V5a1.5 1.5 0 011.5-1.5z" />
    <path d="M14 3.5v4.5h4.5M8.5 12h7M8.5 15.5h5" />
  </svg>
);

export const FileGenericIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M6.5 3.5h8l4 4v13a1.5 1.5 0 01-1.5 1.5h-10.5A1.5 1.5 0 015 20.5V5a1.5 1.5 0 011.5-1.5z" />
    <path d="M14 3.5v4.5h4.5" />
  </svg>
);

export const DownloadIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M12 4v11m0 0l-4-4m4 4l4-4" />
    <path d="M4.5 17.5v1.5a1.5 1.5 0 001.5 1.5h12a1.5 1.5 0 001.5-1.5v-1.5" />
  </svg>
);

export const CloseIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M6 6l12 12M18 6L6 18" />
  </svg>
);

export const SmartphoneIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg {...baseProps(size, className)}>
    <rect x="6.5" y="2.5" width="11" height="19" rx="2.2" />
    <path d="M10.5 18.5h3" />
  </svg>
);

export const LayersIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M12 3.5l8.5 4.5-8.5 4.5L3.5 8 12 3.5z" />
    <path d="M3.5 12l8.5 4.5 8.5-4.5" />
    <path d="M3.5 16l8.5 4.5 8.5-4.5" />
  </svg>
);

export const CpuIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <rect x="6" y="6" width="12" height="12" rx="2" />
    <rect x="9.5" y="9.5" width="5" height="5" rx="0.5" />
    <path d="M9 3v3M15 3v3M9 18v3M15 18v3M3 9h3M3 15h3M18 9h3M18 15h3" />
  </svg>
);

export const LockIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg {...baseProps(size, className)}>
    <rect x="5" y="11" width="14" height="9.5" rx="2" />
    <path d="M8.5 11V7.5a3.5 3.5 0 017 0V11" />
  </svg>
);

export const PowerIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M12 3.5v8" />
    <path d="M6.8 6.4a7.5 7.5 0 1010.4 0" />
  </svg>
);

export const WifiIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M5 12.6a10 10 0 0114 0" />
    <path d="M8.5 16.1a5 5 0 017 0" />
    <path d="M2 9a14.5 14.5 0 0120 0" />
    <circle cx="12" cy="19.5" r="0.9" fill="currentColor" stroke="none" />
  </svg>
);

export const UsersIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <circle cx="9.5" cy="8.5" r="3.2" />
    <path d="M3.5 19.5a6 6 0 0112 0" />
    <path d="M16.2 6.2a2.6 2.6 0 010 4.6" />
    <path d="M17.5 14.2a4.5 4.5 0 013.5 4.3" />
  </svg>
);

export const GridIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <rect x="4" y="4" width="6.5" height="6.5" rx="1.5" />
    <rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5" />
    <rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5" />
    <rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.5" />
  </svg>
);

export const SortIcon: React.FC<{ direction: 'asc' | 'desc' | null; size?: number; className?: string }> = ({
  direction,
  size = 12,
  className,
}) => {
  if (direction === 'asc') {
    return (
      <svg {...baseProps(size, className)}>
        <path d="M7 14l5-5 5 5" />
      </svg>
    );
  }
  if (direction === 'desc') {
    return (
      <svg {...baseProps(size, className)}>
        <path d="M7 10l5 5 5-5" />
      </svg>
    );
  }
  return (
    <svg {...baseProps(size, className)} style={{ opacity: 0.45 }}>
      <path d="M8 9l4-4 4 4" />
      <path d="M8 15l4 4 4-4" />
    </svg>
  );
};

export const SettingsIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <circle cx="12" cy="12" r="3" />
    <path d="M19.4 15a1.65 1.65 0 00.33 1.82l.06.06a2 2 0 01-2.83 2.83l-.06-.06a1.65 1.65 0 00-1.82-.33 1.65 1.65 0 00-1 1.51V21a2 2 0 01-4 0v-.09A1.65 1.65 0 009 19.4a1.65 1.65 0 00-1.82.33l-.06.06a2 2 0 01-2.83-2.83l.06-.06a1.65 1.65 0 00.33-1.82 1.65 1.65 0 00-1.51-1H3a2 2 0 010-4h.09A1.65 1.65 0 004.6 9a1.65 1.65 0 00-.33-1.82l-.06-.06a2 2 0 012.83-2.83l.06.06a1.65 1.65 0 001.82.33H9a1.65 1.65 0 001-1.51V3a2 2 0 014 0v.09a1.65 1.65 0 001 1.51 1.65 1.65 0 001.82-.33l.06-.06a2 2 0 012.83 2.83l-.06.06a1.65 1.65 0 00-.33 1.82V9a1.65 1.65 0 001.51 1H21a2 2 0 010 4h-.09a1.65 1.65 0 00-1.51 1z" />
  </svg>
);

export const PaletteIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <circle cx="13.5" cy="6.5" r="0.8" fill="currentColor" stroke="none" />
    <circle cx="17.5" cy="10.5" r="0.8" fill="currentColor" stroke="none" />
    <circle cx="8.5" cy="7.5" r="0.8" fill="currentColor" stroke="none" />
    <circle cx="6.5" cy="12.5" r="0.8" fill="currentColor" stroke="none" />
    <path d="M12 2C6.5 2 2 6.5 2 12s4.5 10 10 10c.93 0 1.65-.75 1.65-1.69 0-.43-.17-.84-.44-1.13-.29-.32-.44-.71-.44-1.13 0-.94.76-1.69 1.69-1.69H16c3.31 0 6-2.69 6-6 0-4.96-4.49-8.36-10-8.36z" />
  </svg>
);

export const CheckIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M5 12.5l4.5 4.5L19 7.5" />
  </svg>
);

export const ChevronRightIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M9 6l6 6-6 6" />
  </svg>
);

export const ChevronLeftIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M15 6l-6 6 6 6" />
  </svg>
);

export const SparklesIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M12 3l1.6 4.4L18 9l-4.4 1.6L12 15l-1.6-4.4L6 9l4.4-1.6L12 3z" />
    <path d="M19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8L19 15z" />
  </svg>
);

export const HomeIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M3.5 10.5L12 3.5l8.5 7v9a1.5 1.5 0 01-1.5 1.5H5a1.5 1.5 0 01-1.5-1.5v-9z" />
    <path d="M9.5 21v-6.5h5V21" />
  </svg>
);

export const QrCodeIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <rect x="3.5" y="3.5" width="6.5" height="6.5" rx="1" />
    <rect x="14" y="3.5" width="6.5" height="6.5" rx="1" />
    <rect x="3.5" y="14" width="6.5" height="6.5" rx="1" />
    <path d="M14 14h2.5v2.5H14zM18.5 14h2v2.5M14 18.5h2.5v2M18.5 18.5h2v2" />
  </svg>
);

export const SlidersIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg {...baseProps(size, className)}>
    <path d="M4 7h16M4 17h16" />
    <circle cx="9" cy="7" r="2.2" fill="var(--bg)" />
    <circle cx="15" cy="17" r="2.2" fill="var(--bg)" />
  </svg>
);

export const GlobeIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg {...baseProps(size, className)}>
    <circle cx="12" cy="12" r="9" />
    <path d="M3 12h18" />
    <path d="M12 3a14 14 0 010 18 14 14 0 010-18z" />
  </svg>
);

export const ShieldOrbitEmblem: React.FC<IconProps> = ({ size = 34, className }) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 36 36"
    fill="none"
    className={className}
    aria-hidden="true"
  >
    <defs>
      <linearGradient id="dsOrbitGrad" x1="2" y1="2" x2="34" y2="34" gradientUnits="userSpaceOnUse">
        <stop offset="0%" stopColor="var(--accent-cobalt)" />
        <stop offset="52%" stopColor="var(--accent-violet)" />
        <stop offset="100%" stopColor="var(--accent)" />
      </linearGradient>
    </defs>
    <path
      d="M19.5 7.5l8 3.2v6c0 5-3.2 9.1-8 10.8-4.8-1.7-8-5.8-8-10.8v-6l8-3.2z"
      fill="url(#dsOrbitGrad)"
      fillOpacity="0.22"
      stroke="url(#dsOrbitGrad)"
      strokeWidth="1.5"
    />
    <rect
      x="11"
      y="7"
      width="10.5"
      height="19"
      rx="2.6"
      transform="rotate(-12 16 16.5)"
      fill="var(--surface-elevated)"
      stroke="currentColor"
      strokeWidth="1.5"
    />
    <path
      d="M14.5 9.2h2.8"
      transform="rotate(-12 16 16.5)"
      stroke="currentColor"
      strokeWidth="1.4"
      strokeLinecap="round"
    />
    <ellipse
      cx="18"
      cy="18"
      rx="14.5"
      ry="7.5"
      transform="rotate(-28 18 18)"
      stroke="var(--accent-gold)"
      strokeWidth="1.35"
      strokeLinecap="round"
      strokeDasharray="60 12"
      className="living-emblem-orbit"
    />
  </svg>
);
