package tls

import (
	"slices"
	"testing"
)

// A shutdown asked for while the handshake's last flight is held (close_notify written into it) is
// handed to the loop after that flight, and one asked for once nothing is held at once; a dropped
// flight still lets the shutdown finish.
func TestAfterFlushFollowsHeldWrites(t *testing.T) {
	var got []string
	c := newMemConn(func(p []byte) { got = append(got, string(p)) })
	c.Write([]byte("finished,"))
	c.Write([]byte("close_notify"))
	c.afterFlush(func() { got = append(got, "shutdown") })
	if len(got) != 0 {
		t.Fatalf("handed to the loop while the flight is held: %q", got)
	}
	c.unhold(false)
	c.afterFlush(func() { got = append(got, "after") })
	if want := []string{"finished,close_notify", "shutdown", "after"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	got = nil
	d := newMemConn(func(p []byte) { got = append(got, string(p)) })
	d.Write([]byte("close_notify"))
	d.afterFlush(func() { got = append(got, "shutdown") })
	d.unhold(true)
	if want := []string{"shutdown"}; !slices.Equal(got, want) {
		t.Fatalf("dropped flight: got %q, want %q", got, want)
	}
}
