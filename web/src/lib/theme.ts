import type { TranslationKey } from '../i18n';

export type Theme =
  | 'alabaster'
  | 'bauhaus'
  | 'monet'
  | 'mint'
  | 'peach'
  | 'obsidian'
  | 'nordic'
  | 'aurora'
  | 'sakura'
  | 'mocha';

export interface ThemeOption {
  id: Theme;
  mode: 'light' | 'dark';
  labelKey: TranslationKey;
  descKey: TranslationKey;
  swatches: readonly [string, string, string];
}

export const THEME_OPTIONS: ReadonlyArray<ThemeOption> = [
  // 5 Light Artistic Palettes
  {
    id: 'alabaster',
    mode: 'light',
    labelKey: 'theme.alabaster.name',
    descKey: 'theme.alabaster.desc',
    swatches: ['#f6f4fb', '#2b44c4', '#ff7847'],
  },
  {
    id: 'bauhaus',
    mode: 'light',
    labelKey: 'theme.bauhaus.name',
    descKey: 'theme.bauhaus.desc',
    swatches: ['#f8f5ef', '#1d4ed8', '#dc2626'],
  },
  {
    id: 'monet',
    mode: 'light',
    labelKey: 'theme.monet.name',
    descKey: 'theme.monet.desc',
    swatches: ['#f2f7f6', '#5b6ee1', '#e07a9a'],
  },
  {
    id: 'mint',
    mode: 'light',
    labelKey: 'theme.mint.name',
    descKey: 'theme.mint.desc',
    swatches: ['#f2faf5', '#0f766e', '#84cc16'],
  },
  {
    id: 'peach',
    mode: 'light',
    labelKey: 'theme.peach.name',
    descKey: 'theme.peach.desc',
    swatches: ['#fdf6f0', '#ea580c', '#e11d74'],
  },
  // 5 Dark Artistic Palettes
  {
    id: 'obsidian',
    mode: 'dark',
    labelKey: 'theme.obsidian.name',
    descKey: 'theme.obsidian.desc',
    swatches: ['#0f1124', '#3b5bdb', '#ff7e47'],
  },
  {
    id: 'nordic',
    mode: 'dark',
    labelKey: 'theme.nordic.name',
    descKey: 'theme.nordic.desc',
    swatches: ['#0c131d', '#38bdf8', '#2dd4bf'],
  },
  {
    id: 'aurora',
    mode: 'dark',
    labelKey: 'theme.aurora.name',
    descKey: 'theme.aurora.desc',
    swatches: ['#07131a', '#06b6d4', '#10b981'],
  },
  {
    id: 'sakura',
    mode: 'dark',
    labelKey: 'theme.sakura.name',
    descKey: 'theme.sakura.desc',
    swatches: ['#160e1c', '#f43f5e', '#fb923c'],
  },
  {
    id: 'mocha',
    mode: 'dark',
    labelKey: 'theme.mocha.name',
    descKey: 'theme.mocha.desc',
    swatches: ['#15120f', '#d97706', '#f59e0b'],
  },
];

const THEME_STORAGE_KEY = 'droidshadow.theme';
const VALID_THEME_SET = new Set<string>(THEME_OPTIONS.map((t) => t.id));

export function isValidTheme(value: unknown): value is Theme {
  return typeof value === 'string' && VALID_THEME_SET.has(value);
}

export function getThemeOption(theme: Theme): ThemeOption {
  return THEME_OPTIONS.find((opt) => opt.id === theme) ?? THEME_OPTIONS[0];
}

export function getInitialTheme(): Theme {
  if (typeof document !== 'undefined') {
    const attr = document.documentElement.dataset.theme;
    if (isValidTheme(attr)) {
      return attr;
    }
  }
  try {
    const saved = localStorage.getItem(THEME_STORAGE_KEY);
    if (isValidTheme(saved)) {
      return saved;
    }
    if (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) {
      return 'obsidian';
    }
  } catch {
    // Ignore storage errors.
  }
  return 'alabaster';
}

export function applyThemeAttribute(theme: Theme): void {
  document.documentElement.dataset.theme = theme;
  try {
    localStorage.setItem(THEME_STORAGE_KEY, theme);
  } catch {
    // Ignore storage errors.
  }
}

interface ViewTransitionLike {
  ready: Promise<void>;
  finished: Promise<void>;
}

/**
 * Transitions between any two palettes using a 420ms Circular Iris
 * clip-path expansion originating at the pointer click coordinates.
 */
export function toggleThemeWithIris(
  nextTheme: Theme,
  originX: number,
  originY: number,
  applyState: (theme: Theme) => void,
): void {
  const prefersReduced =
    typeof window !== 'undefined' &&
    window.matchMedia &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  const doc = document as Document & {
    startViewTransition?: (cb: () => void) => ViewTransitionLike;
  };

  if (prefersReduced || typeof doc.startViewTransition !== 'function') {
    applyThemeAttribute(nextTheme);
    applyState(nextTheme);
    return;
  }

  const x = Number.isFinite(originX) && originX > 0 ? originX : window.innerWidth / 2;
  const y = Number.isFinite(originY) && originY > 0 ? originY : window.innerHeight / 2;
  const maxRadius = Math.hypot(
    Math.max(x, window.innerWidth - x),
    Math.max(y, window.innerHeight - y),
  );

  const transition = doc.startViewTransition(() => {
    applyThemeAttribute(nextTheme);
    applyState(nextTheme);
  });

  transition.ready
    .then(() => {
      document.documentElement.animate(
        {
          clipPath: [
            `circle(0px at ${x}px ${y}px)`,
            `circle(${Math.ceil(maxRadius)}px at ${x}px ${y}px)`,
          ],
        },
        {
          duration: 420,
          easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
          pseudoElement: '::view-transition-new(root)',
        },
      );
    })
    .catch(() => {
      // Safe fallback if view transition is skipped.
    });
}
