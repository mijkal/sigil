import { describe, it, expect } from 'vitest';
import {
  resolveTerminalThemeId, resolveTerminalTheme, getTerminalTheme,
  buildExtendedAnsi, capLuminance, relativeLuminance, contrastRatio,
  parseHex, withAlpha, isLightBackground, TERMINAL_THEME_IDS,
} from './termThemes';

// ── resolution: session override → global default → site theme ──────────────

describe('resolveTerminalThemeId', () => {
  it('follows the site theme when everything is auto', () => {
    expect(resolveTerminalThemeId('auto', null, 'light')).toBe('light');
    expect(resolveTerminalThemeId('auto', null, 'dark')).toBe('dark');
  });

  it('lets the global default pin a palette against the site theme', () => {
    expect(resolveTerminalThemeId('nord', null, 'light')).toBe('nord');
  });

  it('lets a session override beat the global default', () => {
    expect(resolveTerminalThemeId('nord', 'gruvbox-dark', 'dark')).toBe('gruvbox-dark');
  });

  // The distinction that makes `auto` worth storing as a real override value
  // rather than as "no override": a session can opt back INTO following the
  // site theme while the global default is pinned to something fixed.
  it('treats a session override of auto as "follow the site", not "inherit global"', () => {
    expect(resolveTerminalThemeId('nord', 'auto', 'light')).toBe('light');
    expect(resolveTerminalThemeId('nord', 'auto', 'dark')).toBe('dark');
  });

  it('treats empty/absent overrides as inheriting the global default', () => {
    for (const missing of ['', null, undefined] as const) {
      expect(resolveTerminalThemeId('nord', missing, 'light')).toBe('nord');
    }
  });

  // Persisted ids arrive from localStorage and from the SHARED prefs KV, which a
  // newer client on another device may have written. An unknown palette must
  // degrade, not hand xterm an undefined theme.
  it('falls back to the site theme for an unknown id from persisted state', () => {
    expect(resolveTerminalThemeId('dracula-9000', null, 'light')).toBe('light');
    expect(resolveTerminalThemeId('auto', 'not-a-theme', 'dark')).toBe('dark');
  });

  it('resolves through to a usable palette', () => {
    const t = resolveTerminalTheme('auto', null, 'light');
    expect(t.id).toBe('light');
    expect(t.light).toBe(true);
    expect(t.xterm.background).toBeTruthy();
  });
});

// ── every shipped palette is complete ───────────────────────────────────────

describe('palettes', () => {
  const concrete = TERMINAL_THEME_IDS.filter(id => id !== 'auto');

  it('ships every id named in TERMINAL_THEME_IDS', () => {
    for (const id of concrete) {
      const t = getTerminalTheme(id as never);
      expect(t.id, `theme ${id}`).toBe(id);
      expect(t.label).toBeTruthy();
    }
  });

  // 16-255 is where real TUI output lives — a palette missing extendedAnsi
  // would look "themed" in a demo and unchanged in practice.
  it('gives every palette all 240 extended colours', () => {
    for (const id of concrete) {
      const ext = getTerminalTheme(id as never).xterm.extendedAnsi!;
      expect(ext, `theme ${id}`).toHaveLength(240);
      for (const c of ext) expect(c).toMatch(/^#[0-9a-f]{6}$/i);
    }
  });

  it('defines all 16 named ANSI slots plus fg/bg/cursor', () => {
    for (const id of concrete) {
      const x = getTerminalTheme(id as never).xterm as Record<string, unknown>;
      for (const k of ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white',
        'brightBlack', 'brightRed', 'brightGreen', 'brightYellow',
        'brightBlue', 'brightMagenta', 'brightCyan', 'brightWhite',
        'background', 'foreground', 'cursor']) {
        expect(x[k], `${id}.${k}`).toMatch(/^#[0-9a-f]{6}$/i);
      }
    }
  });

  it('classifies light and dark grounds correctly', () => {
    expect(getTerminalTheme('light').light).toBe(true);
    expect(getTerminalTheme('solarized-light').light).toBe(true);
    expect(getTerminalTheme('dark').light).toBe(false);
    expect(getTerminalTheme('nord').light).toBe(false);
    expect(getTerminalTheme('gruvbox-dark').light).toBe(false);
  });

  // The per-cell safety net. A static palette cannot see which fg lands on which
  // bg; xterm.js can, so light grounds lean on it and dark grounds leave the
  // authors' own colours alone.
  it('enables minimumContrastRatio on light grounds only', () => {
    expect(getTerminalTheme('light').minimumContrastRatio).toBeGreaterThanOrEqual(4.5);
    expect(getTerminalTheme('solarized-light').minimumContrastRatio).toBeGreaterThanOrEqual(4.5);
    expect(getTerminalTheme('dark').minimumContrastRatio).toBe(1);
  });
});

// Anyone who never opens the setting must see exactly what they saw before.
// These are the values that were hardcoded in TerminalTile/UnifiedTerminalTile.
describe('the default dark palette is unchanged', () => {
  it('matches the previously hardcoded TERM_THEME', () => {
    const x = getTerminalTheme('dark').xterm as Record<string, string>;
    expect(x.background).toBe('#0A0A0C');
    expect(x.foreground).toBe('#E2E8F0');
    expect(x.cursor).toBe('#6366F1');
    expect(x.black).toBe('#1E2330');
    expect(x.red).toBe('#EF4444');
    expect(x.green).toBe('#22C55E');
    expect(x.yellow).toBe('#F59E0B');
    expect(x.blue).toBe('#6366F1');
    expect(x.magenta).toBe('#A855F7');
    expect(x.cyan).toBe('#06B6D4');
    expect(x.white).toBe('#E2E8F0');
    expect(x.brightBlack).toBe('#64748B');
    expect(x.brightWhite).toBe('#F1F5F9');
  });
});

// ── the 256 cube ────────────────────────────────────────────────────────────

describe('buildExtendedAnsi (dark)', () => {
  const ext = buildExtendedAnsi(false);
  // Indices are offset by 16: ext[0] is colour 16.
  const at = (n: number) => ext[n - 16].toLowerCase();

  // On a dark ground the cube must be the REAL xterm palette, untouched —
  // it is what these TUIs were designed against.
  it('reproduces the standard xterm cube exactly', () => {
    expect(at(16)).toBe('#000000');
    expect(at(21)).toBe('#0000ff');
    expect(at(46)).toBe('#00ff00');
    expect(at(196)).toBe('#ff0000');
    expect(at(231)).toBe('#ffffff');
  });

  it('reproduces the standard 24-step grey ramp', () => {
    expect(at(232)).toBe('#080808');
    expect(at(255)).toBe('#eeeeee');
  });
});

describe('buildExtendedAnsi (light)', () => {
  const ext = buildExtendedAnsi(true);
  const at = (n: number) => ext[n - 16];
  const WHITE = '#FFFFFF';

  // The actual failure this exists to prevent: these are indices observed in
  // real traffic. On a light ground the untransformed cube renders them as
  // white-on-white.
  it('keeps colours seen in real output visible on white', () => {
    for (const idx of [231, 255, 153, 246, 216, 174, 44]) {
      expect(contrastRatio(at(idx), WHITE), `index ${idx}`).toBeGreaterThan(2);
    }
  });

  it('caps every cube entry below the light-ground luminance ceiling', () => {
    for (let i = 0; i < 216; i++) {
      expect(relativeLuminance(ext[i]), `cube index ${i + 16}`).toBeLessThanOrEqual(0.46);
    }
  });

  // The grey ramp is ordinal — 236 means "barely there", 254 means "prominent".
  // Capping would crush its top half into one smear and destroy that ordering,
  // so it is mirrored instead.
  it('mirrors rather than crushes the grey ramp', () => {
    expect(at(232).toLowerCase()).toBe('#eeeeee'); // was near-black, now near-white
    expect(at(255).toLowerCase()).toBe('#080808'); // was near-white, now near-black
  });

  it('keeps the grey ramp strictly monotonic so steps stay distinguishable', () => {
    const greys = ext.slice(216).map(relativeLuminance);
    for (let i = 1; i < greys.length; i++) {
      expect(greys[i], `grey step ${i}`).toBeLessThan(greys[i - 1]);
    }
  });

  it('leaves already-dark cube entries untouched', () => {
    expect(at(16).toLowerCase()).toBe('#000000');
  });
});

// ── colour maths ────────────────────────────────────────────────────────────

describe('capLuminance', () => {
  it('leaves colours already under the ceiling alone', () => {
    expect(capLuminance('#000000', 0.45)).toBe('#000000');
    expect(capLuminance('#123456', 0.45)).toBe('#123456');
  });

  it('brings bright colours down to the ceiling', () => {
    const capped = capLuminance('#FFFFFF', 0.45);
    expect(relativeLuminance(capped)).toBeLessThanOrEqual(0.46);
    expect(relativeLuminance(capped)).toBeGreaterThan(0.40);
  });

  // Only lightness may move. If hue drifted, a themed terminal would recolour
  // the author's output rather than re-light it.
  it('preserves hue by keeping the channel ratio', () => {
    const capped = capLuminance('#00FFFF', 0.2);
    const [r, g, b] = parseHex(capped);
    expect(r).toBe(0);
    expect(g).toBe(b);
  });
});

describe('colour helpers', () => {
  it('computes known luminances', () => {
    expect(relativeLuminance('#000000')).toBeCloseTo(0, 5);
    expect(relativeLuminance('#FFFFFF')).toBeCloseTo(1, 5);
  });

  it('computes the known black/white contrast ratio', () => {
    expect(contrastRatio('#000000', '#FFFFFF')).toBeCloseTo(21, 1);
  });

  it('parses both 3- and 6-digit hex', () => {
    expect(parseHex('#fff')).toEqual([255, 255, 255]);
    expect(parseHex('#0A0A0C')).toEqual([10, 10, 12]);
  });

  it('builds rgba strings for the transparent live pane', () => {
    expect(withAlpha('#0A0A0C', 0)).toBe('rgba(10, 10, 12, 0)');
  });

  it('classifies backgrounds', () => {
    expect(isLightBackground('#FFFFFF')).toBe(true);
    expect(isLightBackground('#0A0A0C')).toBe(false);
    expect(isLightBackground('#FDF6E3')).toBe(true);
  });
});
