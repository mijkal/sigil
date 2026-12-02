package metrics

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sigil "sigil.dev/sigil/pkg/sigil"
)

// A mountinfo modelled on a real Docker VM: root + data disks, one bind mount
// of a data disk, a docker data mount with overlay layers beneath it, CIFS and
// NFS shares, and the usual pseudo filesystems that must be filtered out.
const mountinfoFixture = `22 1 0:21 / /sys rw,nosuid,nodev,noexec,relatime shared:7 - sysfs sysfs rw
23 1 0:22 / /proc rw,nosuid,nodev,noexec,relatime shared:12 - proc proc rw
25 1 0:5 / /dev rw,nosuid,relatime shared:2 - devtmpfs udev rw
27 1 0:25 / /run rw,nosuid,nodev,noexec,relatime shared:5 - tmpfs tmpfs rw
28 1 8:33 / / rw,relatime shared:1 - ext4 /dev/sdc1 rw,errors=remount-ro
40 28 8:1 / /mnt/backup-disk rw,relatime shared:21 - ext4 /dev/sda1 rw
41 28 8:16 / /srv/app rw,noatime shared:22 - ext4 /dev/sdb rw
42 28 8:16 /data /srv/app-data rw,noatime shared:22 - ext4 /dev/sdb rw
43 28 8:35 / /var/lib/docker rw,noatime shared:23 - ext4 /dev/sdc3 rw
50 43 0:60 / /var/lib/docker/overlay2/abc/merged rw,relatime - overlay overlay rw,lowerdir=x
51 28 0:51 / /mnt/Media\040Library ro,relatime shared:30 - cifs //192.0.2.10/Media rw,vers=3.1.1
52 28 0:52 / /mnt/dead-share rw,relatime shared:31 - cifs //192.0.2.10/Gone rw,vers=3.1.1
53 28 0:574 / /data/projects ro,relatime shared:32 - nfs4 192.0.2.20:/data/projects ro
`

// fakeDF answers like `df -Pk` / `df -Pi` for any path, and hangs (like df on
// a dead CIFS server) for /mnt/dead-share.
const fakeDF = `#!/bin/sh
for a; do p=$a; done
case "$p" in /mnt/dead-share) sleep 8 ;; esac
if [ "$1" = -Pi ]; then
  echo "Filesystem Inodes IUsed IFree IUse% Mounted on"
  echo "/dev/x 1000 250 750 25% $p"
else
  echo "Filesystem 1024-blocks Used Available Capacity Mounted on"
  echo "//192.0.2.10/My Share 1000 400 600 40% $p"
fi
`

func runMountScript(t *testing.T, skip []string) []sigil.MountInfo {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mountinfo"), []byte(mountinfoFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "df"), []byte(fakeDF), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-s")
	cmd.Stdin = strings.NewReader(mountScript(false, skip))
	cmd.Env = append(os.Environ(),
		"PATH="+dir+":"+os.Getenv("PATH"),
		"SIGIL_MOUNTINFO="+filepath.Join(dir, "mountinfo"),
	)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("mount script: %v\n%s", err, out)
	}
	return parseMounts(string(out))
}

func byMP(ms []sigil.MountInfo) map[string]sigil.MountInfo {
	m := make(map[string]sigil.MountInfo, len(ms))
	for _, x := range ms {
		m[x.Mountpoint] = x
	}
	return m
}

func TestMountScriptLinux(t *testing.T) {
	if testing.Short() {
		t.Skip("waits out the df deadline (~5s)")
	}
	start := time.Now()
	ms := runMountScript(t, nil)
	if took := time.Since(start); took > 7*time.Second {
		t.Fatalf("a hung df held the probe for %s; the deadline is ~5s", took)
	}

	got := byMP(ms)
	want := []string{"/", "/mnt/backup-disk", "/srv/app", "/var/lib/docker", "/mnt/Media Library", "/mnt/dead-share", "/data/projects"}
	if len(ms) != len(want) {
		var mps []string
		for _, m := range ms {
			mps = append(mps, m.Mountpoint)
		}
		t.Fatalf("mounts = %q, want %q", mps, want)
	}
	for _, mp := range want {
		if _, ok := got[mp]; !ok {
			t.Errorf("missing %s", mp)
		}
	}

	// Ordering: system, then local, then network.
	if ms[0].Mountpoint != "/" || ms[0].Role != "system" {
		t.Errorf("first mount = %+v, want / as system", ms[0])
	}
	if ms[len(ms)-1].Role != "network" {
		t.Errorf("network mounts should sort last")
	}

	root := got["/"]
	if root.FSType != "ext4" || root.Source != "/dev/sdc1" || root.State != "ok" {
		t.Errorf("root = %+v", root)
	}
	// Sizes come from the numeric triple before the capacity column, even
	// though the fake df's source contains a space.
	if root.Total != 1000*1024 || root.Used != 400*1024 || root.Avail != 600*1024 {
		t.Errorf("root sizes = %d/%d/%d", root.Total, root.Used, root.Avail)
	}
	if root.InodesTotal != 1000 || root.InodesUsed != 250 {
		t.Errorf("root inodes = %d/%d", root.InodesTotal, root.InodesUsed)
	}

	// Bind mount folds onto the filesystem-root mount.
	dd := got["/srv/app"]
	if len(dd.Also) != 1 || dd.Also[0] != "/srv/app-data" {
		t.Errorf("app also = %q, want [/srv/app-data]", dd.Also)
	}

	media := got["/mnt/Media Library"]
	if !media.Network || !media.ReadOnly || media.FSType != "cifs" {
		t.Errorf("media = %+v", media)
	}
	if media.InodesTotal != 0 {
		t.Errorf("network inodes should be dropped, got %d", media.InodesTotal)
	}
	if nfs := got["/data/projects"]; nfs.FSType != "nfs4" || !nfs.Network {
		t.Errorf("nfs = %+v", nfs)
	}

	dead := got["/mnt/dead-share"]
	if dead.State != "timeout" || dead.Total != 0 {
		t.Errorf("dead share = %+v, want state timeout, no sizes", dead)
	}
}

func TestMountScriptSkipsBackedOffShare(t *testing.T) {
	start := time.Now()
	ms := runMountScript(t, []string{"/mnt/dead-share"})
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("skipped share was still waited on (%s)", took)
	}
	if d := byMP(ms)["/mnt/dead-share"]; d.State != "skip" {
		t.Errorf("dead share state = %q, want skip", d.State)
	}
}

func TestFoldMountsDarwinRoot(t *testing.T) {
	// Real shape from a Mac: "/" is the sealed snapshot (13 GB "used" of
	// 494 GB) while the container has only 39 GB free.
	ms := foldMounts([]sigil.MountInfo{
		{Mountpoint: "/Volumes/Scratch", FSType: "apfs", SharedContainer: true, Total: 1000, Used: 600, Avail: 300, State: "ok"},
		{Mountpoint: "/", FSType: "apfs", SharedContainer: true, ReadOnly: true, Options: "apfs,sealed,local,read-only", Total: 494384795648, Used: 13760962560, Avail: 39187546112, InodesTotal: 9, State: "ok"},
	})
	root := ms[0]
	if root.Mountpoint != "/" {
		t.Fatalf("root should sort first, got %q", root.Mountpoint)
	}
	if root.Used != 494384795648-39187546112 {
		t.Errorf("root used = %d, want container usage", root.Used)
	}
	if root.ReadOnly {
		t.Error("macOS / should not be reported read-only")
	}
	if root.InodesTotal != 0 {
		t.Error("apfs inodes should be dropped")
	}
	// Non-root APFS keeps its own share; health counts the container.
	if ms[1].Used != 600 || usedForHealth(ms[1]) != 700 {
		t.Errorf("scratch used=%d health=%d", ms[1].Used, usedForHealth(ms[1]))
	}
}

func TestComputeHealthMounts(t *testing.T) {
	info := sigil.HostInfo{Cores: 4, HasPSI: true}
	s := sigil.MetricSample{DiskTotal: 100, DiskUsed: 10}
	full := sigil.MountInfo{Mountpoint: "/var/lib/docker", Total: 100, Used: 97, State: "ok"}
	if got := computeHealth(info, s, []sigil.MountInfo{full}); got != sigil.HealthErr {
		t.Errorf("full local data disk: %q, want err", got)
	}
	share := full
	share.Network = true
	if got := computeHealth(info, s, []sigil.MountInfo{share}); got != sigil.HealthHealthy {
		t.Errorf("full network share must not affect health: %q", got)
	}
	ro := full
	ro.ReadOnly = true
	if got := computeHealth(info, s, []sigil.MountInfo{ro}); got != sigil.HealthHealthy {
		t.Errorf("full read-only image must not affect health: %q", got)
	}
	inodes := sigil.MountInfo{Mountpoint: "/", Total: 100, Used: 10, InodesTotal: 100, InodesUsed: 90, State: "ok"}
	if got := computeHealth(info, s, []sigil.MountInfo{inodes}); got != sigil.HealthWarn {
		t.Errorf("inode exhaustion: %q, want warn", got)
	}
}
