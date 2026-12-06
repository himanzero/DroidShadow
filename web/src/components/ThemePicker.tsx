import React, { useEffect, useId, useRef, useState } from 'react';
import { useI18n } from '../i18n';
import { getThemeOption, THEME_OPTIONS, type Theme } from '../lib/theme';
import { CheckIcon, MoonIcon, SunIcon } from './Icons';

interface ThemePickerProps {
  theme: Theme;
  onSelectTheme: (next: Theme, clientX: number, clientY: number) => void;
  variant: 'header' | 'gallery';
}

export const ThemePicker: React.FC<ThemePickerProps> = ({
  theme,
  onSelectTheme,
  variant,
}) => {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const panelId = useId();

  useEffect(() => {
    if (variant !== 'header' || !open) {
      return;
    }
    const onPointerDown = (e: PointerEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
      }
    };
    document.addEventListener('pointerdown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('pointerdown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [variant, open]);

  const lightThemes = THEME_OPTIONS.filter((opt) => opt.mode === 'light');
  const darkThemes = THEME_OPTIONS.filter((opt) => opt.mode === 'dark');

  if (variant === 'gallery') {
    const renderGroup = (
      title: string,
      icon: React.ReactNode,
      items: typeof THEME_OPTIONS,
    ) => (
      <div className="theme-gallery-group">
        <div className="theme-gallery-group-head">
          <span className="theme-gallery-group-title">
            {icon}
            <span>{title}</span>
          </span>
          <span className="tag-chip font-mono-num" style={{ fontSize: 10.5, padding: '1px 7px' }}>
            {items.length}
          </span>
        </div>
        <div className="theme-gallery-grid">
          {items.map((opt) => {
            const active = opt.id === theme;
            return (
              <button
                key={opt.id}
                type="button"
                className="theme-card"
                data-active={active ? 'true' : 'false'}
                aria-pressed={active}
                onClick={(e) => onSelectTheme(opt.id, e.clientX, e.clientY)}
              >
                <div
                  className="theme-card-preview"
                  style={{
                    background: `radial-gradient(circle at 18% 24%, ${opt.swatches[1]}55, transparent 62%), radial-gradient(circle at 84% 80%, ${opt.swatches[2]}66, transparent 64%), ${opt.swatches[0]}`,
                  }}
                >
                  <div className="theme-swatch-dots">
                    {opt.swatches.map((hex, i) => (
                      <span
                        key={i}
                        className="theme-swatch-dot"
                        style={{ backgroundColor: hex }}
                      />
                    ))}
                  </div>
                  <span
                    className="theme-card-check"
                    data-visible={active ? 'true' : 'false'}
                    aria-hidden="true"
                  >
                    <CheckIcon size={11} />
                  </span>
                </div>
                <div className="theme-card-title-row">
                  <span className="theme-card-name">{t(opt.labelKey)}</span>
                </div>
                <div className="theme-card-desc">{t(opt.descKey)}</div>
              </button>
            );
          })}
        </div>
      </div>
    );

    return (
      <div className="theme-gallery-wrap">
        {renderGroup(t('theme.groupLight'), <SunIcon size={13} />, lightThemes)}
        {renderGroup(t('theme.groupDark'), <MoonIcon size={13} />, darkThemes)}
      </div>
    );
  }

  const currentOpt = getThemeOption(theme);

  const renderPopoverColumn = (
    heading: string,
    icon: React.ReactNode,
    items: typeof THEME_OPTIONS,
  ) => (
    <div className="theme-popover-section">
      <div className="theme-popover-heading">
        {icon}
        <span>{heading}</span>
      </div>
      {items.map((opt) => {
        const active = opt.id === theme;
        return (
          <button
            key={opt.id}
            type="button"
            aria-pressed={active}
            className="theme-popover-item"
            data-active={active ? 'true' : 'false'}
            onClick={(e) => {
              onSelectTheme(opt.id, e.clientX, e.clientY);
              setOpen(false);
            }}
          >
            <span className="theme-swatch-dots" aria-hidden="true">
              {opt.swatches.map((hex, i) => (
                <span
                  key={i}
                  className="theme-swatch-dot"
                  style={{ backgroundColor: hex }}
                />
              ))}
            </span>
            <span className="theme-popover-name">{t(opt.labelKey)}</span>
            <span
              className="theme-popover-check"
              data-visible={active ? 'true' : 'false'}
              aria-hidden="true"
            >
              <CheckIcon size={13} />
            </span>
          </button>
        );
      })}
    </div>
  );

  return (
    <div ref={wrapRef} className="theme-picker-wrap">
      <button
        type="button"
        className="editorial-btn theme-picker-btn"
        aria-expanded={open}
        aria-controls={panelId}
        aria-label={t('header.paletteLabel')}
        title={t('header.paletteLabel')}
        onClick={() => setOpen((prev) => !prev)}
      >
        <span className="theme-swatch-stack" aria-hidden="true">
          {currentOpt.swatches.map((hex, idx) => (
            <span
              key={idx}
              className="theme-swatch-stack-dot"
              style={{ backgroundColor: hex }}
            />
          ))}
        </span>
        <span className="theme-picker-label">{t(currentOpt.labelKey)}</span>
      </button>

      {open && (
        <div
          id={panelId}
          className="theme-popover"
          role="region"
          aria-label={t('header.paletteLabel')}
        >
          {renderPopoverColumn(t('theme.groupLight'), <SunIcon size={12} />, lightThemes)}
          {renderPopoverColumn(t('theme.groupDark'), <MoonIcon size={12} />, darkThemes)}
        </div>
      )}
    </div>
  );
};
