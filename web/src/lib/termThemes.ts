import type { ITheme } from '@xterm/xterm';

// Terminal colour themes.
//
// WHY THIS EXISTS AND WHY IT CAN WORK AT ALL: the host does not send colours, it
// sends *indices*. sigild requests an `xterm-256color` pty and never sets
// COLORTERM, so Ink/chalk downgrade to the 256-colour cube and every colour on
// the wire is `ESC[38;5;N` — an index whose meaning the emulator owns. (A host
// emitting 24-bit `ESC[38;2;r;g;b` would pin literal RGB and no theme could
// touch it; we verified none does.) That is what makes re-theming possible
// rather than cosmetic.
//
// The catch is WHICH indices. Real traffic sits almost entirely in the 16-255
// cube — 174, 246, 216, 153, 231, 77 — not the 16 named slots. So re-theming
// `red`/`green`/`blue` alone changes essentially nothing on screen. The whole
// job is `extendedAnsi`, the 240-entry array covering 16-255.

export type ConcreteThemeId =
  | 'dark' | 'light'
  | 'solarized-dark' | 'solarized-light'
  | 'nord' | 'gruvbox-dark';

/** `auto` follows the site light/dark theme; the rest pin a palette. */
export type TerminalThemeId = ConcreteThemeId | 'auto';

export const TERMINAL_THEME_IDS: TerminalThemeId[] = [
  'auto', 'dark', 'light', 'solarized-dark', 'solarized-light', 'nord', 'gruvbox-dark',
];

interface PaletteSpec {
  label: string;
  bg: string;
  fg: string;
  cursor: string;
  /**
   * Wash colour behind the pane sigil backdrop (--term-ink-wash). Defaults to
   * the foreground; `dark` pins the exact value shipped before theming existed
   * so the default look is untouched.
   */
  inkWash?: string;
  /** 16 named ANSI slots, black → brightWhite. */
  ansi: readonly string[];
}

// Named-slot order, matching ITheme's field names.
const ANSI_KEYS = [
  'black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white',
  'brightBlack', 'brightRed', 'brightGreen', 'brightYellow',
  'brightBlue', 'brightMagenta', 'brightCyan', 'brightWhite',
] as const;

const PALETTES: Record<ConcreteThemeId, PaletteSpec> = {
  // The palette Sigil has always shipped — kept byte-identical so switching to
  // an explicit "Dark" is a no-op for anyone who never opens the setting.
  dark: {
    label: 'Sigil Dark',
    bg: '#0A0A0C', fg: '#E2E8F0', cursor: '#6366F1', inkWash: '#cbd5e1',
    ansi: [
      '#1E2330', '#EF4444', '#22C55E', '#F59E0B', '#6366F1', '#A855F7', '#06B6D4', '#E2E8F0',
      '#64748B', '#F87171', '#4ADE80', '#FCD34D', '#818CF8', '#C084FC', '#22D3EE', '#F1F5F9',
    ],
  },
  // Tuned against the site's light tokens (--color-bg #F8F9FC, text #111827,
  // accent #4F46E5) so a light terminal sits in the page rather than on it.
  // Note black/white are NOT swapped: on a light ground the "white" slot has to
  // read as a mid grey and "brightWhite" as near-black, or bright text vanishes.
  light: {
    label: 'Sigil Light',
    bg: '#FFFFFF', fg: '#1F2430', cursor: '#4F46E5',
    ansi: [
      '#2E3440', '#B91C1C', '#15803D', '#B45309', '#4F46E5', '#7E22CE', '#0E7490', '#4B5563',
      '#6B7280', '#DC2626', '#16A34A', '#D97706', '#6366F1', '#9333EA', '#0891B2', '#111827',
    ],
  },
  'solarized-dark': {
    label: 'Solarized Dark',
    bg: '#002B36', fg: '#839496', cursor: '#93A1A1',
    ansi: [
      '#073642', '#DC322F', '#859900', '#B58900', '#268BD2', '#D33682', '#2AA198', '#EEE8D5',
      '#002B36', '#CB4B16', '#586E75', '#657B83', '#839496', '#6C71C4', '#93A1A1', '#FDF6E3',
    ],
  },
  'solarized-light': {
    label: 'Solarized Light',
    bg: '#FDF6E3', fg: '#657B83', cursor: '#586E75',
    ansi: [
      '#EEE8D5', '#DC322F', '#859900', '#B58900', '#268BD2', '#D33682', '#2AA198', '#073642',
      '#FDF6E3', '#CB4B16', '#93A1A1', '#839496', '#657B83', '#6C71C4', '#586E75', '#002B36',
    ],
  },
  nord: {
    label: 'Nord',
    bg: '#2E3440', fg: '#D8DEE9', cursor: '#D8DEE9',
    ansi: [
      '#3B4252', '#BF616A', '#A3BE8C', '#EBCB8B', '#81A1C1', '#B48EAD', '#88C0D0', '#E5E9F0',
      '#4C566A', '#BF616A', '#A3BE8C', '#EBCB8B', '#81A1C1', '#B48EAD', '#8FBCBB', '#ECEFF4',
    ],
  },
  'gruvbox-dark': {
    label: 'Gruvbox Dark',
    bg: '#282828', fg: '#EBDBB2', cursor: '#EBDBB2',
    ansi: [
      '#282828', '#CC241D', '#98971A', '#D79921', '#458588', '#B16286', '#689D6A', '#A89984',
      '#928374', '#FB4934', '#B8BB26', '#FABD2F', '#83A598', '#D3869B', '#8EC07C', '#EBDBB2',
    ],
  },
};

// ── colour maths ────────────────────────────────────────────────────────────

export function parseHex(hex: string): [number, number, number] {
  const h = hex.replace('#', '');
  const full = h.length === 3 ? h.split('').map(c => c + c).join('') : h;
  return [
    parseInt(full.slice(0, 2), 16),
    parseInt(full.slice(2, 4), 16),
    parseInt(full.slice(4, 6), 16),
  ];
}

const toHex = (n: number) =>
  Math.max(0, Math.min(255, Math.round(n))).toString(16).padStart(2, '0');

export const rgbToHex = (r: number, g: number, b: number) => `#${toHex(r)}${toHex(g)}${toHex(b)}`;

/** WCAG relative luminance, 0 (black) … 1 (white). */
export function relativeLuminance(hex: string): number {
  const lin = (c: number) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  const [r, g, b] = parseHex(hex);
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

/** WCAG contrast ratio between two colours, 1 … 21. */
export function contrastRatio(a: string, b: string): number {
  const la = relativeLuminance(a), lb = relativeLuminance(b);
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}

/** True when a background should be treated as light for palette purposes. */
export const isLightBackground = (bg: string) => relativeLuminance(bg) > 0.5;

/**
 * Scale a colour down until its luminance is at most `maxLum`, preserving the
 * R:G:B ratio (so hue survives; only lightness moves). Used to pull the 256
 * cube — designed for dark terminals — down onto a light ground, where its
 * near-white entries would otherwise be invisible.
 */
export function capLuminance(hex: string, maxLum: number): string {
  if (relativeLuminance(hex) <= maxLum) return hex;
  const [r, g, b] = parseHex(hex);
  // Binary search the scale factor: luminance is non-linear in the scale, so
  // solving directly is messier than 20 bisections that land within 1e-6.
  let lo = 0, hi = 1;
  for (let i = 0; i < 20; i++) {
    const mid = (lo + hi) / 2;
    if (relativeLuminance(rgbToHex(r * mid, g * mid, b * mid)) > maxLum) hi = mid;
    else lo = mid;
  }
  return rgbToHex(r * lo, g * lo, b * lo);
}

// Luminance ceiling for cube entries on a light ground. 0.45 keeps roughly a
// 3:1 ratio against white by itself; minimumContrastRatio then finishes the job
// per-cell at render time (it can see the actual pair, which we cannot).
const LIGHT_CUBE_MAX_LUM = 0.45;

// ── the 240-entry extended palette (indices 16-255) ─────────────────────────

// xterm's standard 6×6×6 colour cube levels, and its 24-step grey ramp.
const CUBE_LEVELS = [0, 95, 135, 175, 215, 255];

/**
 * Build ITheme.extendedAnsi — the 240 colours for indices 16-255, which is
 * where virtually all real TUI output lives.
 *
 * Dark grounds get the standard xterm cube verbatim: that is exactly what a
 * real terminal shows, and what the authors of these TUIs picked against.
 *
 * Light grounds get two corrections. Chromatic cube entries are luminance-capped
 * so near-white indices stay visible. The 232-255 grey ramp is *mirrored*
 * rather than capped, because capping would crush its top half into one
 * indistinguishable smear — and the ramp is ordinal: an author reaching for 236
 * means "barely there" and 254 means "prominent", which on a light ground is
 * the opposite end of the ramp.
 */
export function buildExtendedAnsi(light: boolean): string[] {
  const out: string[] = [];
  for (let r = 0; r < 6; r++) {
    for (let g = 0; g < 6; g++) {
      for (let b = 0; b < 6; b++) {
        const hex = rgbToHex(CUBE_LEVELS[r], CUBE_LEVELS[g], CUBE_LEVELS[b]);
        out.push(light ? capLuminance(hex, LIGHT_CUBE_MAX_LUM) : hex);
      }
    }
  }
  for (let i = 0; i < 24; i++) {
    const level = 8 + i * 10;                     // 8 … 238
    const v = light ? 238 - (level - 8) : level;  // mirror the ramp on light
    out.push(rgbToHex(v, v, v));
  }
  return out;
}

// ── assembling an xterm theme ───────────────────────────────────────────────

export interface ResolvedTerminalTheme {
  id: ConcreteThemeId;
  label: string;
  /** Solid background — for the CSS var and the classic tile. */
  background: string;
  foreground: string;
  /** For the --term-ink-wash CSS var (pane sigil backdrop). */
  inkWash: string;
  light: boolean;
  /** Ready to assign to Terminal.options.theme. */
  xterm: ITheme;
  /**
   * Passed to Terminal.options.minimumContrastRatio. xterm.js lifts any cell
   * that falls below this against its actual background — the per-cell safety
   * net a static palette cannot provide. Off (1) on dark grounds, where the
   * authors' own colours already work.
   */
  minimumContrastRatio: number;
}

const cache = new Map<ConcreteThemeId, ResolvedTerminalTheme>();

export function getTerminalTheme(id: ConcreteThemeId): ResolvedTerminalTheme {
  const hit = cache.get(id);
  if (hit) return hit;

  const spec = PALETTES[id] ?? PALETTES.dark;
  const light = isLightBackground(spec.bg);
  const xterm: ITheme = {
    background: spec.bg,
    foreground: spec.fg,
    cursor: spec.cursor,
    cursorAccent: spec.bg,
    selectionBackground: withAlpha(spec.cursor, 0.3),
    extendedAnsi: buildExtendedAnsi(light),
  };
  ANSI_KEYS.forEach((k, i) => { (xterm as Record<string, unknown>)[k] = spec.ansi[i]; });

  const resolved: ResolvedTerminalTheme = {
    id, label: spec.label,
    background: spec.bg, foreground: spec.fg,
    inkWash: spec.inkWash ?? spec.fg, light,
    xterm,
    minimumContrastRatio: light ? 4.5 : 1,
  };
  cache.set(id, resolved);
  return resolved;
}

/** `#rrggbb` → `rgba(r, g, b, a)`. */
export function withAlpha(hex: string, alpha: number): string {
  const [r, g, b] = parseHex(hex);
  return `rgba(${r}, ${g}, ${b}, ${alpha})`;
}

export const themeLabel = (id: TerminalThemeId): string =>
  id === 'auto' ? 'Auto (follow site)' : (PALETTES[id]?.label ?? id);

/**
 * Resolve the three inputs down to one concrete palette.
 *
 * Precedence is session override → global default → site theme. A session
 * override of `auto` is meaningful and distinct from having no override: it
 * pins that session to the SITE theme even when the global default is a fixed
 * palette. "No override" is null/undefined/'' and inherits the global.
 */
export function resolveTerminalThemeId(
  // Both arrive from persistence — localStorage and the shared prefs KV — so
  // they are untrusted strings, not a narrow union. The KV also clears a pref
  // by writing '', which must read as "no override" rather than as an id.
  globalId: string | null | undefined,
  sessionOverride: string | null | undefined,
  siteTheme: 'light' | 'dark',
): ConcreteThemeId {
  const chosen = sessionOverride || globalId || 'auto';
  const effective = chosen === 'auto' ? siteTheme : chosen;
  // An id from persisted state (localStorage, or the shared prefs KV written by
  // a newer client) may name a palette this build does not have. Fall back
  // rather than handing xterm an undefined theme.
  return (effective in PALETTES) ? effective as ConcreteThemeId : siteTheme;
}

/** Convenience: resolve straight to the palette. */
export function resolveTerminalTheme(
  globalId: string | null | undefined,
  sessionOverride: string | null | undefined,
  siteTheme: 'light' | 'dark',
): ResolvedTerminalTheme {
  return getTerminalTheme(resolveTerminalThemeId(globalId, sessionOverride, siteTheme));
}
