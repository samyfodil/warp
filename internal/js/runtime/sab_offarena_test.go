package runtime

// The load-bearing invariant of the off-arena SharedArrayBuffer design (sabstore.go).
//
// A SharedArrayBuffer's bytes live outside any VM's mem arena, in a process-global registry, and a VM
// holds one reference per handle it has adopted. Reachability is decided by a census taken while
// marking: markInternalCell's TagArrayBuffer arm records every shared cell it is dispatched for, and
// collect() releases `adopted minus census` right after Sweep. That is sound only because all three
// tracer paths pair mem.Mark with the markInternalCell dispatch (markObjectBody, markRemembered,
// markCellRef). A fourth path that marked an internal cell directly would drop a live store from the
// census and hand a second agent a freed buffer. So the invariant is asserted post-sweep, both ways:
//
//	(a) every live ABShared cell's handle is in adopted     - a missed census arm frees bytes in use
//	(b) every adopted handle has at least one live ABShared cell - a missed release leaks the bytes
//
// Ablation: delete the `case value.TagArrayBuffer` arm from markInternalCell (object.go) and
// TestSABCensusInvariant fails on (a) at the first collect that sees a live SharedArrayBuffer.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// sabLiveHandles returns, per handle, how many LIVE shared ArrayBuffer cells this VM's arena holds.
// Valid only right after a Sweep, which rewrites every dead run's header as TagFree, so a bump-order
// walk visits exactly the survivors.
func sabLiveHandles(v *VM) map[uint32]int {
	out := map[uint32]int{}
	v.mem.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == value.TagArrayBuffer && v.readU32(uint32(ref), value.ABFlagsOff)&value.ABShared != 0 {
			out[v.readU32(uint32(ref), value.ABHandleOff)]++
		}
		return true
	})
	return out
}

// checkSABInvariant asserts the two-way set equality above, plus the two ways a cell can survive a
// the two ways a cell can survive a sweep without being marked, pinned (mem.Pin) and tenured, would
// make a live cell invisible to the census and get its store released; nothing does either today.
func checkSABInvariant(t *testing.T, v *VM, what string) {
	t.Helper()
	live := sabLiveHandles(v)
	for h, n := range live {
		if _, ok := v.sabAdopted[h]; !ok {
			t.Fatalf("%s: %d live shared ArrayBuffer cell(s) hold handle %d, which this VM has NOT adopted — "+
				"its off-arena store can be freed under a live cell (cross-agent stale read)", what, n, h)
		}
	}
	for h := range v.sabAdopted {
		if live[h] == 0 {
			t.Fatalf("%s: adopted handle %d has no live shared ArrayBuffer cell — the store is leaked", what, h)
		}
	}
	v.mem.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag != value.TagArrayBuffer {
			return true
		}
		if v.mem.IsPinned(ref) {
			t.Fatalf("%s: ArrayBuffer cell %d is pinned — it survives a sweep unmarked, so the census "+
				"never sees it and its store is released while it lives", what, ref)
		}
		if v.mem.IsTenured(ref) {
			t.Fatalf("%s: ArrayBuffer cell %d is TENURED — markOne skips the sealed prefix, so the census "+
				"never sees it and its store is released while it lives", what, ref)
		}
		return true
	})
}

// runSAB compiles and runs src with builtins installed, optionally collecting at every safe point.
func runSAB(t *testing.T, src string, stress bool) *VM {
	t.Helper()
	m := mem.New(1<<22, 1<<16)
	v := loadVM(t, m, src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	m.SetGCStress(stress)
	if _, err := v.Run(); err != nil {
		t.Fatalf("run(%q): %v", src, err)
	}
	m.SetGCStress(false)
	return v
}

// forceCollect runs a full cycle unconditionally: collect() skips the mark when nothing was allocated
// since the last sweep, which is the state after Run() returns.
func forceCollect(v *VM) {
	v.mem.SetGCStress(true)
	v.gcFull = true
	v.collect()
	v.gcFull = false
	v.mem.SetGCStress(false)
}

// TestSABCensusInvariant: post-sweep the adopted set and the live-cell set agree exactly, over shapes
// that make a SharedArrayBuffer live, dead, aliased, view-held and grown, each under gcStress.
func TestSABCensusInvariant(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want int // handles this VM must still hold after the final collect
	}{
		{"live root", `var s = new SharedArrayBuffer(64); s.byteLength`, 1},
		// Reachable only through a typed array's TABufferOff: the census must arrive via the TagTypedArray
		// arm's markPush of the buffer object.
		{"live via view only", `var a = new Int32Array(new SharedArrayBuffer(64)); a[3] = 7; a[3]`, 1},
		{"live via dataview only", `var d = new DataView(new SharedArrayBuffer(64)); d.setInt32(0, 5); d.getInt32(0)`, 1},
		{"two live", `var x = new SharedArrayBuffer(8), y = new SharedArrayBuffer(16); x.byteLength + y.byteLength`, 2},
		{"live behind object graph", `var o = {list: [{buf: new SharedArrayBuffer(32)}]}; o.list[0].buf.byteLength`, 1},
		{"dead after drop", `var s = new SharedArrayBuffer(64); s = null; 1`, 0},
		{"churn all dead", `var n = 0; for (var i = 0; i < 40; i++) { var t = new SharedArrayBuffer(16); n += t.byteLength; } t = null; n`, 0},
		{"churn one survivor", `var keep = new SharedArrayBuffer(8); for (var i = 0; i < 40; i++) { var t = new SharedArrayBuffer(16); } t = null; keep.byteLength`, 1},
		{"growable grown", `var s = new SharedArrayBuffer(8, {maxByteLength: 64}); s.grow(40); s.byteLength`, 1},
		{"slice makes a second", `var s = new SharedArrayBuffer(16); var t = s.slice(0, 8); s.byteLength + t.byteLength`, 2},
		{"plain buffer adopts nothing", `var a = new ArrayBuffer(64); var b = new Uint8Array(a); b[0] = 1; a.byteLength`, 0},
	}
	// Without stress the first collection is the forced one below, so a census bug shows as a set
	// difference; with stress the collector runs mid-construction, where a missed tracer path would hide.
	for _, tc := range cases {
		for _, stress := range []bool{false, true} {
			name := tc.name
			if stress {
				name += " (gcStress)"
			}
			t.Run(name, func(t *testing.T) {
				v := runSAB(t, tc.src, stress)
				defer v.Close()
				checkSABInvariant(t, v, "after run")
				forceCollect(v)
				checkSABInvariant(t, v, "after final collect")
				if got := len(v.sabAdopted); got != tc.want {
					t.Fatalf("adopted handles = %d, want %d", got, tc.want)
				}
			})
		}
	}
}

// TestSABStoreOutlivesOneVM: a store adopted by two VMs survives one of them dropping every reference
// and being torn down; the survivor still reads its bytes.
func TestSABStoreOutlivesOneVM(t *testing.T) {
	a := runSAB(t, `var s = new SharedArrayBuffer(32); var v = new Uint8Array(s); v[0] = 0xAB; v[0]`, false)
	defer a.Close()
	forceCollect(a)
	checkSABInvariant(t, a, "vm A after collect")
	if len(a.sabAdopted) != 1 {
		t.Fatalf("vm A adopted = %d, want 1", len(a.sabAdopted))
	}
	var handle uint32
	for h := range a.sabAdopted {
		handle = h
	}
	if got := sabRefs(handle); got != 1 {
		t.Fatalf("refs after creation = %d, want 1", got)
	}

	// A second VM adopts the same handle and builds its own cell over it (the broadcast-receive path).
	b := loadVM(t, mem.New(1<<20, 1<<16), `var out = new Uint8Array(shared); out[0] * 1000 + shared.byteLength`)
	defer b.Close()
	if err := b.InstallBuiltins(); err != nil {
		t.Fatalf("vm B InstallBuiltins: %v", err)
	}
	s := b.sabAdopt(handle)
	if s == nil {
		t.Fatal("vm B could not adopt the handle")
	}
	if got := sabRefs(handle); got != 2 {
		t.Fatalf("refs after second adoption = %d, want 2", got)
	}
	cell, err := b.mem.Alloc(value.TagArrayBuffer, value.ABSharedSize)
	if err != nil {
		t.Fatalf("vm B alloc: %v", err)
	}
	c := uint32(cell)
	// Everything a receiving cell needs comes out of the store, not the originating cell.
	flags := uint32(value.ABShared)
	if s.growable {
		flags |= value.ABResizable
	}
	b.writeU32(c, value.ABFlagsOff, flags)
	b.writeU32(c, value.ABMaxByteLenOff, s.maxByteLen)
	b.writeU32(c, value.ABHandleOff, handle)
	obj, err := b.newObject()
	if err != nil {
		t.Fatalf("vm B newObject: %v", err)
	}
	b.writeU32(obj.Ref(), value.ObjProtoOff, b.sharedArrayBufferProto)
	b.setObjInternal(obj.Ref(), c)
	if err := b.putGlobal("shared", obj, false); err != nil {
		t.Fatalf("vm B putGlobal: %v", err)
	}

	for _, name := range []string{"s", "v"} {
		if err := a.putGlobal(name, value.Null, false); err != nil {
			t.Fatalf("vm A putGlobal(%s): %v", name, err)
		}
	}
	forceCollect(a)
	checkSABInvariant(t, a, "vm A after dropping the buffer")
	if len(a.sabAdopted) != 0 {
		t.Fatalf("vm A adopted = %d after dropping, want 0", len(a.sabAdopted))
	}
	if got := sabRefs(handle); got != 1 {
		t.Fatalf("refs after vm A released = %d, want 1 (vm B still holds it)", got)
	}

	// VM B runs JS over bytes VM A wrote into an arena B has never seen: 0xAB * 1000 + 32.
	res, rerr := b.Run()
	if rerr != nil {
		t.Fatalf("vm B run: %v", rerr)
	}
	if got := b.ToString(res); got != "171032" {
		t.Fatalf("vm B computed %s over the shared store, want 171032 (0xAB * 1000 + 32)", got)
	}
	forceCollect(b)
	checkSABInvariant(t, b, "vm B after collect")
	if len(b.sabAdopted) != 1 {
		t.Fatalf("vm B adopted = %d, want 1", len(b.sabAdopted))
	}

	b.Close()
	if got := sabRefs(handle); got != 0 {
		t.Fatalf("refs after vm B teardown = %d, want 0", got)
	}
	if sabLookup(handle) != nil {
		t.Fatalf("handle %d still resolves after its last release", handle)
	}
}

// TestSABHandlesAreNeverRecycled: the monotonic counter is what makes ABA impossible — a handle that
// outlives its store must FAIL to resolve, never resolve to a different store.
func TestSABHandlesAreNeverRecycled(t *testing.T) {
	h1, _ := sabAlloc(8, 8, false)
	sabRelease(h1)
	if sabLookup(h1) != nil {
		t.Fatalf("handle %d still resolves after release", h1)
	}
	h2, _ := sabAlloc(8, 8, false)
	defer sabRelease(h2)
	if h2 == h1 {
		t.Fatalf("handle %d was recycled — a stale handle would resolve to the WRONG store (ABA)", h1)
	}
}

// TestSABStoreIsEightByteAligned: BigInt64Array atomics need 8-byte alignment, and Go's tiny allocator
// can return sub-8 alignment for a small odd-sized []byte. The store is a []uint64 so it cannot.
func TestSABStoreIsEightByteAligned(t *testing.T) {
	for _, n := range []uint32{0, 1, 3, 5, 7, 9, 15, 17, 33} {
		h, s := sabAlloc(n, n, false)
		b := s.bytes()
		if uint32(len(b)) < n {
			sabRelease(h)
			t.Fatalf("store for %d bytes has only %d", n, len(b))
		}
		if n > 0 && uintptr(unsafe.Pointer(&b[0]))%8 != 0 {
			sabRelease(h)
			t.Fatalf("store for %d bytes is not 8-byte aligned", n)
		}
		sabRelease(h)
	}
}

// TestABDataOffHasExactlyOneReader: value.ABDataOff addresses inline arena bytes, which a shared buffer
// lacks, so only the inline branch of abData may read it. value.ABByteLenOff is dead for a shared buffer
// not over an embedder's bytes (its byteLength is an off-arena atomic); abByteLen/abSetByteLen must be
// its only accessors.
func TestABDataOffHasExactlyOneReader(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	allowed := map[string][]string{
		"value.ABDataOff":    {"func (vm *VM) abData("},
		"value.ABByteLenOff": {"func (vm *VM) abByteLen(", "func (vm *VM) abSetByteLen("},
		// SharedArrayBufferHandle / sharedArrayBufferOver are the cross-agent handoff seam: the ONLY
		// places a handle legitimately leaves or enters a cell besides construction.
		"value.ABHandleOff": {"func (vm *VM) sabStoreOf(", "func (vm *VM) sabCensusAdd(", "func (vm *VM) allocArrayBufferCell(",
			"func (vm *VM) SharedArrayBufferHandle(", "func (vm *VM) sharedArrayBufferOver(",
			"func (vm *VM) NewExternalArrayBuffer(", "func (vm *VM) DetachExternalArrayBuffer(", "func (vm *VM) extBytes(",
			"func (vm *VM) extCensusAdd("},
	}
	seen := map[string]int{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, rerr := os.ReadFile(f)
		if rerr != nil {
			t.Fatalf("read %s: %v", f, rerr)
		}
		src := string(data)
		for sym, owners := range allowed {
			for i := 0; i < len(src); {
				j := strings.Index(src[i:], sym)
				if j < 0 {
					break
				}
				at := i + j
				i = at + len(sym)
				seen[sym]++
				if !insideOneOf(src, at, owners) {
					t.Errorf("%s:%d: %s is used outside %v — a SharedArrayBuffer has no inline bytes and "+
						"no per-cell byteLength, so this site reads the wrong thing for one",
						f, 1+strings.Count(src[:at], "\n"), sym, owners)
				}
			}
		}
	}
	// A guard that scans nothing passes vacuously; every symbol must actually have been found.
	for sym := range allowed {
		if seen[sym] == 0 {
			t.Fatalf("%s was not found in any non-test file — this guard is scanning nothing", sym)
		}
	}
}

// insideOneOf reports whether byte offset at falls inside the body of one of the named functions —
// i.e. between its `func …(` header and the next top-level `\nfunc `.
func insideOneOf(src string, at int, headers []string) bool {
	for _, h := range headers {
		start := strings.Index(src, h)
		if start < 0 {
			continue
		}
		end := strings.Index(src[start+len(h):], "\nfunc ")
		if end < 0 {
			end = len(src)
		} else {
			end += start + len(h)
		}
		if at >= start && at < end {
			return true
		}
	}
	return false
}
