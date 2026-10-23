package sshpool

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"golang.org/x/crypto/ssh"
)

// isChannelExhausted decides whether NewSession grows the pool sideways or
// surfaces the error. Getting it wrong in either direction is bad: a false
// negative reproduces the outage it exists to fix (a host wedged at MaxSessions
// with discovery and capture-pane failing while established channels keep
// streaming, so panes go stale instead of visibly disconnecting), and a false
// positive dials a new connection on every unrelated transport error.
func TestIsChannelExhausted(t *testing.T) {
	exhausted := []error{
		// What x/crypto/ssh surfaces when sshd refuses the channel.
		&ssh.OpenChannelError{Reason: ssh.Prohibited, Message: "open failed"},
		// The wrapped/stringified form seen in the sigild logs during the incident.
		errors.New("ssh: rejected: connect failed (open failed)"),
		fmt.Errorf("new ssh session: %w",
			errors.New("ssh: rejected: connect failed (open failed)")),
		errors.New("ssh: rejected: administratively prohibited (open failed)"),
	}
	for _, err := range exhausted {
		if !isChannelExhausted(err) {
			t.Errorf("should be treated as channel exhaustion: %v", err)
		}
	}

	notExhausted := []error{
		nil,
		errors.New("ssh: handshake failed: no supported methods remain"),
		errors.New("dial tcp 192.0.2.1:22: connect: connection refused"),
		errors.New("ssh: unexpected packet in response to channel open"),
		errors.New("use of closed network connection"),
		errors.New("host \"a Linux host\" not connected"),
	}
	for _, err := range notExhausted {
		if isChannelExhausted(err) {
			t.Errorf("should NOT be treated as channel exhaustion: %v", err)
		}
	}
}

func TestNewSessionRejectsUnknownHost(t *testing.T) {
	p := &Pool{conns: map[string]*HostConn{}}
	if _, err := p.NewSession("nope"); err == nil {
		t.Fatal("expected an error for an unconnected host")
	}
}

func TestNewSessionRejectsDisconnectedHost(t *testing.T) {
	p := &Pool{conns: map[string]*HostConn{
		"h": {Connected: false},
	}}
	if _, err := p.NewSession("h"); err == nil {
		t.Fatal("expected an error for a host marked disconnected")
	}
}

func TestOverflowIsBounded(t *testing.T) {
	// The cap is what turns a channel LEAK into a visible error instead of an
	// unbounded dial loop against the host.
	if maxOverflowConns < 1 || maxOverflowConns > 16 {
		t.Errorf("maxOverflowConns = %d, want a small positive bound", maxOverflowConns)
	}
}

// A host can be marked connected in memory and be unusable in fact.
//
// On 2026-08-15 jupiter sat at status=error("EOF") for 12.5 hours with twelve
// live tmux sessions on it and sshd answering ssh from the sigild host itself.
// The reconnect loop logs every attempt and logged none in that window, because
// it skipped on IsConnected() — a bool set at dial time and cleared only by the
// keepalive goroutine, which returns for good on its first miss and is never
// restarted. One manual /connect fixed it instantly; nothing was wrong with the
// host. These pin the two halves of that.

func TestAliveIsFalseWithoutAClient(t *testing.T) {
	// The probe must never report a host healthy on the strength of a struct
	// existing — that is the same mistake as trusting Connected.
	p := &Pool{conns: map[string]*HostConn{"h": {Connected: true}}}
	if p.alive("h") {
		t.Fatal("alive() must be false when there is no client to ask")
	}
	if p.alive("missing") {
		t.Fatal("alive() must be false for an unknown host")
	}
}

func TestMarkDisconnectedClearsTheFlagAndRecordsWhy(t *testing.T) {
	// The reconnect loop reads the flag; the API reads the DB. If only one is
	// updated they disagree, which is precisely the 12.5-hour stall.
	p := &Pool{conns: map[string]*HostConn{"h": {Connected: true}}}
	cause := errors.New("liveness probe failed")
	p.markDisconnected("h", cause)
	if p.conns["h"].Connected {
		t.Fatal("markDisconnected must clear the in-memory flag")
	}
	if p.conns["h"].Err == nil {
		t.Fatal("markDisconnected must record the cause")
	}
	if p.IsConnected("h") {
		t.Fatal("IsConnected must follow markDisconnected")
	}
}

func TestMarkDisconnectedIsSafeForAnUnknownHost(t *testing.T) {
	// Called from the reconnect loop, which iterates config — a host in config
	// but never dialled has no conns entry, and a panic there would take the
	// loop down for every other host too.
	p := &Pool{conns: map[string]*HostConn{}}
	p.markDisconnected("never-dialled", errors.New("x"))
}

// ── overflow pruning ──────────────────────────────────────────────────────
//
// jupiter wedged twice on this, silently, for four days each time (2026-08-31
// and 2026-09-08..12): every session on the host returned an empty capture and
// sigild logged "all 5 connections at MaxSessions" on a 5s loop, while ssh,
// sshd and tmux on the target were all healthy. The cause was that `overflow`
// was append-only — a connection that died quietly stayed in the slice forever,
// failing every call, and once all the slots were corpses nothing short of a
// manual /disconnect could clear them. These tests pin both halves of the fix:
// a dead slot is dropped, and a merely-busy one is NOT.

type fakeConn struct {
	sessErr   error         // what NewSession returns (nil => hands back a session)
	aliveErr  error         // what SendRequest returns
	hang      chan struct{} // if set, SendRequest blocks until it is closed
	closed    bool
	sessCalls int
}

func (f *fakeConn) NewSession() (*ssh.Session, error) {
	f.sessCalls++
	if f.sessErr != nil {
		return nil, f.sessErr
	}
	return &ssh.Session{}, nil
}

func (f *fakeConn) SendRequest(string, bool, []byte) (bool, []byte, error) {
	if f.hang != nil {
		<-f.hang
	}
	return true, nil, f.aliveErr
}

func (f *fakeConn) Close() error { f.closed = true; return nil }

var (
	errRefused = errors.New("ssh: rejected: connect failed (open failed)")
	errDead    = errors.New("use of closed network connection")
)

func TestTakeOverflowSessionDropsDeadConnections(t *testing.T) {
	// The wedge itself: every slot dead. Without pruning the slice stays full
	// at maxOverflowConns and NewSession can never dial a replacement, so the
	// host never recovers on its own.
	dead := []*fakeConn{
		{sessErr: errDead},
		{sessErr: errDead},
		// The nastiest variant: sshd-style refusal from a connection that is
		// actually gone. Judged on the channel error alone this reads as "busy"
		// and the corpse keeps its slot.
		{sessErr: errRefused, aliveErr: errDead},
	}
	hc := &HostConn{}
	for _, c := range dead {
		hc.overflow = append(hc.overflow, c)
	}

	sess, err := hc.takeOverflowSession(zerolog.Nop(), "h")
	if sess != nil {
		t.Fatal("no connection could serve a session; expected nil")
	}
	if err == nil {
		t.Fatal("expected the last error to be reported for diagnostics")
	}
	if len(hc.overflow) != 0 {
		t.Fatalf("dead connections must be pruned, %d left", len(hc.overflow))
	}
	for i, c := range dead {
		if !c.closed {
			t.Errorf("pruned connection %d was not closed — that leaks the socket", i)
		}
	}
}

func TestTakeOverflowSessionKeepsBusyConnections(t *testing.T) {
	// A connection at MaxSessions is carrying live channels — pipe-pane sinks,
	// attached viewers. Dropping it would break all of them to fix nothing.
	busy := &fakeConn{sessErr: errRefused} // refuses channels, answers keepalive
	hc := &HostConn{overflow: []sshConn{busy}}

	if sess, _ := hc.takeOverflowSession(zerolog.Nop(), "h"); sess != nil {
		t.Fatal("a full connection cannot yield a session")
	}
	if len(hc.overflow) != 1 {
		t.Fatal("a busy-but-alive connection must keep its slot")
	}
	if busy.closed {
		t.Fatal("a busy connection must never be closed — that tears down live channels")
	}
}

func TestTakeOverflowSessionServesAndStopsProbing(t *testing.T) {
	// Serving must be cheap: this runs on the discovery path, so once a slot
	// hands back a session the rest are left alone rather than keepalive-probed.
	full := &fakeConn{sessErr: errRefused}
	good := &fakeConn{}
	spare := &fakeConn{}
	hc := &HostConn{overflow: []sshConn{full, good, spare}}

	sess, _ := hc.takeOverflowSession(zerolog.Nop(), "h")
	if sess == nil {
		t.Fatal("expected the healthy connection to serve the session")
	}
	if len(hc.overflow) != 3 {
		t.Fatalf("no connection was dead; all 3 should remain, got %d", len(hc.overflow))
	}
	if spare.sessCalls != 0 {
		t.Error("connections past the one that served should not be touched")
	}
}

func TestConnAlive(t *testing.T) {
	if connAlive(nil) {
		t.Error("a nil connection is not alive")
	}
	if !connAlive(&fakeConn{}) {
		t.Error("a connection that answers a keepalive is alive")
	}
	if connAlive(&fakeConn{aliveErr: errDead}) {
		t.Error("a connection that cannot answer a keepalive is not alive")
	}
}

func TestConnAliveTimesOutOnHungConnection(t *testing.T) {
	old := connAliveTimeout
	connAliveTimeout = 50 * time.Millisecond
	defer func() { connAliveTimeout = old }()

	hang := make(chan struct{})
	defer close(hang)
	start := time.Now()
	if connAlive(&fakeConn{hang: hang}) {
		t.Error("a connection that never answers a keepalive is not alive")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("connAlive blocked %v on a hung connection", d)
	}
}

func TestCloseHostConnRetiresEverything(t *testing.T) {
	// Connect used to overwrite the map entry and abandon the old HostConn, so
	// its clients stayed open holding channels on the target forever — a slow
	// bleed of the very MaxSessions budget this file exists to survive.
	a, b := &fakeConn{}, &fakeConn{}
	hc := &HostConn{Connected: true, overflow: []sshConn{a, b}}

	if err := closeHostConn(hc); err != nil {
		t.Fatalf("close: %v", err)
	}
	if hc.Connected {
		t.Error("a retired conn must not still read as connected")
	}
	if len(hc.overflow) != 0 {
		t.Error("overflow must be emptied, not just closed")
	}
	if !a.closed || !b.closed {
		t.Error("every overflow connection must be closed")
	}
	if err := closeHostConn(nil); err != nil {
		t.Errorf("closing a nil conn must be a no-op, got %v", err)
	}
}
