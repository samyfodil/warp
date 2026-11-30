package runtime

// DetachArrayBuffer's shared-buffer brand check.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ── DetachArrayBuffer ─────────────────────────────────────────────────────────────

// TestDetachRefusesSharedArrayBuffer: detaching is asserted-impossible for a shared buffer. Its byteLength
// lives in the shared store, so zeroing it would be seen by every other agent holding that handle.
//
// ABLATION: delete the ABShared guard in DetachArrayBuffer and the second agent's view goes to
// length 0 without anything in its own program having touched the buffer.
func TestDetachRefusesSharedArrayBuffer(t *testing.T) {
	h, release := newSharedStore(t, 32)
	defer release()
	a := newAgent(t, `0`)
	defer a.Close()
	shareInto(t, a, h, "sab")
	other := newAgent(t, `new Int32Array(sab).length`)
	defer other.Close()
	shareInto(t, other, h, "sab")

	buf, err := a.GetProperty(value.NewObject(a.globalObj), "sab")
	if err != nil {
		t.Fatalf("read sab: %v", err)
	}
	if _, derr := a.DetachArrayBuffer(buf); derr == nil {
		t.Fatal("DetachArrayBuffer accepted a SharedArrayBuffer")
	}
	if got := sabLookup(h).byteLen.Load(); got != 32 {
		t.Fatalf("the store's byteLength is %d after a refused detach, want 32", got)
	}
	if got := other.ToString(runAgent(t, other, "other agent")); got != "8" {
		t.Fatalf("a second agent's view is %s elements long, want 8 — the detach reached its buffer", got)
	}
	// A plain ArrayBuffer still detaches.
	p := newAgent(t, `var b=new ArrayBuffer(8); b`)
	defer p.Close()
	if _, derr := p.DetachArrayBuffer(runAgent(t, p, "plain")); derr != nil {
		t.Fatalf("DetachArrayBuffer refused a plain ArrayBuffer: %v", derr)
	}
}
