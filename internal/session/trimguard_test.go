package session

import "testing"

// A host whose trim is still running must not get a second one stacked on it.
func TestTrimGuardOnePerHost(t *testing.T) {
	m := &Manager{}
	if !m.beginTrim("jupiter") {
		t.Fatal("first trim on a host should be allowed")
	}
	if m.beginTrim("jupiter") {
		t.Fatal("second trim must wait for the first to finish")
	}
	if !m.beginTrim("utopia") {
		t.Fatal("a different host is independent")
	}
	m.endTrim("jupiter")
	if !m.beginTrim("jupiter") {
		t.Fatal("after the trim ends the host is free again")
	}
}
