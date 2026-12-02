package metrics

import (
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runLikeSSHD runs a probe the way sshd does: `sh -s` in its own session, the
// script on stdin, and stdout collected until EOF.
func runLikeSSHD(t *testing.T, script string) (string, time.Duration, error) {
	t.Helper()
	cmd := exec.Command("sh", "-s")
	cmd.Stdin = strings.NewReader(script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	start := time.Now()
	out, err := cmd.Output()
	return string(out), time.Since(start), err
}

func TestWatchdogKillsHungProbe(t *testing.T) {
	// A hung child (sleep) stands in for netstat stalling on an overloaded Mac.
	out, took, err := runLikeSSHD(t, watchdog(2)+"echo started\nsleep 30\necho never\n")
	if err == nil {
		t.Fatalf("expected the probe to be killed, got clean exit after %s", took)
	}
	if took > 6*time.Second {
		t.Fatalf("watchdog fired too late: %s", took)
	}
	if !strings.Contains(out, "started") || strings.Contains(out, "never") {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestWatchdogDoesNotDelayNormalProbe(t *testing.T) {
	// The watchdog must not hold stdout open: a fast probe returns fast.
	out, took, err := runLikeSSHD(t, watchdog(10)+"echo T=1\n")
	if err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	if strings.TrimSpace(out) != "T=1" {
		t.Fatalf("unexpected output %q", out)
	}
	if took > 3*time.Second {
		t.Fatalf("normal probe held open by watchdog: %s", took)
	}
}

func TestInflightGuard(t *testing.T) {
	c := New(nil, nil)
	if !c.tryBegin(c.inflight, "h") {
		t.Fatal("first probe should start")
	}
	if c.tryBegin(c.inflight, "h") {
		t.Fatal("second probe must be skipped while the first is running")
	}
	if !c.tryBegin(c.inflight, "other") {
		t.Fatal("guard must be per host")
	}
	c.end(c.inflight, "h")
	if !c.tryBegin(c.inflight, "h") {
		t.Fatal("probe should start again once the previous one ended")
	}
}
