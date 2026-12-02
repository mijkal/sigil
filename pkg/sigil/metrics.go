package sigil

// HostInfo is static host information, collected once per connection (it does
// not change while a host stays up). Bytes are absolute, not KiB/MiB.
type HostInfo struct {
	OS        string `json:"os"`         // "linux" | "darwin"
	OSPretty  string `json:"os_pretty"`  // e.g. "Debian GNU/Linux 13 (trixie)", "macOS 15.1"
	Kernel    string `json:"kernel"`     // uname -r
	Arch      string `json:"arch"`       // uname -m
	CPUModel  string `json:"cpu_model"`  // e.g. "Intel(R) Core(TM) i7-8850H"
	Cores     int    `json:"cores"`      // logical cores
	MemTotal  int64  `json:"mem_total"`  // bytes
	DiskTotal int64  `json:"disk_total"` // bytes, filesystem mounted at /
	HasPSI    bool   `json:"has_psi"`    // Linux Pressure Stall Info present (false on macOS)
}

// ProcInfo is one entry in the top-processes list.
type ProcInfo struct {
	CPU  float64 `json:"cpu"`  // percent
	Mem  float64 `json:"mem"`  // percent
	Name string  `json:"name"` // command
}

// MetricSample is a point-in-time resource reading. PSI fields are -1 when the
// host has no Pressure Stall Info (macOS). Network counters are cumulative
// interface totals; the client derives rates by differencing adjacent samples.
type MetricSample struct {
	T         int64   `json:"t"` // unix seconds
	Load1     float64 `json:"load1"`
	Load5     float64 `json:"load5"`
	Load15    float64 `json:"load15"`
	PSICPU    float64 `json:"psi_cpu"`    // "some" avg10, Linux only (-1 = N/A)
	PSIMem    float64 `json:"psi_mem"`    // "some" avg10, Linux only (-1 = N/A)
	MemUsed   int64   `json:"mem_used"`   // bytes
	MemTotal  int64   `json:"mem_total"`  // bytes
	SwapUsed  int64   `json:"swap_used"`  // bytes
	SwapTotal int64   `json:"swap_total"` // bytes
	DiskUsed  int64   `json:"disk_used"`  // bytes (on /)
	DiskTotal int64   `json:"disk_total"` // bytes (on /)
	NetRx     int64   `json:"net_rx"`     // cumulative bytes received
	NetTx     int64   `json:"net_tx"`     // cumulative bytes transmitted
}

// MountInfo is one mounted filesystem. Mounts are probed on a slower cadence
// than MetricSample (they rarely change, and df on a network share can block).
// Sizes are absolute bytes; they are zero when State is not "ok".
type MountInfo struct {
	Mountpoint string   `json:"mountpoint"`
	Source     string   `json:"source"`  // device or remote, e.g. /dev/nvme0n1p2, //nas/Media, server:/export
	FSType     string   `json:"fstype"`  // ext4, xfs, btrfs, zfs, apfs, cifs, nfs4, …
	Options    string   `json:"options"` // comma-separated mount options as reported by the host
	Role       string   `json:"role"`    // "system" (/) | "local" | "network"
	Network    bool     `json:"network"` // remote filesystem
	ReadOnly   bool     `json:"read_only"`
	Also       []string `json:"also,omitempty"`      // other mountpoints of the same filesystem (bind mounts)
	AlsoMore   int      `json:"also_more,omitempty"` // further bind mounts beyond Also
	Label      string   `json:"label,omitempty"`     // volume/filesystem label
	// Media facts about the backing disk, when the host can tell us.
	Model      string `json:"model,omitempty"`      // e.g. "Samsung SSD 980 PRO 1TB", "QEMU HARDDISK"
	Transport  string `json:"transport,omitempty"`  // nvme, sata, usb, "Apple Fabric", USB, Thunderbolt, …
	Rotational *bool  `json:"rotational,omitempty"` // true = spinning disk, false = SSD, nil = unknown
	External   bool   `json:"external,omitempty"`
	Encrypted  bool   `json:"encrypted,omitempty"`
	// SharedContainer: an APFS volume sharing its container's space with
	// sibling volumes. Used is this volume's own share; Total − Avail − Used is
	// what the siblings hold. ("/" on macOS reports the whole container.)
	SharedContainer bool  `json:"shared_container,omitempty"`
	Total           int64 `json:"total"`
	Used            int64 `json:"used"`
	Avail           int64 `json:"avail"`
	InodesTotal     int64 `json:"inodes_total,omitempty"` // 0 when the fs has no fixed inode table (btrfs, zfs, apfs)
	InodesUsed      int64 `json:"inodes_used,omitempty"`
	// State: "ok", "timeout" (df did not answer — a hung network mount), or
	// "skip" (recently timed out; not re-probed until the back-off expires).
	State string `json:"state"`
}

// Health levels for the sidebar badge.
const (
	HealthHealthy = "healthy"
	HealthWarn    = "warn"
	HealthErr     = "err"
	HealthUnknown = "unknown" // host unreachable / never probed
)

// HostMetrics is the full metrics view for one host, served over REST
// (/hosts/{name}/metrics) and pushed over WS (metrics.update).
type HostMetrics struct {
	Host    string         `json:"host"`
	Health  string         `json:"health"`
	Info    HostInfo       `json:"info"`
	Current MetricSample   `json:"current"`
	History []MetricSample `json:"history"` // ring buffer, oldest → newest
	Procs   []ProcInfo     `json:"procs"`
	// Mounts lists the host's real filesystems (root, local disks, network
	// shares), refreshed about once a minute. MountsAt is the unix time of
	// that probe; 0 until the first one completes.
	Mounts   []MountInfo `json:"mounts"`
	MountsAt int64       `json:"mounts_at"`
	Stale    bool        `json:"stale"`           // last probe failed; data is prior-good
	Error    string      `json:"error,omitempty"` // last probe error, if any
}
