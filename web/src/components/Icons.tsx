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
