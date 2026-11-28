import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import en from './en.json';
import es from './es.json';
import fr from './fr.json';
import ja from './ja.json';
import ko from './ko.json';
import zhHans from './zh-Hans.json';
import zhHK from './zh-HK.json';
import zhTW from './zh-TW.json';

export type Locale = 'en' | 'zh-Hans' | 'zh-HK' | 'zh-TW' | 'ja' | 'fr' | 'es' | 'ko';
export type TranslationKey = keyof typeof en;

export const LOCALE_OPTIONS: ReadonlyArray<{ value: Locale; label: string }> = [
  { value: 'en', label: 'English' },
  { value: 'zh-Hans', label: '简体中文' },
  { value: 'zh-HK', label: '繁體中文（香港）' },
  { value: 'zh-TW', label: '繁體中文（台灣）' },
  { value: 'ja', label: '日本語' },
  { value: 'ko', label: '한국어' },
  { value: 'fr', label: 'Français' },
  { value: 'es', label: 'Español' },
];

const LOCALE_STORAGE_KEY = 'droidshadow.locale';

const catalogs: Record<Locale, Record<string, string>> = {
  en,
  'zh-Hans': zhHans,
  'zh-HK': zhHK,
  'zh-TW': zhTW,
  ja,
  fr,
  es,
  ko,
};

function isSupportedLocale(val: string | null): val is Locale {
  return val !== null && Object.prototype.hasOwnProperty.call(catalogs, val);
}

function resolveBrowserLocale(raw: string): Locale {
  const lower = raw.toLowerCase();
  if (lower.startsWith('zh-hk') || lower.startsWith('zh-mo') || lower.startsWith('zh-hant-hk') || lower.startsWith('zh-hant-mo')) {
    return 'zh-HK';
  }
  if (lower.startsWith('zh-tw') || lower.startsWith('zh-hant')) {
    return 'zh-TW';
  }
  if (lower.startsWith('zh')) {
    return 'zh-Hans';
  }
  if (lower.startsWith('ja')) {
    return 'ja';
  }
  if (lower.startsWith('fr')) {
    return 'fr';
  }
  if (lower.startsWith('es')) {
    return 'es';
  }
  if (lower.startsWith('ko')) {
    return 'ko';
  }
  return 'en';
}

function detectInitialLocale(): Locale {
  try {
    const saved = localStorage.getItem(LOCALE_STORAGE_KEY);
    if (isSupportedLocale(saved)) {
      return saved;
    }
    if (typeof navigator !== 'undefined' && navigator.language) {
      return resolveBrowserLocale(navigator.language);
    }
  } catch {
    // Ignore storage access restrictions.
  }
  return 'en';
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

  useEffect(() => {
    try {
      document.documentElement.lang = locale;
    } catch {
      // Ignore DOM access errors.
    }
  }, [locale]);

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
    const idx = LOCALE_OPTIONS.findIndex((o) => o.value === locale);
    const next = LOCALE_OPTIONS[(idx + 1) % LOCALE_OPTIONS.length].value;
    setLocale(next);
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
