import { TERMINAL_THEME_IDS, themeLabel, getTerminalTheme, resolveTerminalThemeId } from '../lib/termThemes';
import { useTheme } from '../hooks/useTheme';
import { useTerminalStore } from '../stores/terminalStore';

// A palette picker plus a live swatch of what it actually looks like. The
// swatch matters more than usual here: the names are conventions ("Nord",
// "Gruvbox") that mean nothing unless you already know them, and the whole
// point of the setting is how the terminal looks.

interface Props {
  /** Current value. '' means "inherit" when `inheritLabel` is given. */
  value: string;
  onChange: (id: string) => void;
  /** When set, prepends an inherit option carrying the empty-string value. */
  inheritLabel?: string;
  id?: string;
}

export function TerminalThemeSelect({ value, onChange, inheritLabel, id }: Props) {
  const { resolvedTheme } = useTheme();
  const globalId = useTerminalStore(s => s.themeId);

  // Preview what this choice ACTUALLY resolves to, running the same cascade the
  // terminal will: an inherit or `auto` selection has no palette of its own, so
  // showing a neutral swatch would tell you nothing.
  const previewId = inheritLabel
    ? resolveTerminalThemeId(globalId, value, resolvedTheme)
    : resolveTerminalThemeId(value, null, resolvedTheme);
  const preview = getTerminalTheme(previewId);

  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
      <select
        id={id}
        value={value}
        onChange={e => onChange(e.target.value)}
        style={{
          flex: 1, minWidth: 0, fontSize: 13, padding: '5px 8px', borderRadius: 6,
          background: 'var(--color-panel-alt)', color: 'var(--color-text)',
          border: '1px solid var(--color-border)', outline: 'none', cursor: 'pointer',
        }}
      >
        {inheritLabel && <option value="">{inheritLabel}</option>}
        {TERMINAL_THEME_IDS.map(t => (
          <option key={t} value={t}>{themeLabel(t)}</option>
        ))}
      </select>

      <ThemeSwatch bg={preview.background} fg={preview.foreground} theme={preview} />
    </div>
  );
}

function ThemeSwatch({ bg, fg, theme }: {
  bg: string; fg: string; theme: ReturnType<typeof getTerminalTheme>;
}) {
  const x = theme.xterm as Record<string, string>;
  return (
    <div
      title={theme.label}
      aria-hidden
      style={{
        display: 'flex', alignItems: 'center', gap: 3, flexShrink: 0,
        background: bg, color: fg, border: '1px solid var(--color-border)',
        borderRadius: 5, padding: '4px 7px', fontFamily: 'var(--font-mono)', fontSize: 11,
      }}
    >
      <span style={{ opacity: 0.9 }}>Aa</span>
      {[x.red, x.green, x.yellow, x.blue, x.magenta, x.cyan].map((c, i) => (
        <span key={i} style={{ width: 7, height: 7, borderRadius: '50%', background: c }} />
      ))}
    </div>
  );
}
