package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// 2026-10-06 regression. one host was forking ~250 processes a second and every
// sigil operation on it crawled. ~70/s of those were one hub SSH connection
// running the pipe-log size check, once per pipedSessions entry per minute —
// and the set held thousands of hostsh-* sessions that had exited days
// earlier, because only an explicit API destroy ever removed an entry.
//
// Two things are pinned here: the trim costs one exec per HOST no matter how
// many sessions the set holds, and the command really does trim in place.

func TestPipedHostsIsOnePerHostNotPerSession(t *testing.T) {
	var ids []string
	for i := 0; i < 3000; i++ {
		ids = append(ids, "alpha:hostsh-"+strings.Repeat("a", i%7+1)+string(rune('a'+i%26)))
	}
	ids = append(ids, "beta:general", "beta:build", "no-colon", ":leading")

	got := pipedHosts(ids)
	sort.Strings(got)
	if strings.Join(got, ",") != "alpha,beta" {
		t.Fatalf("pipedHosts = %v, want exactly [alpha beta]: the trim loop "+
			"spawns one SSH exec per element, so this must not scale with sessions", got)
	}
}

func TestPipeLogTrimCmdNamesNoSession(t *testing.T) {
	cmd := pipeLogTrimCmd(pipeLogMaxBytes)
	if strings.Contains(cmd, "stat -c") {
		t.Fatal("trim must not size files with `stat -c`: it forks per file and is GNU-only (never trimmed on macOS targets)")
	}
	if !strings.Contains(cmd, "-size +52428800c") {
		t.Fatalf("trim command lost its size filter: %s", cmd)
	}
}

func TestPipeLogTrimCmdTruncatesOversizedLogsInPlace(t *testing.T) {
	if _, err := exec.LookPath("find"); err != nil {
		t.Skip("no find on this machine")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".local", "share", "sigil", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(dir, "big.log")
	small := filepath.Join(dir, "small.log")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", 4000)+"TAIL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(small, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(big)

	c := exec.Command("sh", "-c", pipeLogTrimCmd(1024))
	c.Env = append(os.Environ(), "HOME="+home)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("trim command failed: %v\n%s", err, out)
	}

	data, _ := os.ReadFile(big)
	if len(data) != 1024 || !strings.HasSuffix(string(data), "TAIL") {
		t.Fatalf("big.log: got %d bytes (suffix ok=%v), want the last 1024", len(data), strings.HasSuffix(string(data), "TAIL"))
	}
	after, _ := os.Stat(big)
	if !os.SameFile(before, after) {
		t.Fatal("big.log was replaced, not truncated in place: the pipe-pane writer's O_APPEND fd would be orphaned")
	}
	if data, _ := os.ReadFile(small); string(data) != "keep me" {
		t.Fatalf("small.log was touched: %q", data)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*.trim.*"))
	if len(left) != 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}
