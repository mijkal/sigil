package metrics

import (
	"bufio"
	"sort"
	"strings"
	"time"

	sigil "sigil.dev/sigil/pkg/sigil"
)

// Mount discovery.
//
// Mounts change rarely and `df` on a network filesystem can block, so this is
// a separate, slower probe (mountInterval) with its own in-flight guard: a hung
// NFS/CIFS mount can never stall the 5s resource probe.
//
// Hang safety, in layers:
//   - The mount list itself comes from /proc/self/mountinfo (Linux) or
//     `mount` (macOS) — neither touches the filesystems.
//   - Each `df` runs in a detached background job that writes its result to a
//     temp file and renames it into place when done. The script waits at most
//     mountDFWait for those files, then reports whatever arrived; a mount whose
//     df did not finish is reported state=timeout, with no sizes.
//   - The collector remembers timed-out network mounts and skips their df for
//     mountSkipFor, so a dead share does not leave a new stuck df (unkillable
//     in D state) behind on every probe.

const (
	mountInterval = 60 * time.Second
	mountSkipFor  = 10 * time.Minute
)

// mountProbeHeader returns the shared shell prologue: the skip list and the
// detached df runner. SKIP holds newline-separated mountpoints to not df.
func mountProbeHeader(skip []string) string {
	var b strings.Builder
	b.WriteString("SKIP='")
	for _, s := range skip {
		// Mountpoints come from our own previous probe output; strip any quote
		// so the literal cannot be broken out of.
		b.WriteString(strings.ReplaceAll(s, "'", ""))
		b.WriteString("\n")
	}
	b.WriteString("'\n")
	b.WriteString("_US=$(printf '\\037')\n")
	b.WriteString(mountRunner)
	return b.String()
}

// mountRunner reads candidate lines from the platform lister (_mlist). Fields
// are separated by ASCII US (\037), not TAB: TAB is IFS whitespace, so `read`
// would collapse consecutive empty fields and shift every later column.
//
//	mp  src  fstype  opts  net  also  label  rota  tran  model  extra
//
// starts one detached df per mountpoint, waits up to 5s in total, then prints
// one MNT line per mount with sizes appended. Field order of MNT lines is what
// parseMounts expects.
const mountRunner = `
_md=$(mktemp -d 2>/dev/null || { mkdir -p /tmp/sigil-mnt.$$ && echo /tmp/sigil-mnt.$$; })
trap 'rm -rf "$_md"' EXIT
_mdf() {
  # $1=index $2=mountpoint. Detached: stdio closed so a df stuck in D state
  # can't hold the SSH channel open.
  ( { df -Pk "$2" 2>/dev/null | tail -n 1; df -Pi "$2" 2>/dev/null | tail -n 1; } > "$_md/$1.t" && mv "$_md/$1.t" "$_md/$1" ) </dev/null >/dev/null 2>&1 &
}
_mn=0
while IFS="$_US" read -r mp src fst opts net also label rota tran model extra; do
  [ -n "$mp" ] || continue
  _mn=$((_mn+1))
  printf '%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\n' "$mp" "$src" "$fst" "$opts" "$net" "$also" "$label" "$rota" "$tran" "$model" "$extra" > "$_md/$_mn.m"
  if [ "$net" = 1 ] && printf '%s\n' "$SKIP" | grep -qxF -- "$mp"; then
    : > "$_md/$_mn.skip"
  else
    _mdf "$_mn" "$mp"
  fi
done <<_SIGIL_MOUNTS_
$(_mlist)
_SIGIL_MOUNTS_
_w=0
while [ $_w -lt 25 ]; do
  _pend=0; _i=1
  while [ $_i -le $_mn ]; do
    [ -e "$_md/$_i" ] || [ -e "$_md/$_i.skip" ] || _pend=1
    _i=$((_i+1))
  done
  [ $_pend = 0 ] && break
  sleep 0.2 2>/dev/null || sleep 1
  _w=$((_w+1))
done
_i=1
while [ $_i -le $_mn ]; do
  _st=ok
  if [ -e "$_md/$_i.skip" ]; then _st=skip
  elif [ ! -e "$_md/$_i" ]; then _st=timeout
  fi
  # Sizes: on each df line, the first numeric triple followed by a capacity
  # column (N% or -) is blocks/used/avail — robust to spaces in the source or
  # mountpoint. Inodes the same, from the second line.
  _sz=$( [ "$_st" = ok ] && awk '{
      for (i=4;i<=NF;i++) if ($(i-3)~/^[0-9]+$/ && $(i-2)~/^[0-9]+$/ && $(i-1)~/^[0-9]+$/ && $i~/^([0-9]+%|-)$/) {
        if (NR==1) printf "%.0f\037%.0f\037%.0f", $(i-3)*1024, $(i-2)*1024, $(i-1)*1024
        else printf "\037%.0f\037%.0f", $(i-3), $(i-2)
        next
      }
    } END { }' "$_md/$_i" )
  printf 'MNT\037%s\037%s\037%s\n' "$_st" "$(cat "$_md/$_i.m")" "$_sz"
  _i=$((_i+1))
done
`

// linuxMountList emits candidate mounts from /proc/self/mountinfo. Pseudo and
// container-runtime filesystems are dropped; the same filesystem mounted more
// than once (bind mounts) collapses onto its shortest mountpoint, with the
// others listed in "also". Media facts come from lsblk when present (absent on
// busybox systems such as Synology — fields are then empty).
const linuxMountList = `
_mlist() {
awk '
BEGIN {
  split("tmpfs devtmpfs proc sysfs cgroup cgroup2 devpts mqueue overlay nsfs securityfs debugfs tracefs bpf pstore configfs fusectl hugetlbfs autofs binfmt_misc efivarfs ramfs rpc_pipefs squashfs nfsd selinuxfs fuse.lxcfs fuse.gvfsd-fuse fuse.portal tracefs aufs", v, " ")
  for (i in v) virt[v[i]] = 1
  split("nfs nfs4 cifs smb3 smbfs 9p fuse.sshfs sshfs fuse.rclone glusterfs ceph fuse.s3fs davfs fuse.davfs2 afs fuse.mergerfs.net", w, " ")
  for (i in w) net[w[i]] = 1
}
function unesc(s) { gsub(/\\040/, " ", s); gsub(/\\011/, " ", s); gsub(/\\012/, " ", s); gsub(/\\134/, "\\", s); return s }
{
  for (i = 7; i <= NF; i++) if ($i == "-") break
  t = $(i+1); src = $(i+2); mp = unesc($5); dev = $3; opts = $6
  if (t in virt) next
  if (mp ~ /^\/(proc|sys|dev|run|snap|var\/snap)(\/|$)/) next
  if (mp ~ /^\/var\/lib\/(docker|kubelet|containers|rancher|lxcfs|k0s)\//) next
  # Same filesystem mounted twice (bind mounts): keep the mount of the fs
  # root ($4 == "/") — that is the real one — then the shortest path.
  key = dev; r = ($4 == "/") ? 0 : 1
  if (key in best) {
    if (r < br[key] || (r == br[key] && length(mp) < length(best[key]))) { also[key] = also[key] (also[key] == "" ? "" : ",") best[key]; best[key] = mp; bsrc[key] = src; bt[key] = t; bo[key] = opts; br[key] = r }
    else also[key] = also[key] (also[key] == "" ? "" : ",") mp
    next
  }
  order[++n] = key; best[key] = mp; bsrc[key] = src; bt[key] = t; bo[key] = opts; br[key] = r; also[key] = ""
}
END {
  for (k = 1; k <= n; k++) {
    key = order[k]
    printf "%s\037%s\037%s\037%s\037%d\037%s\n", best[key], bsrc[key], bt[key], bo[key], (bt[key] in net) ? 1 : 0, also[key]
  }
}' "${SIGIL_MOUNTINFO:-/proc/self/mountinfo}" | while IFS="$_US" read -r mp src fst opts net also; do
  label= rota= tran= model=
  case "$src" in
    /dev/*)
      if command -v lsblk >/dev/null 2>&1; then
        _lb=$(lsblk -Pnso TYPE,ROTA,TRAN,LABEL,MODEL "$src" 2>/dev/null)
        label=$(printf '%s\n' "$_lb" | head -n 1 | sed -n 's/.*LABEL="\([^"]*\)".*/\1/p')
        _dk=$(printf '%s\n' "$_lb" | grep 'TYPE="disk"' | head -n 1)
        rota=$(printf '%s' "$_dk" | sed -n 's/.*ROTA="\([^"]*\)".*/\1/p')
        tran=$(printf '%s' "$_dk" | sed -n 's/.*TRAN="\([^"]*\)".*/\1/p')
        model=$(printf '%s' "$_dk" | sed -n 's/.*MODEL="\([^"]*\)".*/\1/p' | sed 's/ *$//')
      fi ;;
  esac
  printf '%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\n' "$mp" "$src" "$fst" "$opts" "$net" "$also" "$label" "$rota" "$tran" "$model" ""
done
}
`

// darwinMountList emits candidate mounts from `mount`. macOS mounts a dozen
// hidden APFS system volumes (Preboot, VM, simulator runtimes, cryptexes);
// they all carry "nobrowse" and are dropped, leaving what Finder shows. The
// sealed system volume "/" is reported with the APFS container's usage (its
// own "used" is only the read-only snapshot, ~3%, which hides a full Data
// volume) — see the "container" extra flag. Media facts via diskutil.
const darwinMountList = `
_mlist() {
mount | awk '
{
  line = $0
  on = index(line, " on "); if (on == 0) next
  src = substr(line, 1, on - 1)
  rest = substr(line, on + 4)
  p = 0; for (i = length(rest); i > 0; i--) if (substr(rest, i, 2) == " (") { p = i; break }
  if (p == 0) next
  mp = substr(rest, 1, p - 1)
  opts = substr(rest, p + 2); sub(/\)$/, "", opts); gsub(/, /, ",", opts); gsub(/,mounted by [^,]*/, "", opts)
  split(opts, o, ","); t = o[1]
  if (t == "devfs" || t == "autofs" || t == "devicefs" || t == "nullfs") next
  if (mp != "/" && opts ~ /(^|,)nobrowse(,|$)/) next
  net = (t ~ /^(smbfs|nfs|afpfs|webdav|cifs|osxfuse|macfuse)$/) ? 1 : 0
  sub(/^\/\/[^@\/]*@/, "//", src)
  printf "%s\037%s\037%s\037%s\037%d\037\n", mp, src, t, opts, net
}' | while IFS="$_US" read -r mp src fst opts net also; do
  label= rota= tran= model= extra=
  case "$src" in
    /dev/disk*)
      _di=$(diskutil info "$src" 2>/dev/null)
      _g() { printf '%s\n' "$_di" | sed -n "s|^ *$1: *||p" | head -n 1; }
      label=$(_g 'Volume Name')
      tran=$(_g 'Protocol')
      case "$(_g 'Solid State')" in Yes) rota=0 ;; No) rota=1 ;; esac
      model=$(_g 'Device / Media Name')
      [ "$(_g 'Device Location')" = External ] && extra="external"
      [ "$fst" = apfs ] && extra="${extra:+$extra,}container"
      [ "$(_g 'FileVault')" = Yes ] && extra="${extra:+$extra,}encrypted" ;;
  esac
  printf '%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\037%s\n' "$mp" "$src" "$fst" "$opts" "$net" "" "$label" "$rota" "$tran" "$model" "$extra"
done
}
`

// mountScript assembles the full probe for one platform.
func mountScript(darwin bool, skip []string) string {
	list := linuxMountList
	if darwin {
		list = darwinMountList
	}
	return list + mountProbeHeader(skip)
}

// parseMounts turns MNT lines into MountInfo, ordered: the root filesystem
// first, then local mounts, then network mounts, each by mountpoint.
func parseMounts(out string) []sigil.MountInfo {
	var mounts []sigil.MountInfo
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\x1f")
		if len(f) < 13 || f[0] != "MNT" {
			continue
		}
		// MNT state mp src fstype opts net also label rota tran model extra [size used avail [itotal iused]]
		m := sigil.MountInfo{
			State:      f[1],
			Mountpoint: f[2],
			Source:     f[3],
			FSType:     f[4],
			Options:    f[5],
			Network:    f[6] == "1",
			Label:      f[8],
			Transport:  f[10],
			Model:      strings.TrimSpace(f[11]),
		}
		if f[7] != "" {
			m.Also = strings.Split(f[7], ",")
		}
		switch f[9] {
		case "0":
			m.Rotational = boolPtr(false)
		case "1":
			m.Rotational = boolPtr(true)
		}
		for _, x := range strings.Split(f[12], ",") {
			switch x {
			case "external":
				m.External = true
			case "encrypted":
				m.Encrypted = true
			case "container":
				m.SharedContainer = true
			}
		}
		for _, o := range strings.Split(m.Options, ",") {
			if o == "ro" || o == "read-only" {
				m.ReadOnly = true
			}
		}
		if len(f) >= 16 {
			m.Total, m.Used, m.Avail = atoi64Safe(f[13]), atoi64Safe(f[14]), atoi64Safe(f[15])
		}
		if len(f) >= 18 {
			m.InodesTotal, m.InodesUsed = atoi64Safe(f[16]), atoi64Safe(f[17])
		}
		mounts = append(mounts, m)
	}
	return foldMounts(mounts)
}

// foldMounts applies platform semantics and sorts.
//
// APFS volumes share their container's free space, so each volume's own
// "used" is only its slice; the frontend draws the siblings' share as a second
// segment (Total − Avail − Used). "/" is special: it is a sealed read-only
// snapshot whose own "used" is just the OS (~13 GB of 500), while the user's
// data lives on the hidden /System/Volumes/Data in the same container. So "/"
// reports the whole container's usage — what Finder shows as the Mac's disk —
// and is not marked read-only (the disk as a whole is writable).
//
// Inode counts are dropped where they are meaningless: network shares report
// the server's numbers, and apfs/btrfs/zfs allocate inodes dynamically.
func foldMounts(ms []sigil.MountInfo) []sigil.MountInfo {
	out := ms[:0]
	for i := range ms {
		m := ms[i]
		// Tiny loop-backed images (e.g. Synology's auth-service scratch fs)
		// are implementation detail, not disks anyone manages.
		if strings.HasPrefix(m.Source, "/dev/loop") && m.Total > 0 && m.Total < 256<<20 {
			continue
		}
		switch {
		case m.Mountpoint == "/":
			m.Role = "system"
		case m.Network:
			m.Role = "network"
		default:
			m.Role = "local"
		}
		if m.SharedContainer && m.Mountpoint == "/" && m.Total > 0 {
			m.Used = m.Total - m.Avail
			m.ReadOnly = false
		}
		switch m.FSType {
		case "apfs", "btrfs", "zfs":
			m.InodesTotal, m.InodesUsed = 0, 0
		}
		if m.Network {
			m.InodesTotal, m.InodesUsed = 0, 0
		}
		if len(m.Also) > maxAlso {
			m.AlsoMore = len(m.Also) - maxAlso
			m.Also = m.Also[:maxAlso]
		}
		out = append(out, m)
	}
	ms = out
	rank := map[string]int{"system": 0, "local": 1, "network": 2}
	sort.SliceStable(ms, func(a, b int) bool {
		if rank[ms[a].Role] != rank[ms[b].Role] {
			return rank[ms[a].Role] < rank[ms[b].Role]
		}
		return ms[a].Mountpoint < ms[b].Mountpoint
	})
	return ms
}

// maxAlso caps the bind-mount list: a Synology volume can carry dozens of
// container bind mounts, which would swamp the UI.
const maxAlso = 4

// usedForHealth is the space that is really gone on m's backing store: for an
// APFS volume that is the whole container, not just its own slice.
func usedForHealth(m sigil.MountInfo) int64 {
	if m.SharedContainer {
		return m.Total - m.Avail
	}
	return m.Used
}

func boolPtr(b bool) *bool { return &b }
