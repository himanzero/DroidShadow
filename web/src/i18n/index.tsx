import React, { createContext, useCallback, useContext, useMemo, useState } from 'react';
import en from './en.json';
import zhHans from './zh-Hans.json';

export type Locale = 'zh-Hans' | 'en';
export type TranslationKey = keyof typeof en;

const LOCALE_STORAGE_KEY = 'driodshadow.locale';

const catalogs: Record<Locale, Record<string, string>> = {
  en,
  'zh-Hans': zhHans,
};

function detectInitialLocale(): Locale {
  try {
    const saved = localStorage.getItem(LOCALE_STORAGE_KEY);
    if (saved === 'en' || saved === 'zh-Hans') {
      return saved;
    }
    if (typeof navigator !== 'undefined' && navigator.language.toLowerCase().startsWith('zh')) {
      return 'zh-Hans';
    }
  } catch {
    // Ignore storage access restrictions.
  }
  return 'zh-Hans';
}

interface I18nContextValue {
  locale: Locale;
  setLocale: (next: Locale) => void;
  toggleLocale: () => void;
  t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
}

const I18nContext = createContext<I18nContextValue | null>(null);

export const I18nProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [locale, setLocaleState] = useState<Locale>(detectInitialLocale);

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next);
    try {
      localStorage.setItem(LOCALE_STORAGE_KEY, next);
      document.documentElement.lang = next;
    } catch {
      // Ignore storage errors.
    }
  }, []);

  const toggleLocale = useCallback(() => {
    setLocale(locale === 'zh-Hans' ? 'en' : 'zh-Hans');
  }, [locale, setLocale]);

  const t = useCallback(
    (key: TranslationKey, vars?: Record<string, string | number>): string => {
      const template = catalogs[locale]?.[key] ?? catalogs.en[key] ?? String(key);
      if (!vars) {
        return template;
      }
      return template.replace(/\{(\w+)\}/g, (_match, k: string) => {
        const v = vars[k];
        return v !== undefined && v !== null ? String(v) : '';
      });
    },
    [locale],
  );

  const value = useMemo<I18nContextValue>(
    () => ({ locale, setLocale, toggleLocale, t }),
    [locale, setLocale, toggleLocale, t],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
};

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext);
  if (!ctx) {
    throw new Error('useI18n must be used within I18nProvider');
  }
  return ctx;
}
