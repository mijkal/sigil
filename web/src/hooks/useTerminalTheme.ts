import { useEffect } from 'react';
import { useTerminalStore } from '../stores/terminalStore';
import { useSessionColorStore, scopeKeyFor } from '../stores/sessionColorStore';
import { useTheme } from './useTheme';
import { resolveTerminalTheme, type ResolvedTerminalTheme } from '../lib/termThemes';

/**
 * The one place the three inputs are combined: per-session override (shared,
 * server-side) → global default (per-browser) → site light/dark.
 *
 * Subscribing to the site theme here is what makes `auto` live: the hook
 * re-renders on a site theme flip, so callers reassign the palette instead of
 * having to remount the terminal and lose its buffer.
 */
export function useResolvedTerminalTheme(host?: string, session?: string): ResolvedTerminalTheme {
  const globalId = useTerminalStore(s => s.themeId);
  const { resolvedTheme } = useTheme();
  const override = useSessionColorStore(s =>
    host && session ? s.termThemes[scopeKeyFor(host, session)] : undefined);
  return resolveTerminalTheme(globalId, override, resolvedTheme);
}

/** The override as stored — `undefined` means "inherit the global default". */
export function useSessionThemeOverride(host?: string, session?: string): string | undefined {
  return useSessionColorStore(s =>
    host && session ? s.termThemes[scopeKeyFor(host, session)] : undefined);
}

/**
 * Publish the GLOBAL default palette onto the document as CSS vars, for chrome
 * that is not tied to one session (the pane sigil backdrop reads
 * --term-ink-wash). Per-session panes paint their own resolved colour inline;
 * this is the fallback, not the source of truth.
 */
export function useTerminalThemeCssVars(): void {
  const globalId = useTerminalStore(s => s.themeId);
  const { resolvedTheme } = useTheme();
  const theme = resolveTerminalTheme(globalId, null, resolvedTheme);
  useEffect(() => {
    const el = document.documentElement;
    el.style.setProperty('--term-bg', theme.background);
    el.style.setProperty('--term-fg', theme.foreground);
    el.style.setProperty('--term-ink-wash', theme.inkWash);
  }, [theme]);
}
