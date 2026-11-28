export type Theme = 'alabaster' | 'obsidian';

const THEME_STORAGE_KEY = 'droidshadow.theme';

export function getInitialTheme(): Theme {
  if (typeof document !== 'undefined') {
    const attr = document.documentElement.dataset.theme;
    if (attr === 'alabaster' || attr === 'obsidian') {
      return attr;
    }
  }
  try {
    const saved = localStorage.getItem(THEME_STORAGE_KEY);
    if (saved === 'alabaster' || saved === 'obsidian') {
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
 * Transitions between Warm Alabaster and Obsidian Velvet using a 420ms Circular Iris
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
