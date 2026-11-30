package runtime

import (
	"os"
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Every internal/js/runtime test runs with released argument slots poisoned, so a host function that keeps
// its args slice past the call computes a wrong value in some test instead of passing silently.
func init() { zzArgPoison = os.Getenv("ZZ_ARGPOISON") != "0" }

// TestArgStackLifetime: slots are LIFO, a callee's append cannot reach the next caller's slots, a
// grown buffer leaves handed-out slices intact, and a slice kept past its release reads the poison.
func TestArgStackLifetime(t *testing.T) {
	v := &VM{}
	a, ma := v.argTake(2)
	a[0], a[1] = value.Number(1), value.Number(2)
	b, mb := v.argTake(1)
	b[0] = value.Number(3)
	if grown := append(a, value.Number(9)); &grown[0] == &a[0] {
		t.Fatal("append to a capped args slice reused its backing array")
	}
	if b[0] != value.Number(3) {
		t.Fatal("append clobbered the next caller's slot")
	}
	big, mbig := v.argTake(500)
	big[0] = value.Number(4)
	if a[1] != value.Number(2) || b[0] != value.Number(3) {
		t.Fatal("growing the buffer disturbed slices already handed out")
	}
	v.argRelease(mbig)
	v.argRelease(mb)
	c, mc := v.argTake(1)
	c[0] = value.Number(5)
	v.argRelease(mc)
	v.argRelease(ma)
	d, md := v.argTake(3)
	defer v.argRelease(md)
	if d[0] != argPoison {
		t.Fatalf("released slot reads %v, want the poison", d[0])
	}
}
