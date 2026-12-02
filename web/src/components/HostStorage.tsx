// HostStorage — every real filesystem on a host, for the stats popover.
//
// Each mount is a compact two-line row: what it is (icon, mountpoint, label,
// filesystem type, flags) and how full it is (bar + used/total). Clicking a
// row opens its details: source, media, mount options, inodes, bind mounts.
// Rows group as System → Local → Network, matching the backend's sort order.
import { useState } from 'react';
import type { CSSProperties } from 'react';
import type { MountInfo } from '../types';
import { UsageBar, fmtBytes } from './MetricCharts';
import { DriveIcon, NetDriveIcon, ChevronIcon } from './icons';

function pctColor(pct: number): string {
  if (pct > 95) return 'var(--color-danger)';
  if (pct > 85) return 'var(--color-warning)';
  return 'var(--color-info)';
}

/** Space consumed on the backing store — for APFS, the whole container. */
function consumed(m: MountInfo): number {
  return m.shared_container ? m.total - m.avail : m.used;
}

/** Plain-language media description, e.g. "NVMe SSD", "USB HDD", "Virtual disk". */
export function mediaLabel(m: MountInfo): string {
  const model = m.model ?? '';
  const tran = (m.transport ?? '').toLowerCase();
  if (/qemu|vbox|vmware|virtual|xen/i.test(model) || tran === 'virtio') return 'Virtual disk';
  let kind = '';
  if (m.rotational === true) kind = 'HDD';
  else if (m.rotational === false) kind = tran === 'nvme' ? 'NVMe SSD' : 'SSD';
  else if (tran === 'nvme') kind = 'NVMe';
  let bus = '';
  if (tran === 'usb') bus = 'USB';
  else if (tran === 'thunderbolt') bus = 'Thunderbolt';
  else if (tran === 'apple fabric') bus = 'Internal';
  const out = [bus, kind].filter(Boolean).join(' ');
  return out || (m.external ? 'External disk' : '');
}

function roleTitle(role: MountInfo['role']): string {
  return role === 'system' ? 'System' : role === 'local' ? 'Local' : 'Network';
}

export function HostStorage({ mounts }: { mounts: MountInfo[] }) {
  const [open, setOpen] = useState<string | null>(null);

  const local = mounts.filter((m) => !m.network && m.state === 'ok');
  const localTotal = local.reduce((a, m) => a + m.total, 0);
  const localFree = local.reduce((a, m) => a + m.avail, 0);
  const groups = (['system', 'local', 'network'] as const)
    .map((role) => ({ role, items: mounts.filter((m) => m.role === role) }))
    .filter((g) => g.items.length > 0);
  const showGroupHeads = groups.length > 1;

  return (
    <div style={st.section}>
      <div style={st.headRow}>
        <span style={st.label}>STORAGE · {mounts.length} {mounts.length === 1 ? 'mount' : 'mounts'}</span>
        {localTotal > 0 && (
          <span style={st.label} title="Free space across local filesystems">
            {fmtBytes(localFree)} free local
          </span>
        )}
      </div>
      {groups.map((g) => (
        <div key={g.role} style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
          {showGroupHeads && <div style={st.groupHead}>{roleTitle(g.role)}</div>}
          {g.items.map((m) => (
            <MountRow
              key={m.mountpoint}
              m={m}
              open={open === m.mountpoint}
              onToggle={() => setOpen((o) => (o === m.mountpoint ? null : m.mountpoint))}
            />
          ))}
        </div>
      ))}
    </div>
  );
}

function MountRow({ m, open, onToggle }: { m: MountInfo; open: boolean; onToggle: () => void }) {
  const ok = m.state === 'ok' && m.total > 0;
  const usedAll = consumed(m);
  const pct = ok ? (usedAll / m.total) * 100 : 0;
  // APFS: own share solid, sibling volumes faded. Elsewhere one solid segment.
  const ownPct = ok ? (m.used / m.total) * 100 : 0;
  const color = m.network ? 'var(--color-muted)' : pctColor(pct);
  const Icon = m.network ? NetDriveIcon : DriveIcon;
  const media = mediaLabel(m);

  return (
    <div style={{ ...st.row, ...(open ? st.rowOpen : null) }}>
      <button style={st.rowBtn} onClick={onToggle} aria-expanded={open} title={m.source}>
        <div style={st.line1}>
          <span style={{ color: 'var(--color-muted)', display: 'flex', flexShrink: 0 }}><Icon size={13} /></span>
          <span style={st.mp}>{m.mountpoint}</span>
          {m.label && m.label !== m.mountpoint.split('/').pop() && <span style={st.vlabel}>{m.label}</span>}
          <span style={{ flex: 1 }} />
          <span style={st.chip}>{m.fstype}</span>
          {m.read_only && <span style={st.chip} title="Mounted read-only">ro</span>}
          {m.encrypted && <span style={st.chip} title="Encrypted">enc</span>}
          <span style={{ color: 'var(--color-muted)', display: 'flex' }}><ChevronIcon open={open} size={9} /></span>
        </div>
        {ok ? (
          <>
            <UsageBar
              pct={m.shared_container ? ownPct : pct}
              extraPct={m.shared_container ? pct - ownPct : 0}
              color={color}
              height={5}
            />
            <div style={st.line3}>
              <span style={st.sub}>{media || m.source}</span>
              <span style={{ ...st.sub, color: m.network || pct <= 85 ? 'var(--color-muted)' : pctColor(pct), flexShrink: 0 }}>
                {fmtBytes(usedAll)} / {fmtBytes(m.total)} · {pct.toFixed(0)}%
              </span>
            </div>
          </>
        ) : (
          <div style={{ ...st.sub, color: 'var(--color-warning)' }}>
            {m.state === 'skip' ? 'not responding — retrying in a few minutes' : 'not responding (df timed out)'}
          </div>
        )}
      </button>
      {open && <MountDetails m={m} media={media} />}
    </div>
  );
}

function MountDetails({ m, media }: { m: MountInfo; media: string }) {
  const rows: [string, React.ReactNode][] = [];
  rows.push(['Source', m.source]);
  rows.push(['Type', `${m.fstype}${m.network ? ' · network' : ''}${m.read_only ? ' · read-only' : ''}`]);
  if (m.label) rows.push(['Label', m.label]);
  if (media || m.model) {
    rows.push(['Media', [media, m.model && media !== 'Virtual disk' ? m.model : m.model && `(${m.model})`].filter(Boolean).join(' ')]);
  }
  // Bus only when the media line doesn't already say it ("USB SSD").
  if (m.transport && !/virtio/i.test(m.transport) && !media.toLowerCase().includes(m.transport.toLowerCase())) {
    rows.push(['Bus', m.transport]);
  }
  if (m.state === 'ok' && m.total > 0) {
    rows.push(['Free', `${fmtBytes(m.avail)} of ${fmtBytes(m.total)}`]);
    if (m.shared_container && m.mountpoint !== '/') {
      rows.push(['Container', wrap(`APFS, shared — ${fmtBytes(m.used)} in this volume, ${fmtBytes(Math.max(0, m.total - m.avail - m.used))} in its siblings (faded)`)]);
    } else if (m.shared_container) {
      rows.push(['Container', wrap('APFS — includes the Data, VM and system volumes')]);
    }
  }
  if (m.inodes_total && m.inodes_total > 0) {
    const ip = ((m.inodes_used ?? 0) / m.inodes_total) * 100;
    rows.push(['Inodes', (
      <span style={{ color: ip > 85 ? pctColor(ip) : undefined }}>
        {ip.toFixed(0)}% · {(m.inodes_used ?? 0).toLocaleString()} / {m.inodes_total.toLocaleString()}
      </span>
    )]);
  }
  if (m.also?.length) {
    rows.push(['Also at', m.also.join(', ') + (m.also_more ? ` +${m.also_more} more` : '')]);
  }
  // macOS lists the fs type as the first "option"; drop the echo.
  rows.push(['Options', wrap(m.options.split(',').filter((o) => o && o !== m.fstype).join(', '))]);

  return (
    <div style={st.details}>
      {rows.map(([k, v]) => (
        <div key={k} style={{ display: 'contents' }}>
          <span style={st.dk}>{k}</span>
          <span style={st.dv}>{v}</span>
        </div>
      ))}
    </div>
  );
}

function wrap(text: string) {
  return <span style={{ whiteSpace: 'normal', wordBreak: 'break-word' }}>{text}</span>;
}

const st: Record<string, CSSProperties> = {
  section: { display: 'flex', flexDirection: 'column', gap: 6 },
  headRow: { display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 8 },
  label: { fontSize: 10, color: 'var(--color-muted)', fontFamily: 'var(--font-mono)', letterSpacing: 0.5 },
  groupHead: {
    fontSize: 9, color: 'var(--color-muted)', fontFamily: 'var(--font-mono)', letterSpacing: 0.8,
    textTransform: 'uppercase', opacity: 0.75, margin: '2px 0 0 2px',
  },
  row: { borderRadius: 6, border: '1px solid transparent' },
  rowOpen: { borderColor: 'var(--color-border)', background: 'color-mix(in srgb, var(--color-border) 25%, transparent)' },
  rowBtn: {
    all: 'unset', boxSizing: 'border-box', width: '100%', cursor: 'pointer',
    display: 'flex', flexDirection: 'column', gap: 3, padding: '4px 6px', borderRadius: 6,
  },
  line1: { display: 'flex', alignItems: 'center', gap: 5, minWidth: 0 },
  mp: {
    fontSize: 11.5, fontFamily: 'var(--font-mono)', color: 'var(--color-text)', fontWeight: 500,
    overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0, flexShrink: 1,
  },
  vlabel: {
    fontSize: 10, color: 'var(--color-muted)', overflow: 'hidden', textOverflow: 'ellipsis',
    whiteSpace: 'nowrap', minWidth: 0, flexShrink: 2,
  },
  chip: {
    fontSize: 9, fontFamily: 'var(--font-mono)', color: 'var(--color-muted)', flexShrink: 0,
    border: '1px solid var(--color-border)', borderRadius: 4, padding: '0 4px', lineHeight: '14px',
  },
  line3: { display: 'flex', justifyContent: 'space-between', gap: 8, minWidth: 0 },
  sub: {
    fontSize: 10, fontFamily: 'var(--font-mono)', color: 'var(--color-muted)',
    overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0,
  },
  details: {
    display: 'grid', gridTemplateColumns: 'auto 1fr', columnGap: 10, rowGap: 2,
    padding: '2px 8px 7px 26px', fontSize: 10.5, fontFamily: 'var(--font-mono)', alignItems: 'baseline',
  },
  dk: { color: 'var(--color-muted)', whiteSpace: 'nowrap' },
  dv: { color: 'var(--color-text)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0 },
};
